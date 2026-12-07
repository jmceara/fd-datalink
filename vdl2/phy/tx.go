package phy

import "math/bits"

// Symbols encodes one transmission the way a VDL mode 2 transmitter does (Annex 10 Vol III 6.4.3.1): header with
// its (25,20) code, Reed-Solomon blocks, interleaver and scrambler. It returns the phase change of every symbol in
// eighths of a turn (Table 6-1), starting with the unique word; data holds the frames' bits, the first one sent in
// the most significant bit of data[0], as Burst.Data does. It is the reference transmitter of the tests and of the
// signal generator.
func Symbols(data []byte) []byte {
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
		rsEncode(&table[i])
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
	steps := make([]byte, 0, uwLen+len(stream)/3)
	for _, s := range uwStep {
		steps = append(steps, byte(s))
	}
	for i := 0; i < len(stream); i += 3 {
		steps = append(steps, grayStep[stream[i]<<2|stream[i+1]<<1|stream[i+2]])
	}
	return steps
}

// grayStep is the inverse of gray: the phase change of the bits X, Y, Z (X in bit 2).
var grayStep = func() (t [8]byte) {
	for k, g := range gray {
		t[g[0]<<2|g[1]<<1|g[2]] = byte(k)
	}
	return t
}()

// rsEncode writes the six check octets of a block (systematic code).
func rsEncode(cw *[255]byte) {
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
