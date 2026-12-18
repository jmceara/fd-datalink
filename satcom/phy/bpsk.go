package phy

import (
	"errors"
	"math"
)

// BPSK is a coherent BPSK demodulator: carrier loop (Costas), integrate-and-dump
// matched filter for rectangular pulses and a Gardner symbol-clock loop.
type BPSK struct {
	sps        float64
	phase, frq float64 // carrier NCO (rad, rad/sample)
	alpha, bet float64 // carrier loop gains
	win        []complex64
	wpos       int
	sum        complex128
	tcount     float64 // samples since the last symbol
	tgain      float64
	yPrev      complex128 // previous symbol-instant output
	yMid       complex128 // value half a symbol before the current one
	agc        float64
	out        func(soft byte)
}

// NewBPSK builds the demodulator for fs samples/s and rate symbols/s (fs/rate >= 4).
// out receives one soft bit per symbol.
func NewBPSK(fs, rate float64, out func(soft byte)) (*BPSK, error) {
	if rate <= 0 || fs/rate < 4 || out == nil {
		return nil, errors.New("phy: need at least 4 samples per symbol and an output")
	}
	sps := fs / rate
	d := &BPSK{sps: sps, out: out, agc: 1, tgain: 0.02}
	d.win = make([]complex64, int(math.Round(sps)))
	bw := 0.02 // normalised to the symbol rate
	damp := 0.707
	w := 2 * math.Pi * bw / sps
	d.alpha = 2 * damp * w
	d.bet = w * w
	return d, nil
}

// Freq returns the tracked carrier offset in Hz for sample rate fs.
func (d *BPSK) Freq(fs float64) float64 { return d.frq * fs / (2 * math.Pi) }

// Process demodulates a block of baseband samples.
func (d *BPSK) Process(iq []complex64) {
	for _, x := range iq {
		s, c := math.Sincos(-d.phase)
		y := complex128(x) * complex(c, s)
		// sliding boxcar of one symbol length
		old := d.win[d.wpos]
		d.win[d.wpos] = complex64(y)
		d.wpos = (d.wpos + 1) % len(d.win)
		d.sum += y - complex128(old)
		// instantaneous carrier error from the filtered sample
		z := d.sum / complex(d.sps, 0)
		e := real(z) * imag(z)
		e /= math.Max(d.agc*d.agc, 1e-12)
		if e > 1 {
			e = 1
		} else if e < -1 {
			e = -1
		}
		d.frq += d.bet * e
		d.phase += d.frq + d.alpha*e
		if d.phase > math.Pi {
			d.phase -= 2 * math.Pi
		} else if d.phase < -math.Pi {
			d.phase += 2 * math.Pi
		}
		// symbol clock
		d.tcount++
		half := d.sps / 2
		if d.tcount >= half && d.tcount-1 < half {
			d.yMid = z
		}
		if d.tcount >= d.sps {
			d.tcount -= d.sps
			// Gardner error with the previous symbol and the mid sample
			te := real((d.yPrev - z) * cmplxConj(d.yMid))
			te /= math.Max(d.agc*d.agc, 1e-12)
			if te > 1 {
				te = 1
			} else if te < -1 {
				te = -1
			}
			d.tcount -= d.tgain * te * d.sps
			d.yPrev = z
			d.agc += 0.01 * (math.Abs(real(z)) - d.agc)
			v := real(z) / math.Max(d.agc, 1e-9)
			d.out(soft(v))
		}
	}
}

func cmplxConj(c complex128) complex128 { return complex(real(c), -imag(c)) }

// soft maps a value normalised to about +-1 to a soft bit (1 = positive).
func soft(v float64) byte {
	s := 128 + 100*v
	if s < 0 {
		s = 0
	} else if s > 255 {
		s = 255
	}
	return byte(s)
}
