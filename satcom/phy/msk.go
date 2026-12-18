package phy

import (
	"errors"
	"math"
)

// MSK is a differential MSK demodulator: a frequency discriminator over one bit,
// with the mean frequency (the carrier offset) removed by a slow tracker, so no
// carrier loop is needed. Bits come out differentially encoded as transmitted:
// the caller (or the unique word search) handles the encoding.
type MSK struct {
	sps       float64
	prev      complex128
	have      bool
	win       []float64
	wpos      int
	sum       float64
	mean      float64 // tracked offset, rad/sample
	tcount    float64
	agc       float64
	out       func(soft byte)
	meanAlpha float64
}

// NewMSK builds the demodulator for fs samples/s and rate bit/s.
func NewMSK(fs, rate float64, out func(soft byte)) (*MSK, error) {
	if rate <= 0 || fs/rate < 4 || out == nil {
		return nil, errors.New("phy: need at least 4 samples per bit and an output")
	}
	sps := fs / rate
	return &MSK{sps: sps, win: make([]float64, int(math.Round(sps))), agc: 0.5 * math.Pi / sps, out: out, meanAlpha: 2e-3}, nil
}

// Freq returns the tracked carrier offset in Hz for sample rate fs.
func (d *MSK) Freq(fs float64) float64 { return d.mean * fs / (2 * math.Pi) }

// Process demodulates a block of baseband samples.
func (d *MSK) Process(iq []complex64) {
	for _, x := range iq {
		c := complex128(x)
		if !d.have {
			d.prev, d.have = c, true
			continue
		}
		f := math.Atan2(imag(c*cmplxConj(d.prev)), real(c*cmplxConj(d.prev))) // rad/sample
		d.prev = c
		d.sum += f - d.win[d.wpos]
		d.win[d.wpos] = f
		d.wpos = (d.wpos + 1) % len(d.win)
		d.tcount++
		if d.tcount >= d.sps {
			d.tcount -= d.sps
			avg := d.sum / float64(len(d.win))
			v := (avg - d.mean) / d.agc
			d.mean += d.meanAlpha * (avg - d.mean)
			d.agc += 0.01 * (math.Abs(avg-d.mean) - d.agc)
			d.out(soft(v))
		}
	}
}
