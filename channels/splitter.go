// Package channels cuts a receiver's wideband IQ into the narrow channels the physical layer reads.
package channels

import (
	"fmt"
	"math"

	"github.com/jmceara/fd-sdr/channelizer"
	"github.com/jmceara/fd-sdr/dsp"
)

// Rate is the sample rate of every channel: 12 kHz (5 samples per ACARS symbol).
const Rate = 12000

// bankRate is the lowest input rate that is split by the shared filter bank (one FFT for all channels). Below it
// (a remote server's narrow IQ) each channel has its own mixer and filter, which is cheap there.
const bankRate = 16 * Rate

// minBankChannelRate leaves the bank's filter at least 3 kHz of transition.
const minBankChannelRate = 15000

// The channel filter: flat to channelPassHz (an ACARS channel with its frequency error), 60 dB at the edge.
const (
	channelPassHz = 4500
	channelAttDB  = 60
)

// cu8Plain is the map of the bank's byte input that only converts: x = u/127.5 - 1.
var cu8Plain = [5]float32{1 / 127.5, -1, 1 / 127.5, 0, -1}

// Splitter cuts a receiver's wideband IQ into channels at Rate. It is not safe for concurrent use, and Add
// must not be called after the first samples.
type Splitter struct {
	rate   int
	bank   *channelizer.Bank // nil when every channel has its own filter
	chRate float64           // output rate of the bank
	own    []*split          // channels with their own filter
	// wide is the bank of the channels wider than ACARS (nil until AddWide makes it); wideW is its filter.
	wide  *channelizer.Bank
	wideW Wide
	n     int
	// Correct, when set, corrects the byte path: it gives the map of the next batch and is told its moments (see
	// dsp.IQCorrector.CU8Map and ObserveCU8). Nil only converts.
	Correct Corrector
	// raw holds a dongle's bytes until a batch is complete. Filtering a tenth of a second at once keeps the filter
	// bank in the processor's cache: block by block, as USB delivers them, costs about 40 % more on a small board.
	raw []byte
}

// Corrector is the part of dsp.IQCorrector the byte path uses.
type Corrector interface {
	CU8Map() (k [5]float32, ok bool)
	ObserveCU8(m [5]float64, n int)
}

// resampler brings a channel to exactly Rate.
type resampler interface {
	OutputsFor(n int) int
	Process(dst, src []complex64) (nOut, nIn int)
}

// split is one channel: either an output of the shared bank (nco and fir nil) or its own mixer and filter.
type split struct {
	nco       *dsp.NCO
	fir       *dsp.FIRDecimator
	res       resampler // set when the filter's output rate is not Rate
	sink      func([]complex64)
	mix       []complex64
	out       []complex64
	resampled []complex64
}

// NewSplitter returns a splitter for an input of rate samples per second.
func NewSplitter(rate int) (*Splitter, error) {
	if rate < Rate {
		return nil, fmt.Errorf("sample rate %d is below %d", rate, Rate)
	}
	return &Splitter{rate: rate}, nil
}

// narrowBank makes the shared bank of the ACARS channels with the first of them: an input that carries only wide
// channels runs no transform for nothing.
func (s *Splitter) narrowBank() error {
	if s.bank != nil || s.rate < bankRate {
		return nil
	}
	bank, err := channelizer.New(bankConfig(float64(s.rate)))
	if err != nil {
		return err
	}
	s.bank, s.chRate = bank, bank.Config().ChannelRate()
	return nil
}

// bankConfig is the bank's default shape, with one halving of the block when its channels would come out so slow
// that the filter between channelPassHz and half their rate would not fit the overlap.
func bankConfig(rate float64) channelizer.Config {
	c := channelizer.DefaultConfig(rate)
	if c.ChannelRate() < minBankChannelRate {
		c.FFTSize, c.Overlap = c.FFTSize/2, 0
	}
	return c
}

// Add adds the channel offsetHz away from the center of the input. sink gets its samples at Rate while a
// Push runs; the slice is only valid during the call.
func (s *Splitter) Add(offsetHz float64, sink func([]complex64)) error {
	c := &split{sink: sink}
	if err := s.narrowBank(); err != nil {
		return err
	}
	var err error
	// The bank cannot cut a channel this close to the band edge: it gets its own filter.
	if s.bank != nil && math.Abs(offsetHz)+s.chRate/2 <= float64(s.rate)/2 {
		if s.chRate != Rate {
			if c.res, err = newResampler(s.chRate); err != nil {
				return err
			}
		}
		spec := channelizer.ChannelSpec{OffsetHz: offsetHz, PassbandHz: channelPassHz, AttenuationDB: channelAttDB}
		if _, err = s.bank.AddChannel(spec, func(_ *channelizer.Channel, x []complex64) { c.deliver(x) }); err != nil {
			return err
		}
	} else {
		if err = c.ownFilter(s.rate, offsetHz); err != nil {
			return err
		}
		s.own = append(s.own, c)
	}
	s.n++
	return nil
}

