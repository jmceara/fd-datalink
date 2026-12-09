package phy

import "fmt"

// Symbols encodes one burst the way an HFDL transmitter does (appendix 2.2.2): prekey, preamble, then the data
// segment (code, interleaver, Gray map, scrambler) with the probe after every 30 information symbols. data holds the
// bits to send, the first in the least significant bit of data[0] (HFDL sends every octet least significant bit
// first), as Burst.Data does; it is cut or padded with zeros to Mode.Bits. The result is one unit-amplitude point
// per symbol. It is the reference transmitter of the tests and of the signal generator.
func Symbols(data []byte, m Mode) ([]complex64, error) {
	idx := -1
	for i, s := range specs {
		if s.Mode == m {
			idx = i
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("hfdl: no mode %v", m)
	}
	s := specs[idx]
	in := make([]byte, s.bits())
	for i := range in {
		if i/8 < len(data) {
			in[i] = data[i/8] >> (i % 8) & 1
		}
	}
	coded := encode(make([]byte, 0, 2*len(in)), in)
	if s.repeat == 2 {
		r := make([]byte, 0, 2*len(coded))
		for _, c := range coded {
			r = append(r, c, c)
		}
		coded = r
	}
	p := permOf(idx)
	out := make([]complex64, 0, m.Symbols())
	for range prekeyLen {
		out = append(out, -1)
	}
	for _, v := range symPre[idx] {
		out = append(out, complex(v, 0))
	}
	mpsk := 1 << s.bitsPerSym
	for j := 0; j < s.dataSymbols(); j++ {
		var chips byte
		for b := 0; b < s.bitsPerSym; b++ {
			chips |= coded[p[j*s.bitsPerSym+b]] << b
		}
		k := int(symbolOf[s.bitsPerSym][chips])
		if scramble[j%len(scramble)] == 1 {
			k += mpsk / 2
		}
		out = append(out, point(s.bitsPerSym, k%mpsk))
		if j%frameData == frameData-1 {
			for _, v := range symProbe {
				out = append(out, complex(v, 0))
			}
		}
	}
	return out, nil
}
