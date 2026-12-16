// Package engine runs the receive pipeline: baseband of a channel, physical
// layer, message layer (reassembly, duplicate suppression), application layer
// and the store, and fans the finished messages out to the outputs, the alert
// rules and the live subscribers.
//
// A source of baseband is a Feed (a dongle, a recording, a remote receiver):
// it asks the engine for an Input per channel and pushes samples into it.
// Messages that were already decoded elsewhere enter through Ingest.
package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/apps"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/counters"
	"github.com/jmceara/fd-datalink/hfdl"
	hfdlphy "github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-datalink/vdl2"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

// Feed is a source of channel baseband. Run adds its inputs to the engine, pushes
// samples until ctx ends or the source runs out, and returns.
type Feed interface {
	Run(ctx context.Context, e *Engine) error
}

// ChannelInfo describes one channel of a feed.
type ChannelInfo struct {
	ID         string
	FreqHz     int64
	SampleRate float64 // of the baseband the feed pushes: a multiple of 2400 samples/s with at least 4 per symbol
	Number     int     // the receiver's own channel number, 0 when none
	Station    string  // the remote site the channel is heard on, "" for a receiver of this station
	// Mode is the link the channel carries: message.ModeVDL2, message.ModeHFDL, or ACARS for any other value. The
	// baseband of an HFDL channel is centred HFDLOffsetHz above FreqHz (on the PSK carrier).
	Mode message.Mode
}

// Event is one finished message, after the store assigned its id.
type Event struct {
	Record store.Record
	// Alerts are the rules the message hit.
	Alerts []store.Alert
}

// Config configures an Engine.
type Config struct {
	// Store receives every message; required.
	Store *store.Buffered
	// Alerts and Retention return the current rules (read on every use, so a
	// configuration reload takes effect at once); nil means none.
	Alerts    func() config.Alerts
	Retention func() config.Retention
	// Hold and Wait tune the duplicate suppression and the reassembly (see package message).
	Dedup       message.DedupConfig
	Reassembler message.ReassemblerConfig
	// TickEvery is the period of Run's housekeeping (default 500 ms).
	TickEvery time.Duration
	// Now is the clock (default time.Now); the message layer's clocks come from Dedup.Now and Reassembler.Now.
	Now func() time.Time
	// Logf reports events; nil discards them.
	Logf func(string, ...any)
	// HFDLTable is the HFDL system table every HFDL channel reads and updates (nil: an empty one), HFDLCache the
	// aircraft identifiers they share (nil: one with the default lifetime).
	HFDLTable *systable.Store
	HFDLCache *hfdl.Cache
	// Counters, when set, keeps the statistics counters of every message, ground station and channel.
	Counters *counters.Counter
	// FailCap, when set, writes the samples of the transmissions that failed their check to disk (see FailCap).
	FailCap *FailCap
	// Coverage, when set, aggregates HFDL propagation and VHF reach (see Coverage).
	Coverage *Coverage
}

// Coverage returns the propagation and reach aggregator (nil when none).
func (e *Engine) Coverage() *Coverage { return e.cfg.Coverage }

// FailCap returns the failed-frame capture (nil when none).
func (e *Engine) FailCap() *FailCap { return e.cfg.FailCap }

// Engine is the receive pipeline. It is safe for concurrent use.
type Engine struct {
	cfg Config

	mu      sync.Mutex // guards the message layer and the maps below
	reass   *message.Reassembler
	dedup   *message.Deduper
	inputs  map[string]*Input
	ground  map[string]*GroundStation
	lastRet time.Time

	spec spectrumHub
	cal  calHub
	hfdl hfdlState

	subMu sync.Mutex
	subs  map[int]chan Event
	next  int
	fsubs frameSubs

	frames, messages, dropped atomic.Uint64

	// threads groups messages into conversations (CPDLC dialogues, ADS-C contracts, acknowledgements).
	threads *apps.Threader
}

