package frame

import "fmt"

// Aircraft identifiers with a meaning of their own (Attachment 2, field 3). 1 to FD are assigned at log-on.
const (
	AircraftBroadcast = 0x00
	AircraftLogon     = 0xFF
)

// MPDU is a media access unit: the header of one transmission and the LPDUs it carries.
type MPDU struct {
	// Uplink is set for a ground station transmission (T = 0).
	Uplink bool
	// GS is the ground station that sends (uplink) or is addressed (downlink); UTCSync is the bit beside it.
	GS      uint8
	UTCSync bool
	// Parity is false when the first octet (or, uplink, an aircraft octet) does not have the odd parity the text
	// asks for. The header check sequence covers it; this is information only.
	Parity bool
	// Downlink header: the sending aircraft, its reservation request (SlotSel, H, N1, N2, or NF when SlotSel is
	// set), the uplink data rate it asks for (UDR, a Rate code) and its uplink acknowledgements (UR, URVect).
	Aircraft   uint8
	SlotSel, H bool
	N1, N2, NF uint8
	UDR, UR    uint8
	URVect     uint8
	// Destinations lists, for an uplink, each addressed aircraft with the downlink data rate it may use (DDR, a
	// Rate code) and how many LPDUs are for it.
	Destinations []Destination
	// HeaderLen is the length of the header without its check sequence.
	HeaderLen int
	// LPDUs are the link units in transmission order, each with its own check result.
	LPDUs []LPDU
}

// Destination is one aircraft address field of an uplink MPDU.
type Destination struct {
	Aircraft uint8
	DDR      uint8
	LPDUs    int
}

// LPDU is one link unit as the MPDU delimits it: its octets including its check sequence.
type LPDU struct {
	// Aircraft is the aircraft the unit is for (uplink) or from (downlink).
	Aircraft uint8
	// Data is the unit, check sequence included (it aliases the burst data); OK says whether the check sequence
	// matches. Truncated is set when the burst ended before the size the header gave.
	Data      []byte
	OK        bool
	Truncated bool
}

// ParseMPDU reads an MPDU from the start of a data segment. The header check sequence must match: without it the
// LPDU sizes cannot be trusted, and ErrFCS is returned with what was read so far. LPDUs whose own check fails are
// still listed, with OK false.
func ParseMPDU(data []byte) (*MPDU, error) {
	if len(data) < 1 || IsSPDU(data) {
		return nil, fmt.Errorf("hfdl: not an MPDU")
	}
	m := &MPDU{Uplink: data[0]&2 == 0, Parity: oddParity(data[0])}
	if len(data) < 2 {
		return m, ErrShort
	}
	m.GS, m.UTCSync = data[1]&0x7F, data[1]&0x80 != 0
	var sizes []int
	var owners []uint8
	pos := 2
	if m.Uplink {
		nac := int(data[0]>>4&7) + 1
		for i := 0; i < nac; i++ {
			if pos+2 > len(data) {
				return m, ErrShort
			}
			d := Destination{Aircraft: data[pos], DDR: data[pos+1] >> 1 & 7, LPDUs: int(data[pos+1] >> 4)}
			if !oddParity(data[pos+1]) {
				m.Parity = false
			}
			pos += 2
			if pos+d.LPDUs > len(data) {
				return m, ErrShort
			}
			for k := 0; k < d.LPDUs; k++ {
				sizes = append(sizes, int(data[pos+k])+1)
				owners = append(owners, d.Aircraft)
			}
			pos += d.LPDUs
			m.Destinations = append(m.Destinations, d)
		}
	} else {
		if len(data) < 6 {
			return m, ErrShort
		}
		nlp := int(data[0] >> 2 & 0x0F)
		m.Aircraft = data[2]
		m.SlotSel = data[3]&0x80 != 0
		if m.SlotSel {
			m.NF = data[3] & 0x7F
		} else {
			m.H, m.N2, m.N1 = data[3]&0x40 != 0, data[3]>>3&7, data[3]&7
		}
		m.UDR, m.UR, m.URVect = data[4]&7, data[4]>>3, data[5]
		pos = 6
		if pos+nlp > len(data) {
			return m, ErrShort
		}
		for k := 0; k < nlp; k++ {
			sizes = append(sizes, int(data[pos+k])+1)
			owners = append(owners, m.Aircraft)
		}
		pos += nlp
	}
	m.HeaderLen = pos
	if pos+2 > len(data) {
		return m, ErrShort
	}
	if !CheckFCS(data[:pos+2]) {
		return m, ErrFCS
	}
	pos += 2
	for i, n := range sizes {
		l := LPDU{Aircraft: owners[i]}
		end := pos + n
		if end > len(data) {
			end, l.Truncated = len(data), true
		}
		l.Data = data[pos:end]
		l.OK = !l.Truncated && n >= 3 && CheckFCS(l.Data)
		m.LPDUs = append(m.LPDUs, l)
		pos = end
	}
	return m, nil
}

