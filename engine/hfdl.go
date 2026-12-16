package engine

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/hfdl"
	hfdlphy "github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
)

// HFDL channels: the listed frequency is the reference of the single sideband; the PSK carrier sits
// hfdlphy.CarrierHz above it, and the channel handed to the demodulator is centred on that carrier.

// HFDLOffsetHz is how far above a listed HFDL frequency the receiver centres the channel.
const HFDLOffsetHz = hfdlphy.CarrierHz

// hfdlState is what the HFDL channels of one engine share: the system table and the aircraft identifiers.
type hfdlState struct {
	table *systable.Store
	cache *hfdl.Cache
}

// HFDLStats counts what the data segments of an HFDL channel carried.
type HFDLStats struct {
	// Squitters and MPDUs are the segments read; Units the link units inside the MPDUs.
	Squitters, MPDUs, Units uint64
	// ACARS are the units that carried an ACARS block, Reports those with performance or frequency data.
	ACARS, Reports uint64
	// Bad counts segments and units whose check failed.
	Bad uint64
	// NoiseDB is the channel's noise floor in dB of full scale, 0 before the first measure.
	NoiseDB float64
}

type hfdlCounters struct {
	samples, bursts, bad, squitters, mpdus, units, acars, reports atomic.Uint64
	noise                                                         atomic.Uint64 // math.Float64bits of the noise floor
}

// HFDLTable returns the system table in force (nil when none was loaded or heard).
func (e *Engine) HFDLTable() *systable.Table { return e.hfdl.table.Table() }

// SetHFDLTable replaces the system table (a file the operator loaded).
func (e *Engine) SetHFDLTable(t *systable.Table) { e.hfdl.table.Set(t) }

// HFDLAircraft is how many aircraft identifiers the HFDL cache ties to an address now.
func (e *Engine) HFDLAircraft() int { return e.hfdl.cache.Len() }

func (in *Input) newHFDL() {
	in.hdec = hfdl.NewDecoder(in.e.hfdl.table, in.e.hfdl.cache)
	in.hdem = hfdlphy.New(in.onHFDLBurst)
}

// hfdlIQ feeds one block of an HFDL channel.
func (in *Input) hfdlIQ(src []complex64) {
	in.keepHFDL(in.hst.samples.Load(), src) // before Push: a burst it completes is cut from the ring at once
	in.hst.samples.Add(uint64(len(src)))
	in.hdem.Push(src)
	in.hst.noise.Store(floatBits(in.hdem.NoiseDB()))
}

// onHFDLBurst reads one HFDL data segment: its ACARS blocks and aircraft reports become messages, the ground
// station that sent it is noted.
func (in *Input) onHFDLBurst(b hfdlphy.Burst) {
	in.hst.bursts.Add(1)
	in.mu.Lock()
	t := in.t0.Add(time.Duration(float64(b.Start) / in.info.SampleRate * float64(time.Second)))
	in.mu.Unlock()
	meta := message.Meta{Time: t, FreqHz: float64(in.info.FreqHz), Channel: in.info.Number}
	if in.info.Station != "" {
		meta.Origin, meta.Station = message.OriginRemote, in.info.Station
	}
	dd := in.hdec.Decode(b.Data, meta)
	if hfdlOK(dd) {
		in.q.note(in.e.cfg.Now(), b.Errors > 0, b.SNRdB, true)
	} else {
		in.q.failed(in.e.cfg.Now(), 1)
		in.captureHFDL(t, b.Start, b.End, b.SignalDB, b.SNRdB, b.OffsetHz)
	}
	in.noteHFDL(dd, t, b)
	if gs, ok := dd.Station(); ok && dd.Uplink() && dd.Err == nil {
		in.e.noteHFDLStation(gs, dd.Table, float64(in.info.FreqHz)/1e6, t)
	}
	if cv := in.e.cfg.Coverage; cv != nil && dd.Err == nil {
		if gs, ok := dd.Station(); ok {
			cv.NoteHFDL(gs, hfdl.StationName(dd.Table, gs), float64(in.info.FreqHz), dd.SPDU != nil, b.SNRdB, t)
		}
	}
	for _, m := range dd.Messages(meta) {
		m.LevelDB = b.SignalDB
		in.e.frames.Add(1)
		in.e.Ingest(m)
	}
}

