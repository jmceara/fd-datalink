package engine

import (
	"encoding/json"
	"math"
	"os"
	"slices"
	"sync"
	"time"
)

// Coverage keeps, in memory, what the receivers heard over the last CoverageDays days, to show how the bands
// propagate and how far the station reaches. The HFDL part is a matrix of ground station x band x UTC hour: how many
// data segments and squitters, and the best SNR. The memory is written to a file now and then (Save), never read from
// disk to answer a request.

// CoverageDays is how many UTC days the aggregators keep.
const CoverageDays = 31

// Coverage aggregates propagation and reach. Safe for concurrent use; the zero value is not ready, use NewCoverage.
type Coverage struct {
	mu    sync.Mutex
	now   func() time.Time
	path  string
	dirty bool
	saved time.Time
	prop  map[string]map[propKey]*propCell // by UTC day "2006-01-02"
}

type propKey struct {
	GS   uint8
	Band int // floor of the frequency in MHz
	Hour int
}

type propCell struct {
	Name     string
	Messages uint32
	Squitter uint32
	BestSNR  float64
}

// NewCoverage returns an aggregator using now as its clock (nil: time.Now). With a path it loads what an earlier run
// saved there; a missing or damaged file starts empty.
func NewCoverage(path string, now func() time.Time) *Coverage {
	if now == nil {
		now = time.Now
	}
	c := &Coverage{now: now, path: path, prop: map[string]map[propKey]*propCell{}}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			var f coverageFile
			if json.Unmarshal(raw, &f) == nil {
				c.load(f)
			}
		}
	}
	return c
}

// HFBand is the band an HFDL frequency belongs to: its whole MHz (8977 kHz is band 8).
func HFBand(freqHz float64) int { return int(math.Floor(freqHz / 1e6)) }

// NoteHFDL counts one HFDL segment of ground station gs heard on freqHz at time at: a squitter or a data segment,
// with its SNR in dB.
func (c *Coverage) NoteHFDL(gs uint8, name string, freqHz float64, squitter bool, snrDB float64, at time.Time) {
	if c == nil || freqHz <= 0 {
		return
	}
	at = at.UTC()
	day := at.Format(time.DateOnly)
	k := propKey{gs, HFBand(freqHz), at.Hour()}
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.prop[day]
	if d == nil {
		d = map[propKey]*propCell{}
		c.prop[day] = d
		c.pruneLocked(at)
	}
	cell := d[k]
	if cell == nil {
		if len(d) >= 4096 {
			return
		}
		cell = &propCell{BestSNR: math.Inf(-1)}
		d[k] = cell
	}
	if name != "" {
		cell.Name = name
	}
	if squitter {
		cell.Squitter++
	} else {
		cell.Messages++
	}
	if !math.IsNaN(snrDB) && !math.IsInf(snrDB, 0) && snrDB > cell.BestSNR {
		cell.BestSNR = snrDB
	}
	c.dirty = true
}

// pruneLocked drops the days older than CoverageDays before at.
func (c *Coverage) pruneLocked(at time.Time) {
	old := at.AddDate(0, 0, -CoverageDays).Format(time.DateOnly)
	for day := range c.prop {
		if day <= old {
			delete(c.prop, day)
		}
	}
}

// PropCell is one cell of the propagation matrix, summed over the days asked.
type PropCell struct {
	Station    uint8   `json:"station"`
	Name       string  `json:"name,omitempty"`
	BandMHz    int     `json:"band_mhz"`
	Hour       int     `json:"hour"`
	Messages   uint32  `json:"messages"`
	Squitters  uint32  `json:"squitters"`
	BestSNRdB  float64 `json:"best_snr_db"`
	LastDayUTC string  `json:"last_day"`
}

// Propagation sums the matrix over the last days UTC days (today included); days is clamped to 1..CoverageDays.
// The cells are sorted by station, band and hour.
func (c *Coverage) Propagation(days int) []PropCell {
	days = max(1, min(days, CoverageDays))
	now := c.now().UTC()
	first := now.AddDate(0, 0, 1-days).Format(time.DateOnly)
	c.mu.Lock()
	defer c.mu.Unlock()
	sum := map[propKey]*PropCell{}
	for day, d := range c.prop {
		if day < first {
			continue
		}
		for k, cell := range d {
			p := sum[k]
			if p == nil {
				p = &PropCell{Station: k.GS, BandMHz: k.Band, Hour: k.Hour, BestSNRdB: math.Inf(-1)}
				sum[k] = p
			}
			if cell.Name != "" && day >= p.LastDayUTC {
				p.Name = cell.Name
			}
			p.Messages += cell.Messages
			p.Squitters += cell.Squitter
			p.BestSNRdB = math.Max(p.BestSNRdB, cell.BestSNR)
			p.LastDayUTC = max(p.LastDayUTC, day)
		}
	}
	out := make([]PropCell, 0, len(sum))
	for _, p := range sum {
		if math.IsInf(p.BestSNRdB, -1) {
			p.BestSNRdB = 0
		}
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b PropCell) int {
		if a.Station != b.Station {
			return int(a.Station) - int(b.Station)
		}
		if a.BandMHz != b.BandMHz {
			return a.BandMHz - b.BandMHz
		}
		return a.Hour - b.Hour
	})
	return out
}

// coverageFile is the memory on disk.
type coverageFile struct {
	Prop map[string][]propRow `json:"prop"`
}

type propRow struct {
	GS   uint8   `json:"gs"`
	Name string  `json:"name,omitempty"`
	Band int     `json:"band"`
	Hour int     `json:"hour"`
	Msgs uint32  `json:"msgs"`
	Sq   uint32  `json:"sq"`
	SNR  float64 `json:"snr"`
}

func (c *Coverage) load(f coverageFile) {
	for day, rows := range f.Prop {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			continue
		}
		d := map[propKey]*propCell{}
		for _, r := range rows {
			if r.Hour < 0 || r.Hour > 23 || len(d) >= 4096 {
				continue
			}
			snr := r.SNR
			if snr <= -900 {
				snr = math.Inf(-1) // saved for "no SNR yet"
			}
			d[propKey{r.GS, r.Band, r.Hour}] = &propCell{Name: r.Name, Messages: r.Msgs, Squitter: r.Sq, BestSNR: snr}
		}
		c.prop[day] = d
	}
	c.pruneLocked(c.now().UTC())
}

// coverageSaveEvery bounds how often the memory is written (the SD card of a small computer).
const coverageSaveEvery = time.Hour

// Save writes the memory when it changed and coverageSaveEvery passed, or always with force (shutdown).
func (c *Coverage) Save(now time.Time, force bool) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.path == "" || !c.dirty || !force && now.Sub(c.saved) < coverageSaveEvery {
		c.mu.Unlock()
		return nil
	}
	f := coverageFile{Prop: map[string][]propRow{}}
	for day, d := range c.prop {
		rows := make([]propRow, 0, len(d))
		for k, cell := range d {
			snr := cell.BestSNR
			if math.IsInf(snr, -1) {
				snr = -999
			}
			rows = append(rows, propRow{k.GS, cell.Name, k.Band, k.Hour, cell.Messages, cell.Squitter, snr})
		}
		f.Prop[day] = rows
	}
	c.dirty, c.saved = false, now
	path := c.path
	c.mu.Unlock()
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