// Wide is the filter of a channel wider than ACARS: flat to PassHz from the center, AttenuationDB down from
// StopHz on (where the next channel's signal starts).
type Wide struct {
	PassHz, StopHz, AttenuationDB float64
}

// wideAttDB is the attenuation of a wide channel filter when Wide does not say.
const wideAttDB = 50

// AddWide adds a channel wider than ACARS delivered at outRate samples per second. Every wide channel of an input
// shares a second filter bank (one FFT for all of them, cut at a rate just above twice StopHz) and is resampled from
// there to outRate; a channel too close to the band edge, or an input too slow for a bank, gets its own mixer and
// filter.
func (s *Splitter) AddWide(offsetHz float64, outRate int, w Wide, sink func([]complex64)) error {
	if s.rate < outRate {
		return fmt.Errorf("sample rate %d is below %d", s.rate, outRate)
	}
	if w.AttenuationDB == 0 {
		w.AttenuationDB = wideAttDB
	}
	if !(w.PassHz > 0 && w.StopHz > w.PassHz && 2*w.StopHz <= float64(outRate)) {
		return fmt.Errorf("wide channel: passband %.0f Hz, stopband %.0f Hz at %d samples/s", w.PassHz, w.StopHz, outRate)
	}
	c := &split{sink: sink}
	if s.wide == nil && s.rate >= wideBankMin {
		if cfg, ok := wideConfig(float64(s.rate), w); ok {
			bank, err := channelizer.New(cfg)
			if err != nil {
				return err
			}
			s.wide, s.wideW = bank, w
		}
	}
	var err error
	if s.wide != nil && s.wideW == w && math.Abs(offsetHz)+s.wide.Config().ChannelRate()/2 <= float64(s.rate)/2 {
		chRate := s.wide.Config().ChannelRate()
		if c.res, err = wideRes(s.rate, s.wide.Config().FFTSize/s.wide.Config().ChannelSize, outRate, wideResampler(w, chRate)); err != nil {
			return err
		}
		spec := channelizer.ChannelSpec{OffsetHz: offsetHz, PassbandHz: w.PassHz, StopbandHz: w.StopHz, AttenuationDB: w.AttenuationDB}
		if _, err = s.wide.AddChannel(spec, func(_ *channelizer.Channel, x []complex64) { c.deliver(x) }); err != nil {
			return err
		}
		s.n++
		return nil
	}
	// Its own filter: decimate to about twice the stopband, resample from there.
	dec := max(int(float64(s.rate)/(2*w.StopHz)), 1)
	inter := float64(s.rate) / float64(dec)
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: float64(s.rate), PassbandHz: w.PassHz,
		TransitionHz: min(w.StopHz, inter-w.StopHz) - w.PassHz, AttenuationDB: w.AttenuationDB})
	if err != nil {
		return err
	}
	if c.nco, err = dsp.NewNCO(float64(s.rate), -offsetHz); err != nil {
		return err
	}
	if c.fir, err = dsp.NewFIRDecimator(taps, dec); err != nil {
		return err
	}
	if inter != float64(outRate) {
		if c.res, err = dsp.NewArbitrary(float64(outRate)/inter, dsp.DefaultResamplerSpec); err != nil {
			return err
		}
	}
	s.own = append(s.own, c)
	s.n++
	return nil
}

// wideResampler keeps the channel's passband flat and leaves the rest to the bank's filter, which already removed what
// lies beyond the stopband: a shorter filter than the default, which is flat to 80 % of the Nyquist frequency.
func wideResampler(w Wide, rate float64) dsp.ResamplerSpec {
	return dsp.ResamplerSpec{AttenuationDB: w.AttenuationDB, PassbandFraction: min(max(w.PassHz/(rate/2), 0.1), 0.8)}
}

// wideRes goes from the wide bank's channel rate (rate/dec) to outRate: by a ratio of whole numbers when it is a small one,
// one dot product per output where the arbitrary ratio takes two and an interpolation.
func wideRes(rate, dec, outRate int, spec dsp.ResamplerSpec) (resampler, error) {
	if r, err := dsp.NewRational(outRate*dec, rate, spec); err == nil {
		return r, nil
	}
	return dsp.NewArbitrary(float64(outRate)*float64(dec)/float64(rate), spec)
}

// wideBankMin is the lowest input rate split by a wide bank; below it (a remote server's narrow IQ) a channel's own
// filter is cheap.
const wideBankMin = 500_000

// wideConfig shapes the wide bank: the largest power-of-two decimation whose channel rate still holds twice the
// stopband, an overlap as long as the filter, and a transform at least four times the overlap so that most of every
// FFT is new samples.
func wideConfig(rate float64, w Wide) (channelizer.Config, bool) {
	d := 1
	for rate/float64(2*d) >= 2*w.StopHz {
		d *= 2
	}
	if d < 2 {
		return channelizer.Config{}, false
	}
	taps := dsp.KaiserTaps(w.AttenuationDB+dsp.DesignMarginDB, (w.StopHz-w.PassHz)/rate)
	ov := (taps + 8 + d - 1) / d * d // a few taps of slack: the design may round up
	m := 16
	for m*d < 4*ov {
		m *= 2
	}
	return channelizer.Config{SampleRate: rate, FFTSize: m * d, ChannelSize: m, Overlap: ov}, ov+1 <= dsp.MaxTaps
}

