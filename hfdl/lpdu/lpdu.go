// Package lpdu reads the HFDL link units (LPDUs) an MPDU carries: unnumbered data (with or without
// acknowledgement), the log-on, log-on resume, log-on confirm, log-on denied and log-off units, and the numbered
// units of the reliable link service (named, their payload left as it is).
//
// Source (public): ICAO AMCP/5-WP/72, Appendix C, Attachment 1 figures 6 to 8 and Attachment 2 fields 2, 25, 28,
// 55, 56 and 59. Two things were measured on recordings because the text does not settle them: the pairing of the
// type codes with their names (the table of field 28 lost its alignment in the published text) and the aircraft
// address, whose most significant bit is sent first (each octet reads bit-reversed), unlike the numeric fields.
package lpdu

import (
	"fmt"
	"math/bits"

	"github.com/jmceara/fd-datalink/hfdl/frame"
)

// LPDU types (field 28). A type whose first bit (the least significant) is 0 is a numbered unit of the reliable
// link service.
const (
	UnnumberedData      = 0x0D
	UnnumberedAckedData = 0x1D
	LogonRequest        = 0x8F
	LogonRequestDLS     = 0xBF
	LogonResume         = 0x4F
	LogonConfirm        = 0x9F
	LogonResumeConfirm  = 0x5F
	LogonDenied         = 0x2F
	LogoffRequest       = 0x3F
)

// LPDU is one link unit.
type LPDU struct {
	// Type is the first octet. Numbered units carry RN (bits 2-3) and Seq, D(S) or U(S) (bits 4-8).
	Type     uint8
	Numbered bool
	RN, Seq  uint8
	// ICAO is the aircraft address of the log-on, log-on resume, confirm, denied and log-off units (HasICAO).
	ICAO    uint32
	HasICAO bool
	// AssignedID is the aircraft identifier a log-on confirm gives; K the transmit window size (1-16) and DR,
	// DRVect the downlink sequence state of the reliable link service.
	AssignedID uint8
	K          uint8
	DR, DRVect uint8
	// Reason is the code of a log-on denied or log-off unit.
	Reason uint8
	// Payload is the HFNPDU an unnumbered data or log-on unit carries (it may be empty for a log-on), or the basic
	// data units of a numbered one. It aliases the input.
	Payload []byte
}

// Parse reads one LPDU, its two check sequence octets included. A unit whose check fails returns frame.ErrFCS.
func Parse(data []byte) (*LPDU, error) {
	if len(data) < 3 {
		return nil, frame.ErrShort
	}
	if !frame.CheckFCS(data) {
		return nil, frame.ErrFCS
	}
	body := data[:len(data)-2]
	l := &LPDU{Type: body[0]}
	if l.Type&1 == 0 {
		l.Numbered, l.RN, l.Seq = true, l.Type>>1&3, l.Type>>3
		l.Payload = body[1:]
		return l, nil
	}
	need := map[uint8]int{LogonRequest: 4, LogonRequestDLS: 4, LogonResume: 4, LogonConfirm: 8, LogonResumeConfirm: 8,
		LogonDenied: 5, LogoffRequest: 5}
	if n, ok := need[l.Type]; ok {
		if len(body) < n {
			return l, frame.ErrShort
		}
		l.ICAO, l.HasICAO = ICAO(body[1:4]), true
	}
	switch l.Type {
	case UnnumberedData, UnnumberedAckedData:
		l.Payload = body[1:]
	case LogonRequest, LogonRequestDLS, LogonResume:
		l.Payload = body[4:]
	case LogonConfirm, LogonResumeConfirm:
		l.AssignedID, l.K = body[4], body[5]&0x0F
		l.DR, l.DRVect = body[6]>>3, body[7]
	case LogonDenied, LogoffRequest:
		l.Reason = body[4]
	default:
		return l, fmt.Errorf("hfdl: unknown LPDU type %02X", l.Type)
	}
	return l, nil
}

// ICAO reads a 24-bit aircraft address sent most significant bit first.
func ICAO(p []byte) uint32 {
	return uint32(bits.Reverse8(p[0]))<<16 | uint32(bits.Reverse8(p[1]))<<8 | uint32(bits.Reverse8(p[2]))
}

// AppendICAO writes an address the way ICAO reads it.
func AppendICAO(dst []byte, a uint32) []byte {
	return append(dst, bits.Reverse8(byte(a>>16)), bits.Reverse8(byte(a>>8)), bits.Reverse8(byte(a)))
}

// Append encodes l as Parse reads it, check sequence included.
func (l *LPDU) Append(dst []byte) []byte {
	start := len(dst)
	dst = append(dst, l.Type)
	if l.Numbered {
		dst[start] = l.RN&3<<1 | l.Seq<<3
		return appendFCSFrom(append(dst, l.Payload...), start)
	}
	switch l.Type {
	case UnnumberedData, UnnumberedAckedData:
		dst = append(dst, l.Payload...)
	case LogonRequest, LogonRequestDLS, LogonResume:
		dst = append(AppendICAO(dst, l.ICAO), l.Payload...)
	case LogonConfirm, LogonResumeConfirm:
		dst = append(AppendICAO(dst, l.ICAO), l.AssignedID, l.K&0x0F, l.DR<<3, l.DRVect)
	case LogonDenied, LogoffRequest:
		dst = append(AppendICAO(dst, l.ICAO), l.Reason)
	}
	return appendFCSFrom(dst, start)
}

// appendFCSFrom appends the check sequence of dst[start:].
func appendFCSFrom(dst []byte, start int) []byte {
	f := frame.FCS(dst[start:])
	return append(dst, byte(f), byte(f>>8))
}

// Name names an LPDU type.
func Name(t uint8) string {
	if t&1 == 0 {
		return "Numbered data"
	}
	switch t {
	case UnnumberedData:
		return "Unnumbered data"
	case UnnumberedAckedData:
		return "Unnumbered ack'ed data"
	case LogonRequest:
		return "Logon request"
	case LogonRequestDLS:
		return "Logon request (DLS)"
	case LogonResume:
		return "Logon resume"
	case LogonConfirm:
		return "Logon confirm"
	case LogonResumeConfirm:
		return "Logon resume confirm"
	case LogonDenied:
		return "Logon denied"
	case LogoffRequest:
		return "Logoff request"
	}
	return fmt.Sprintf("Unknown (%02X)", t)
}

// ReasonName names the reason code of a log-on denied or log-off unit (field 25).
func ReasonName(t, code uint8) string {
	var names []string
	switch t {
	case LogonDenied:
		names = []string{"", "Aircraft ID not available", "Ground station does not support RLS"}
	case LogoffRequest:
		names = []string{"", "Not within slot boundaries", "Downlink sent in uplink slot", "RLS protocol error",
			"Invalid aircraft ID", "Ground station does not support RLS", "Other"}
	}
	if int(code) < len(names) && names[code] != "" {
		return names[code]
	}
	return "Reserved"
}