// New returns an Engine.
func New(cfg Config) (*Engine, error) {
	if cfg.Store == nil {
		return nil, errors.New("engine: a store is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	if cfg.TickEvery <= 0 {
		cfg.TickEvery = 500 * time.Millisecond
	}
	if cfg.Dedup.Now == nil {
		cfg.Dedup.Now = cfg.Now
	}
	if cfg.Reassembler.Now == nil {
		cfg.Reassembler.Now = cfg.Now
	}
	if cfg.HFDLTable == nil {
		cfg.HFDLTable = systable.NewStore(nil, nil)
	}
	if cfg.HFDLCache == nil {
		cfg.HFDLCache = hfdl.NewCache(0)
	}
	return &Engine{
		cfg:     cfg,
		hfdl:    hfdlState{table: cfg.HFDLTable, cache: cfg.HFDLCache},
		reass:   message.NewReassembler(cfg.Reassembler),
		dedup:   message.NewDeduper(cfg.Dedup),
		inputs:  map[string]*Input{},
		ground:  map[string]*GroundStation{},
		subs:    map[int]chan Event{},
		threads: apps.NewThreader(cfg.Now),
	}, nil
}

// Input is the entry of one channel's baseband.
type Input struct {
	e    *Engine
	info ChannelInfo
	dem  *phy.Demod     // ACARS channel
	vdem *vdl2phy.Demod // VDL mode 2 channel (dem is nil)
	vdec *vdl2.Decoder  // its upper layers; used on the feeding goroutine only
	vst  struct {
		samples, bursts, corrected, bad   atomic.Uint64
		acars, xid, atn, link, unreadable atomic.Uint64
	}
	hdem *hfdlphy.Demod // HFDL channel (dem is nil)
	hdec *hfdl.Decoder
	hst  hfdlCounters
	// ring keeps the latest input of an HFDL channel while the failed-frame capture wants HFDL (feeding goroutine).
	ring *iqRing
	q    quality

	mu      sync.Mutex
	t0      time.Time // time of sample 0 since the last Reset
	haveT0  bool
	blocks  uint64
	last    time.Time
	samples atomic.Uint64
	tel     telemetry
	// base is what the counters read when the records were last cleared: the interface counts from there.
	base struct {
		phy  phy.Stats
		vdl2 VDL2Stats
		hfdl HFDLStats
	}
	// onCarrier is the feed's drift tracking, nil when off; set before the first samples.
	onCarrier func(errPPM float64, d time.Duration)
}

// Input registers a channel and returns its entry. A second call with the same ID returns an error.
func (e *Engine) Input(info ChannelInfo) (*Input, error) {
	in := &Input{e: e, info: info}
	in.q.init(info.Mode)
	switch info.Mode {
	case message.ModeVDL2:
		if info.SampleRate != vdl2phy.Rate {
			return nil, fmt.Errorf("engine: a VDL mode 2 channel needs %d samples/s, not %.0f", vdl2phy.Rate, info.SampleRate)
		}
		in.vdem, in.vdec = vdl2phy.New(in.onBurst), vdl2.NewDecoder()
		in.vdem.SetLost(in.onVDL2Lost)
	case message.ModeHFDL:
		if info.SampleRate != hfdlphy.InputRate {
			return nil, fmt.Errorf("engine: an HFDL channel needs %d samples/s, not %.0f", hfdlphy.InputRate, info.SampleRate)
		}
		in.newHFDL()
	default:
		d, err := phy.New(phy.Config{SampleRate: info.SampleRate, OnFrame: in.onFrame})
		if err != nil {
			return nil, err
		}
		in.dem = d
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, dup := e.inputs[info.ID]; dup {
		return nil, errors.New("engine: duplicate channel " + info.ID)
	}
	e.inputs[info.ID] = in
	return in, nil
}

// Channel returns the entry of a registered channel, or nil.
func (e *Engine) Channel(id string) *Input {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inputs[id]
}

// Remove forgets a channel (a feed that ended).
func (e *Engine) Remove(in *Input) {
	e.mu.Lock()
	delete(e.inputs, in.info.ID)
	e.mu.Unlock()
}

// IQ feeds complex baseband whose first sample was captured at `at`. Not safe to call concurrently for one Input.
func (in *Input) IQ(src []complex64, at time.Time) {
	in.mark(at)
	in.samples.Add(uint64(len(src)))
	if in.vdem != nil {
		in.vst.samples.Add(uint64(len(src)))
		in.vdem.Push(src)
		return
	}
	if in.hdem != nil {
		in.hfdlIQ(src)
		return
	}
	in.retap()
	in.dem.ProcessIQ(src)
	in.noteACARSFails()
}

// Audio feeds AM-demodulated audio at the channel's sample rate.
func (in *Input) Audio(src []float32, at time.Time) {
	in.mark(at)
	in.samples.Add(uint64(len(src)))
	if in.dem == nil {
		return // VDL mode 2 and HFDL cannot be received from AM audio
	}
	in.retap()
	in.dem.ProcessAudio(src)
	in.noteACARSFails()
}

// maxStreamLag is how far behind the clock of the blocks the count of samples may fall before the samples in
// between are taken as never delivered.
const maxStreamLag = time.Second

// mark keeps the time of sample 0: it is set from the first block, so a frame's time is exact even when a
// recording replays faster than real time. A receiver that is only heard now and then (a dongle taken in turns)
// or that lost blocks leaves holes in the count: time 0 then moves so that the count agrees with the clock again.
func (in *Input) mark(at time.Time) {
	counted := time.Duration(float64(in.samples.Load()) / in.info.SampleRate * float64(time.Second))
	in.mu.Lock()
	if !in.haveT0 || at.Sub(in.t0.Add(counted)) > maxStreamLag {
		in.t0, in.haveT0 = at.Add(-counted), true
	}
	in.blocks++
	in.last = at
	in.mu.Unlock()
}

// Stats are the counters of the physical layer of this channel.
func (in *Input) Stats() phy.Stats {
	if in.dem != nil {
		return in.dem.Stats()
	}
	if in.hdem != nil {
		h := &in.hst
		return phy.Stats{Samples: h.samples.Load(), Blocks: h.bursts.Load(), CRCFail: h.bad.Load()}
	}
	return phy.Stats{Samples: in.vst.samples.Load(), Blocks: in.vst.bursts.Load(), Corrected: in.vst.corrected.Load(), CRCFail: in.vst.bad.Load()}
}

// onBurst takes one VDL mode 2 burst: its ACARS blocks become messages and the
// ground stations that transmit are noted.
func (in *Input) onBurst(b vdl2phy.Burst) {
	frames, bad := avlc.Frames(b.Data, b.Bits)
	in.vst.bursts.Add(1)
	if b.Corrected > 0 {
		in.vst.corrected.Add(1)
	}
	in.vst.bad.Add(uint64(bad))
	in.mu.Lock()
	t := in.t0.Add(time.Duration(float64(b.Start) / in.info.SampleRate * float64(time.Second)))
	in.mu.Unlock()
	snr := b.LevelDB - in.vdem.NoiseDB()
	if bad > 0 {
		in.q.failed(in.e.cfg.Now(), 1)
		in.captureVDL2("fcs", t, b.Start, b.End, b.LevelDB, snr, b.OffsetHz)
	} else if len(frames) > 0 {
		in.q.note(in.e.cfg.Now(), b.Corrected > 0, snr, true)
	}
	meta := message.Meta{Time: t, FreqHz: float64(in.info.FreqHz), Channel: in.info.Number}
	if in.info.Station != "" {
		meta.Origin, meta.Station = message.OriginRemote, in.info.Station
	}
	if len(frames) > 0 {
		in.noteCarrier(b.OffsetHz, vdl2Burst)
	}
	for i := range frames {
		f := &frames[i]
		d := in.vdec.Decode(f, meta)
		if f.Src.Ground() {
			var loc *avlc.Location
			if d.XID != nil {
				if l, ok := d.XID.GroundLocation(); ok {
					loc = &l
				}
			}
			in.e.noteStation(fmt.Sprintf("%06X", f.Src.Addr), float64(in.info.FreqHz)/1e6, t, loc)
		}
		in.noteVDL2(d, t, b.LevelDB)
		if d.ACARS != nil {
			m := *d.ACARS
			m.LevelDB, m.Corrected = b.LevelDB, b.Corrected
			if a := aircraftOf(f); a != "" {
				m.ICAO = a
			}
			in.e.frames.Add(1)
			in.e.Ingest(m)
		}
		for _, m := range d.Messages(meta) {
			m.LevelDB, m.Corrected = b.LevelDB, b.Corrected
			in.e.frames.Add(1)
			in.e.Ingest(m)
		}
	}
}

// vdl2Burst is the weight a decoded VDL mode 2 burst has in the drift tracking.
const vdl2Burst = 100 * time.Millisecond

// noteCarrier hands the carrier error of a decoded transmission to the drift tracking.
func (in *Input) noteCarrier(offsetHz float64, d time.Duration) {
	if in.onCarrier != nil && in.info.FreqHz > 0 {
		in.onCarrier(offsetHz/float64(in.info.FreqHz)*1e6, d)
	}
}

// aircraftOf is the ICAO address of the aircraft end of a frame, "" when neither end is an aircraft.
func aircraftOf(f *avlc.Frame) string {
	switch {
	case f.Src.Type == avlc.TypeAircraft:
		return fmt.Sprintf("%06X", f.Src.Addr)
	case f.Dst.Type == avlc.TypeAircraft:
		return fmt.Sprintf("%06X", f.Dst.Addr)
	}
	return ""
}

// noteVDL2 counts a frame by what it carried and keeps it among the channel's recent frames.
func (in *Input) noteVDL2(d *vdl2.Decoded, t time.Time, level float64) {
	switch {
	case d.ACARS != nil:
		in.vst.acars.Add(1)
	case d.XID != nil:
		in.vst.xid.Add(1)
	case d.Packet != nil:
		in.vst.atn.Add(1)
	case d.Err != "":
		in.vst.unreadable.Add(1)
	default:
		in.vst.link.Add(1)
	}
	fr := VDL2Frame{Time: t, LevelDB: level, Summary: d.Summary(), Text: d.Text()}
	if fr.Summary == "" {
		fr.Summary = d.Frame.Kind()
	}
	if in.e.wantFrames() {
		f := in.frameOf(t, message.ModeVDL2, level)
		f.Uplink, f.Summary, f.Text, f.Raw, f.OK = d.Frame.Src.Ground(), fr.Summary, fr.Text, d.Frame.Raw, d.Err == ""
		in.e.publishFrame(f)
	}
	in.tel.mu.Lock()
	if len(in.tel.frames) == MaxFrames {
		in.tel.frames = slices.Delete(in.tel.frames, 0, 1)
	}
	in.tel.frames = append(in.tel.frames, fr)
	in.tel.mu.Unlock()
}

// noteStation records a VDL mode 2 ground station by its link address.
func (e *Engine) noteStation(address string, freqMHz float64, at time.Time, loc *avlc.Location) {
	if c := e.cfg.Counters; c != nil {
		c.GroundStation(address)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	g := e.ground[address]
	if g == nil {
		if len(e.ground) >= 4096 {
			return
		}
		g = &GroundStation{Address: address}
		e.ground[address] = g
	}
	if !slices.Contains(g.FreqsMHz, freqMHz) {
		g.FreqsMHz = append(slices.Clip(g.FreqsMHz), freqMHz)
	}
	g.LastSeen = at
	g.Count++
	if loc != nil {
		g.Lat, g.Lon, g.HasPos = loc.Lat, loc.Lon, true
	}
}

func (in *Input) onFrame(f *phy.Frame) {
	in.mu.Lock()
	t := in.t0.Add(time.Duration(float64(f.StartSample) / in.info.SampleRate * float64(time.Second)))
	in.mu.Unlock()
	meta := message.Meta{Time: t, FreqHz: float64(in.info.FreqHz), Channel: in.info.Number}
	if in.info.Station != "" {
		meta.Origin, meta.Station = message.OriginRemote, in.info.Station
	}
	in.q.note(in.e.cfg.Now(), f.Corrected > 0, f.LevelDB, true)
	m := message.FromFrame(f, meta)
	in.e.frames.Add(1)
	in.e.Ingest(m)
}

// Ingest takes one block (a message, for a source that already reassembled) into the message layer.
func (e *Engine) Ingest(m message.Message) {
	e.mu.Lock()
	var ready []message.Message
	for _, r := range e.reass.Add(m) {
		ready = append(ready, e.dedup.Add(r)...)
	}
	ready = append(ready, e.dedup.Poll()...)
	e.mu.Unlock()
	for _, r := range ready {
		e.finish(r)
	}
}

// Clear deletes every stored message and alert, and what the engine remembers of past traffic (partial messages,
// copies on hold, ground stations, lost blocks and frames of the channels). The configuration is not touched.
func (e *Engine) Clear() error {
	e.mu.Lock()
	defer e.mu.Unlock() // nothing enters the message layer while it is being emptied
	if err := e.cfg.Store.Clear(); err != nil {
		return err
	}
	e.reass = message.NewReassembler(e.cfg.Reassembler)
	e.dedup = message.NewDeduper(e.cfg.Dedup)
	e.ground = map[string]*GroundStation{}
	e.frames.Store(0)
	e.messages.Store(0)
	e.dropped.Store(0)
	for _, in := range e.inputs {
		now, v, h := in.Stats(), in.vdl2Stats(), in.hfdlStats()
		in.mu.Lock()
		in.base.phy, in.base.vdl2, in.base.hfdl = now, v, h
		in.mu.Unlock()
		in.tel.mu.Lock()
		in.tel.eye, in.tel.lost, in.tel.frames = nil, nil, nil
		in.tel.mu.Unlock()
	}
	return nil
}

// Tick runs the housekeeping once: partial messages that waited too long, copies whose hold is over, the
// store's flush and the retention. Run calls it on a timer; a test or a file replay calls it itself.
func (e *Engine) Tick() {
	e.mu.Lock()
	var ready []message.Message
	for _, r := range e.reass.Expire() {
		ready = append(ready, e.dedup.Add(r)...)
	}
	ready = append(ready, e.dedup.Poll()...)
	e.mu.Unlock()
	for _, r := range ready {
		e.finish(r)
	}
	e.hfdl.cache.Expire(e.cfg.Now())
	if c := e.cfg.Counters; c != nil {
		c.Tick(e.phyTotals)
	}
	if err := e.cfg.Store.Tick(); err != nil {
		e.cfg.Logf("store flush: %v", err)
	}
	e.retention()
}

// Flush releases everything the message layer holds back (end of a recording, shutdown).
func (e *Engine) Flush() {
	e.mu.Lock()
	var ready []message.Message
	for _, r := range e.reass.Flush() {
		ready = append(ready, e.dedup.Add(r)...)
	}
	ready = append(ready, e.dedup.Flush()...)
	e.mu.Unlock()
	for _, r := range ready {
		e.finish(r)
	}
}

// Run does the housekeeping every TickEvery until ctx ends, then flushes.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(e.cfg.TickEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Flush()
			if err := e.cfg.Store.Flush(); err != nil {
				e.cfg.Logf("store flush: %v", err)
			}
			if c := e.cfg.Counters; c != nil {
				if err := c.Flush(e.phyTotals); err != nil {
					e.cfg.Logf("counters: %v", err)
				}
			}
			return
		case <-t.C:
			e.Tick()
		}
	}
}

