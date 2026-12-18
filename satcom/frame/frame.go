// Package frame cuts the decoded bits of a satcom packet channel into
// signalling units (SU): the unique-word search, the 12-byte unit with its
// CRC-16, and the message-type table of the P channel.
package frame

import "github.com/jmceara/fd-datalink/satcom/fec"

// UniqueWord is the 32-bit burst/frame marker, first transmitted bit first.
const UniqueWord uint32 = 3780831379

// UWBits returns the unique word as one bit per byte.
func UWBits() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(UniqueWord>>uint(31-i)) & 1
	}
	return b
}

// FindUW returns the index of the first bit after the unique word in bits, allowing
// up to tolerance wrong bits, and whether the stream is inverted (180 degree ambiguity).
func FindUW(bits []byte, tolerance int) (next int, inverted bool, ok bool) {
	uw := UWBits()
	for i := 0; i+len(uw) <= len(bits); i++ {
		diff := 0
		for j, u := range uw {
			if bits[i+j]&1 != u {
				diff++
			}
		}
		if diff <= tolerance {
			return i + len(uw), false, true
		}
		if len(uw)-diff <= tolerance {
			return i + len(uw), true, true
		}
	}
	return 0, false, false
}

// SULen is the size of a signalling unit in bytes: 10 of content and the CRC-16.
const SULen = 12

// SU is one signalling unit.
type SU struct {
	Type    byte
	Payload [SULen - 3]byte // bytes 1..9
	CRCOK   bool
}

// PackBytes packs bits (first bit = least significant bit of each byte, the order the
// channel uses) into bytes. A partial last byte is dropped.
func PackBytes(bits []byte) []byte {
	out := make([]byte, len(bits)/8)
	for i := range out {
		var v byte
		for k := 7; k >= 0; k-- {
			v = v<<1 | bits[i*8+k]&1
		}
		out[i] = v
	}
	return out
}

// UnpackBytes is the inverse of PackBytes.
func UnpackBytes(b []byte) []byte {
	out := make([]byte, 0, len(b)*8)
	for _, v := range b {
		for k := 0; k < 8; k++ {
			out = append(out, v>>uint(k)&1)
		}
	}
	return out
}

// ParseSUs cuts an information field (bytes) into signalling units and checks each CRC.
// An all-zero unit counts as valid fill, as the channel sends them.
func ParseSUs(info []byte) []SU {
	out := make([]SU, 0, len(info)/SULen)
	for k := 0; k+SULen <= len(info); k++ {
		if k%SULen != 0 {
			continue
		}
		u := info[k : k+SULen]
		var su SU
		su.Type = u[0]
		copy(su.Payload[:], u[1:SULen-2])
		rx := uint16(u[SULen-1])<<8 | uint16(u[SULen-2])
		su.CRCOK = rx == fec.CRC16(UnpackBytes(u[:SULen-2]))
		if !su.CRCOK && rx == 0 && allZero(u[:SULen-2]) {
			su.CRCOK = true
		}
		out = append(out, su)
	}
	return out
}

// BuildSU makes a signalling unit of the given type with a payload of up to 9 bytes.
func BuildSU(typ byte, payload []byte) []byte {
	u := make([]byte, SULen)
	u[0] = typ
	copy(u[1:SULen-2], payload)
	c := fec.CRC16(UnpackBytes(u[:SULen-2]))
	u[SULen-2], u[SULen-1] = byte(c), byte(c>>8)
	return u
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

var typeNames = map[byte]string{
	0x01: "fill-in",
	0x05: "AES system table (GES Psmc/Rsmc channels)",
	0x07: "AES system table (GES beam support)",
	0x0A: "AES system table index",
	0x0C: "AES system table (satellite identification)",
	0x10: "log-on request",
	0x11: "log-on confirm",
	0x12: "log-off request",
	0x13: "log-on reject",
	0x14: "log-on interrogation",
	0x15: "log-on/log-off acknowledge",
	0x16: "log-on prompt",
	0x17: "data channel reassignment",
	0x21: "call announcement",
	0x28: "data EIRP table broadcast",
	0x30: "call progress",
	0x31: "C channel assignment (distress)",
	0x32: "C channel assignment (flight safety)",
	0x33: "C channel assignment (other safety)",
	0x34: "C channel assignment (non-safety)",
	0x40: "P/R channel control",
	0x41: "T channel control",
	0x51: "T channel assignment",
	0x61: "request for acknowledgement",
	0x62: "acknowledge (RACK/TACK)",
	0x71: "user data (ISU, RLS)",
	0x74: "user data (3-octet LSDU)",
	0x76: "user data (4-octet LSDU)",
}

// TypeName names a P-channel message type, or "" when it is not in the table.
func TypeName(t byte) string { return typeNames[t] }
