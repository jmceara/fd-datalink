// Package avlc reads the Aviation VHF Link Control frames carried by a VDL
// mode 2 burst: HDLC framing (ISO/IEC 13239) with bit stuffing and a 16-bit
// frame check sequence, two four-octet addresses and one control octet.
package avlc

import "fmt"

// AddressType is the three-bit type of an AVLC address.
type AddressType uint8

// Address types.
const (
	TypeAircraft        AddressType = 1
	TypeGroundICAO      AddressType = 4 // ground station, ICAO-administered address space
	TypeGroundDelegated AddressType = 5 // ground station, ICAO-delegated address space (a service provider's)
	TypeAllStations     AddressType = 7
)

// Address is one AVLC address.
type Address struct {
	Type AddressType
	// Addr is the 24-bit address (the ICAO address for an aircraft).
	Addr uint32
	// Status is the air/ground bit in a destination address and the
	// command/response bit in a source address.
	Status bool
}

// Ground reports whether the address is a ground station's.
func (a Address) Ground() bool { return a.Type == TypeGroundICAO || a.Type == TypeGroundDelegated }

// Frame is one AVLC frame with a good check sequence.
type Frame struct {
	Dst, Src Address
	Control  byte
	// Info is the information field, possibly empty.
	Info []byte
	// Raw is the whole frame between the flags, frame check sequence included.
	Raw []byte
}

// Kind names the HDLC frame type of the control field: "I", "RR", "RNR",
// "REJ", "SREJ", "UI", "DM", "DISC", "UA", "FRMR", "XID", "TEST" or "U".
func (f *Frame) Kind() string {
	c := f.Control
	switch {
	case c&1 == 0:
		return "I"
	case c&3 == 1:
		return [4]string{"RR", "RNR", "REJ", "SREJ"}[c>>2&3]
	}
	switch c &^ 0x10 { // without the poll/final bit
	case 0x03:
		return "UI"
	case 0x0F:
		return "DM"
	case 0x43:
		return "DISC"
	case 0x63:
		return "UA"
	case 0x87:
		return "FRMR"
	case 0xAF:
		return "XID"
	case 0xE3:
		return "TEST"
	}
	return "U"
}

// Response reports a response frame (the command/response bit of the source address is 1).
func (f *Frame) Response() bool { return f.Src.Status }

// OnGround reports the air/ground bit of the destination address: the sender is on the ground.
func (f *Frame) OnGround() bool { return f.Dst.Status }

// PollFinal is the poll/final bit of the control field.
func (f *Frame) PollFinal() bool { return f.Control&0x10 != 0 }

// SendSeq is N(S) of an information frame.
func (f *Frame) SendSeq() int { return int(f.Control>>1) & 7 }

// RecvSeq is N(R) of an information or supervisory frame.
func (f *Frame) RecvSeq() int { return int(f.Control>>5) & 7 }

// maxFrame bounds a frame under assembly.
const maxFrame = 8192

// Frames returns the frames found in the first bits bits of data, the first
// bit received in the most significant bit of data[0]. bad counts the frames
// delimited by flags whose check sequence or shape is wrong.
func Frames(data []byte, bits int) (frames []Frame, bad int) {
	bits = min(bits, 8*len(data))
	var (
		octets []byte
		cur    byte
		n      int // bits in cur
		ones   int
		open   bool
	)
	for i := 0; i < bits; i++ {
		b := data[i/8] >> (7 - i%8) & 1
		if b == 1 {
			ones++
			if ones > 6 { // abort
				open = false
				continue
			}
		} else {
			run := ones
			ones = 0
			if run == 5 { // stuffed bit
				continue
			}
			if run == 6 { // flag: the zero and six ones before it were collected
				if open && len(octets) > 0 {
					if f, ok := parse(octets); ok && n == 7 {
						frames = append(frames, f)
					} else {
						bad++
					}
				}
				open, octets, cur, n = true, octets[:0], 0, 0
				continue
			}
		}
		cur |= b << n // octets are sent least significant bit first
		if n++; n == 8 {
			if len(octets) >= maxFrame {
				open = false
			}
			if open {
				octets = append(octets, cur)
			}
			cur, n = 0, 0
		}
	}
	return frames, bad
}

// fcsGood checks the HDLC frame check sequence over the frame including it.
func fcsGood(p []byte) bool {
	crc := uint16(0xFFFF)
	for _, b := range p {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	return crc == 0xF0B8
}

// AddressOf reads a four-octet DLS address field (ETSI EN 301 841-2 table 5.1a); XID parameters carry addresses in
// the same layout.
func AddressOf(p []byte) Address { return address(p) }

// String is the address type's letter and the 24 bits in hexadecimal: "A" aircraft, "G" ground station, "*" all
// stations, "?" reserved.
func (a Address) String() string {
	k := "?"
	switch a.Type {
	case TypeAircraft:
		k = "A"
	case TypeGroundICAO, TypeGroundDelegated:
		k = "G"
	case TypeAllStations:
		k = "*"
	}
	return fmt.Sprintf("%s%06X", k, a.Addr)
}

func address(p []byte) Address {
	var raw, v uint32
	for i := 0; i < 4; i++ {
		raw |= uint32(p[i]>>1) << (7 * i)
	}
	for i := 0; i < 28; i++ {
		v |= (raw >> i & 1) << (27 - i)
	}
	return Address{Status: v>>27 != 0, Type: AddressType(v >> 24 & 7), Addr: v & 0xFFFFFF}
}

func parse(p []byte) (Frame, bool) {
	if len(p) < 11 || !fcsGood(p) {
		return Frame{}, false
	}
	raw := append([]byte(nil), p...)
	return Frame{Dst: address(raw), Src: address(raw[4:]), Control: raw[8], Info: raw[9 : len(raw)-2], Raw: raw}, true
}