func (e *Engine) retention() {
	if e.cfg.Retention == nil {
		return
	}
	now := e.cfg.Now()
	e.mu.Lock()
	due := now.Sub(e.lastRet) >= time.Hour
	if due {
		e.lastRet = now
	}
	e.mu.Unlock()
	if !due {
		return
	}
	r := e.cfg.Retention()
	var msgs, alerts time.Time
	if r.MessagesDays > 0 {
		msgs = now.AddDate(0, 0, -r.MessagesDays)
	}
	if r.AlertsDays > 0 {
		alerts = now.AddDate(0, 0, -r.AlertsDays)
	}
	if err := e.cfg.Store.Prune(msgs, alerts); err != nil {
		e.cfg.Logf("retention: %v", err)
	}
}

// finish runs the application layer, stores the message, evaluates the alerts and publishes it.
func (e *Engine) finish(m message.Message) {
	an := apps.Analyze(m, "en")
	rec := store.Record{Msg: m, Category: string(an.Category), Thread: e.threads.Assign(m, an)}
	if an.Country != nil {
		rec.Country = an.Country.ISO
	}
	if key := apps.FlightKey(m); key != "" {
		for _, fe := range apps.FlightEvents(m) {
			rec.Events = append(rec.Events, store.FlightEvent{Key: key, Kind: string(fe.Kind), At: fe.At, Clock: fe.Clock,
				Value: fe.Value, Origin: fe.Origin, Dest: fe.Dest})
		}
	}
	rec = e.cfg.Store.Add(rec)
	e.threads.Note(m, rec.ID, rec.Thread)
	e.messages.Add(1)
	if sq, ok := message.ParseSquitter(m); ok {
		e.noteGround(m, sq)
	}
	ev := Event{Record: rec}
	if e.cfg.Alerts != nil {
		for _, a := range matchAlerts(e.cfg.Alerts(), m) {
			a.Time, a.MessageID = m.Time, rec.ID
			ev.Alerts = append(ev.Alerts, e.cfg.Store.AddAlert(a))
		}
	}
	if c := e.cfg.Counters; c != nil {
		c.Message(m, an.Position != nil || m.HasPos, len(ev.Alerts))
	}
	e.noteReach(m, an)
	e.publish(ev)
}

