package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/channels"
	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
	"github.com/jmceara/fd-sdr/device"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/dsp"
)

// The time constants of the IQ correction, in seconds.
const (
	iqDCTau        = 0.05
	iqImbalanceTau = 1.0
)

// ChannelRate is the rate every channel is brought to before the physical layer: 12 kHz (5 samples per symbol).
const ChannelRate = channels.Rate

// vdl2Filter keeps a VDL mode 2 signal (10500 symbols/s, roll-off 0.6: 8.4 kHz each side) with 1.6 kHz of frequency
// error, and is 50 dB down where the signal of the next channel (25 kHz away) starts.
var vdl2Filter = channels.Wide{PassHz: 10000, StopHz: 16500, AttenuationDB: 50}

// HalfWidthHz is how far from its frequency a channel of the mode needs the receiver's band (for HFDL, from the
// carrier HFDLOffsetHz above it).
func HalfWidthHz(m message.Mode) int64 {
	if m == message.ModeVDL2 {
		return 12500
	}
	return 4000
}

// DeviceFeed feeds the engine from one fd-sdr device (a dongle, a recording, a remote receiver). Each channel
// is brought to baseband at ChannelRate on the device's own goroutine; the planner chooses the center so that
// every channel lies inside the sample rate.
type DeviceFeed struct {
	// ID names the device in the spectrum leases (Engine.WatchSpectrum); empty keeps the feed out of them.
	ID     string
	Device driver.Device
	// Center and Rate are what the device runs at; 0 keeps what the device already has (a recording's own).
	Center int64
	Rate   int
	// Channels are the frequencies to decode; the feed assigns Number from the order.
	Channels []ChannelInfo
	// Turns, with more than one centre, are the windows the device takes turns between, Dwell on each (default
	// TurnDwell), for channels that do not fit in one: each is heard only that part of the time.
	Turns []int64
	Dwell time.Duration
	// Choose, when set, picks the next window among Turns at the end of every Dwell instead of taking them in order
	// (the HFDL band planner); it runs on the feed's own goroutine.
	Choose func(now time.Time) int64
	// OnTuned, when set, is told the center and rate the device really runs at, with its first samples and again
	// each time the window changes.
	OnTuned func(center int64, rate int)
	// Logf reports events; nil discards them.
	Logf func(string, ...any)
	// CorrectIQ removes the DC offset and the I/Q mismatch before the channels are cut.
	CorrectIQ bool
	// OnRaw, when set, sees every block as the device delivered it (the smart gain reads it); it must not keep it.
	OnRaw func(b *driver.Block)
	// OnCarrier, when set, is told the frequency error in ppm of every transmission decoded, and for how long it
	// was measured (drift tracking). It runs on the feeding goroutine.
	OnCarrier func(errPPM float64, d time.Duration)
	// Stall ends the feed with ErrNoSamples after this long without a block; 0 means StallAfter for a dongle of
	// this computer and no limit for the others (a recording, a remote or a shared receiver may pause).
	Stall time.Duration
	// Now stamps blocks whose capture time is unset (default time.Now).
	Now func() time.Time
}

// StallAfter is how long a dongle of this computer may deliver nothing before its feed ends with ErrNoSamples.
const StallAfter = 10 * time.Second

// ErrNoSamples ends the feed of a receiver that opened but delivers nothing (a stuck USB device).
var ErrNoSamples = errors.New("the receiver delivers no samples: unplug it and plug it again")

// TurnDwell is how long a device that takes turns stays on each window.
const TurnDwell = 5 * time.Second

// turn retunes the device to the next window every Dwell, until ctx ends. A calibration in progress holds it.
func (f *DeviceFeed) turn(ctx context.Context, s *blockSink) {
	dwell := f.Dwell
	if dwell <= 0 {
		dwell = TurnDwell
	}
	t := time.NewTicker(dwell)
	defer t.Stop()
	for i := 1; ; {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s.calibrating.Load() {
			continue
		}
		next := f.Turns[i%len(f.Turns)]
		if f.Choose != nil {
			next = f.Choose(f.Now())
			if next == s.centre() {
				continue
			}
		}
		if err := f.Device.SetCenter(next); err != nil {
			f.logf("device feed: tuning %d Hz: %v", next, err)
		}
		i++
	}
}

