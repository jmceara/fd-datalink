package vdl2

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/vdl2/atn"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// The ATN subnetwork above AVLC: ISO 8208 packets (ITU-T X.25 is its public equivalent), the network layer they carry
// (ISO 8473 CLNP, ITU-T X.233; ISO 9542 ES-IS; ISO 10747 IDRP) and the transport layer above CLNP (ISO 8073 class 4,
// ITU-T X.224). The session and presentation layers of the ATN upper layers are recognised by their short forms
// (ETSI EN 303 214 tables 5 and 6); the application messages above them (CM, CPDLC, ADS-C of the ATN) are kept as bytes.

// Limits of the reassembly state: a frame that never gets its last part is dropped after reassemblyTTL, and no more
// than reassemblyMax partial units (or reassemblyBytes bytes in one) are kept.
const (
	reassemblyTTL   = 2 * time.Minute
	reassemblyMax   = 256
	reassemblyBytes = 64 << 10
)

// Packet is what one AVLC information frame of the ATN subnetwork carried, layer by layer. A layer is nil when the
// frame did not reach it (a part of a unit split over several frames, a packet without user data).
type Packet struct {
	X25  X25
	CLNP *CLNP
	// LREF is a CLNP data unit with a compressed header (mobile SNDCF local reference).
	LREF *CompressedCLNP
	ESIS *ESIS
	IDRP *IDRP
	// TPDUs are the transport units the network data carried (several may be concatenated).
	TPDUs []TPDU
	// Note says why a layer was not read further.
	Note string
}

// X25 is an ISO 8208 packet header.
type X25 struct {
	Modulo  int // 8 or 128
	Q, D    bool
	LCN     uint16 // logical channel (group and number)
	Type    string
	PS, PR  int  // send and receive sequence numbers (data and flow control packets)
	More    bool // M bit of a data packet
	Called  string
	Calling string
	// Facilities is the facility field of a call setup packet.
	Facilities []byte
	// CallData is the call user data of a call setup packet.
	CallData []byte
	// Cause and Diag are the cause and diagnostic of a clearing, reset or restart.
	Cause, Diag     byte
	HasCause, Diag2 bool
	// Data is the user data of the packet (before any reassembly).
	Data []byte
	// Reassembled is the whole unit when this packet completed one split by the M bit.
	Reassembled []byte
}

// packetTypes names the packet type identifiers that do not depend on the modulo (ISO 8208 table 6).
var packetTypes = map[byte]string{
	0x0B: "Call Request", 0x0F: "Call Accepted", 0x13: "Clear Request", 0x17: "Clear Confirmation",
	0x23: "Interrupt", 0x27: "Interrupt Confirmation", 0x1B: "Reset Request", 0x1F: "Reset Confirmation",
	0xFB: "Restart Request", 0xFF: "Restart Confirmation", 0xF1: "Diagnostic", 0xF3: "Registration Request",
	0xF7: "Registration Confirmation",
}

