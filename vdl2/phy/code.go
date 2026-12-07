package phy

import "math/bits"

// Header, scrambler and interleaver of Annex 10 Vol III 6.4.3.1.

const (
	headerBits = 25   // reserved symbol (3), transmission length (17), parity (5)
	rowData    = 249  // data octets of one Reed-Solomon block
	rowBits    = 1992 // rowData in bits
	// MaxBits bounds the transmission length accepted from a header.
	MaxBits = 1 << 16
)

// parity is the matrix H of 6.4.3.1.1.5: bit i of a row (leftmost first)
// multiplies bit i of reserved symbol + transmission length.
var parity = [5]string{
	"00000000111111111111",
	"00111111000011111111",
	"11000111001100001111",
	"11011011010100110011",
	"01101001111001010101",
}

func syndrome(h []byte) (s int) {
	for r, row := range parity {
		p := h[20+r]
		for i := 0; i < 20; i++ {
			if row[i] == '1' {
				p ^= h[i]
			}
		}
		s = s<<1 | int(p)
	}
	return s
}

// header checks the 25 header bits (one bit per byte), corrects one wrong bit,
// and returns the transmission length.
func header(h []byte) (length, corrected int, ok bool) {
	if s := syndrome(h); s != 0 {
		for i := range h {
			h[i] ^= 1
			if syndrome(h) == 0 {
				corrected = 1
				break
			}
			h[i] ^= 1
		}
		if corrected == 0 {
			return 0, 0, false
		}
	}
	if h[0]|h[1]|h[2] != 0 {
		return 0, 0, false
	}
	for i := 16; i >= 0; i-- { // least significant bit first
		length = length<<1 | int(h[3+i])
	}
	return length, corrected, length > 0 && length <= MaxBits
}

// scrambler is the generator x^15 + x + 1 of 6.4.3.1.4.
type scrambler uint16

// newScrambler loads 110100101011001, the leftmost bit in stage 1 (bit 0).
func newScrambler() scrambler {
	var s scrambler
	for i, c := range "110100101011001" {
		if c == '1' {
			s |= 1 << i
		}
	}
	return s
}

func (s *scrambler) next() byte {
	b := (*s ^ *s>>14) & 1
	*s = (*s<<1 | b) & 0x7FFF
	return byte(b)
}

// layout is the shape of the interleaver table for a transmission length.
type layout struct{ rows, lastData, lastCheck int }

func newLayout(length int) layout {
	l := layout{rows: (length + rowBits - 1) / rowBits}
	l.lastData = (length - (l.rows-1)*rowBits + 7) / 8
	switch { // 6.4.3.1.2.3
	case l.lastData <= 2:
		l.lastCheck = 0
	case l.lastData <= 30:
		l.lastCheck = 2
	case l.lastData <= 67:
		l.lastCheck = 4
	default:
		l.lastCheck = 6
	}
	return l
}

// octets is the number of octets on the air.
func (l layout) octets() int { return (l.rows-1)*255 + l.lastData + l.lastCheck }

func (l layout) sent(row, col int) bool {
	if row < l.rows-1 {
		return true
	}
	if col < rowData {
		return col < l.lastData
	}
	return col-rowData < l.lastCheck
}

// decode de-interleaves the received octets, corrects every block and returns
// the data octets. It reports false when a block cannot be corrected.
func (l layout) decode(rx []byte) (data []byte, corrected int, ok bool) {
	table := make([][255]byte, l.rows)
	i := 0
	for col := 0; col < 255; col++ {
		for row := range table {
			if l.sent(row, col) {
				table[row][col] = rx[i]
				i++
			}
		}
	}
	var erased []int
	for row := range table {
		erased = erased[:0]
		n, check := rowData, 6
		if row == l.rows-1 {
			n, check = l.lastData, l.lastCheck
		}
		if check > 0 {
			for c := rowData + check; c < 255; c++ {
				erased = append(erased, c)
			}
			fixed, good := rsDecode(&table[row], erased)
			if !good {
				return nil, 0, false
			}
			corrected += fixed
		}
		// A Reed-Solomon symbol has the first bit received in its least
		// significant bit (measured on the air); Data keeps arrival order.
		for _, o := range table[row][:n] {
			data = append(data, bits.Reverse8(o))
		}
	}
	return data, corrected, true
}