// noteHFDL counts a segment by what it carried and keeps it among the channel's recent frames.
func (in *Input) noteHFDL(dd *hfdl.Decoded, t time.Time, b hfdlphy.Burst) {
	h := &in.hst
	switch {
	case dd.SPDU != nil && dd.Err == nil:
		h.squitters.Add(1)
	case dd.MPDU != nil:
		h.mpdus.Add(1)
		for _, u := range dd.Units {
			h.units.Add(1)
			switch {
			case !u.OK:
				h.bad.Add(1)
			case u.ACARS != nil:
				h.acars.Add(1)
			case u.HFNPDU != nil && (u.HFNPDU.Performance != nil || u.HFNPDU.Frequency != nil):
				h.reports.Add(1)
			}
		}
	default:
		h.bad.Add(1)
	}
	text := dd.Text()
	fr := VDL2Frame{Time: t, LevelDB: b.SignalDB, Summary: dd.Summary(),
		Text: fmt.Sprintf("%s, SNR %.1f dB, offset %+.1f Hz\n%s\n%s", b.Mode, b.SNRdB, b.OffsetHz, text, hexOf(dd.Raw))}
	if in.e.wantFrames() {
		f := in.frameOf(t, message.ModeHFDL, b.SignalDB)
		f.SNRdB, f.OffsetHz, f.Rate, f.Uplink = b.SNRdB, b.OffsetHz, b.Mode.String(), dd.Uplink()
		f.Summary, f.Text, f.Raw, f.OK = fr.Summary, text, dd.Raw, hfdlOK(dd)
		in.e.publishFrame(f)
	}
	in.tel.mu.Lock()
	if len(in.tel.frames) == MaxFrames {
		in.tel.frames = slices.Delete(in.tel.frames, 0, 1)
	}
	in.tel.frames = append(in.tel.frames, fr)
	in.tel.mu.Unlock()
}

// hfdlOK reports whether every check of a segment passed.
func hfdlOK(dd *hfdl.Decoded) bool {
	if dd.Err != nil {
		return false
	}
	for _, u := range dd.Units {
		if !u.OK {
			return false
		}
	}
	return true
}

// hexOf is the raw segment as an operator copies it.
func hexOf(b []byte) string {
	var s strings.Builder
	for i, c := range b {
		if i > 0 {
			s.WriteByte(' ')
		}
		fmt.Fprintf(&s, "%02X", c)
	}
	return s.String()
}

func (in *Input) hfdlStats() HFDLStats {
	h := &in.hst
	return HFDLStats{Squitters: h.squitters.Load(), MPDUs: h.mpdus.Load(), Units: h.units.Load(), ACARS: h.acars.Load(),
		Reports: h.reports.Load(), Bad: h.bad.Load(), NoiseDB: floatFrom(h.noise.Load())}
}

// noteHFDLStation records an HFDL ground station that transmitted, with its name and position from the system table.
func (e *Engine) noteHFDLStation(gs uint8, t *systable.Table, freqMHz float64, at time.Time) {
	key := fmt.Sprintf("HFDL-%d", gs)
	if c := e.cfg.Counters; c != nil {
		c.GroundStation(key)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	g := e.ground[key]
	if g == nil {
		if len(e.ground) >= 4096 {
			return
		}
		g = &GroundStation{Address: key, Mode: message.ModeHFDL}
		e.ground[key] = g
	}
	g.Name = hfdl.StationName(t, gs)
	if st := t.Station(gs); st != nil {
		g.Lat, g.Lon, g.HasPos = st.Lat, st.Lon, true
	}
	if !slices.Contains(g.FreqsMHz, freqMHz) {
		g.FreqsMHz = append(slices.Clip(g.FreqsMHz), freqMHz)
	}
	g.LastSeen = at
	g.Count++
}

func floatBits(f float64) uint64 { return math.Float64bits(f) }

func floatFrom(b uint64) float64 {
	f := math.Float64frombits(b)
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return 0
	}
	return f
}