// parseX25 reads a packet header.
func parseX25(p []byte) (X25, error) {
	var x X25
	if len(p) < 3 {
		return x, fmt.Errorf("X.25: %d octets, too short", len(p))
	}
	gfi := p[0] >> 4
	switch gfi & 3 {
	case 1:
		x.Modulo = 8
	case 2:
		x.Modulo = 128
	default:
		return x, fmt.Errorf("X.25: general format identifier %X", gfi)
	}
	x.Q, x.D = gfi&8 != 0, gfi&4 != 0
	x.LCN = uint16(p[0]&0x0F)<<8 | uint16(p[1])
	t := p[2]
	rest := p[3:]
	switch {
	case t&1 == 0:
		x.Type = "Data"
		if x.Modulo == 8 {
			x.PR, x.More, x.PS = int(t>>5), t&0x10 != 0, int(t>>1)&7
		} else {
			if len(rest) < 1 {
				return x, fmt.Errorf("X.25: data packet too short")
			}
			x.PS, x.PR, x.More = int(t>>1), int(rest[0]>>1), rest[0]&1 != 0
			rest = rest[1:]
		}
		x.Data = rest
		return x, nil
	case t&0x1F == 0x01 || t&0x1F == 0x05 || t&0x1F == 0x09:
		x.Type = map[byte]string{0x01: "Receive Ready", 0x05: "Receive Not Ready", 0x09: "Reject"}[t&0x1F]
		if x.Modulo == 8 {
			x.PR = int(t >> 5)
		} else if len(rest) > 0 {
			x.PR = int(rest[0] >> 1)
		}
		return x, nil
	}
	name, ok := packetTypes[t]
	if !ok {
		return x, fmt.Errorf("X.25: packet type %02X", t)
	}
	x.Type = name
	switch t {
	case 0x0B, 0x0F:
		if len(rest) == 0 {
			return x, nil // a call accepted packet may stop after its type
		}
		if gfi&8 != 0 {
			// The A bit selects the TOA/NPI address format, not read here.
			x.CallData = rest
			return x, nil
		}
		called, calling := int(rest[0]&0x0F), int(rest[0]>>4)
		n := (called + calling + 1) / 2
		if len(rest) < 1+n {
			return x, fmt.Errorf("X.25: address block too short")
		}
		digits := hex.EncodeToString(rest[1 : 1+n])
		x.Called, x.Calling = digits[:called], digits[called:called+calling]
		rest = rest[1+n:]
		if len(rest) > 0 {
			fl := int(rest[0])
			if len(rest) < 1+fl {
				return x, fmt.Errorf("X.25: facilities too short")
			}
			x.Facilities = rest[1 : 1+fl]
			x.CallData = rest[1+fl:]
		}
	case 0x13, 0x1B, 0xFB, 0xF1:
		if len(rest) > 0 {
			x.Cause, x.HasCause = rest[0], true
		}
		if len(rest) > 1 {
			x.Diag, x.Diag2 = rest[1], true
		}
	}
	return x, nil
}

