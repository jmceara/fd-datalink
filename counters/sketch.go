package counters

import (
	"encoding/base64"
	"hash/fnv"
	"math"
	"math/bits"
)

// A sketch counts distinct values (aircraft, flights, ground stations) without keeping them: the HyperLogLog of
// P. Flajolet, É. Fusy, O. Gandouet and F. Meunier, "HyperLogLog: the analysis of a near-optimal cardinality estimation
// algorithm" (AofA 2007), with 2^14 registers (about 0.8 % standard error) and the linear counting of the same paper for
// small numbers, where it is close to exact. Two sketches merge by taking the larger register, so the distinct count of
// any period is the merge of its hours or days. The values themselves are hashed and dropped.

const (
	sketchP = 14
	sketchM = 1 << sketchP
)

type sketch [sketchM]uint8

// hash64 is FNV-1a followed by the SplitMix64 finaliser, which spreads FNV's weak low bits over the whole word.
func hash64(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s)) // never fails
	x := h.Sum64()
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return x
}

func (k *sketch) add(v string) {
	h := hash64(v)
	idx := h >> (64 - sketchP)
	w := h<<sketchP | 1<<(sketchP-1) // the guard bit bounds the run of zeros
	if r := uint8(bits.LeadingZeros64(w) + 1); r > k[idx] {
		k[idx] = r
	}
}

func (k *sketch) merge(o *sketch) {
	for i, v := range o {
		if v > k[i] {
			k[i] = v
		}
	}
}

// estimate is the distinct count.
func (k *sketch) estimate() int64 {
	sum, zeros := 0.0, 0
	for _, v := range k {
		sum += math.Ldexp(1, -int(v))
		if v == 0 {
			zeros++
		}
	}
	m := float64(sketchM)
	e := 0.7213 / (1 + 1.079/m) * m * m / sum
	if e <= 2.5*m && zeros > 0 {
		e = m * math.Log(m/float64(zeros))
	}
	return int64(math.Round(e))
}

// encode writes the sketch as text: "s" + the non-zero registers (index, value; three bytes each) while they are few,
// else "d" + every register, base64 in both cases. An empty sketch is "".
func (k *sketch) encode() string {
	n := 0
	for _, v := range k {
		if v != 0 {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	if 3*n < sketchM {
		b := make([]byte, 0, 3*n)
		for i, v := range k {
			if v != 0 {
				b = append(b, byte(i>>8), byte(i), v)
			}
		}
		return "s" + base64.RawStdEncoding.EncodeToString(b)
	}
	return "d" + base64.RawStdEncoding.EncodeToString(k[:])
}

// decodeSketch reads what encode wrote; anything else (damaged text) reads as an empty sketch.
func decodeSketch(s string) *sketch {
	k := new(sketch)
	k.mergeText(s)
	return k
}

// mergeText merges an encoded sketch into k without building a second one; damaged text adds nothing.
func (k *sketch) mergeText(s string) {
	if len(s) < 2 {
		return
	}
	b, err := base64.RawStdEncoding.DecodeString(s[1:])
	if err != nil {
		return
	}
	switch s[0] {
	case 's':
		if len(b)%3 != 0 {
			return
		}
		for i := 0; i+2 < len(b); i += 3 {
			idx := int(b[i])<<8 | int(b[i+1])
			if idx < sketchM && b[i+2] <= 64 && b[i+2] > k[idx] {
				k[idx] = b[i+2]
			}
		}
	case 'd':
		if len(b) == sketchM {
			for i, v := range b {
				if v <= 64 && v > k[i] {
					k[i] = v
				}
			}
		}
	}
}

// MergeSketches joins two encoded sketches (the store calls it when it adds a cell).
func MergeSketches(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	k := decodeSketch(a)
	k.mergeText(b)
	return k.encode()
}
