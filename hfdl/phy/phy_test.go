package phy

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"testing"
)

func TestInterleaverIsAPermutation(t *testing.T) {
	for i, s := range specs {
		p := permOf(i)
		if len(p) != s.chips() {
			t.Fatalf("%v: %d chips, want %d", s.Mode, len(p), s.chips())
		}
		seen := make([]bool, len(p))
		for _, c := range p {
			if seen[c] {
				t.Fatalf("%v: chip %d twice", s.Mode, c)
			}
			seen[c] = true
		}
	}
}

// The example of the interleaver text for 108 columns: the second chip out comes from row 1, column 91, the third
// from row 2, column 74. Chip k is loaded in row 9k mod 40 of column k/40.
func TestInterleaverTextExample(t *testing.T) {
	p := newPerm(108, 17)
	at := func(row, col int) uint16 {
		for k := 0; k < 40; k++ {
			if 9*k%40 == row {
				return uint16(col*40 + k)
			}
		}
		return 0xffff
	}
	if p[0] != 0 || p[1] != at(1, 91) || p[2] != at(2, 74) {
		t.Fatalf("first chips %d %d %d, want 0 %d %d", p[0], p[1], p[2], at(1, 91), at(2, 74))
	}
	// after row 39 the column moves one right, then step left
	r, c := 0, 0
	for j := 1; j <= 40; j++ {
		if r == 39 {
			r, c = 0, ((c+1-17)%108+108)%108
		} else {
			r, c = r+1, ((c-17)%108+108)%108
		}
		if j == 40 && p[j] != at(r, c) {
			t.Fatalf("chip 40 from row %d col %d: got %d want %d", r, c, p[j], at(r, c))
		}
	}
}

func TestPreambleSequences(t *testing.T) {
	// A, M1 and the probe are +-1; the prekey is 180 degrees; M2 is the start of the shifted M1
	for i, s := range specs {
		pre := symPre[i]
		for k := 0; k < seqLen; k++ {
			if pre[k] != symA[k] || pre[seqLen+k] != symA[k] {
				t.Fatalf("%v: A A differs at %d", s.Mode, k)
			}
		}
		for k := 0; k < m2Len; k++ {
			if pre[3*seqLen+k] != pre[2*seqLen+k] {
				t.Fatalf("%v: M2 is not the start of M1 at %d", s.Mode, k)
			}
		}
		for k := 0; k < tLen; k++ {
			if pre[3*seqLen+m2Len+k] != symProbe[k%frameProbe] {
				t.Fatalf("%v: T differs at %d", s.Mode, k)
			}
		}
	}
	// the eight M1 are different shifts of one sequence: no two alike
	for i := range specs {
		for j := i + 1; j < len(specs); j++ {
			if symM12[i] == symM12[j] {
				t.Fatalf("modes %v and %v share M1", specs[i].Mode, specs[j].Mode)
			}
		}
	}
}

func TestViterbiRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	in := make([]byte, 600)
	for i := range in[:len(in)-6] {
		in[i] = byte(r.IntN(2))
	}
	coded := encode(nil, in)
	llr := make([]float32, len(coded))
	for i, c := range coded {
		llr[i] = 4 * (1 - 2*float32(c))
	}
	// one chip in twenty flipped, never two close together
	for i := 7; i < len(llr); i += 20 {
		llr[i] = -llr[i]
	}
	var v viterbi
	out := v.decode(nil, llr)
	if len(out) != len(in) {
		t.Fatalf("%d bits, want %d", len(out), len(in))
	}
	for i := range in {
		if out[i] != in[i] {
			t.Fatalf("bit %d differs", i)
		}
	}
}

func TestSymbolsLength(t *testing.T) {
	for _, m := range Modes() {
		s, err := Symbols(make([]byte, m.Bits()/8), m)
		if err != nil {
			t.Fatal(err)
		}
		if len(s) != m.Symbols() {
			t.Fatalf("%v: %d symbols, want %d", m, len(s), m.Symbols())
		}
	}
	if _, err := Symbols(nil, Mode{BitRate: 2400}); err == nil {
		t.Fatal("no error for an unknown mode")
	}
}