func oddParity(b byte) bool {
	b ^= b >> 4
	b ^= b >> 2
	b ^= b >> 1
	return b&1 == 1
}

// AppendMPDU encodes an MPDU header and its LPDUs (each already carrying its check sequence) the way ParseMPDU
// reads them, with the parity bits and the header check sequence filled in. For an uplink, m.Destinations gives
// how many of lpdus go to each aircraft, in order. It is the encoder of the tests and signal generators.
func AppendMPDU(dst []byte, m *MPDU, lpdus [][]byte) ([]byte, error) {
	if m.Uplink {
		if len(m.Destinations) < 1 || len(m.Destinations) > 8 {
			return dst, fmt.Errorf("hfdl: %d destinations", len(m.Destinations))
		}
		dst = append(dst, parityHigh(1|byte(len(m.Destinations)-1)<<4), m.GS&0x7F|b2b(m.UTCSync)<<7)
		k := 0
		for _, d := range m.Destinations {
			if d.LPDUs > 15 || k+d.LPDUs > len(lpdus) {
				return dst, fmt.Errorf("hfdl: destination LPDU count")
			}
			dst = append(dst, d.Aircraft, parityLow(d.DDR&7<<1|byte(d.LPDUs)<<4))
			for _, l := range lpdus[k : k+d.LPDUs] {
				dst = append(dst, byte(len(l)-1))
			}
			k += d.LPDUs
		}
		if k != len(lpdus) {
			return dst, fmt.Errorf("hfdl: %d LPDUs, destinations name %d", len(lpdus), k)
		}
	} else {
		if len(lpdus) > 15 {
			return dst, fmt.Errorf("hfdl: %d LPDUs", len(lpdus))
		}
		res := m.N1&7 | m.N2&7<<3 | b2b(m.H)<<6
		if m.SlotSel {
			res = 0x80 | m.NF&0x7F
		}
		dst = append(dst, parityHigh(3|byte(len(lpdus))<<2), m.GS&0x7F|b2b(m.UTCSync)<<7, m.Aircraft, res,
			m.UDR&7|m.UR<<3, m.URVect)
		for _, l := range lpdus {
			dst = append(dst, byte(len(l)-1))
		}
	}
	for _, l := range lpdus {
		if len(l) < 3 || len(l) > 256 {
			return dst, fmt.Errorf("hfdl: LPDU of %d octets", len(l))
		}
	}
	dst = AppendFCS(dst)
	for _, l := range lpdus {
		dst = append(dst, l...)
	}
	return dst, nil
}

// parityHigh sets bit 8 of b (the first octet of an MPDU) so that the octet has odd parity.
func parityHigh(b byte) byte {
	if !oddParity(b) {
		b ^= 0x80
	}
	return b
}

// parityLow does the same with bit 1, where an uplink aircraft address field keeps its parity bit.
func parityLow(b byte) byte {
	if !oddParity(b) {
		b ^= 1
	}
	return b
}

func b2b(b bool) byte {
	if b {
		return 1
	}
	return 0
}
