package phy

import (
	"math"
	"math/bits"
	"sync"
)

// The rate 1/2 convolutional code (appendix 2.2.2.1.4): 64 states, generators 133 and 171 (octal), the chip of 133
// sent first. The register holds the current input in bit 0 and the input k steps ago in bit k; the octal
// generators name the current input in their most significant bit, hence the reversed masks.
const (
	gen1 = 0o155 // 133 reversed over 7 bits
	gen2 = 0o117 // 171 reversed
)

func parity(x uint) byte { return byte(bits.OnesCount(x) & 1) }

// encode appends the two chips of every input bit to dst.
func encode(dst, in []byte) []byte {
	var reg uint
	for _, b := range in {
		reg = (reg<<1 | uint(b)) & 0x7f
		dst = append(dst, parity(reg&gen1), parity(reg&gen2))
	}
	return dst
}

// perm is the interleaver of a mode: perm[j] is the index of the coded chip sent in position j.
type perm []uint16

var (
	permOnce sync.Once
	perms    [len(specs)]perm
)

// permOf returns the interleaver of specs[i].
func permOf(i int) perm {
	permOnce.Do(func() {
		for k, s := range specs {
			perms[k] = newPerm(s.columns, s.step)
		}
	})
	return perms[i]
}

// newPerm builds the 40 x n block interleaver of 2.2.2.1.5. Loading: column by column, the row of each chip 9 more
// (modulo 40) than the one before. Unloading starts at row 0, column 0; each next chip is one row down and step
// columns to the left (modulo n); after row 39 the row goes back to 0 and the column moves one to the right and
// then step to the left. That last rule is how the text reads ("the column number increased by 1 and then decreased
// by 17"), and it is the one that decodes on the air.
func newPerm(n, step int) perm {
	const rows = 40
	at := make([]uint16, rows*n) // at[row*n+col] = chip
	for k := range at {
		row, col := 9*(k%rows)%rows, k/rows
		at[row*n+col] = uint16(k)
	}
	p := make(perm, rows*n)
	r, c := 0, 0
	for j := range p {
		p[j] = at[r*n+c]
		if r == rows-1 {
			r, c = 0, ((c+1-step)%n+n)%n
		} else {
			r, c = r+1, ((c-step)%n+n)%n
		}
	}
	return p
}

// viterbi decodes the rate 1/2 code. It keeps its buffers between bursts.
type viterbi struct {
	dec []uint64 // dec[i] bit s: the survivor into state s at step i came from the predecessor with the high bit set
}

// branch[s][b] holds the chips (as signs, +1 for chip 0) produced when the register moves into state s from the
// predecessor s>>1 | b<<5.
var branch [64][2][2]float32

func init() {
	for s := 0; s < 64; s++ {
		for b := 0; b < 2; b++ {
			reg := uint(s) | uint(b)<<6 // input in bit 0, the six older ones above it
			branch[s][b][0] = 1 - 2*float32(parity(reg&gen1))
			branch[s][b][1] = 1 - 2*float32(parity(reg&gen2))
		}
	}
}

// decode reads n bits from the chip pairs llr[2i], llr[2i+1] (positive: chip 0 more likely). The encoder starts
// in state 0; the survivor is traced back from the best final state. out gets one bit per byte.
func (v *viterbi) decode(out []byte, llr []float32) []byte {
	n := len(llr) / 2
	if cap(v.dec) < n {
		v.dec = make([]uint64, n)
	}
	dec := v.dec[:n]
	var pm, next [64]float32
	for s := 1; s < 64; s++ {
		pm[s] = -1e30
	}
	for i := 0; i < n; i++ {
		l0, l1 := llr[2*i], llr[2*i+1]
		var d uint64
		for s := 0; s < 64; s++ {
			p := s >> 1
			m0 := pm[p] + branch[s][0][0]*l0 + branch[s][0][1]*l1
			m1 := pm[p|32] + branch[s][1][0]*l0 + branch[s][1][1]*l1
			if m1 > m0 {
				next[s] = m1
				d |= 1 << uint(s)
			} else {
				next[s] = m0
			}
		}
		dec[i] = d
		// keep the metrics small: subtract the best
		best := next[0]
		for _, m := range next[1:] {
			best = max(best, m)
		}
		for s := range pm {
			pm[s] = next[s] - best
		}
	}
	s, best := 0, float32(math.Inf(-1))
	for k, m := range pm {
		if m > best {
			s, best = k, m
		}
	}
	start := len(out)
	for range n {
		out = append(out, 0)
	}
	for i := n - 1; i >= 0; i-- {
		out[start+i] = byte(s & 1)
		s = s>>1 | int(dec[i]>>uint(s)&1)<<5
	}
	return out
}
