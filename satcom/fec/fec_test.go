package fec

import (
	"bytes"
	"math/rand"
	"testing"
)

func randBits(r *rand.Rand, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Intn(2))
	}
	return b
}

func TestScramblerIsItsOwnInverse(t *testing.T) {
	in := randBits(rand.New(rand.NewSource(1)), 500)
	x := append([]byte(nil), in...)
	s := NewScrambler(1000)
	s.Apply(x)
	if bytes.Equal(x, in) {
		t.Fatal("scrambler changed nothing")
	}
	s.Apply(x)
	if !bytes.Equal(x, in) {
		t.Fatal("not self-inverse")
	}
}

func TestInterleaveRoundTripAndSpread(t *testing.T) {
	for _, cols := range []int{1, 6, 12} {
		in := make([]byte, Rows*cols)
		for i := range in {
			in[i] = byte(i)
		}
		x, err := Interleave(in, cols)
		if err != nil {
			t.Fatal(err)
		}
		y, _ := Deinterleave(x, cols)
		if !bytes.Equal(y, in) {
			t.Fatalf("cols %d: round trip failed", cols)
		}
	}
	if _, err := Interleave(make([]byte, 5), 6); err == nil {
		t.Fatal("wrong size accepted")
	}
}

func TestCRC16RoundTripAndDetectsFlip(t *testing.T) {
	m := randBits(rand.New(rand.NewSource(2)), 120)
	w := AppendCRC16(m)
	if !CheckCRC16(w) {
		t.Fatal("good word rejected")
	}
	w[17] ^= 1
	if CheckCRC16(w) {
		t.Fatal("corrupted word accepted")
	}
}

func softOf(bits []byte, flip map[int]bool) []byte {
	s := make([]byte, len(bits))
	for i, b := range bits {
		v := byte(0)
		if b == 1 {
			v = 255
		}
		if flip[i] {
			v = 255 - v
		}
		s[i] = v
	}
	return s
}

func TestViterbiCleanAndWithErrors_Regression(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	m := randBits(r, 200)
	c := Encode(m)
	if got := Decode(softOf(c, nil)); !bytes.Equal(got, m) {
		t.Fatal("clean decode failed")
	}
	flip := map[int]bool{}
	for len(flip) < 12 { // sparse hard errors, below the free distance budget
		flip[r.Intn(len(c))] = true
	}
	if got := Decode(softOf(c, flip)); !bytes.Equal(got, m) {
		t.Fatal("did not correct sparse errors")
	}
}

func TestViterbiErasuresAreTolerated(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	m := randBits(r, 150)
	c := Encode(m)
	s := softOf(c, nil)
	for i := 0; i < len(s); i += 7 {
		s[i] = 128
	}
	if !bytes.Equal(Decode(s), m) {
		t.Fatal("erasures broke the decoder")
	}
}

func TestFullChainScrambleInterleave(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	cols := 6
	m := randBits(r, Rows*cols/2-6)
	c := Encode(m)
	sc := NewScrambler(len(c))
	sc.Apply(c)
	x, _ := Interleave(c, cols)
	y, _ := Deinterleave(softOf(x, nil), cols)
	// unscramble in the soft domain: flip where the sequence is 1
	for i := range y {
		if sc.seq[i] == 1 {
			y[i] = 255 - y[i]
		}
	}
	if !bytes.Equal(Decode(y), m) {
		t.Fatal("chain failed")
	}
}
