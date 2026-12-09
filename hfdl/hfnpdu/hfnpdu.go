// Package hfnpdu reads the HFDL network units (HFNPDUs) of the direct link service: the system table and its
// request, performance data, frequency data, the delayed echo and enveloped data (ACARS). A unit whose first octet
// is not FF belongs to the ISO 8208 subnetwork access and is kept as it is.
//
// Source (public): ICAO AMCP/5-WP/72, Appendix C, Attachment 1 figures 5, 9, 10 and 11 and Attachment 2 fields
// 8, 9, 13 to 17, 19 to 21, 23, 24, 30, 36, 37, 39, 40, 42, 43, 45, 52, 53 and 61 to 69. Checked on recordings:
// the layout of performance and frequency data, positions as signed fractions of 180° with 7FFFF as the full
// scale, and the frequency indexes counted from 0 (the highest frequency of the station).
package hfnpdu

import (
	"fmt"
	"strings"

	"github.com/jmceara/fd-datalink/hfdl/frame"
)

// HFNPDU types (field 24, the octet after FF).
const (
	SystemTable        = 0xD0
	PerformanceData    = 0xD1
	SystemTableRequest = 0xD2
	FrequencyData      = 0xD5
	DelayedEcho        = 0xDE
	EnvelopedData      = 0xFF
)

// HFNPDU is one network unit.
type HFNPDU struct {
	// Type is the second octet; ISO8208 is set (and Type 0) when the first octet is not FF.
	Type    uint8
	ISO8208 bool
	// One of these is set by type.
	Performance *Performance
	Frequency   *Frequency
	Systable    *SystablePart
	Request     *SystableRequest
	// Data is the rest of the unit for enveloped data (an ACARS block starting with SOH), a delayed echo and an
	// ISO 8208 unit (the whole unit). It aliases the input.
	Data []byte
}

// Position is an aircraft report: flight, position and the UTC time of the report in seconds of the day.
type Position struct {
	FlightID string
	Lat, Lon float64
	Seconds  int
}

// Performance is a performance data unit (figure 9). Counts by rate are indexed 0 = 300, 1 = 600, 2 = 1200,
// 3 = 1800 bit/s.
type Performance struct {
	Position
	Version       uint8
	FlightLeg     uint8
	GS            uint8
	FreqID        uint8
	SearchPrev    uint16
	SearchCur     uint16
	DisabledPrev  uint16 // seconds
	DisabledCur   uint16
	RxOK, RxErr   [4]uint8
	SPDUOK        uint16
	SPDUMissed    uint8
	Tx, Delivered [4]uint8
	ChangeCode    uint8
}

// Frequency is a frequency data unit (figures 10 and 11): what the aircraft hears of each station.
type Frequency struct {
	Position
	Stations []Propagation
}

// Propagation is one station of a frequency data unit: the frequencies whose squitters are heard (Heard) and the
// ones the aircraft tuned to (Tuned), as bit masks of the station's frequency indexes.
type Propagation struct {
	GS           uint8
	Reserved     bool // bit 8 of the station octet, 0 in the text
	Heard, Tuned uint32
}

// SystablePart is one of the units that carry the system table: Seq of Total, the table version and the station
// data that follows (joined across the parts by the systable package).
type SystablePart struct {
	Total, Seq int
	Version    uint16
	Data       []byte
}

// SystableRequest asks for the system table: Mask has bit i set for part i.
type SystableRequest struct {
	Mask uint16
}

// Lengths of the fixed units, type octets included.
const (
	perfLen     = 47
	posLen      = 15
	propLen     = 6
	stHeaderLen = 5
)

