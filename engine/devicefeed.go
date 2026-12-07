package engine

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jmceara/fd-datalink/channels"
	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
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

// HalfWidthHz is how far from its frequency a channel of the mode needs the receiver's band.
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
	// OnTuned, when set, is told the center and rate the device really runs at, once, with its first samples.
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
	// Now stamps blocks whose capture time is unset (default time.Now).
	Now func() time.Time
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
	go func() {
		defer close(done)
		if d, ok := f.Device.(interface{ Done() <-chan struct{} }); ok {
			select {
			case <-d.Done():
			case <-ctx.Done():
			}
			return
		}
		<-ctx.Done()
	}()
	<-done
	err := f.Device.Close()
	if s.split != nil {
		s.split.Flush() // the last samples of a recording
	}
	if d, ok := f.Device.(interface{ Err() error }); ok && err == nil && ctx.Err() == nil {
		err = d.Err()
	}
	return err
}

type blockSink struct {
	f      *DeviceFeed
	e      *Engine
	split  *channels.Splitter
	inputs []*Input
	setup  bool
	// center and rate are what the chains were built for; a block from another window (the owner of a shared
	// dongle retuned) rebuilds them.
	center int64
	rate   int
	err    error
	tmp    []complex64
	tap    *specTap
	at     time.Time // capture time of the block being processed
	iq     *dsp.IQCorrector
	cal    *calRun // a calibration capture in progress
}

// Push implements driver.Sink; the samples are processed before it returns.
func (s *blockSink) Push(b *driver.Block) {
	defer b.Release()
	if b.Retuned {
		return
	}
	n := b.Len()
	if n == 0 {
		return
	}
	if s.setup && (b.Center != s.center || b.Rate != s.rate) {
		s.err = nil
		s.f.logf("device feed: the window changed to %d Hz at %d samples/s: channels rebuilt", b.Center, b.Rate)
		s.drop()
		s.setup = false
	}
	if !s.setup {
		s.setup = true
		s.center, s.rate = b.Center, b.Rate
		if err := s.build(b); err != nil {
			s.err = err
			s.e.cfg.Logf("device feed: %v", err)
			return
		}
	}
	if s.err != nil {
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

// build adds one channel to the splitter per configured frequency, from the first block's real center and rate.
func (s *blockSink) build(b *driver.Block) error {
	split, err := channels.NewSplitter(b.Rate)
	if err != nil {
		return err
	}
	s.split = split
	if s.f.CorrectIQ {
		if s.iq, err = dsp.NewIQCorrector(float64(b.Rate), iqDCTau, iqImbalanceTau); err != nil {
			return err
		}
		split.Correct = s.iq
	}
	if s.f.OnTuned != nil {
		s.f.OnTuned(b.Center, b.Rate)
	}
	for i, ch := range s.f.Channels {
		off := float64(ch.FreqHz - b.Center)
		if math.Abs(off) > float64(b.Rate)/2-float64(HalfWidthHz(ch.Mode)) {
			// A window the owner of a shared dongle chose may leave some channels out: the others still run.
			s.f.logf("device feed: channel %d Hz is outside the receiver band (center %d, rate %d): not decoded", ch.FreqHz, b.Center, b.Rate)
			continue
		}
		ci := ch
		ci.SampleRate = ChannelRate
		wide := ci.Mode == message.ModeVDL2
		if wide {
			ci.SampleRate = vdl2phy.Rate
		}
		if ci.Number == 0 {
			ci.Number = i + 1
		}
		in, err := s.e.Input(ci)
		if err != nil {
			return err
		}
		in.onCarrier = s.f.OnCarrier
		s.inputs = append(s.inputs, in)
		sink := func(x []complex64) { in.IQ(x, s.at) }
		if wide {
			err = split.AddWide(off, vdl2phy.Rate, vdl2Filter, sink)
		} else {
			err = split.Add(off, sink)
		}
		if err != nil {
			return err
		}
	}
	if len(s.inputs) == 0 {
		return fmt.Errorf("no channel lies inside the receiver band (center %d, rate %d)", b.Center, b.Rate)
	}
	return nil
}

// drop removes the channels from the engine.
func (s *blockSink) drop() {
	s.endCalibration(ErrNotTuned)
	for _, in := range s.inputs {
		s.e.Remove(in)
	}
	s.inputs, s.split = nil, nil
}

func (f *DeviceFeed) logf(format string, args ...any) {
	if f.Logf != nil {
		f.Logf(format, args...)
	}
}
