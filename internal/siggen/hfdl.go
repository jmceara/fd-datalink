package siggen

import (
	"math"
	"math/rand/v2"

	hfdlphy "github.com/jmceara/fd-datalink/hfdl/phy"
)

// HFDLPath is one propagation path of an HF channel (the Watterson model of ITU-R F.1487): its delay, its mean
// power and the two-sided spread of its Rayleigh fading (0: a fixed path).
type HFDLPath struct {
	DelayS    float64
	GainDB    float64
	DopplerHz float64
}

// HFDLParams shapes an HFDL burst.
type HFDLParams struct {
	Rate     float64 // baseband sample rate
	Amp      float64 // peak amplitude of a symbol (default 0.3)
	SNRdB    float64 // signal power over the noise power in 3 kHz (as Annex 10 Table 11-3 counts it); >= 200 = no noise
	OffsetHz float64 // carrier error
	ClockPPM float64 // symbol clock error
	Lead     int     // samples before the burst
	Tail     int     // samples after it
	Paths    []HFDLPath
	Seed     uint64
}

// hfdlRollOff is the pulse of Annex 10 Vol III 11.3.1.5.2: a raised cosine spectrum with roll-off 0.31.
const (
	hfdlRollOff = 0.31
	hfdlSpan    = 12
)

// HFDL renders a burst carrying data in mode m as complex baseband centred on the PSK carrier: raised-cosine
// pulses, the paths (one fixed path when none is given), a carrier error and complex Gaussian noise.
func HFDL(data []byte, m hfdlphy.Mode, p HFDLParams) ([]complex64, error) {
	syms, err := hfdlphy.Symbols(data, m)
	if err != nil {
		return nil, err
	}
	if p.Amp == 0 {
		p.Amp = 0.3
	}
	paths := p.Paths
	if len(paths) == 0 {
		paths = []HFDLPath{{}}
	}
	rng := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9E3779B97F4A7C15))
	sps := p.Rate / hfdlphy.SymbolRate * (1 + p.ClockPPM*1e-6)
	maxDelay := 0.0
	for _, q := range paths {
		maxDelay = max(maxDelay, q.DelayS)
	}
	n := p.Lead + int(math.Ceil((float64(len(syms)+2*hfdlSpan))*sps+maxDelay*p.Rate)) + p.Tail
	out := make([]complex64, n)
	// each path: a fading process (sum of sinusoids with Gaussian Doppler frequencies, unit mean power)
	type fader struct {
		gain  float64
		delay float64
		f, ph []float64
	}
	var fs []fader
	var total float64
	for _, q := range paths {
		g := math.Pow(10, q.GainDB/20)
		total += g * g
		fd := fader{gain: g, delay: q.DelayS * p.Rate}
		if q.DopplerHz > 0 {
			for range 24 {
				fd.f = append(fd.f, rng.NormFloat64()*q.DopplerHz/2)
				fd.ph = append(fd.ph, rng.Float64()*2*math.Pi)
			}
		}
		fs = append(fs, fd)
	}
	norm := 1 / math.Sqrt(total)
	for _, fd := range fs {
		for i := range out {
			t := (float64(i-p.Lead) - fd.delay - hfdlSpan*sps) / sps
			if t <= -hfdlSpan || t >= float64(len(syms)+hfdlSpan) {
				continue
			}
			lo, hi := max(int(math.Floor(t))-hfdlSpan, 0), min(int(math.Ceil(t))+hfdlSpan, len(syms)-1)
			var v complex128
			for k := lo; k <= hi; k++ {
				v += complex128(syms[k]) * complex(hfdlPulse(t-float64(k)), 0)
			}
			c := complex(fd.gain*norm, 0)
			if len(fd.f) > 0 {
				sec := float64(i) / p.Rate
				var re, im float64
				for j, f := range fd.f {
					s, co := math.Sincos(2*math.Pi*f*sec + fd.ph[j])
					re += co
					im += s
				}
				c *= complex(re, im) / complex(math.Sqrt(float64(len(fd.f))), 0)
			}
			out[i] += complex64(v * c)
		}
	}
	sigma := 0.0
	if p.SNRdB < 200 {
		// mean symbol power is Amp^2; the noise over the whole sample bandwidth is Rate/3000 times the noise in 3 kHz
		sigma = p.Amp * math.Sqrt(p.Rate/3000*math.Pow(10, -p.SNRdB/10)/2)
	}
	for i := range out {
		v := complex128(out[i]) * complex(p.Amp, 0)
		s, c := math.Sincos(2 * math.Pi * p.OffsetHz * float64(i) / p.Rate)
		v *= complex(c, s)
		re, im := real(v), imag(v)
		if sigma > 0 {
			re += sigma * rng.NormFloat64()
			im += sigma * rng.NormFloat64()
		}
		out[i] = complex(float32(re), float32(im))
	}
	return out, nil
}

// hfdlPulse is the raised cosine pulse at t symbols from its centre.
func hfdlPulse(t float64) float64 {
	if t == 0 {
		return 1
	}
	if d := 1 - 4*hfdlRollOff*hfdlRollOff*t*t; math.Abs(d) < 1e-9 {
		return math.Pi / 4 * math.Sin(math.Pi*t) / (math.Pi * t)
	}
	return math.Sin(math.Pi*t) / (math.Pi * t) * math.Cos(math.Pi*hfdlRollOff*t) / (1 - 4*hfdlRollOff*hfdlRollOff*t*t)
}