// Parse reads one HFNPDU (the payload of an LPDU, without the LPDU's check sequence).
func Parse(p []byte) (*HFNPDU, error) {
	if len(p) < 2 {
		return nil, frame.ErrShort
	}
	if p[0] != 0xFF {
		return &HFNPDU{ISO8208: true, Data: p}, nil
	}
	h := &HFNPDU{Type: p[1]}
	switch h.Type {
	case EnvelopedData, DelayedEcho:
		h.Data = p[2:]
	case PerformanceData:
		if len(p) < perfLen {
			return h, frame.ErrShort
		}
		q := &Performance{Position: position(p), Version: p[15], FlightLeg: p[16], GS: p[17] & 0x7F, FreqID: p[18],
			SearchPrev: le16(p[19:]), SearchCur: le16(p[21:]), DisabledPrev: le16(p[23:]), DisabledCur: le16(p[25:]),
			SPDUOK: le16(p[35:]), SPDUMissed: p[37], ChangeCode: p[46] & 0x0F}
		for i := 0; i < 4; i++ { // sent 1800, 1200, 600, 300
			q.RxOK[3-i], q.RxErr[3-i], q.Tx[3-i], q.Delivered[3-i] = p[27+i], p[31+i], p[38+i], p[42+i]
		}
		h.Performance = q
	case FrequencyData:
		if len(p) < posLen {
			return h, frame.ErrShort
		}
		f := &Frequency{Position: position(p)}
		for o := posLen; o+propLen <= len(p); o += propLen {
			e := p[o : o+propLen]
			f.Stations = append(f.Stations, Propagation{GS: e[0] & 0x7F, Reserved: e[0]&0x80 != 0,
				Heard: frame.Field(e, 8, 20), Tuned: frame.Field(e, 28, 20)})
		}
		h.Frequency = f
	case SystemTable:
		if len(p) < stHeaderLen {
			return h, frame.ErrShort
		}
		h.Systable = &SystablePart{Total: int(p[2]>>4) + 1, Seq: int(p[2] & 0x0F), Version: uint16(frame.Field(p, 3*8+4, 12)),
			Data: p[stHeaderLen:]}
	case SystemTableRequest:
		if len(p) < 4 {
			return h, frame.ErrShort
		}
		h.Request = &SystableRequest{Mask: le16(p[2:])}
	default:
		h.Data = p[2:]
		return h, fmt.Errorf("hfdl: unknown HFNPDU type %02X", h.Type)
	}
	return h, nil
}

func le16(p []byte) uint16 { return uint16(p[0]) | uint16(p[1])<<8 }

// position reads the flight, position and time that performance and frequency data start with (octets 3-15).
func position(p []byte) Position {
	var b strings.Builder
	for _, c := range p[2:8] {
		c &= 0x7F
		if c >= ' ' && c < 0x7F {
			b.WriteByte(c)
		}
	}
	return Position{FlightID: strings.TrimSpace(b.String()), Lat: Coord(frame.Field(p, 8*8, 20)),
		Lon: Coord(frame.Field(p, 8*8+20, 20)), Seconds: 2 * int(le16(p[13:]))}
}

// Coord turns a 20-bit two's complement fraction of 180° (field 20) into degrees.
func Coord(v uint32) float64 {
	s := int32(v<<12) >> 12
	return float64(s) * 180 / 0x7FFFF
}

// CoordBits is the inverse of Coord, rounded.
func CoordBits(deg float64) uint32 {
	v := deg * 0x7FFFF / 180
	if v < 0 {
		v -= 0.5
	} else {
		v += 0.5
	}
	return uint32(int32(v)) & 0xFFFFF
}

// FreqKHz reads a frequency field of the system table (field 69): six BCD digits from 100 Hz up to 10 MHz, sent
// least significant digit first. ok is false when a digit is not decimal.
func FreqKHz(p []byte) (khz float64, ok bool) {
	v := frame.Field(p, 0, 24)
	scale := 0.1
	for i := 0; i < 6; i++ {
		d := v >> (4 * i) & 0xF
		if d > 9 {
			return 0, false
		}
		khz += float64(d) * scale
		scale *= 10
	}
	return khz, true
}

// AppendFreq writes a frequency field.
func AppendFreq(dst []byte, khz float64) []byte {
	n := uint32(khz*10 + 0.5)
	var v uint32
	for i := 0; i < 6; i++ {
		v |= n % 10 << (4 * i)
		n /= 10
	}
	return append(dst, byte(v), byte(v>>8), byte(v>>16))
}

// ChangeCodeName names the reason of the last frequency change in performance data (field 67).
func ChangeCodeName(c uint8) string {
	names := []string{"First search of the flight leg", "Too many NACKs", "SPDUs no longer received", "HF data disabled",
		"Ground station frequency change", "Ground station or channel down", "Poor uplink channel quality", "No change"}
	if int(c) < len(names) {
		return names[c]
	}
	return "Reserved"
}

// RateName names the index of the counts by rate.
func RateName(i int) string { return [4]string{"300", "600", "1200", "1800"}[i&3] }