// Run implements Feed.
func (f *DeviceFeed) Run(ctx context.Context, e *Engine) error {
	if f.Now == nil {
		f.Now = time.Now
	}
	if f.Rate > 0 {
		if err := f.Device.SetSampleRate(f.Rate); err != nil {
			return err
		}
	}
	if f.Center > 0 {
		if err := f.Device.SetCenter(f.Center); err != nil {
			return err
		}
	}
	s := &blockSink{f: f, e: e}
	defer s.drop()
	if err := f.Device.Start(ctx, s); err != nil {
		return err
	}
	done := make(chan struct{})
	stalled := false // written before done closes, read after
	stall := f.Stall
	if _, local := f.Device.(*device.Lease); local && stall == 0 {
		stall = StallAfter
	}
	go func() {
		defer close(done)
		var ended <-chan struct{}
		if d, ok := f.Device.(interface{ Done() <-chan struct{} }); ok {
			ended = d.Done()
		}
		var check <-chan time.Time
		if stall > 0 {
			t := time.NewTicker(stall)
			defer t.Stop()
			check = t.C
		}
		for seen := uint64(0); ; {
			select {
			case <-ended:
				return
			case <-ctx.Done():
				return
			case <-check:
				n := s.blocks.Load()
				if n == seen {
					stalled = true
					return
				}
				seen = n
			}
		}
	}()
	if len(f.Turns) > 1 {
		turning, stop := context.WithCancel(ctx)
		turned := make(chan struct{})
		go func() { defer close(turned); f.turn(turning, s) }()
		<-done
		stop()
		<-turned // no retune while the device closes
	}
	<-done
	err := f.Device.Close()
	if stalled {
		return ErrNoSamples
	}
	if s.split != nil {
		s.split.Flush() // the last samples of a recording
	}
	if d, ok := f.Device.(interface{ Err() error }); ok && err == nil && ctx.Err() == nil {
		err = d.Err()
	}
	return err
}

type blockSink struct {
	f *DeviceFeed
	e *Engine
	// split is the chain of the window in hand; splits keeps one per window seen, so a receiver that takes turns
	// (or follows the owner of a shared dongle) goes back to a window without rebuilding the channels.
	split  *channels.Splitter
	splits map[tuned]*channels.Splitter
	inputs map[int]*Input // by index in the feed's channels
	setup  bool
	// center and rate are what split was built for.
	center      int64
	rate        int
	tmp         []complex64
	tap         *specTap
	at          time.Time // capture time of the block being processed
	iq          *dsp.IQCorrector
	iqRate      int
	cal         *calRun // a calibration capture in progress
	calibrating atomic.Bool
	blocks      atomic.Uint64 // delivered by the device, for the stall check
	tunedAt     atomic.Int64  // center, for the goroutine that retunes
}

// centre is the window the device delivers now (0 before its first block).
func (s *blockSink) centre() int64 { return s.tunedAt.Load() }

// tuned is one window of the receiver.
type tuned struct {
	center int64
	rate   int
}

// maxWindows bounds the chains kept: more than any plan of turns needs.
const maxWindows = 16

// Push implements driver.Sink; the samples are processed before it returns.
func (s *blockSink) Push(b *driver.Block) {
	defer b.Release()
	s.blocks.Add(1)
	if b.Retuned {
		return
	}
	n := b.Len()
	if n == 0 {
		return
	}
	if !s.setup || b.Center != s.center || b.Rate != s.rate {
		s.retune(b)
	}
	if s.split == nil {
		return
	}
	if s.f.OnRaw != nil {
		s.f.OnRaw(b)
	}
	s.at = time.Unix(0, b.CaptureNs)
	if b.CaptureNs == 0 {
		s.at = s.f.Now()
	}
	watched := s.f.ID != "" && s.e.spec.wanted(s.f.ID)
	if !watched {
		s.tap = nil // nobody watches: the memory goes back
	}
	// A dongle's bytes go straight into the filter bank when nothing else needs the samples.
	if s.f.ID != "" {
		s.startCalibration()
	}
	if b.Format == driver.FormatCU8 && !watched && s.cal == nil && s.split.PushCU8(b.Samples[:2*n]) {
		return
	}
	if cap(s.tmp) < n {
		s.tmp = make([]complex64, n)
	}
	src := s.tmp[:n]
	dsp.Convert(src, b.Format, b.Samples)
	if s.iq != nil {
		s.iq.Process(src, src)
	}
	if s.cal != nil {
		s.feedCalibration(src)
	}
	if watched {
		if s.tap == nil || s.tap.rate != b.Rate || s.tap.centre != float64(b.Center) {
			s.tap, _ = newSpecTap(b.Rate, float64(b.Center))
		}
		if s.tap != nil {
			s.tap.process(s.f.ID, src, &s.e.spec, s.f.Now())
		}
	}
	s.split.Push(src)
}

