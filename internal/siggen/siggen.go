// Package siggen builds synthetic VHF ACARS signals for tests and benches:
// a block (with correct parity and BCS) turned into the AM-MSK baseband of a
// 25 kHz channel, with noise, clock error and any bit mapping.
//
// It is deliberately independent of the decoder (its own CRC and parity), so a
// shared mistake cannot make the two agree.
package siggen

import (
	"math"
	"math/bits"
	"math/rand/v2"
)

// Block describes one ACARS block.
type Block struct {
	Mode    byte
	Addr    string // 7 characters
	Ack     byte
	Label   string // 2 characters
	BlockID byte
	Text    string // after STX; empty means no STX
	ETB     bool   // terminator ETB instead of ETX
}

func parity(c byte) byte {
	c &= 0x7F
	if bits.OnesCount8(c)%2 == 0 {
		c |= 0x80
	}
	return c
}

func crc16(data []byte) uint16 {
	var c uint16
	for _, b := range data {
		c ^= uint16(b)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ 0x8408
			} else {
				c >>= 1
			}
		}
	}
	return c
}

// Bytes returns the transmitted bytes after the sync word: SOH, header, text,
// terminator, BCS (low byte first) and DEL.
func (b Block) Bytes() []byte {
	mode := b.Mode
	if mode == 0 {
		mode = '2'
	}
	out := []byte{parity(0x01)}
	body := []byte{parity(mode)}
	for i := 0; i < 7; i++ {
		c := byte('.')
		if i < len(b.Addr) {
			c = b.Addr[i]
		}
		body = append(body, parity(c))
	}
	body = append(body, parity(b.Ack))
	for i := 0; i < 2; i++ {
		c := byte('_')
		if i < len(b.Label) {
			c = b.Label[i]
		}
		body = append(body, parity(c))
	}
	body = append(body, parity(b.BlockID))
	if b.Text != "" {
		body = append(body, parity(0x02))
		for i := 0; i < len(b.Text); i++ {
			body = append(body, parity(b.Text[i]))
		}
	}
	if b.ETB {
		body = append(body, parity(0x17))
	} else {
		body = append(body, parity(0x03))
	}
	c := crc16(body)
	out = append(out, body...)
	out = append(out, byte(c), byte(c>>8), parity(0x7F))
	return out
}

// Bits returns the bit stream: preKey one-bits, the sync word "+*" SYN SYN,
// then Bytes, each character least significant bit first.
func (b Block) Bits(preKey int) []byte {
	var out []byte
	for range preKey {
		out = append(out, 1)
	}
	add := func(c byte) {
		for i := 0; i < 8; i++ {
			out = append(out, c>>i&1)
		}
	}
	for _, c := range []byte{parity('+'), parity('*'), parity(0x16), parity(0x16)} {
		add(c)
	}
	for _, c := range b.Bytes() {
		add(c)
	}
	return out
}

// Tones maps data bits to tone choices (true = 2400 Hz): the tone is 2400 Hz
// when the data bit equals the previous one and 1200 Hz when it changes. The
// bit before the first is a one (the carrier pre-key).
func Tones(data []byte) []bool {
	t := make([]bool, len(data))
	prev := byte(1)
	for i, d := range data {
		t[i] = d == prev
		prev = d
	}
	return t
}

// Params shapes the channel signal.
type Params struct {
	Rate     float64 // baseband sample rate (multiple of 2400 is not required)
	PreKey   int     // one-bits before the sync word (default 16)
	Depth    float64 // AM modulation index (default 0.5)
	Amp      float64 // carrier amplitude (default 0.3)
	SNRdB    float64 // carrier power over noise power in the sample bandwidth; ≥ 200 = no noise
	ClockPPM float64 // transmitter bit-clock error
	Lead     int     // silent samples before the block (noise only)
	Tail     int     // silent samples after the block
	Offset   float64 // start of the first bit, in samples (fractional), after Lead
	Seed     uint64
}

// Baseband renders the block as complex baseband: the carrier modulated by the
// MSK audio, plus complex Gaussian noise. The audio phase is continuous.
func Baseband(b Block, p Params) []complex64 {
	if p.PreKey == 0 {
		p.PreKey = 16
	}
	if p.Depth == 0 {
		p.Depth = 0.5
	}
	if p.Amp == 0 {
		p.Amp = 0.3
	}
	data := b.Bits(p.PreKey)
	tones := Tones(data)
	bitLen := p.Rate / (2400 * (1 + p.ClockPPM*1e-6)) // samples per bit
	n := p.Lead + int(math.Ceil(float64(len(tones))*bitLen+p.Offset)) + p.Tail
	out := make([]complex64, n)
	rng := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9E3779B97F4A7C15))
	sigma := 0.0
	if p.SNRdB < 200 {
		sigma = p.Amp * math.Pow(10, -p.SNRdB/20) / math.Sqrt2 // per component
	}
	phase := 0.0
	for i := range out {
		t := float64(i-p.Lead) - p.Offset
		a := 0.0
		if t >= 0 {
			if k := int(t / bitLen); k < len(tones) {
				f := 1200.0
				if tones[k] {
					f = 2400
				}
				phase += 2 * math.Pi * f * (1 + p.ClockPPM*1e-6) / p.Rate
				a = math.Cos(phase)
			}
		}
		env := 0.0 // the transmitter is keyed only while the block is sent
		if t >= 0 && t < float64(len(tones))*bitLen {
			env = p.Amp * (1 + p.Depth*a)
		}
		re, im := env, 0.0
		if sigma > 0 {
			re += sigma * rng.NormFloat64()
			im += sigma * rng.NormFloat64()
		}
		out[i] = complex(float32(re), float32(im))
	}
	return out
}

// Audio returns the envelope of Baseband (what an AM receiver would give).
func Audio(b Block, p Params) []float32 {
	iq := Baseband(b, p)
	out := make([]float32, len(iq))
	for i, v := range iq {
		out[i] = float32(math.Hypot(float64(real(v)), float64(imag(v))))
	}
	return out
}
