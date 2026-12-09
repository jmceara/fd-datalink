// Package frame reads what the HFDL physical layer delivers: it tells a squitter (SPDU) from a media access unit
// (MPDU), checks the frame check sequences and cuts an MPDU into its header and the link units (LPDUs) it carries.
//
// Sources (public): ICAO AMCP/5-WP/72, Appendix C (the draft appendix to Annex 10 Vol. III chapter 11), Attachment
// 1 figures 1 to 3 and the field descriptions of Attachment 2: fields are sent least significant bit first, the
// first bit of the first octet tells an MPDU (1) from an SPDU (0), and every check sequence is the ITU-T CRC-16
// seeded with ones. The parts the text leaves open (the bit order of the check sequence, the final inversion) were
// measured on recordings: the check is CRC-16/X.25 (reflected, init FFFF, output inverted), stored low octet
// first.
package frame

import (
	"errors"

	acarsphy "github.com/jmceara/fd-datalink/acars/phy"
)

// Errors of the readers.
var (
	// ErrShort is returned when the data ends before the unit does.
	ErrShort = errors.New("hfdl: unit truncated")
	// ErrFCS is returned when a check sequence does not match.
	ErrFCS = errors.New("hfdl: check sequence mismatch")
)

// FCS returns the CRC-16/X.25 of p (polynomial x^16+x^12+x^5+1, least significant bit first, register seeded with
// ones, result inverted).
func FCS(p []byte) uint16 { return acarsphy.CRC16(0xFFFF, p) ^ 0xFFFF }

// CheckFCS reports whether the last two octets of p are the check sequence of the octets before them, low octet
// first.
func CheckFCS(p []byte) bool {
	n := len(p)
	return n >= 2 && FCS(p[:n-2]) == uint16(p[n-2])|uint16(p[n-1])<<8
}

// AppendFCS appends the check sequence of p to p, low octet first.
func AppendFCS(p []byte) []byte {
	f := FCS(p)
	return append(p, byte(f), byte(f>>8))
}

// IsSPDU reports whether data starts a squitter: the first transmitted bit is 0 (1 for an MPDU).
func IsSPDU(data []byte) bool { return len(data) > 0 && data[0]&1 == 0 }

// Field reads n bits (at most 32) of p starting at bit off, counting from the least significant bit of p[0]: the
// field coding of the HFDL units, where numbers go least significant bit first across octets. Bits past the end
// of p read as 0.
func Field(p []byte, off, n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		b := off + i
		if b>>3 < len(p) && p[b>>3]>>(b&7)&1 != 0 {
			v |= 1 << i
		}
	}
	return v
}

// SetField writes the n low bits of v into p at bit off, the inverse of Field. p must be long enough.
func SetField(p []byte, off, n int, v uint32) {
	for i := 0; i < n; i++ {
		b := off + i
		if v>>i&1 != 0 {
			p[b>>3] |= 1 << (b & 7)
		} else {
			p[b>>3] &^= 1 << (b & 7)
		}
	}
}

// Rate turns a data rate code (UDR, DDR: 1 to 4) into bit/s, 0 for a reserved code.
func Rate(code uint8) int {
	switch code {
	case 1:
		return 300
	case 2:
		return 600
	case 3:
		return 1200
	case 4:
		return 1800
	}
	return 0
}