// noteReach feeds the VHF polar diagram with the position of a message heard by this station (not by a remote one).
func (e *Engine) noteReach(m message.Message, an apps.Analysis) {
	cv := e.cfg.Coverage
	if cv == nil || m.Origin != message.OriginLocal || m.Mode != message.ModeACARS && m.Mode != message.ModeVDL2 {
		return
	}
	switch {
	case an.Position != nil:
		cv.NotePosition(m.Mode == message.ModeVDL2, an.Position.Lat, an.Position.Lon, an.Position.AltFt, an.Position.HasAlt, m.Time)
	case m.HasPos:
		cv.NotePosition(m.Mode == message.ModeVDL2, m.Lat, m.Lon, m.AltFt, m.HasAlt, m.Time)
	}
}

// phyTotals reads what the physical layer of every channel counted since it started (not since the records were
// cleared: the counters do not follow a deletion of the records).
func (e *Engine) phyTotals() []counters.Phy {
	e.mu.Lock()
	ins := make([]*Input, 0, len(e.inputs))
	for _, in := range e.inputs {
		ins = append(ins, in)
	}
	e.mu.Unlock()
	out := make([]counters.Phy, 0, len(ins))
	for _, in := range ins {
		p := in.Stats()
		out = append(out, counters.Phy{Channel: in.info.ID, Blocks: p.Blocks, Corrected: p.Corrected, CRCFail: p.CRCFail})
	}
	return out
}

