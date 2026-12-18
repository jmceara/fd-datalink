package fec

import "errors"

// Rows is the fixed number of interleaver rows.
const Rows = 64

// rowStep spreads the rows: row i of the transmitted block is source row (i*27) mod 64.
const rowStep = 27

// Scrambler is the 15-stage LFSR (taps 1 and 15) that whitens the coded bits.
type Scrambler struct{ seq []byte }

// NewScrambler pre-computes n bits of the sequence from the standard seed.
func NewScrambler(n int) *Scrambler {
	state := []byte{1, 1, 0, 1, 0, 0, 1, 0, 1, 0, 1, 1, 0, 0, 1}
	s := &Scrambler{seq: make([]byte, n)}
	for a := 0; a < n; a++ {
		v := state[0] ^ state[14]
		s.seq[a] = v
		copy(state[1:], state[:14])
		state[0] = v
	}
	return s
}

// Apply XORs the sequence, starting at its first bit, into bits (one bit per byte). It
// is its own inverse. Bits beyond the pre-computed length are left unchanged.
func (s *Scrambler) Apply(bits []byte) {
	for i := range bits {
		if i >= len(s.seq) {
			return
		}
		bits[i] ^= s.seq[i]
	}
}

// Interleave writes a Rows x cols block: output k takes source index perm(row)+Rows*col.
func Interleave(in []byte, cols int) ([]byte, error) {
	if cols < 1 || len(in) != Rows*cols {
		return nil, errors.New("fec: block size does not match Rows*cols")
	}
	perm := rowPerm()
	out := make([]byte, len(in))
	k := 0
	for i := 0; i < Rows; i++ {
		for j := 0; j < cols; j++ {
			out[k] = in[perm[i]+Rows*j]
			k++
		}
	}
	return out, nil
}

// Deinterleave reverses Interleave. Elements may be bits or soft values.
func Deinterleave(in []byte, cols int) ([]byte, error) {
	if cols < 1 || len(in) != Rows*cols {
		return nil, errors.New("fec: block size does not match Rows*cols")
	}
	perm := rowPerm()
	out := make([]byte, len(in))
	for i := 0; i < Rows; i++ {
		for j := 0; j < cols; j++ {
			out[perm[i]+Rows*j] = in[i*cols+j]
		}
	}
	return out, nil
}

func rowPerm() [Rows]int {
	var p [Rows]int
	for i := 0; i < Rows; i++ {
		p[(i*rowStep)%Rows] = i
	}
	return p
}

// CRC16 is the closing check of a unit: CRC-CCITT, reflected, seed 0xFFFF, complemented.
func CRC16(bits []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range bits {
		fb := byte(crc&1) ^ (b & 1)
		crc >>= 1
		if fb != 0 {
			crc ^= 0x8408
		}
	}
	return ^crc
}

// CheckCRC16 reports whether the last 16 bits (first transmitted = least significant)
// equal the CRC of the bits before them.
func CheckCRC16(bits []byte) bool {
	if len(bits) < 16 {
		return false
	}
	n := len(bits) - 16
	var rx uint16
	for i := len(bits) - 1; i >= n; i-- {
		rx = rx<<1 | uint16(bits[i]&1)
	}
	return rx == CRC16(bits[:n])
}

// AppendCRC16 returns bits followed by their CRC in the transmitted order.
func AppendCRC16(bits []byte) []byte {
	c := CRC16(bits)
	out := append([]byte(nil), bits...)
	for i := 0; i < 16; i++ {
		out = append(out, byte(c>>uint(i))&1)
	}
	return out
}

// Seq returns bit i of the scrambling sequence (0 beyond its length).
func (s *Scrambler) Seq(i int) byte {
	if i < 0 || i >= len(s.seq) {
		return 0
	}
	return s.seq[i]
}
