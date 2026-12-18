package phy

import (
	"errors"
	"math"
)

// OQPSK demodulates offset QPSK with rectangular half-rate pulses: the I and Q
// streams each run at half the bit rate and are offset by one bit. The bits
// come out interleaved I, Q, I, Q... The symbol phase (Offset, in samples, 0 to
// 2*sps-1) is not tracked: a burst receiver finds it with SearchOffset.
type OQPSK struct {
	sps        float64 // samples per BIT
	offset     int
	phase, frq float64
	alpha, bet float64
	win        []complex64
	wpos       int
	sum        complex128
	idx        int
	qPrev      float64
	agc        float64
	flip       bool
	out        func(soft byte)
}

// NewOQPSK builds the demodulator for fs samples/s and a bit rate in bit/s; fs/rate must
// be an integer of at least 2 so a component symbol is a whole number of samples.
func NewOQPSK(fs, rate float64, offset int, out func(soft byte)) (*OQPSK, error) {
	sps := fs / rate
	if rate <= 0 || sps < 2 || math.Abs(sps-math.Round(sps)) > 1e-9 || out == nil {
		return nil, errors.New("phy: OQPSK needs an integer number (>=2) of samples per bit and an output")
	}
	d := &OQPSK{sps: sps, offset: offset, agc: 1, out: out}
	d.win = make([]complex64, 2*int(sps))
	w := 2 * math.Pi * 0.01 / (2 * sps)
	d.alpha = 2 * 0.707 * w
	d.bet = w * w
	return d, nil
}

// Freq returns the tracked carrier offset in Hz for sample rate fs.
func (d *OQPSK) Freq(fs float64) float64 { return d.frq * fs / (2 * math.Pi) }

// Process demodulates a block of baseband samples.
func (d *OQPSK) Process(iq []complex64) {
	n := len(d.win)
	half := n / 2
	for _, x := range iq {
		s, c := math.Sincos(-d.phase)
		y := complex128(x) * complex(c, s)
		old := d.win[d.wpos]
		d.win[d.wpos] = complex64(y)
		d.wpos = (d.wpos + 1) % n
		d.sum += y - complex128(old)
		d.idx++
		// A decision every half component symbol (one bit), alternating I and Q.
		if (d.idx-d.offset)%half != 0 || d.idx < n {
			continue
		}
		z := d.sum / complex(float64(n), 0)
		isI := ((d.idx-d.offset)/half)%2 == 0
		var bit float64
		var e float64
		if isI {
			bit = real(z)
			e = sign(real(z))*d.qPrev - sign(d.qPrev)*real(z)
		} else {
			bit = imag(z)
			d.qPrev = imag(z)
		}
		e /= math.Max(d.agc*d.agc, 1e-12)
		if e > 1 {
			e = 1
		} else if e < -1 {
			e = -1
		}
		if isI {
			d.frq += d.bet * e * float64(half)
			d.phase += d.frq*float64(half) + d.alpha*e*float64(half)
		} else {
			d.phase += d.frq * float64(half)
		}
		for d.phase > math.Pi {
			d.phase -= 2 * math.Pi
		}
		for d.phase < -math.Pi {
			d.phase += 2 * math.Pi
		}
		d.agc += 0.01 * (math.Abs(bit) - d.agc)
		d.out(soft(bit / math.Max(d.agc, 1e-9)))
	}
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// SearchOffset runs the demodulator for every symbol phase over iq and returns the
// offset whose hard bits correlate best (either polarity, either I/Q order swap
// handled by the caller's pattern) with pattern. It returns the best offset and its
// score in [0,1].
func SearchOffset(iq []complex64, fs, rate float64, pattern []byte) (int, float64) {
	sps := int(math.Round(fs / rate))
	best, bestScore := 0, -1.0
	for off := 0; off < 2*sps; off++ {
		var bits []byte
		d, err := NewOQPSK(fs, rate, off, func(s byte) { bits = append(bits, s) })
		if err != nil {
			return 0, 0
		}
		d.Process(iq)
		if sc := bestSlide(bits, pattern); sc > bestScore {
			best, bestScore = off, sc
		}
	}
	return best, bestScore
}

// bestSlide is the best agreement of hard bits with pattern over every alignment and
// both polarities (the carrier loop leaves a 180 degree ambiguity).
func bestSlide(soft []byte, pattern []byte) float64 {
	best := 0.0
	for i := 0; i+len(pattern) <= len(soft); i++ {
		agree := 0
		for j, p := range pattern {
			if (soft[i+j] >= 128) == (p == 1) {
				agree++
			}
		}
		f := float64(agree) / float64(len(pattern))
		if f < 0.5 {
			f = 1 - f
		}
		if f > best {
			best = f
		}
	}
	return best
}