// matchAlerts returns the rules a message hits: a watched registration or flight, or a word of the text.
func matchAlerts(a config.Alerts, m message.Message) []store.Alert {
	var out []store.Alert
	for _, w := range a.Watched {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if strings.EqualFold(w, m.Registration) || strings.EqualFold(w, m.Flight) {
			out = append(out, store.Alert{Rule: "watch", Match: w})
		}
	}
	if len(a.Words) > 0 {
		low := strings.ToLower(m.Text)
		for _, w := range a.Words {
			w = strings.TrimSpace(w)
			if w != "" && strings.Contains(low, strings.ToLower(w)) {
				out = append(out, store.Alert{Rule: "word", Match: w})
			}
		}
	}
	return out
}

// Subscribe returns a channel of finished messages and a function that ends the subscription. A subscriber
// that does not keep up loses events (counted in Stats().Dropped) rather than slowing the pipeline.
func (e *Engine) Subscribe(buffer int) (<-chan Event, func()) {
	if buffer <= 0 {
		buffer = 256
	}
	ch := make(chan Event, buffer)
	e.subMu.Lock()
	id := e.next
	e.next++
	e.subs[id] = ch
	e.subMu.Unlock()
	return ch, func() {
		e.subMu.Lock()
		if _, ok := e.subs[id]; ok {
			delete(e.subs, id)
			close(ch)
		}
		e.subMu.Unlock()
	}
}