// retune moves to the window of b, building its chain the first time.
func (s *blockSink) retune(b *driver.Block) {
	if s.setup {
		s.endCalibration(ErrNotTuned)
	}
	s.setup = true
	s.center, s.rate = b.Center, b.Rate
	s.tunedAt.Store(b.Center)
	if s.iq != nil {
		s.iq.RetuneDC()
	}
	key := tuned{b.Center, b.Rate}
	split, ok := s.splits[key]
	if !ok {
		// said once per window: going back and forth between known ones is routine
		if len(s.splits) > 0 && len(s.f.Turns) < 2 {
			s.f.logf("device feed: new window at %d Hz, %d samples/s", b.Center, b.Rate)
		}
		var err error
		if split, err = s.build(b); err != nil {
			s.e.cfg.Logf("device feed: %v", err)
			split = nil
		}
		if s.splits == nil || len(s.splits) >= maxWindows {
			s.splits = map[tuned]*channels.Splitter{}
		}
		s.splits[key] = split
	}
	s.split = split
	if split == nil {
		return
	}
	if split.Correct != nil && s.iqRate != b.Rate {
		s.iq, s.iqRate = split.Correct.(*dsp.IQCorrector), b.Rate
	}
	if s.f.OnTuned != nil {
		s.f.OnTuned(b.Center, b.Rate)
	}
}

// build makes the splitter of one window: a chain for every configured frequency inside it.
func (s *blockSink) build(b *driver.Block) (*channels.Splitter, error) {
	split, err := channels.NewSplitter(b.Rate)
	if err != nil {
		return nil, err
	}
	if s.f.CorrectIQ {
		if s.iq == nil || s.iqRate != b.Rate {
			if s.iq, err = dsp.NewIQCorrector(float64(b.Rate), iqDCTau, iqImbalanceTau); err != nil {
				return nil, err
			}
			s.iqRate = b.Rate
		}
		split.Correct = s.iq
	}
	carried := 0
	for i, ch := range s.f.Channels {
		off := float64(ch.FreqHz - b.Center)
		if ch.Mode == message.ModeHFDL {
			off += HFDLOffsetHz // the channel is centred on the PSK carrier
		}
		if math.Abs(off) > float64(b.Rate)/2-float64(HalfWidthHz(ch.Mode)) {
			// Outside this window (a turn, or the owner of a shared dongle chose it): the others still run.
			if len(s.f.Turns) < 2 {
				s.f.logf("device feed: channel %d Hz is outside the receiver band (center %d, rate %d): not decoded", ch.FreqHz, b.Center, b.Rate)
			}
			continue
		}
		wide := ch.Mode == message.ModeVDL2
		in := s.inputs[i]
		if in == nil {
			ci := ch
			ci.SampleRate = ChannelRate
			if wide {
				ci.SampleRate = vdl2phy.Rate
			}
			if ci.Number == 0 {
				ci.Number = i + 1
			}
			if in, err = s.e.Input(ci); err != nil {
				return nil, err
			}
			in.onCarrier = s.f.OnCarrier
			if s.inputs == nil {
				s.inputs = map[int]*Input{}
			}
			s.inputs[i] = in
		}
		sink := func(x []complex64) { in.IQ(x, s.at) }
		if wide {
			err = split.AddWide(off, vdl2phy.Rate, vdl2Filter, sink)
		} else {
			err = split.Add(off, sink)
		}
		if err != nil {
			return nil, err
		}
		carried++
	}
	if carried == 0 {
		return nil, fmt.Errorf("no channel lies inside the receiver band (center %d, rate %d)", b.Center, b.Rate)
	}
	return split, nil
}

// drop removes the channels from the engine.
func (s *blockSink) drop() {
	s.endCalibration(ErrNotTuned)
	for _, in := range s.inputs {
		s.e.Remove(in)
	}
	s.inputs, s.split, s.splits = nil, nil, nil
}

func (f *DeviceFeed) logf(format string, args ...any) {
	if f.Logf != nil {
		f.Logf(format, args...)
	}
}