// Len is the number of channels.
func (s *Splitter) Len() int { return s.n }

// PushCU8 takes unsigned 8-bit IQ (whole I, Q pairs) straight into the bank, without a conversion of its own. The
// samples are kept until a tenth of a second is there, so the sinks run later: call Flush when the input ends. It
// reports false, having done nothing, when some channel needs converted samples: use Push then.
func (s *Splitter) PushCU8(raw []byte) bool {
	if s.bank == nil && s.wide == nil || len(s.own) > 0 {
		return false
	}
	if s.Correct != nil {
		if _, ok := s.Correct.CU8Map(); !ok {
			return false // not measured yet: the converted samples seed it
		}
	}
	batch := s.rate / 10 * 2
	if cap(s.raw) == 0 {
		s.raw = make([]byte, 0, batch)
	}
	for len(raw) > 0 {
		n := min(len(raw), batch-len(s.raw))
		s.raw = append(s.raw, raw[:n]...)
		raw = raw[n:]
		if len(s.raw) == batch {
			s.Flush()
		}
	}
	return true
}

// Flush processes the bytes PushCU8 still holds.
func (s *Splitter) Flush() {
	if len(s.raw) > 0 {
		k := cu8Plain
		if s.Correct != nil {
			if c, ok := s.Correct.CU8Map(); ok {
				k = c
			}
		}
		var m [5]float64
		if s.bank != nil {
			m = s.bank.ProcessCU8(s.raw, k)
		}
		if s.wide != nil {
			m = s.wide.ProcessCU8(s.raw, k)
		}
		if s.Correct != nil {
			s.Correct.ObserveCU8(m, len(s.raw)/2)
		}
		s.raw = s.raw[:0]
	}
}

// Push takes converted samples.
func (s *Splitter) Push(src []complex64) {
	s.Flush()
	if s.bank != nil {
		s.bank.Process(src)
	}
	if s.wide != nil {
		s.wide.Process(src)
	}
	n := len(src)
	for _, c := range s.own {
		if cap(c.mix) < n {
			c.mix = make([]complex64, n)
			if c.fir != nil {
				c.out = make([]complex64, n/c.fir.Decimation()+2)
			}
		}
		c.nco.Process(c.mix[:n], src)
		if c.fir == nil { // an input at the channel rate: mixed only, the demodulator filters
			c.sink(c.mix[:n])
			continue
		}
		out := c.out[:cap(c.out)]
		no, _ := c.fir.Process(out, c.mix[:n])
		c.deliver(out[:no])
	}
}

// deliver resamples when needed and hands the samples over.
func (c *split) deliver(x []complex64) {
	if c.res != nil && len(x) > 0 {
		if need := c.res.OutputsFor(len(x)); cap(c.resampled) < need {
			c.resampled = make([]complex64, need+2)
		}
		n, _ := c.res.Process(c.resampled[:cap(c.resampled)], x)
		x = c.resampled[:n]
	}
	if len(x) > 0 {
		c.sink(x)
	}
}

// newResampler goes from rate to Rate, by a ratio of whole numbers when there is a small one.
func newResampler(rate float64) (resampler, error) {
	if rate == math.Trunc(rate) {
		if r, err := dsp.NewRational(Rate, int(rate), dsp.DefaultResamplerSpec); err == nil {
			return r, nil
		}
	}
	return dsp.NewArbitrary(Rate/rate, dsp.DefaultResamplerSpec)
}

// ownFilter gives the channel its mixer and decimating filter. A rate that is a multiple of Rate is decimated
// exactly; any other (a remote server's) is decimated to about twice the channel rate and resampled from there.
func (c *split) ownFilter(rate int, off float64) (err error) {
	if rate == Rate { // a narrow receiver (KiwiSDR) already delivers the channel rate
		c.nco, err = dsp.NewNCO(float64(rate), -off)
		return err
	}
	dec, exact := rate/Rate, rate%Rate == 0
	transition := 3500.0
	if !exact {
		dec = max(rate/(2*Rate), 1)
		transition = min(3500, max(float64(rate)/float64(dec)/2-channelPassHz, 1000))
	}
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: float64(rate), PassbandHz: channelPassHz, TransitionHz: transition, AttenuationDB: channelAttDB})
	if err != nil {
		return err
	}
	if c.nco, err = dsp.NewNCO(float64(rate), -off); err != nil {
		return err
	}
	if c.fir, err = dsp.NewFIRDecimator(taps, dec); err != nil {
		return err
	}
	if !exact {
		c.res, err = newResampler(float64(rate) / float64(dec))
	}
	return err
}