func (e *Engine) publish(ev Event) {
	e.subMu.Lock()
	defer e.subMu.Unlock()
	for _, ch := range e.subs {
		select {
		case ch <- ev:
		default:
			e.dropped.Add(1)
		}
	}
}

// GroundStation is a ground station heard through its squitters.
type GroundStation struct {
	// Mode is the link it was heard on: zero for ACARS squitters and VDL mode 2, ModeHFDL for HFDL.
	Mode    message.Mode
	Address string
	// Name is what the HFDL system table calls the station ("GS 7" without one).
	Name     string
	IATA     string
	ICAO     string
	Lat, Lon float64
	HasPos   bool
	FreqsMHz []float64
	LastSeen time.Time
	Count    int
}

func (e *Engine) noteGround(m message.Message, sq message.Squitter) {
	key := m.Registration
	if key == "" {
		key = sq.IATA + sq.ICAO
	}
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
		g = &GroundStation{Address: key}
		e.ground[key] = g
	}
	g.IATA, g.ICAO, g.FreqsMHz, g.LastSeen = sq.IATA, sq.ICAO, sq.FreqsMHz, m.Time
	if sq.HasPosition {
		g.Lat, g.Lon, g.HasPos = sq.Lat, sq.Lon, true
	}
	g.Count++
}

