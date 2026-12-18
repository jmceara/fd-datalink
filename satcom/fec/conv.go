package fec

// Constraint length and generator polynomials of the rate-1/2 code.
const (
	constraint = 7
	polyA      = 109
	polyB      = 79
	nStates    = 1 << (constraint - 1)
)

func parity(x uint) byte {
	x ^= x >> 4
	x ^= x >> 2
	x ^= x >> 1
	return byte(x & 1)
}

// Encode convolutionally encodes bits and appends constraint-1 zero tail bits so the
// trellis ends in state 0. The output holds 2*(len+6) bits.
func Encode(bits []byte) []byte {
	out := make([]byte, 0, 2*(len(bits)+constraint-1))
	var reg uint
	push := func(b byte) {
		reg = (reg<<1 | uint(b&1)) & (1<<constraint - 1)
		out = append(out, parity(reg&polyA), parity(reg&polyB))
	}
	for _, b := range bits {
		push(b)
	}
	for i := 0; i < constraint-1; i++ {
		push(0)
	}
	return out
}

// Decode runs a soft-decision Viterbi over soft (0 = surely 0, 255 = surely 1, 128 =
// no information), two values per trellis step, and returns the information bits
// without the tail. The trellis is forced to end in state 0.
func Decode(soft []byte) []byte {
	steps := len(soft) / 2
	if steps < constraint {
		return nil
	}
	const inf = int32(1 << 29)
	var cost, next [nStates]int32
	for i := range cost {
		cost[i] = inf
	}
	cost[0] = 0
	surv := make([][nStates]byte, steps) // chosen input bit and predecessor top bit
	pred := make([][nStates]uint8, steps)
	// Precompute the expected output pair per (state, input).
	var expA, expB [nStates][2]byte
	for s := 0; s < nStates; s++ {
		for b := 0; b < 2; b++ {
			r := uint(s)<<1 | uint(b)
			expA[s][b] = parity(r & polyA)
			expB[s][b] = parity(r & polyB)
		}
	}
	for t := 0; t < steps; t++ {
		for i := range next {
			next[i] = inf
		}
		sa, sb := int32(soft[2*t]), int32(soft[2*t+1])
		for s := 0; s < nStates; s++ {
			if cost[s] >= inf {
				continue
			}
			for b := 0; b < 2; b++ {
				c := cost[s]
				if expA[s][b] == 1 {
					c += 255 - sa
				} else {
					c += sa
				}
				if expB[s][b] == 1 {
					c += 255 - sb
				} else {
					c += sb
				}
				ns := (s<<1 | b) & (nStates - 1)
				if c < next[ns] {
					next[ns] = c
					surv[t][ns] = byte(b)
					pred[t][ns] = uint8(s)
				}
			}
		}
		cost = next
	}
	out := make([]byte, steps)
	s := 0
	for t := steps - 1; t >= 0; t-- {
		out[t] = surv[t][s]
		s = int(pred[t][s])
	}
	return out[:steps-(constraint-1)]
}
