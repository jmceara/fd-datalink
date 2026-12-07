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
	n      int
	// raw holds a dongle's bytes until a batch is complete. Filtering a tenth of a second at once keeps the filter
	// bank in the processor's cache: block by block, as USB delivers them, costs about 40 % more on a small board.
	raw []byte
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
	s := &Splitter{rate: rate}
	if rate >= bankRate {
		bank, err := channelizer.New(bankConfig(float64(rate)))
		if err != nil {
			return nil, err
		}
		s.bank, s.chRate = bank, bank.Config().ChannelRate()
	}
	return s, nil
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

// AddWide adds a channel with its own mixer and filter at outRate samples per
// second, flat to passHz from the center: for modes wider than ACARS.
func (s *Splitter) AddWide(offsetHz float64, outRate int, passHz float64, sink func([]complex64)) error {
	if s.rate < outRate {
		return fmt.Errorf("sample rate %d is below %d", s.rate, outRate)
	}
	dec := max(s.rate/outRate, 1)
	inter := float64(s.rate) / float64(dec)
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: float64(s.rate), PassbandHz: passHz,
		TransitionHz: max(min(passHz, inter-2*passHz), 2000), AttenuationDB: 50})
	if err != nil {
		return err
	}
	c := &split{sink: sink}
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

// Len is the number of channels.
func (s *Splitter) Len() int { return s.n }

// PushCU8 takes unsigned 8-bit IQ (whole I, Q pairs) straight into the bank, without a conversion of its own. The
// samples are kept until a tenth of a second is there, so the sinks run later: call Flush when the input ends. It
// reports false, having done nothing, when some channel needs converted samples: use Push then.
func (s *Splitter) PushCU8(raw []byte) bool {
	if s.bank == nil || len(s.own) > 0 {
		return false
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
		s.bank.ProcessCU8(s.raw, cu8Plain)
		s.raw = s.raw[:0]
	}
}

// Push takes converted samples.
func (s *Splitter) Push(src []complex64) {
	s.Flush()
	if s.bank != nil {
		s.bank.Process(src)
	}
	n := len(src)
	for _, c := range s.own {
		if cap(c.mix) < n {
			c.mix = make([]complex64, n)
			c.out = make([]complex64, n/c.fir.Decimation()+2)
		}
		c.nco.Process(c.mix[:n], src)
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