func TestEqualiserConvergesOnAKnownChannel(t *testing.T) {
	// two-tap channel, the equaliser trained on known symbols then checked on new ones
	r := rand.New(rand.NewPCG(3, 4))
	c := eqs[2]
	eq := newRLS(c.taps(), c.lambda)
	eq.reset(eqDelta)
	sym := make([]complex128, 3000)
	for i := range sym {
		sym[i] = complex(float64(1-2*r.IntN(2)), 0)
	}
	// half-symbol samples: the symbol plus an echo one symbol later at half amplitude, turned by 1 rad
	echo := complex(0.5*0.54, 0.5*0.84)
	x := make([]complex128, 2*len(sym)+2)
	for i, s := range sym {
		x[2*i] += s
		x[2*i+2] += s * echo
	}
	v := make([]complex128, c.taps())
	bad := 0
	for k := c.past; k < len(sym)-c.future; k++ {
		copy(v, x[2*(k-c.past):2*(k-c.past)+c.ff()])
		for i := 0; i < c.feedback; i++ {
			if k-1-i >= 0 {
				v[c.ff()+i] = sym[k-1-i]
			}
		}
		y := eq.output(v)
		if k > 1000 && (real(y) < 0) != (real(sym[k]) < 0) {
			bad++
		}
		eq.update(v, y, sym[k])
	}
	if bad > 0 {
		t.Fatalf("%d wrong decisions after training", bad)
	}
}

// The transmitter as the reference decoder accepted it, every mode (M1 shift, interleaver, chip mapping, scrambler):
// the phase index of each symbol of a fixed payload, hashed.
func TestSymbolsMatchReferenceDecoder(t *testing.T) {
	want := []struct {
		m    Mode
		hash string
	}{
		{Mode{BitRate: 300, Long: false}, "b2b59de3852387c1"},
		{Mode{BitRate: 600, Long: false}, "bcafd9dcc138e0be"},
		{Mode{BitRate: 1200, Long: false}, "45ec9d54af9d75cd"},
		{Mode{BitRate: 1800, Long: false}, "cc6a8489a5d323de"},
		{Mode{BitRate: 300, Long: true}, "074360487d157bb6"},
		{Mode{BitRate: 600, Long: true}, "df33855ed29cfc8b"},
		{Mode{BitRate: 1200, Long: true}, "e7e126f670560e48"},
		{Mode{BitRate: 1800, Long: true}, "5adf7cfe39e41fb5"},
	}
	for _, w := range want {
		data := make([]byte, w.m.Bits()/8)
		for i := range data {
			data[i] = byte(i*37 + 11)
		}
		s, err := Symbols(data, w.m)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		for _, v := range s {
			h.Write([]byte{byte(int(math.Round(cmplx.Phase(complex128(v))/(math.Pi/4))) & 7)})
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)[:8]); got != w.hash {
			t.Errorf("%v: %s, want %s", w.m, got, w.hash)
		}
	}
}

// Table 2-7 read with the left-most chip first, as the reference decoder does: the QPSK label "10" (first chip 1,
// second 0) is at 270 degrees, the 8PSK label "100" (first chip 1, then 0 0) at 315 degrees.
func TestChipMapping_RegressionLeftMostChipFirst(t *testing.T) {
	deg := func(b int, chips byte) float64 {
		p := complex128(point(b, int(symbolOf[b][chips])))
		return math.Mod(cmplx.Phase(p)*180/math.Pi+360, 360)
	}
	if d := deg(2, 0b01); math.Abs(d-270) > 1e-3 {
		t.Fatalf("QPSK first chip 1: %.1f degrees", d)
	}
	if d := deg(3, 0b001); math.Abs(d-315) > 1e-3 {
		t.Fatalf("8PSK first chip 1: %.1f degrees", d)
	}
}
