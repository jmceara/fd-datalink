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
	polar map[string]*polarDay             // by UTC day
	// station gives the position of the antenna; false until it is known.
	station func() (lat, lon float64, ok bool)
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
	c := &Coverage{now: now, path: path, prop: map[string]map[propKey]*propCell{}, polar: map[string]*polarDay{}}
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
	for day := range c.polar {
		if day <= old {
			delete(c.polar, day)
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
	Prop  map[string][]propRow  `json:"prop"`
	Polar map[string][]polarRow `json:"polar,omitempty"`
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
	for day, rows := range f.Polar {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			continue
		}
		d := &polarDay{}
		for _, r := range rows {
			if r.Mode < 0 || r.Mode >= polarModes || r.Sector < 0 || r.Sector >= PolarSectors || r.Alt < 0 || r.Alt >= PolarAlts ||
				!(r.MaxKm >= 0 && r.MaxKm <= MaxVHFKm) {
				continue
			}
			d[r.Mode][r.Sector][r.Alt] = polarCell{MaxKm: float32(r.MaxKm), N: r.N}
		}
		c.polar[day] = d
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
	f := coverageFile{Prop: map[string][]propRow{}, Polar: map[string][]polarRow{}}
	for day, d := range c.polar {
		var rows []polarRow
		for m := range d {
			for sec := range d[m] {
				for a, cell := range d[m][sec] {
					if cell.N > 0 {
						rows = append(rows, polarRow{m, sec, a, float64(cell.MaxKm), cell.N})
					}
				}
			}
		}
		f.Polar[day] = rows
	}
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

// The VHF polar diagram: the farthest aircraft heard in each 10 degree sector of bearing from the antenna, by
// altitude band, for ACARS and VDL mode 2, from the positions the messages carry.

// Polar diagram geometry.
const (
	// PolarSectors is the number of bearing sectors (10 degrees each, sector 0 from north).
	PolarSectors = 36
	// PolarAlts is the number of altitude bands: below 10000 ft, 10000-20000, 20000-30000, 30000-40000, 40000 and above,
	// and unknown altitude.
	PolarAlts = 6
	// MaxVHFKm is the farthest a position is believed on VHF (line of sight from FL450 is about 480 km, the radio
	// horizon of a good antenna less): a position beyond is a decoding or parsing error and is dropped.
	MaxVHFKm = 450
)

const polarModes = 2 // 0 ACARS, 1 VDL mode 2

type polarCell struct {
	MaxKm float32
	N     uint32
}

type polarDay [polarModes][PolarSectors][PolarAlts]polarCell

type polarRow struct {
	Mode   int     `json:"m"`
	Sector int     `json:"s"`
	Alt    int     `json:"a"`
	MaxKm  float64 `json:"km"`
	N      uint32  `json:"n"`
}

// SetStation tells where the antenna is: f is called for every position noted (it must be cheap), false while unknown.
func (c *Coverage) SetStation(f func() (lat, lon float64, ok bool)) {
	c.mu.Lock()
	c.station = f
	c.mu.Unlock()
}

// altBand is the altitude band of a position (PolarAlts-1 when the altitude is unknown).
func altBand(altFt int, has bool) int {
	if !has {
		return PolarAlts - 1
	}
	return max(0, min(altFt/10000, PolarAlts-2))
}

// greatCircle returns the distance in km and the initial bearing in degrees [0, 360) from point 1 to point 2.
func greatCircle(lat1, lon1, lat2, lon2 float64) (km, bearing float64) {
	const r = 6371.0088
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dl := (lon2 - lon1) * math.Pi / 180
	a := math.Sin((p2-p1)/2)*math.Sin((p2-p1)/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	km = 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
	y := math.Sin(dl) * math.Cos(p2)
	x := math.Cos(p1)*math.Sin(p2) - math.Sin(p1)*math.Cos(p2)*math.Cos(dl)
	bearing = math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
	return km, bearing
}

// NotePosition counts an aircraft position heard by this station on ACARS (vdl2 false) or VDL mode 2. A position
// farther than MaxVHFKm, outside the globe, or heard while the station position is unknown is dropped.
func (c *Coverage) NotePosition(vdl2 bool, lat, lon float64, altFt int, hasAlt bool, at time.Time) {
	if c == nil || math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.station == nil {
		return
	}
	slat, slon, ok := c.station()
	if !ok {
		return
	}
	km, br := greatCircle(slat, slon, lat, lon)
	if km > MaxVHFKm {
		return
	}
	at = at.UTC()
	day := at.Format(time.DateOnly)
	d := c.polar[day]
	if d == nil {
		d = &polarDay{}
		c.polar[day] = d
		c.pruneLocked(at)
	}
	m := 0
	if vdl2 {
		m = 1
	}
	cell := &d[m][min(int(br/10), PolarSectors-1)][altBand(altFt, hasAlt)]
	cell.N++
	cell.MaxKm = max(cell.MaxKm, float32(km))
	c.dirty = true
}

// PolarSector is one 10 degree sector of the diagram.
type PolarSector struct {
	FromDeg int `json:"from_deg"`
	// MaxKm and N are the farthest distance and the positions counted over every altitude.
	MaxKm float64 `json:"max_km"`
	N     uint32  `json:"n"`
	// ByAlt has PolarAlts entries, one per altitude band (the last is unknown altitude).
	ByAlt []PolarCell `json:"by_alt"`
}

// PolarCell is the reach of one sector in one altitude band.
type PolarCell struct {
	MaxKm float64 `json:"max_km"`
	N     uint32  `json:"n"`
}

// Polar is the reach diagram over the last days days. mode is "acars", "vdl2" or "" for both; Lat and Lon are the
// station position (HasStation false when unknown).
type Polar struct {
	Sectors    []PolarSector
	HasStation bool
	Lat, Lon   float64
}

// Polar returns the reach diagram; days is clamped to 1..CoverageDays.
func (c *Coverage) Polar(mode string, days int) Polar {
	days = max(1, min(days, CoverageDays))
	first := c.now().UTC().AddDate(0, 0, 1-days).Format(time.DateOnly)
	out := Polar{Sectors: make([]PolarSector, PolarSectors)}
	for i := range out.Sectors {
		out.Sectors[i] = PolarSector{FromDeg: i * 10, ByAlt: make([]PolarCell, PolarAlts)}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.station != nil {
		out.Lat, out.Lon, out.HasStation = c.station()
	}
	for day, d := range c.polar {
		if day < first {
			continue
		}
		for m := range d {
			if mode == "acars" && m != 0 || mode == "vdl2" && m != 1 {
				continue
			}
			for sec := range d[m] {
				for a, cell := range d[m][sec] {
					if cell.N == 0 {
						continue
					}
					s := &out.Sectors[sec]
					s.N += cell.N
					s.MaxKm = max(s.MaxKm, float64(cell.MaxKm))
					s.ByAlt[a].N += cell.N
					s.ByAlt[a].MaxKm = max(s.ByAlt[a].MaxKm, float64(cell.MaxKm))
				}
			}
		}
	}
	return out
}
