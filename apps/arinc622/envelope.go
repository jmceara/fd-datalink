package arinc622

import (
	"encoding/hex"
	"strings"
)

// IMI values (imbedded message identifiers) this package knows.
const (
	IMIAT1 = "AT1" // CPDLC message
	IMICR1 = "CR1" // CPDLC connect request
	IMICC1 = "CC1" // CPDLC connect confirm
	IMIDR1 = "DR1" // CPDLC disconnect request
	IMIADS = "ADS" // ADS-C message
	IMIDIS = "DIS" // ADS-C disconnect request
	IMIAFN = "AFN" // ATS facility notification (text)
)

var imiDescription = map[string]string{
	IMIAT1: "FANS-1/A CPDLC message",
	IMICR1: "FANS-1/A CPDLC connect request",
	IMICC1: "FANS-1/A CPDLC connect confirm",
	IMIDR1: "FANS-1/A CPDLC disconnect request",
	IMIADS: "ADS-C message",
	IMIDIS: "ADS-C disconnect request",
	IMIAFN: "ATS facility notification",
}

// Envelope is the ARINC 622 wrapper of a message.
type Envelope struct {
	// GroundAddr is the ground station address ("BSBCFYA", or four letters
	// for AFN), IMI the message identifier and Registration the aircraft
	// registration without padding dots.
	GroundAddr   string
	IMI          string
	Registration string
	// Binary is true for the IMIs whose payload is hexadecimal binary data.
	Binary bool
	// Payload is the binary payload without the CRC; CRCOK tells whether the
	// CRC at its end matched. For a text IMI (AFN) Text holds the text after
	// the IMI and CRC is the four hexadecimal digits at its end, when present.
	Payload []byte
	CRCOK   bool
	Text    string
}

// Description returns the description of the message type in English.
func (e Envelope) Description() string {
	if d, ok := imiDescription[e.IMI]; ok {
		return d
	}
	return "ARINC 622 message"
}

// crc16 is the CRC of ARINC 622 (poly 0x1021, init 0xFFFF, final xor 0xFFFF,
// no reflection), computed over the IMI, the 7-character registration field
// and the payload.
func crc16(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return ^crc
}

// imiList is searched in this order.
var imiList = []string{IMIAT1, IMICR1, IMICC1, IMIDR1, IMIADS, IMIDIS, IMIAFN}

// ParseEnvelope reads the ARINC 622 wrapper from the text of a message (H1
// messages must be given without their sublabel header). The second result is
// false when the text is not an ARINC 622 message: no known IMI preceded by a
// 7- or 4-character upper-case ground address.
func ParseEnvelope(text string) (Envelope, bool) {
	t := strings.TrimPrefix(text, "/")
	var imi string
	at := -1
	for _, c := range imiList {
		if i := strings.Index(t, "."+c); i >= 0 && (at < 0 || i < at) {
			imi, at = c, i
		}
	}
	if at != 7 && at != 4 {
		return Envelope{}, false
	}
	gs := t[:at]
	if !upperAlnum(gs) {
		return Envelope{}, false
	}
	e := Envelope{GroundAddr: gs, IMI: imi}
	rest := t[at+1:] // starts with the IMI
	if imi == IMIAFN {
		e.Text = rest[len(imi):]
		if len(e.Text) >= 4 {
			tail := e.Text[len(e.Text)-4:]
			if b, err := hex.DecodeString(tail); err == nil {
				body := e.Text[:len(e.Text)-4]
				sum := crc16([]byte(imi + body))
				e.CRCOK = uint16(b[0])<<8|uint16(b[1]) == sum
				if e.CRCOK {
					e.Text = body
				}
			}
		}
		return e, true
	}
	e.Binary = true
	// IMI (3) + registration field (7) + at least a CRC (4 hex digits).
	if len(rest) < 3+7+4 {
		return Envelope{}, false
	}
	e.Registration = strings.TrimLeft(rest[3:10], ".")
	data, err := hex.DecodeString(rest[10:])
	if err != nil || len(data) < 2 {
		return Envelope{}, false
	}
	body := data[:len(data)-2]
	want := uint16(data[len(data)-2])<<8 | uint16(data[len(data)-1])
	e.CRCOK = crc16(append([]byte(rest[:10]), body...)) == want
	e.Payload = body
	return e, true
}

func upperAlnum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
