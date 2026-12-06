package arinc622

import "errors"

// errShort reports that the data ended before the field.
var errShort = errors.New("arinc622: data too short")

// bitReader reads unaligned PER fields, most significant bit first.
type bitReader struct {
	b   []byte
	pos int // bit position
}

func (r *bitReader) remaining() int { return len(r.b)*8 - r.pos }

// bits reads n (0..32) bits as an unsigned number.
func (r *bitReader) bits(n int) (uint32, error) {
	if n < 0 || n > 32 || r.remaining() < n {
		return 0, errShort
	}
	var v uint32
	for i := 0; i < n; i++ {
		bit := (r.b[r.pos>>3] >> (7 - uint(r.pos&7))) & 1
		v = v<<1 | uint32(bit)
		r.pos++
	}
	return v, nil
}

// flag reads one bit.
func (r *bitReader) flag() (bool, error) {
	v, err := r.bits(1)
	return v == 1, err
}

// width returns the number of bits of a constrained whole number with the
// given range size (ITU-T X.691, unaligned variant).
func width(rangeSize uint32) int {
	n := 0
	for v := rangeSize - 1; v > 0; v >>= 1 {
		n++
	}
	return n
}

// constrained reads an integer constrained to lb..ub.
func (r *bitReader) constrained(lb, ub int) (int, error) {
	if ub < lb {
		return 0, errShort
	}
	v, err := r.bits(width(uint32(ub-lb) + 1))
	if err != nil {
		return 0, err
	}
	n := lb + int(v)
	if n > ub {
		return 0, errors.New("arinc622: value out of range")
	}
	return n, nil
}

// ia5 reads n characters of 7 bits.
func (r *bitReader) ia5(n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		v, err := r.bits(7)
		if err != nil {
			return "", err
		}
		out[i] = byte(v)
	}
	return string(out), nil
}
