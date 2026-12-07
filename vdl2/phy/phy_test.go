package phy

import (
	"bytes"
	"math"
	"math/bits"
	"math/cmplx"
	"math/rand"
	"testing"
)

// encode appends the six check octets of a block (systematic code).
func encode(cw *[255]byte) {
	var gen [rsRoots + 1]byte
	gen[0] = 1
	for j := 0; j < rsRoots; j++ {
		a := alpha(rsFirst + j)
		for i := j + 1; i > 0; i-- {
			gen[i] = gen[i-1] ^ mul(gen[i], a)
		}
		gen[0] = mul(gen[0], a)
	}
	var rem [rsRoots]byte
	for _, d := range cw[:rowData] {
		f := d ^ rem[rsRoots-1]
		for i := rsRoots - 1; i > 0; i-- {
			rem[i] = rem[i-1] ^ mul(f, gen[i])
		}
		rem[0] = mul(f, gen[0])
	}
	for i := 0; i < rsRoots; i++ {
		cw[rowData+i] = rem[rsRoots-1-i]
	}
}

// transmit builds the baseband of one burst carrying data (rectangular pulses).
func transmit(data []byte, offsetHz float64) []complex64 {
	length := 8 * len(data)
	h := make([]byte, headerBits)
	for i := 0; i < 17; i++ {
		h[3+i] = byte(length >> i & 1)
	}
	for r, row := range parity {
		for i := 0; i < 20; i++ {
			if row[i] == '1' {
				h[20+r] ^= h[i]
			}
		}
	}
	l := newLayout(length)
	table := make([][255]byte, l.rows)
	for i, b := range data {
		table[i/rowData][i%rowData] = bits.Reverse8(b)
	}
	for i := range table {
		encode(&table[i])
	}
	stream := h
	for col := 0; col < 255; col++ {
		for row := range table {
			if l.sent(row, col) {
				for i := 0; i < 8; i++ {
					stream = append(stream, table[row][col]>>i&1)
				}
			}
		}
	}
	pn := newScrambler()
	for i := range stream {
		stream[i] ^= pn.next()
	}
	for len(stream)%3 != 0 {
		stream = append(stream, 0)
	}
	steps := append([]int(nil), uwStep[:]...)
	for i := 0; i < len(stream); i += 3 {
		for k, g := range gray {
			if g == [3]byte{stream[i], stream[i+1], stream[i+2]} {
				steps = append(steps, k)
			}
		}
	}
	out := make([]complex64, 500)
	phase, n := 0, 500
	for _, s := range steps {
		phase = (phase + s) % 8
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
