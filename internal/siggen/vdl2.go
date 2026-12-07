package siggen

import (
	"math"
	"math/rand/v2"

	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

// VDL2Params shapes a VDL mode 2 burst.
type VDL2Params struct {
	Rate     float64 // baseband sample rate
	Amp      float64 // amplitude (default 0.3)
	SNRdB    float64 // signal power over noise power in the sample bandwidth; â‰¥ 200 = no noise
	OffsetHz float64 // carrier error
	Lead     int     // samples before the ramp-up (noise only)
	Tail     int     // samples after the burst
	Seed     uint64
}

// rollOff is the raised cosine filter of Annex 10 Vol III 6.4.2.1; pulseSpan is how many symbols each side of its
// centre a pulse is kept (a short pulse would spill into the next channel).
const (
	rollOff   = 0.6
	pulseSpan = 16
)

// VDL2 renders a burst carrying data (the frames' bits, first sent in the most significant bit of data[0]) as complex
// baseband: five ramp-up symbols, the unique word and the encoded data, each symbol a raised-cosine pulse
// (roll-off 0.6) of its D8PSK phase, plus complex Gaussian noise.
func VDL2(data []byte, p VDL2Params) []complex64 {
	if p.Amp == 0 {
		p.Amp = 0.3
	}
	steps := append(make([]byte, 5), vdl2phy.Symbols(data)...) // ramp-up: '000' symbols
	sps := p.Rate / vdl2phy.SymbolRate
	n := p.Lead + int(math.Ceil(float64(len(steps)+2*pulseSpan)*sps)) + p.Tail
	out := make([]complex64, n)
	syms := make([]complex128, len(steps))
	ph := 0
	for i, s := range steps {
		ph = (ph + int(s)) % 8
		syms[i] = complex(math.Cos(float64(ph)*math.Pi/4), math.Sin(float64(ph)*math.Pi/4))
	}
	rng := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9E3779B97F4A7C15))
	sigma := 0.0
	if p.SNRdB < 200 {
		sigma = p.Amp * math.Pow(10, -p.SNRdB/20) / math.Sqrt2
	}
	for i := range out {
		t := (float64(i-p.Lead) - pulseSpan*sps) / sps // in symbols, symbol 0 centred pulseSpan symbols after the lead
		var v complex128
		if t > -pulseSpan && t < float64(len(syms)+pulseSpan) {
			lo, hi := max(int(math.Floor(t))-pulseSpan, 0), min(int(math.Ceil(t))+pulseSpan, len(syms)-1)
			for k := lo; k <= hi; k++ {
				v += syms[k] * complex(raisedCosine(t-float64(k)), 0)
			}
		}
		v *= complex(p.Amp, 0) * complex(math.Cos(2*math.Pi*p.OffsetHz*float64(i)/p.Rate), math.Sin(2*math.Pi*p.OffsetHz*float64(i)/p.Rate))
		re, im := real(v), imag(v)
		if sigma > 0 {
			re += sigma * rng.NormFloat64()
			im += sigma * rng.NormFloat64()
		}
		out[i] = complex(float32(re), float32(im))
	}
	return out
}

// raisedCosine is the pulse at t symbols from its centre.
func raisedCosine(t float64) float64 {
	if t == 0 {
		return 1
	}
	if d := 1 - 4*rollOff*rollOff*t*t; math.Abs(d) < 1e-9 {
		return math.Pi / 4 * math.Sin(math.Pi*t) / (math.Pi * t)
	}
	return math.Sin(math.Pi*t) / (math.Pi * t) * math.Cos(math.Pi*rollOff*t) / (1 - 4*rollOff*rollOff*t*t)
}