// Compression names the compressions of the ATN mobile SNDCF that a call request offers (fourth octet of its SNDCF
// parameters, after the identifier C1 and their length) or that a call accept chooses (first octet of its user
// data): "LREF, DEFLATE"; "" when the packet does not say.
func (x *X25) Compression() string {
	var c byte
	switch {
	case x.Type == "Call Request" && len(x.CallData) >= 6 && x.CallData[0] == 0xC1:
		c = x.CallData[5]
	case x.Type == "Call Accepted" && len(x.CallData) >= 1:
		c = x.CallData[0]
	default:
		return ""
	}
	var out []string
	for _, n := range []struct {
		bit  byte
		name string
	}{{0x40, "ACA"}, {0x20, "DEFLATE"}, {0x10, "M/I"}, {0x02, "LREF"}, {0x01, "LREF-CAN"}} {
		if c&n.bit != 0 {
			out = append(out, n.name)
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

// SNDCF names the subnetwork dependent convergence function a call asks for by the first octet of its user data.
func (x *X25) SNDCF() string {
	if len(x.CallData) == 0 || x.Type == "Call Accepted" {
		return ""
	}
	switch x.CallData[0] {
	case 0xC1:
		return "ATN mobile SNDCF"
	case 0x81:
		return "ISO 8473 (CLNP), full SNDCF"
	case 0x82:
		return "ISO 9542 (ES-IS)"
	}
	return fmt.Sprintf("protocol %02X", x.CallData[0])
}

// CLNP is an ISO 8473 (ITU-T X.233) PDU header.
type CLNP struct {
	Type          string
	Version       byte
	LifetimeMS    int
	Segmenting    bool
	More          bool
	ErrorReport   bool
	Dst, Src      []byte
	ID            uint16 // data unit identifier (with segmenting)
	Offset, Total int
	Options       []Option
	// Reason is the discard reason of an error report (0xC1 option): code and the octet of the header in error.
	Reason       string
	Data         []byte
	Reassembled  []byte
	headerLength int
}

// Option is one network or transport layer option: its code and value.
type Option struct {
	Code  byte
	Value []byte
}

var clnpTypes = map[byte]string{0x1C: "DT", 0x1D: "MD", 0x01: "ER", 0x1E: "ERP", 0x1F: "ERQ"}

// options reads code, length, value triples.
func options(p []byte) ([]Option, error) {
	var out []Option
	for len(p) > 0 {
		if len(p) < 2 || len(p) < 2+int(p[1]) {
			return out, fmt.Errorf("option %02X runs past the header", p[0])
		}
		out = append(out, Option{Code: p[0], Value: p[2 : 2+int(p[1])]})
		p = p[2+int(p[1]):]
	}
	return out, nil
}

func parseCLNP(p []byte) (*CLNP, error) {
	if len(p) < 9 || p[0] != 0x81 {
		return nil, fmt.Errorf("CLNP: not a PDU")
	}
	c := &CLNP{headerLength: int(p[1]), Version: p[2], LifetimeMS: int(p[3]) * 500}
	if c.headerLength > len(p) || c.headerLength < 9 {
		return nil, fmt.Errorf("CLNP: header length %d of %d octets", c.headerLength, len(p))
	}
	fl := p[4]
	c.Segmenting, c.More, c.ErrorReport = fl&0x80 != 0, fl&0x40 != 0, fl&0x20 != 0
	if c.Type = clnpTypes[fl&0x1F]; c.Type == "" {
		c.Type = fmt.Sprintf("type %02X", fl&0x1F)
	}
	segLen := int(binary.BigEndian.Uint16(p[5:]))
	h := p[:c.headerLength]
	i := 9
	addr := func() ([]byte, error) {
		if i >= len(h) || i+1+int(h[i]) > len(h) {
			return nil, fmt.Errorf("CLNP: address runs past the header")
		}
		a := h[i+1 : i+1+int(h[i])]
		i += 1 + int(h[i])
		return a, nil
	}
	var err error
	if c.Dst, err = addr(); err != nil {
		return nil, err
	}
	if c.Src, err = addr(); err != nil {
		return nil, err
	}
	if c.Segmenting {
		if i+6 > len(h) {
			return nil, fmt.Errorf("CLNP: segmentation part runs past the header")
		}
		c.ID = binary.BigEndian.Uint16(h[i:])
		c.Offset = int(binary.BigEndian.Uint16(h[i+2:]))
		c.Total = int(binary.BigEndian.Uint16(h[i+4:]))
		i += 6
	}
	if c.Options, err = options(h[i:]); err != nil {
		return nil, fmt.Errorf("CLNP: %v", err)
	}
	for _, o := range c.Options {
		if o.Code == 0xC1 && len(o.Value) == 2 {
			c.Reason = fmt.Sprintf("%s (header octet %d)", discardReason(o.Value[0]), o.Value[1])
		}
	}
	end := len(p)
	if segLen >= c.headerLength && segLen < end {
		end = segLen
	}
	c.Data = p[c.headerLength:end]
	return c, nil
}

// discardReason names the reason of an error report (ISO 8473 table 9).
func discardReason(c byte) string {
	if s, ok := map[byte]string{
		0x00: "reason not specified", 0x01: "protocol procedure error", 0x02: "incorrect checksum",
		0x03: "PDU discarded due to congestion", 0x04: "header syntax error", 0x05: "segmentation needed but not permitted",
		0x06: "incomplete PDU received", 0x07: "duplicate option", 0x08: "unknown PDU type",
		0x80: "destination address unreachable", 0x81: "destination address unknown",
		0x90: "unspecified source routeing error", 0x91: "syntax error in source routeing field",
		0x92: "unknown address in source routeing field", 0x93: "path not acceptable",
		0xA0: "lifetime expired while data unit in transit", 0xA1: "lifetime expired during reassembly",
		0xB0: "unsupported option not specified", 0xB1: "unsupported protocol version",
		0xB2: "unsupported security option", 0xB3: "unsupported source routeing option",
		0xB4: "unsupported recording of route option", 0xB5: "unsupported or unavailable QoS",
		0xC0: "reassembly interference",
	}[c]; ok {
		return s
	}
	return fmt.Sprintf("reason %02X", c)
}

// ESIS is an ISO 9542 PDU.
type ESIS struct {
	Type        string
	HoldingTime int // seconds
	// Addresses are the network entity titles or addresses the PDU announces (the NET of an IS Hello, the NSAPs of
	// an ES Hello, the destination of a Redirect).
	Addresses [][]byte
	Options   []Option
}

func parseESIS(p []byte) (*ESIS, error) {
	if len(p) < 9 || p[0] != 0x82 || int(p[1]) > len(p) || p[1] < 9 {
		return nil, fmt.Errorf("ES-IS: not a PDU")
	}
	h := p[:p[1]]
	e := &ESIS{HoldingTime: int(binary.BigEndian.Uint16(h[5:]))}
	i := 9
	addr := func() bool {
		if i >= len(h) || i+1+int(h[i]) > len(h) {
			return false
		}
		e.Addresses = append(e.Addresses, h[i+1:i+1+int(h[i])])
		i += 1 + int(h[i])
		return true
	}
	switch h[4] & 0x1F {
	case 0x02:
		e.Type = "ES Hello"
		if i >= len(h) {
			return nil, fmt.Errorf("ES-IS: ES Hello without addresses")
		}
		n := int(h[i])
		i++
		for k := 0; k < n; k++ {
			if !addr() {
				return nil, fmt.Errorf("ES-IS: address runs past the header")
			}
		}
	case 0x04:
		e.Type = "IS Hello"
		if !addr() {
			return nil, fmt.Errorf("ES-IS: NET runs past the header")
		}
	case 0x06:
		e.Type = "Redirect"
		if !addr() {
			return nil, fmt.Errorf("ES-IS: address runs past the header")
		}
	default:
		return nil, fmt.Errorf("ES-IS: type %02X", h[4]&0x1F)
	}
	var err error
	if e.Options, err = options(h[i:]); err != nil {
		e.Options = nil // a redirect carries the subnetwork address there; not read
	}
	return e, nil
}

// IDRP is the fixed header of an ISO 10747 BISPDU.
type IDRP struct {
	Type               string
	Seq, Ack           uint32
	CreditOffered      byte
	CreditAvailable    byte
	HoldTime, MaxPDU   int    // OPEN
	SourceRDI          []byte // OPEN
	ErrorCode, Subcode byte   // ERROR
}

func parseIDRP(p []byte) (*IDRP, error) {
	if len(p) < 30 || p[0] != 0x85 {
		return nil, fmt.Errorf("IDRP: not a BISPDU")
	}
	n := int(binary.BigEndian.Uint16(p[1:]))
	if n < 30 || n > len(p) {
		return nil, fmt.Errorf("IDRP: length %d of %d octets", n, len(p))
	}
	p = p[:n]
	d := &IDRP{Seq: binary.BigEndian.Uint32(p[4:]), Ack: binary.BigEndian.Uint32(p[8:]), CreditOffered: p[12], CreditAvailable: p[13]}
	body := p[30:]
	switch p[3] {
	case 1:
		d.Type = "OPEN"
		if len(body) >= 6 {
			d.HoldTime = int(binary.BigEndian.Uint16(body[1:]))
			d.MaxPDU = int(binary.BigEndian.Uint16(body[3:]))
			if l := int(body[5]); len(body) >= 6+l {
				d.SourceRDI = body[6 : 6+l]
			}
		}
	case 2:
		d.Type = "UPDATE"
	case 3:
		d.Type = "ERROR"
		if len(body) >= 2 {
			d.ErrorCode, d.Subcode = body[0], body[1]
		}
	case 4:
		d.Type = "KEEPALIVE"
	case 5:
		d.Type = "CEASE"
	case 6:
		d.Type = "RIB REFRESH"
	default:
		d.Type = fmt.Sprintf("type %d", p[3])
	}
	return d, nil
}

// TPDU is one ISO 8073 (ITU-T X.224) transport unit.
type TPDU struct {
	Type   string
	DstRef uint16
	SrcRef uint16
	Class  int // CR, CC
	Credit int
	NR     uint32 // TPDU-NR of a DT, YR-TU-NR of an AK
	EOT    bool
	Reason byte // DR reason, ER reject cause
	// CallingTSAP and CalledTSAP are the transport selectors of a CR or CC.
	CallingTSAP, CalledTSAP []byte
	Params                  []Option
	Data                    []byte
	// Reassembled is the TSDU this DT completed (several DTs joined up to the one with EOT).
	Reassembled []byte
	// Session and Presentation name the ATN short-form units at the start of the TSDU, when there are any.
	Session, Presentation string
	// APDU is what the upper layers of the TSDU (the user data of a CR, CC or DR, or the TSDU a DT completed)
	// carried: session, presentation, ACSE and the application unit.
	APDU *atn.APDU
}

var tpduTypes = map[byte]string{0xE0: "CR", 0xD0: "CC", 0x80: "DR", 0xC0: "DC", 0xF0: "DT", 0x10: "ED", 0x60: "AK", 0x20: "EA", 0x50: "RJ", 0x70: "ER"}

// parseTPDUs reads the transport units concatenated in one network service data unit.
func parseTPDUs(p []byte) ([]TPDU, error) {
	var out []TPDU
	for len(p) > 0 {
		li := int(p[0])
		if li < 2 || li == 255 || 1+li > len(p) {
			return out, fmt.Errorf("COTP: length indicator %d of %d octets", li, len(p))
		}
		h := p[1 : 1+li]
		code := h[0] & 0xF0
		t := TPDU{Type: tpduTypes[code]}
		if t.Type == "" {
			return out, fmt.Errorf("COTP: TPDU code %02X", h[0])
		}
		var vp []byte
		switch code {
		case 0xE0, 0xD0:
			if len(h) < 6 {
				return out, fmt.Errorf("COTP: %s too short", t.Type)
			}
			t.Credit = int(h[0] & 0x0F)
			t.DstRef, t.SrcRef = binary.BigEndian.Uint16(h[1:]), binary.BigEndian.Uint16(h[3:])
			t.Class = int(h[5] >> 4)
			vp = h[6:]
		case 0x80:
			if len(h) < 6 {
				return out, fmt.Errorf("COTP: DR too short")
			}
			t.DstRef, t.SrcRef, t.Reason = binary.BigEndian.Uint16(h[1:]), binary.BigEndian.Uint16(h[3:]), h[5]
			vp = h[6:]
		case 0xC0:
			if len(h) < 5 {
				return out, fmt.Errorf("COTP: DC too short")
			}
			t.DstRef, t.SrcRef = binary.BigEndian.Uint16(h[1:]), binary.BigEndian.Uint16(h[3:])
			vp = h[5:]
		case 0xF0, 0x10, 0x60, 0x20:
			if len(h) < 4 {
				return out, fmt.Errorf("COTP: %s too short", t.Type)
			}
			t.Credit = int(h[0] & 0x0F)
			t.DstRef = binary.BigEndian.Uint16(h[1:])
			// Normal format: one octet of sequence number; extended: four. The variable part (a checksum in the ATN)
			// tells them apart.
			if _, err := options(h[4:]); err == nil {
				t.EOT, t.NR, vp = h[3]&0x80 != 0, uint32(h[3]&0x7F), h[4:]
			} else if len(h) >= 7 {
				v := binary.BigEndian.Uint32(h[3:])
				t.EOT, t.NR, vp = v&0x80000000 != 0, v&0x7FFFFFFF, h[7:]
				if code == 0x60 && len(h) >= 9 {
					vp = h[9:] // extended AK: two octets of credit after the number
				}
			} else {
				return out, fmt.Errorf("COTP: %s variable part unreadable", t.Type)
			}
			if code == 0x60 || code == 0x20 {
				t.EOT = false
			}
		case 0x50:
			if len(h) < 4 {
				return out, fmt.Errorf("COTP: RJ too short")
			}
			t.DstRef, t.NR = binary.BigEndian.Uint16(h[1:]), uint32(h[3]&0x7F)
		case 0x70:
			if len(h) < 4 {
				return out, fmt.Errorf("COTP: ER too short")
			}
			t.DstRef, t.Reason = binary.BigEndian.Uint16(h[1:]), h[3]
			vp = h[4:]
		}
		t.Params, _ = options(vp)
		for _, o := range t.Params {
			switch o.Code {
			case 0xC1:
				t.CallingTSAP = o.Value
			case 0xC2:
				t.CalledTSAP = o.Value
			}
		}
		p = p[1+li:]
		switch code {
		case 0xF0, 0x10, 0xE0, 0xD0, 0x80:
			// These carry user data to the end of the NSDU: they are the last of a concatenation.
			t.Data = p
			p = nil
		}
		out = append(out, t)
	}
	return out, nil
}

// part is a unit being reassembled.
type part struct {
	data []byte
	last time.Time
	// For CLNP segments: the octets received (by offset) and the total length.
	have  []bool
	total int
}

// upper keeps the reassembly state of the layers above AVLC.
type upper struct {
	x25, clnp, tsdu map[string]*part
	atn             *atn.Decoder
}

func newUpper() *upper {
	return &upper{x25: map[string]*part{}, clnp: map[string]*part{}, tsdu: map[string]*part{}, atn: atn.NewDecoder()}
}

// ends names the aircraft and ground station of a frame and whether the aircraft sent it.
type ends struct {
	air, ground uint32
	fromAir     bool
}

func endsOf(f *avlc.Frame) ends {
	if f.Src.Type == avlc.TypeAircraft {
		return ends{f.Src.Addr, f.Dst.Addr, true}
	}
	return ends{f.Dst.Addr, f.Src.Addr, false}
}

// key names one end of a transport connection: the aircraft's end ('A') or the ground's ('G') with its reference.
func (e ends) key(side byte, ref uint16) string {
	return fmt.Sprintf("%06X-%06X/%c%04X", e.air, e.ground, side, ref)
}

// expire drops the partial units older than the TTL, and the oldest when there are too many.
func expire(m map[string]*part, now time.Time) {
	var oldest string
	for k, p := range m {
		if now.Sub(p.last) > reassemblyTTL || p.last.After(now.Add(reassemblyTTL)) {
			delete(m, k)
			continue
		}
		if oldest == "" || p.last.Before(m[oldest].last) {
			oldest = k
		}
	}
	if len(m) >= reassemblyMax && oldest != "" {
		delete(m, oldest)
	}
}

// join appends data to the unit at key; it returns the whole unit when last is set.
func join(m map[string]*part, key string, data []byte, last bool, now time.Time) ([]byte, bool) {
	p := m[key]
	if p == nil {
		if last {
			return data, true
		}
		expire(m, now)
		p = &part{}
		m[key] = p
	}
	p.last = now
	if len(p.data)+len(data) > reassemblyBytes {
		delete(m, key)
		return nil, false
	}
	p.data = append(p.data, data...)
	if !last {
		return nil, false
	}
	delete(m, key)
	return p.data, true
}

// packet reads the information field of an I or UI frame as an ISO 8208 packet and the layers above it.
func (u *upper) packet(f *avlc.Frame, now time.Time) *Packet {
	x, err := parseX25(f.Info)
	pk := &Packet{X25: x}
	if err != nil {
		pk.Note = err.Error()
		return pk
	}
	if x.Type != "Data" {
		return pk
	}
	key := fmt.Sprintf("%s>%s/%d", f.Src, f.Dst, x.LCN)
	whole, ok := join(u.x25, key, x.Data, !x.More, now)
	if !ok {
		pk.Note = "first part of a packet sequence (M bit)"
		return pk
	}
	if len(whole) != len(x.Data) {
		pk.X25.Reassembled = whole
	}
	u.network(pk, whole, endsOf(f), f.Src.String(), f.Dst.String(), now)
	return pk
}

// network reads the network layer unit a packet sequence carried.
func (u *upper) network(pk *Packet, p []byte, e ends, src, dst string, now time.Time) {
	if len(p) == 0 {
		return
	}
	var err error
	switch p[0] {
	case 0x81:
		pk.CLNP, err = parseCLNP(p)
		if err == nil {
			u.transport(pk, e, now)
		}
	case 0x82:
		pk.ESIS, err = parseESIS(p)
	case 0x85:
		pk.IDRP, err = parseIDRP(p)
	case 0xE0:
		pk.Note = "SNDCF error report"
	default:
		if isCompressedCLNP(p[0]) {
			err = u.compressed(pk, p, e, src, dst, now)
			break
		}
		err = fmt.Errorf("network layer: header %02X not read (a compressed CLNP header of the mobile SNDCF, or another protocol)", p[0])
	}
	if err != nil {
		pk.Note = err.Error()
	}
}

// transport reads the transport units of a CLNP data PDU, after joining its segments.
func (u *upper) transport(pk *Packet, e ends, now time.Time) {
	c := pk.CLNP
	if c.Type != "DT" {
		return
	}
	data := c.Data
	if c.Segmenting && (c.More || c.Offset > 0) {
		key := fmt.Sprintf("%x>%x/%d", c.Src, c.Dst, c.ID)
		whole, ok := u.segment(key, c, now)
		if !ok {
			pk.Note = "CLNP segment; the data unit is not complete yet"
			return
		}
		c.Reassembled, data = whole, whole
	}
	if len(data) > 0 && data[0] == 0x85 {
		var err error
		if pk.IDRP, err = parseIDRP(data); err != nil {
			pk.Note = err.Error()
		}
		return
	}
	t, err := parseTPDUs(data)
	pk.TPDUs = t
	if err != nil {
		pk.Note = err.Error()
	}
	u.applications(pk, fmt.Sprintf("%x>%x", c.Src, c.Dst), e, now)
}

// applications joins the DTs of each connection into TSDUs and reads the upper layers of every TSDU and of the user
// data of connection requests, confirms and disconnects. route names the network addresses (the DT reassembly key).
func (u *upper) applications(pk *Packet, route string, e ends, now time.Time) {
	// The end that sends: the aircraft's or the ground's; the other end receives.
	tx, rx := byte('G'), byte('A')
	if e.fromAir {
		tx, rx = 'A', 'G'
	}
	for i := range pk.TPDUs {
		d := &pk.TPDUs[i]
		var tsdu []byte
		var conn, peer string
		switch d.Type {
		case "DT":
			key := fmt.Sprintf("%s/%d", route, d.DstRef)
			whole, ok := join(u.tsdu, key, d.Data, d.EOT, now)
			if !ok {
				continue
			}
			if len(whole) != len(d.Data) {
				d.Reassembled = whole
			}
			tsdu, conn = whole, e.key(rx, d.DstRef)
		case "CR":
			tsdu, conn = d.Data, e.key(tx, d.SrcRef)
		case "CC":
			conn, peer = e.key(rx, d.DstRef), e.key(tx, d.SrcRef)
			u.atn.Link(conn, peer, now)
			tsdu = d.Data
		case "DR":
			tsdu, conn = d.Data, e.key(rx, d.DstRef)
		default:
			continue
		}
		if a := u.atn.Decode(tsdu, e.fromAir, conn, peer, now); a != nil {
			d.APDU, d.Session, d.Presentation = a, a.Session, a.Presentation
		}
	}
}

// segment places one CLNP segment; it returns the data unit when every octet of it arrived.
func (u *upper) segment(key string, c *CLNP, now time.Time) ([]byte, bool) {
	total := c.Total - c.headerLength
	if total <= 0 || total > reassemblyBytes || c.Offset < 0 || c.Offset+len(c.Data) > total {
		return nil, false
	}
	p := u.clnp[key]
	if p == nil || p.total != total {
		expire(u.clnp, now)
		p = &part{data: make([]byte, total), have: make([]bool, total), total: total}
		u.clnp[key] = p
	}
	p.last = now
	copy(p.data[c.Offset:], c.Data)
	for i := range c.Data {
		p.have[c.Offset+i] = true
	}
	for _, h := range p.have {
		if !h {
			return nil, false
		}
	}
	delete(u.clnp, key)
	return p.data, true
}

// Summary names the layers the packet reached: "X.25 Data / CLNP DT / COTP DT / Short Connect (SCN)".
func (pk *Packet) Summary() string {
	s := []string{"X.25 " + pk.X25.Type}
	switch {
	case pk.CLNP != nil:
		s = append(s, "CLNP "+pk.CLNP.Type)
	case pk.LREF != nil:
		s = append(s, "CLNP compressed")
	case pk.ESIS != nil:
		s = append(s, "ES-IS "+pk.ESIS.Type)
	}
	if pk.IDRP != nil {
		s = append(s, "IDRP "+pk.IDRP.Type)
	}
	for _, t := range pk.TPDUs {
		s = append(s, "COTP "+t.Type)
	}
	if n := len(pk.TPDUs); n > 0 {
		t := pk.TPDUs[n-1]
		switch {
		case t.APDU != nil && t.APDU.App != "":
			s = append(s, t.APDU.Summary())
		case t.Session != "":
			s = append(s, "Session "+t.Session)
		}
	}
	return strings.Join(s, " / ")
}

// write describes the packet, one item per line.
func (pk *Packet) write(b *strings.Builder) {
	x := &pk.X25
	fmt.Fprintf(b, "X.25 %s: LCN %d", x.Type, x.LCN)
	switch x.Type {
	case "Data":
		fmt.Fprintf(b, " P(S)=%d P(R)=%d", x.PS, x.PR)
		if x.More {
			b.WriteString(" M")
		}
		if x.Q {
			b.WriteString(" Q")
		}
	case "Receive Ready", "Receive Not Ready", "Reject":
		fmt.Fprintf(b, " P(R)=%d", x.PR)
	}
	b.WriteString("\n")
	if x.Called != "" || x.Calling != "" {
		fmt.Fprintf(b, " Called %s Calling %s\n", x.Called, x.Calling)
	}
	if len(x.Facilities) > 0 {
		fmt.Fprintf(b, " Facilities %s\n", hex.EncodeToString(x.Facilities))
	}
	if s := x.SNDCF(); s != "" {
		fmt.Fprintf(b, " Call user data: %s (%s)\n", s, hex.EncodeToString(x.CallData))
	}
	if c := x.Compression(); c != "" {
		fmt.Fprintf(b, " Compression: %s\n", c)
	}
	if x.HasCause {
		fmt.Fprintf(b, " Cause %02X", x.Cause)
		if x.Diag2 {
			fmt.Fprintf(b, " diagnostic %02X", x.Diag)
		}
		b.WriteString("\n")
	}
	if c := pk.CLNP; c != nil {
		fmt.Fprintf(b, "CLNP %s: %s -> %s lifetime %d ms", c.Type, hex.EncodeToString(c.Src), hex.EncodeToString(c.Dst), c.LifetimeMS)
		if c.Segmenting {
			fmt.Fprintf(b, " id %d offset %d total %d", c.ID, c.Offset, c.Total)
			if c.More {
				b.WriteString(" more")
			}
		}
		b.WriteString("\n")
		if c.Reason != "" {
			fmt.Fprintf(b, " Discard reason: %s\n", c.Reason)
		}
	}
	if c := pk.LREF; c != nil {
		fmt.Fprintf(b, "CLNP compressed header (LREF): LRef %04X type %d priority %d lifetime %d ms flags %02X", c.LRef, c.Type, c.Priority, c.LifetimeMS, c.Flags)
		if c.Segmenting {
			fmt.Fprintf(b, " id %d", c.ID)
		}
		if c.Derived {
			fmt.Fprintf(b, " offset %d total %d", c.Offset, c.Total)
			if c.More {
				b.WriteString(" more")
			}
		}
		b.WriteString("\n")
	}
	if e := pk.ESIS; e != nil {
		fmt.Fprintf(b, "ES-IS %s: holding time %d s\n", e.Type, e.HoldingTime)
		for _, a := range e.Addresses {
			fmt.Fprintf(b, " %s\n", hex.EncodeToString(a))
		}
	}
	if d := pk.IDRP; d != nil {
		fmt.Fprintf(b, "IDRP %s: seq %d ack %d credit %d/%d\n", d.Type, d.Seq, d.Ack, d.CreditOffered, d.CreditAvailable)
		if d.Type == "OPEN" {
			fmt.Fprintf(b, " Hold time %d s, max PDU %d, source RDI %s\n", d.HoldTime, d.MaxPDU, hex.EncodeToString(d.SourceRDI))
		}
		if d.Type == "ERROR" {
			fmt.Fprintf(b, " Error %d subcode %d\n", d.ErrorCode, d.Subcode)
		}
	}
	for _, t := range pk.TPDUs {
		fmt.Fprintf(b, "COTP %s: dst ref %04X", t.Type, t.DstRef)
		switch t.Type {
		case "CR", "CC":
			fmt.Fprintf(b, " src ref %04X class %d credit %d", t.SrcRef, t.Class, t.Credit)
		case "DR":
			fmt.Fprintf(b, " src ref %04X reason %02X", t.SrcRef, t.Reason)
		case "DT", "ED":
			fmt.Fprintf(b, " nr %d", t.NR)
			if t.EOT {
				b.WriteString(" EOT")
			}
		case "AK", "EA", "RJ":
			fmt.Fprintf(b, " nr %d credit %d", t.NR, t.Credit)
		case "ER":
			fmt.Fprintf(b, " cause %02X", t.Reason)
		}
		b.WriteString("\n")
		if t.CallingTSAP != nil || t.CalledTSAP != nil {
			fmt.Fprintf(b, " TSAP %s -> %s\n", hex.EncodeToString(t.CallingTSAP), hex.EncodeToString(t.CalledTSAP))
		}
		if t.APDU != nil {
			if s := t.APDU.Text(); s != "" {
				b.WriteString(s)
				b.WriteString("\n")
			}
		}
		data := t.Data
		if t.Reassembled != nil {
			data = t.Reassembled
		}
		// The octets are shown when the upper layers were not read to the end and did not show them themselves.
		if len(data) > 0 && (t.APDU == nil || t.APDU.App == "" && len(t.APDU.Raw) == 0) {
			fmt.Fprintf(b, " User data (%d octets): %s\n", len(data), hex.EncodeToString(data))
		}
	}
	if pk.Note != "" {
		fmt.Fprintf(b, "%s\n", pk.Note)
	}
}