// GroundStations lists the ground stations heard, most recent first.
func (e *Engine) GroundStations() []GroundStation {
	e.mu.Lock()
	out := make([]GroundStation, 0, len(e.ground))
	for _, g := range e.ground {
		out = append(out, *g)
	}
	e.mu.Unlock()
	sortGround(out)
	return out
}

// ChannelStatus is the state of one channel.
type ChannelStatus struct {
	ID       string
	FreqHz   int64
	Samples  uint64
	LastData time.Time
	Phy      phy.Stats
	// Mode is the link the channel carries; VDL2 and HFDL count its frames by content (zero for the other modes).
	Mode message.Mode
	VDL2 VDL2Stats
	HFDL HFDLStats
}

// VDL2Stats counts the AVLC frames of a VDL mode 2 channel by what they carried.
type VDL2Stats struct {
	ACARS, XID, ATN, Link, Unreadable uint64
}

// Status is a snapshot of the engine's counters.
type Status struct {
	Channels []ChannelStatus
	Frames   uint64
	Messages uint64
	// Dropped counts events a slow subscriber missed.
	Dropped uint64
}

// Status returns the counters.
func (e *Engine) Status() Status {
	e.mu.Lock()
	ins := make([]*Input, 0, len(e.inputs))
	for _, in := range e.inputs {
		ins = append(ins, in)
	}
	e.mu.Unlock()
	st := Status{Frames: e.frames.Load(), Messages: e.messages.Load(), Dropped: e.dropped.Load()}
	for _, in := range ins {
		in.mu.Lock()
		last, base := in.last, in.base
		in.mu.Unlock()
		ph, v, h := in.Stats(), in.vdl2Stats(), in.hfdlStats()
		ph.Blocks -= base.phy.Blocks
		ph.Corrected -= base.phy.Corrected
		ph.CRCFail -= base.phy.CRCFail
		v.ACARS -= base.vdl2.ACARS
		v.XID -= base.vdl2.XID
		v.ATN -= base.vdl2.ATN
		v.Link -= base.vdl2.Link
		v.Unreadable -= base.vdl2.Unreadable
		h.Squitters -= base.hfdl.Squitters
		h.MPDUs -= base.hfdl.MPDUs
		h.Units -= base.hfdl.Units
		h.ACARS -= base.hfdl.ACARS
		h.Reports -= base.hfdl.Reports
		h.Bad -= base.hfdl.Bad
		st.Channels = append(st.Channels, ChannelStatus{ID: in.info.ID, FreqHz: in.info.FreqHz, Samples: in.samples.Load(), LastData: last, Phy: ph, Mode: in.info.Mode, VDL2: v, HFDL: h})
	}
	sortChannels(st.Channels)
	return st
}
