package phy

import (
	"bytes"
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

// encode appends the six check octets of a block (systematic code).
func encode(cw *[255]byte) { rsEncode(cw) }

// transmit builds the baseband of one burst carrying data (rectangular pulses).
func transmit(data []byte, offsetHz float64) []complex64 {
	out := make([]complex64, 500)
	phase, n := 0, 500
	for _, s := range Symbols(data) {
		phase = (phase + int(s)) % 8
		for j := 0; j < sps; j++ {
			a := float64(phase)*math.Pi/4 + 1.2 + 2*math.Pi*offsetHz*float64(n)/Rate
			out = append(out, complex64(0.3*cmplx.Rect(1, a)))
			n++
		}
	}
	return append(out, make([]complex64, 500)...)
}
func TestDemodSyntheticBursts(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, size := range []int{2, 13, 50, 100, 249, 254, 600} {
		for _, off := range []float64{-600, 0, 450} {
			data := make([]byte, size)
			r.Read(data)
			x := transmit(data, off)
			for i := range x {
				x[i] += complex(float32(r.NormFloat64()), float32(r.NormFloat64())) * 0.01
			}
			var got []Burst
			d := New(func(b Burst) { got = append(got, b) })
			for i := 0; i < len(x); i += 777 {
				d.Push(x[i:min(i+777, len(x))])
			}
			d.Push(make([]complex64, 4000))
			if len(got) != 1 || !bytes.Equal(got[0].Data, data) || got[0].Bits != 8*size {
				t.Fatalf("size %d offset %.0f: %d bursts", size, off, len(got))
			}
			if math.Abs(got[0].OffsetHz-off) > 60 {
				t.Errorf("offset %.0f measured %.0f", off, got[0].OffsetHz)
			}
		}
	}
}

func TestReedSolomonCorrects(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for n := 0; n < 200; n++ {
		var cw [255]byte
		r.Read(cw[:rowData])
		encode(&cw)
		bad := cw
		for _, p := range r.Perm(255)[:n%4] {
			bad[p] ^= byte(1 + r.Intn(255))
		}
		fixed, ok := rsDecode(&bad, nil)
		if !ok || fixed != n%4 || bad != cw {
			t.Fatalf("%d errors: fixed %d ok %v", n%4, fixed, ok)
		}
	}
}

func TestNoiseAndTruncationAreSilent(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	d := New(func(Burst) { t.Error("burst out of noise") })
	x := make([]complex64, Rate)
	for i := range x {
		x[i] = complex(float32(r.NormFloat64()), float32(r.NormFloat64()))
	}
	d.Push(x)
	y := transmit(make([]byte, 100), 0)
	d.Push(y[:len(y)/2])
}

// A long burst that arrives in small blocks is demodulated once, not again from its unique word with every block
// (that cost a whole core on four busy channels).
func TestDemodLongBurstInSmallBlocks_RegressionRedemodulation(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	data := make([]byte, 700)
	r.Read(data)
	x := transmit(data, 200)
	var got []Burst
	d := New(func(b Burst) { got = append(got, b) })
	for i := 0; i < len(x); i += 37 {
		d.Push(x[i:min(i+37, len(x))])
	}
	d.Push(make([]complex64, 4000))
	if len(got) != 1 || !bytes.Equal(got[0].Data, data) {
		t.Fatalf("%d bursts", len(got))
	}
	want := uint64(len(Symbols(data)) - uwLen)
	if d.symbols > want+want/10 {
		t.Errorf("%d symbols demodulated for a burst of %d", d.symbols, want)
	}
}

// The search skips what lies under the noise floor but still finds a weak burst after a long silence.
func TestDemodWeakBurstAfterNoise(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	data := make([]byte, 200)
	r.Read(data)
	lead := make([]complex64, 3*Rate)
	x := append(lead, transmit(data, -300)...)
	x = append(x, make([]complex64, 2000)...)
	for i := range x {
		x[i] += complex(float32(r.NormFloat64()), float32(r.NormFloat64())) * 0.03 // 17 dB below the signal
	}
	var got []Burst
	d := New(func(b Burst) { got = append(got, b) })
	for i := 0; i < len(x); i += 4096 {
		d.Push(x[i:min(i+4096, len(x))])
	}
	if len(got) != 1 || !bytes.Equal(got[0].Data, data) {
		t.Fatalf("%d bursts", len(got))
	}
	if d.floor <= 0 {
		t.Error("no noise floor")
	}
}
