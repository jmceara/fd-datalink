package app

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/jmceara/fd-datalink/api"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/hfdl"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
)

// bandsFile is where the band planner keeps what it learnt, next to the configuration file.
const bandsFile = "hfdl-bands.json"

// coverageFile is where the propagation and reach aggregators keep their memory, next to the configuration file.
const coverageFile = "coverage.json"

// hfdlParts is the HFDL state of a receiver: the system table (kept in a file), the aircraft identifiers and the
// band planner of the HF receivers.
type hfdlParts struct {
	table *systable.Store
	cache *hfdl.Cache
	bands *bandPlanner
	path  string // of the system table, "" when kept in memory only
}

// beside resolves a file name against the folder of the configuration file; a memory-only configuration keeps
// nothing on disk ("").
func beside(cfgPath, name string) string {
	switch {
	case filepath.IsAbs(name):
		return name
	case cfgPath == "":
		return ""
	}
	return filepath.Join(filepath.Dir(cfgPath), name)
}

// systablePath is the file of the system table the configuration names.
func systablePath(c *config.Config, cfgPath string) string {
	name := c.HFDL.SystemTable
	if name == "" {
		name = config.DefaultSystemTable
	}
	return beside(cfgPath, name)
}

// bandsJSON is what the band planner learnt, for the interface.
func (p *hfdlParts) bandsJSON() []api.HFDLBand {
	snap := p.bands.snapshot()
	out := make([]api.HFDLBand, 0, len(snap))
	for _, s := range snap {
		b := api.HFDLBand{FreqHz: s.FreqHz, Hour: s.Hour, PerMin: s.PerMin, Dwells: s.Dwells}
		if s.LastSec > 0 {
			b.Last = time.Unix(s.LastSec, 0).UTC()
		}
		out = append(out, b)
	}
	return out
}

// setTable puts an uploaded system table in force and writes it to its file.
func (p *hfdlParts) setTable(e *engine.Engine) func(*systable.Table) error {
	return func(t *systable.Table) error {
		if p.path != "" {
			if err := t.Save(p.path); err != nil {
				return err
			}
		}
		e.SetHFDLTable(t)
		return nil
	}
}

// newHFDLParts loads the system table, when there is one, and the band planner's memory.
func newHFDLParts(c *config.Config, cfgPath string, logf func(string, ...any)) *hfdlParts {
	p := &hfdlParts{path: systablePath(c, cfgPath), bands: newBandPlanner(beside(cfgPath, bandsFile))}
	var t *systable.Table
	if p.path != "" {
		var err error
		switch t, err = systable.Load(p.path); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			logf("hfdl: system table %s: %v", p.path, err)
		default:
			logf("hfdl: system table version %d, %d ground stations", t.Version, len(t.Stations))
		}
	}
	path := p.path
	p.table = systable.NewStore(t, func(t *systable.Table) {
		logf("hfdl: system table version %d heard on the air, %d ground stations", t.Version, len(t.Stations))
		if path == "" {
			return
		}
		if err := t.Save(path); err != nil {
			logf("hfdl: saving the system table: %v", err)
		}
	})
	p.cache = hfdl.NewCache(cacheTTL(c))
	return p
}

func cacheTTL(c *config.Config) time.Duration {
	m := c.HFDL.CacheTTLMin
	if m <= 0 {
		m = config.DefaultCacheTTLMin
	}
	return time.Duration(m) * time.Minute
}

// tableChannels are the HFDL channels the system table gives when the operator asked for them: every frequency of
// every station, named after the station.
func tableChannels(c *config.Config, t *systable.Table) []config.Channel {
	if !c.HFDL.TableChannels || t == nil {
		return nil
	}
	seen := map[int64]bool{}
	var out []config.Channel
	for _, s := range t.Stations {
		for _, khz := range s.FreqsKHz {
			hz := int64(math.Round(khz * 1000))
			if seen[hz] || !config.IsHF(hz) {
				continue
			}
			seen[hz] = true
			out = append(out, config.Channel{ID: "hfdl-" + fmtKHz(hz), Label: hfdl.StationName(t, s.ID), FreqHz: hz, Enabled: true,
				Mode: config.ModeHFDL})
		}
	}
	return out
}

// fmtKHz writes a frequency in kHz without a needless decimal ("8927", "8927.5").
func fmtKHz(hz int64) string { return strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) }

// fmtSscan reads a number written by fmtKHz.
func fmtSscan(s string, v *float64) (int, error) { return fmt.Sscan(s, v) }

// bandsOf lists, for each window of a hopping plan, the listed frequencies of the HFDL channels inside it.
func bandsOf(p Plan) [][]int64 {
	out := make([][]int64, len(p.Turns))
	for i, centre := range p.Turns {
		for _, c := range p.Channels {
			if c.Mode == message.ModeHFDL && abs(c.FreqHz+engine.HFDLOffsetHz-centre) <= p.Half {
				out[i] = append(out[i], c.FreqHz)
			}
		}
		slices.Sort(out[i])
	}
	return out
}

// hopper is the band planner's side of one receiver: at the end of each dwell it tells the planner what every
// frequency of the band in hand gave, and asks for the next band.
type hopper struct {
	id     string
	plan   Plan
	bands  [][]int64
	freqOf map[string]int64 // channel id → listed frequency
	p      *bandPlanner
	status func() engine.Status
	logf   func(string, ...any)
	// what the counters read when the band in hand was taken
	since  time.Time
	counts map[int64]uint64
}

func newHopper(id string, plan Plan, p *bandPlanner, status func() engine.Status, logf func(string, ...any)) *hopper {
	h := &hopper{id: id, plan: plan, bands: bandsOf(plan), freqOf: map[string]int64{}, p: p, status: status, logf: logf}
	for _, c := range plan.Channels {
		h.freqOf[c.ID] = c.FreqHz
	}
	return h
}

// heard is what every HFDL channel of the receiver decoded so far (squitters and MPDUs, whatever they carried).
func (h *hopper) heard() map[int64]uint64 {
	out := map[int64]uint64{}
	for _, ch := range h.status().Channels {
		if f, ok := h.freqOf[ch.ID]; ok {
			out[f] = ch.HFDL.Squitters + ch.HFDL.MPDUs
		}
	}
	return out
}

// next learns from the dwell that ends now and returns the centre of the next band.
func (h *hopper) next(now time.Time) int64 {
	cur := h.heard()
	if h.counts != nil {
		gained := map[int64]uint64{}
		for _, f := range h.p.heldBand(h.id) {
			if c, ok := cur[f]; ok && c >= h.counts[f] {
				gained[f] = c - h.counts[f]
			}
		}
		h.p.learn(gained, now.Sub(h.since), now)
	}
	i := h.p.choose(h.id, h.bands, now)
	h.since, h.counts = now, cur
	if h.logf != nil && len(h.bands[i]) > 0 {
		h.logf("device %s: HF band %s-%s kHz for the next dwell", h.id, fmtKHz(h.bands[i][0]), fmtKHz(h.bands[i][len(h.bands[i])-1]))
	}
	return h.plan.Turns[i]
}

// heldBand is the band receiver id holds now.
func (b *bandPlanner) heldBand(id string) []int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held[id]
}

// dwellOf is how long the band planner keeps a band.
func dwellOf(c *config.Config) time.Duration {
	m := c.HFDL.Schedule.DwellMin
	if m <= 0 {
		m = config.DefaultDwellMin
	}
	return time.Duration(m) * time.Minute
}
