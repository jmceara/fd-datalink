package engine

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/dsp"
)

// ChannelRate is the rate every channel is brought to before the physical layer: 12 kHz (5 samples per symbol).
const ChannelRate = 12000

// DeviceFeed feeds the engine from one fd-sdr device (a dongle, a recording, a remote receiver). Each channel
// is mixed to baseband and decimated to ChannelRate on the device's own goroutine; the planner chooses the
// center so that every channel lies inside the sample rate.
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
	// Now stamps blocks whose capture time is unset (default time.Now).
	Now func() time.Time
}

type chain struct {
	in        *Input
	nco       *dsp.NCO
	fir       *dsp.FIRDecimator
	res       *dsp.Arbitrary // set when the device's rate is no multiple of ChannelRate
	mix       []complex64
	out       []complex64
	resampled []complex64
	rate      float64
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
	if d, ok := f.Device.(interface{ Err() error }); ok && err == nil && ctx.Err() == nil {
		err = d.Err()
	}
	return err
}

type blockSink struct {
	f      *DeviceFeed
	e      *Engine
	chains []*chain
	setup  bool
	// center and rate are what the chains were built for; a block from another window (the owner of a shared
	// dongle retuned) rebuilds them.
	center int64
	rate   int
	err    error
	tmp    []complex64
	tap    *specTap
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
	if cap(s.tmp) < n {
		s.tmp = make([]complex64, n)
	}
	src := s.tmp[:n]
	dsp.Convert(src, b.Format, b.Samples)
	at := time.Unix(0, b.CaptureNs)
	if b.CaptureNs == 0 {
		at = s.f.Now()
	}
	if s.f.ID != "" && s.e.spec.wanted(s.f.ID) {
		if s.tap == nil || s.tap.rate != b.Rate || s.tap.centre != float64(b.Center) {
			s.tap, _ = newSpecTap(b.Rate, float64(b.Center))
		}
		if s.tap != nil {
			s.tap.process(s.f.ID, src, &s.e.spec, s.f.Now())
		}
	} else {
		s.tap = nil // nobody watches: the memory goes back
	}
	for _, c := range s.chains {
		if cap(c.mix) < n {
			c.mix = make([]complex64, n)
			c.out = make([]complex64, n/c.fir.Decimation()+2)
		}
		mix := c.mix[:n]
		c.nco.Process(mix, src)
		out := c.out[:0:cap(c.out)]
		out = out[:cap(out)]
		no, _ := c.fir.Process(out, mix)
		if c.res != nil && no > 0 {
			if need := c.res.OutputsFor(no); cap(c.resampled) < need {
				c.resampled = make([]complex64, need+2)
			}
			no, _ = c.res.Process(c.resampled[:cap(c.resampled)], out[:no])
			out = c.resampled[:cap(c.resampled)]
		}
		if no > 0 {
			c.in.IQ(out[:no], at)
		}
	}
}

// build designs one chain per channel from the first block's real center and rate.
func (s *blockSink) build(b *driver.Block) error {
	rate := float64(b.Rate)
	if rate < ChannelRate {
		return fmt.Errorf("sample rate %d is below %d", b.Rate, ChannelRate)
	}
	if s.f.OnTuned != nil {
		s.f.OnTuned(b.Center, b.Rate)
	}
	// A rate that is a multiple of ChannelRate is decimated exactly. Any other (a remote server's) is decimated to
	// about twice the channel rate and resampled from there.
	dec, exact := b.Rate/ChannelRate, b.Rate%ChannelRate == 0
	transition := 3500.0
	if !exact {
		dec = max(b.Rate/(2*ChannelRate), 1)
		transition = min(3500, max(float64(b.Rate)/float64(dec)/2-4500, 1000))
	}
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: rate, PassbandHz: 4500, TransitionHz: transition, AttenuationDB: 60})
	if err != nil {
		return err
	}
	for i, ch := range s.f.Channels {
		off := float64(ch.FreqHz - b.Center)
		if math.Abs(off) > rate/2-4000 {
			// A window the owner of a shared dongle chose may leave some channels out: the others still run.
			s.f.logf("device feed: channel %d Hz is outside the receiver band (center %d, rate %d): not decoded", ch.FreqHz, b.Center, b.Rate)
			continue
		}
		nco, err := dsp.NewNCO(rate, -off)
		if err != nil {
			return err
		}
		fir, err := dsp.NewFIRDecimator(taps, dec)
		if err != nil {
			return err
		}
		ci := ch
		ci.SampleRate = ChannelRate
		if ci.Number == 0 {
			ci.Number = i + 1
		}
		in, err := s.e.Input(ci)
		if err != nil {
			return err
		}
		c := &chain{in: in, nco: nco, fir: fir, rate: rate}
		if !exact {
			if c.res, err = dsp.NewArbitrary(ChannelRate*float64(dec)/rate, dsp.DefaultResamplerSpec); err != nil {
				return err
			}
		}
		s.chains = append(s.chains, c)
	}
	if len(s.chains) == 0 {
		return fmt.Errorf("no channel lies inside the receiver band (center %d, rate %d)", b.Center, b.Rate)
	}
	return nil
}

// drop removes the chains from the engine.
func (s *blockSink) drop() {
	for _, c := range s.chains {
		s.e.Remove(c.in)
	}
	s.chains = nil
}

func (f *DeviceFeed) logf(format string, args ...any) {
	if f.Logf != nil {
		f.Logf(format, args...)
	}
}
