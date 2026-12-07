package avlc

import (
	"errors"
	"fmt"
	"strings"
)

// XID information field (ETSI EN 301 841-2 5.3.2, after ISO/IEC 13239): a format identifier (82 hex) and groups,
// each a group identifier, a two-octet length and parameters of one-octet identifier, one-octet length and value.
// Group 80 hex holds the public HDLC parameters, group F0 hex the VDL private ones.

// XID group identifiers.
const (
	XIDFormat       = 0x82
	XIDGroupPublic  = 0x80
	XIDGroupPrivate = 0xF0
)

// XIDParam is one parameter of an XID frame.
type XIDParam struct {
	Group byte
	ID    byte
	Value []byte
}

// XID is the content of an XID frame.
type XID struct {
	Params []XIDParam
}

// Errors of ParseXID.
var (
	ErrNotXID   = errors.New("avlc: not an XID information field")
	ErrXIDShort = errors.New("avlc: XID field ends inside a parameter")
)

// ParseXID reads an XID information field. Groups and parameters it does not know are kept as they are.
func ParseXID(info []byte) (XID, error) {
	var x XID
	if len(info) == 0 {
		return x, nil // an XID without information field
	}
	if info[0] != XIDFormat {
		return x, ErrNotXID
	}
	p := info[1:]
	for len(p) > 0 {
		if len(p) < 3 {
			return x, ErrXIDShort
		}
		gid, glen := p[0], int(p[1])<<8|int(p[2])
		p = p[3:]
		if glen > len(p) {
			return x, ErrXIDShort
		}
		g := p[:glen]
		p = p[glen:]
		for len(g) > 0 {
			if len(g) < 2 || int(g[1]) > len(g)-2 {
				return x, ErrXIDShort
			}
			n := int(g[1])
			x.Params = append(x.Params, XIDParam{Group: gid, ID: g[0], Value: append([]byte(nil), g[2:2+n]...)})
			g = g[2+n:]
		}
	}
	return x, nil
}

// Param returns the first private parameter with the identifier.
func (x *XID) Param(id byte) (XIDParam, bool) {
	for _, p := range x.Params {
		if p.Group == XIDGroupPrivate && p.ID == id {
			return p, true
		}
	}
	return XIDParam{}, false
}

// VDL private parameter identifiers (ETSI EN 301 841-2 tables 5.10a to 5.44).
const (
	XIDSetID           = 0x00
	XIDConnMgmt        = 0x01
	XIDSQP             = 0x02
	XIDSequencing      = 0x03
	XIDAVLCOptions     = 0x04
	XIDExpeditedSN     = 0x05
	XIDLCRCause        = 0x06
	XIDModulation      = 0x81
	XIDAlternateGS     = 0x82
	XIDDestAirport     = 0x83
	XIDAircraftLoc     = 0x84
	XIDAutotune        = 0x40
	XIDReplacementGS   = 0x41
	XIDTimerT4         = 0x42
	XIDMACPersistence  = 0x43
	XIDCounterM1       = 0x44
	XIDTimerTM2        = 0x45
	XIDTimerTG5        = 0x46
	XIDT3Min           = 0x47
	XIDGSAddressFilter = 0x48
	XIDBroadcastConn   = 0x49
	XIDFreqSupport     = 0xC0
	XIDAirportCoverage = 0xC1
	XIDNearestAirport  = 0xC3
	XIDATNRouterNETs   = 0xC4
	XIDSystemMask      = 0xC5
	XIDTimerTG3        = 0xC6
	XIDTimerTG4        = 0xC7
	XIDGSLocation      = 0xC8
)

var privateNames = map[byte]string{
	XIDSetID: "VDL parameter set ID", XIDConnMgmt: "Connection management", XIDSQP: "Signal quality",
	XIDSequencing: "XID sequencing", XIDAVLCOptions: "AVLC options", XIDExpeditedSN: "Expedited SN connection",
	XIDLCRCause: "LCR cause", XIDModulation: "Modulation support", XIDAlternateGS: "Acceptable alternate ground stations",
	XIDDestAirport: "Destination airport", XIDAircraftLoc: "Aircraft location", XIDAutotune: "Autotune frequency",
	XIDReplacementGS: "Replacement ground stations", XIDTimerT4: "Timer T4", XIDMACPersistence: "MAC persistence",
	XIDCounterM1: "Counter M1", XIDTimerTM2: "Timer TM2", XIDTimerTG5: "Timer TG5", XIDT3Min: "Timer T3min",
	XIDGSAddressFilter: "Ground station address filter", XIDBroadcastConn: "Broadcast connection",
	XIDFreqSupport: "Frequency support list", XIDAirportCoverage: "Airport coverage", XIDNearestAirport: "Nearest airport",
	XIDATNRouterNETs: "ATN router NETs", XIDSystemMask: "System mask", XIDTimerTG3: "Timer TG3", XIDTimerTG4: "Timer TG4",
	XIDGSLocation: "Ground station location",
}

// publicNames are the HDLC parameters of ISO/IEC 13239 that VDL mode 2 uses (uplink = receive, downlink = transmit).
// The set identifier ("8885:1993") is parameter 1 on the air.
var publicNames = map[byte]string{
	0x01: "ISO 8885 parameter set ID", 0x02: "Procedure classes", 0x03: "HDLC options", 0x05: "N1 downlink", 0x06: "N1 uplink", 0x07: "k downlink",
	0x08: "k uplink", 0x09: "Timer T1 downlink", 0x0A: "Counter N2", 0x0B: "Timer T2",
}

// Name is the parameter's name, or its group and identifier in hexadecimal.
func (p XIDParam) Name() string {
	names := privateNames
	if p.Group == XIDGroupPublic {
		names = publicNames
	}
	if n, ok := names[p.ID]; ok && (p.Group == XIDGroupPublic || p.Group == XIDGroupPrivate) {
		return n
	}
	return fmt.Sprintf("parameter %02X/%02X", p.Group, p.ID)
}

// Location is a position of an XID parameter, in tenths of a degree on the air.
type Location struct {
	Lat, Lon float64
	AltFt    int // aircraft location only
}

// twelve reads a 12-bit two's complement number.
func twelve(v int) int {
	if v&0x800 != 0 {
		return v - 0x1000
	}
	return v
}

// location reads latitude and longitude (12 bits each, tenths of a degree).
func location(v []byte) Location {
	lat := twelve(int(v[0])<<4 | int(v[1])>>4)
	lon := twelve(int(v[1]&0x0F)<<8 | int(v[2]))
	return Location{Lat: float64(lat) / 10, Lon: float64(lon) / 10}
}

// GroundLocation is the ground station location parameter.
func (x *XID) GroundLocation() (Location, bool) {
	p, ok := x.Param(XIDGSLocation)
	if !ok || len(p.Value) < 3 {
		return Location{}, false
	}
	return location(p.Value), true
}

// AircraftLocation is the aircraft location parameter.
func (x *XID) AircraftLocation() (Location, bool) {
	p, ok := x.Param(XIDAircraftLoc)
	if !ok || len(p.Value) < 4 {
		return Location{}, false
	}
	l := location(p.Value)
	l.AltFt = int(p.Value[3]) * 1000
	return l, true
}

// FreqMHz reads a modulation and frequency pair (tables 5.26 and 5.37): frequency = f/100 + 100 MHz.
func FreqMHz(v []byte) (mhz float64, modulation byte) {
	f := int(v[0]&0x0F)<<8 | int(v[1])
	return float64(f+10000) / 100, v[0] >> 4
}

// Kind names the XID by its connection management parameter and the frame's command/response and poll/final
// bits (table 5.12): GSIF, XID_CMD_LE, XID_CMD_LCR, XID_CMD_LPM, XID_CMD_HO (initiating, broadcast or requesting),
// XID_RSP_LE, XID_RSP_LCR, XID_RSP_LPM, XID_RSP_HO.
func (x *XID) Kind(response, pollFinal bool, broadcast bool) string {
	cm, ok := x.Param(XIDConnMgmt)
	var h, r bool
	if ok && len(cm.Value) > 0 {
		h, r = cm.Value[0]&1 != 0, cm.Value[0]&2 != 0
	}
	prefix := "XID_CMD_"
	if response {
		prefix = "XID_RSP_"
	}
	switch {
	case !ok && !response && !pollFinal:
		return "GSIF"
	case !ok:
		return prefix + "LPM"
	case r:
		return prefix + "LCR"
	case h:
		if !response && !pollFinal {
			if broadcast {
				return prefix + "HO (broadcast)"
			}
			return prefix + "HO (request)"
		}
		return prefix + "HO"
	}
	return prefix + "LE"
}

// Text describes a parameter's value.
func (p XIDParam) Text() string {
	v := p.Value
	if p.Group == XIDGroupPublic {
		return publicText(p)
	}
	if p.Group != XIDGroupPrivate {
		return hexOf(v)
	}
	switch p.ID {
	case XIDSetID, XIDDestAirport, XIDAirportCoverage, XIDNearestAirport:
		return printableASCII(v)
	case XIDConnMgmt:
		if len(v) < 1 {
			break
		}
		var f []string
		f = append(f, map[bool]string{false: "no link established", true: "link established"}[v[0]&1 != 0])
		f = append(f, map[bool]string{false: "accepted", true: "refused"}[v[0]&2 != 0])
		if v[0]&4 != 0 {
			f = append(f, "ground network DTE addresses")
		}
		if v[0]&8 != 0 {
			f = append(f, "expedited SN connection")
		}
		return strings.Join(f, ", ")
	case XIDSQP:
		if len(v) >= 1 {
			return fmt.Sprintf("%d", v[0]&0x0F)
		}
	case XIDSequencing:
		if len(v) >= 1 {
			return fmt.Sprintf("seq %d, retry %d", v[0]&7, v[0]>>4)
		}
	case XIDAVLCOptions:
		if len(v) >= 1 {
			var f []string
			for i, n := range []string{"ground network DTE addresses", "expedited SN connection", "initiated handoff", "broadcast link handoff", "broadcast SN connection"} {
				if v[0]>>i&1 != 0 {
					f = append(f, n)
				}
			}
			return strings.Join(f, ", ")
		}
	case XIDModulation:
		if len(v) >= 1 {
			return modulation(v[0])
		}
	case XIDAlternateGS, XIDReplacementGS:
		var f []string
		for i := 0; i+4 <= len(v); i += 4 {
			f = append(f, AddressOf(v[i:i+4]).String())
		}
		return strings.Join(f, " ")
	case XIDGSAddressFilter, XIDSystemMask:
		if len(v) >= 4 {
			return AddressOf(v[:4]).String()
		}
	case XIDAircraftLoc:
		if len(v) >= 4 {
			l := location(v)
			return fmt.Sprintf("%.1f %.1f FL%d", l.Lat, l.Lon, int(v[3])*10)
		}
	case XIDGSLocation:
		if len(v) >= 3 {
			l := location(v)
			return fmt.Sprintf("%.1f %.1f", l.Lat, l.Lon)
		}
	case XIDAutotune:
		if len(v) >= 2 {
			mhz, m := FreqMHz(v)
			return fmt.Sprintf("%.3f MHz %s", mhz, modulation(m))
		}
	case XIDFreqSupport:
		var f []string
		for i := 0; i+6 <= len(v); i += 6 {
			mhz, _ := FreqMHz(v[i:])
			f = append(f, fmt.Sprintf("%.3f MHz %s", mhz, AddressOf(v[i+2:i+6]).String()))
		}
		return strings.Join(f, "; ")
	case XIDTimerT4:
		return uintText(v, " min")
	case XIDCounterM1, XIDT3Min:
		return uintText(v, "")
	case XIDTimerTG4:
		return uintText(v, " s")
	case XIDMACPersistence:
		if len(v) >= 1 {
			return fmt.Sprintf("%.3f", float64(int(v[0])+1)/256)
		}
	case XIDTimerTM2:
		return uintText(v, " s")
	case XIDTimerTG5:
		if len(v) >= 2 {
			return fmt.Sprintf("initiating %d s, responding %d s", v[0], v[1])
		}
	case XIDTimerTG3:
		if len(v) >= 4 {
			return fmt.Sprintf("%.1f-%.1f s", float64(int(v[0])<<8|int(v[1]))/2, float64(int(v[2])<<8|int(v[3]))/2)
		}
	case XIDLCRCause:
		if len(v) >= 3 {
			return fmt.Sprintf("cause %02X (%s), delay %d s", v[0], lcrCause(v[0]), int(v[1])<<8|int(v[2]))
		}
	case XIDBroadcastConn:
		if len(v) >= 3 {
			return fmt.Sprintf("aircraft %06X", int(v[0])<<16|int(v[1])<<8|int(v[2]))
		}
	case XIDATNRouterNETs:
		var f []string
		for i := 0; i+6 <= len(v); i += 6 {
			f = append(f, fmt.Sprintf("ADM %06X ARS %06X", int(v[i])<<16|int(v[i+1])<<8|int(v[i+2]), int(v[i+3])<<16|int(v[i+4])<<8|int(v[i+5])))
		}
		return strings.Join(f, "; ")
	}
	return hexOf(v)
}

func publicText(p XIDParam) string {
	switch p.ID {
	case 0x01:
		return printableASCII(p.Value)
	case 0x09:
		if len(p.Value) >= 8 {
			u := func(i int) int { return int(p.Value[i])<<8 | int(p.Value[i+1]) }
			return fmt.Sprintf("min %d ms, max %d ms, mult %.2f, exp %.2f", u(0), u(2), float64(u(4))/100, float64(u(6))/100)
		}
	case 0x05, 0x06, 0x07, 0x08, 0x0A, 0x0B:
		return uintText(p.Value, "")
	}
	return hexOf(p.Value)
}

func modulation(m byte) string {
	var f []string
	if m&1 != 0 {
		f = append(f, "mode 1")
	}
	if m&2 != 0 {
		f = append(f, "mode 2")
	}
	if len(f) == 0 {
		return "none"
	}
	return strings.Join(f, ", ")
}

func lcrCause(c byte) string {
	switch c {
	case 0x00:
		return "bad local parameter"
	case 0x01:
		return "out of link layer resources"
	case 0x02:
		return "out of packet layer resources"
	case 0x03:
		return "terrestrial network not available"
	case 0x04:
		return "terrestrial network congestion"
	case 0x05:
		return "cannot support autotune"
	case 0x06:
		return "station cannot support initiating handoff"
	case 0x7F:
		return "other unspecified local reason"
	case 0x80:
		return "bad global parameter"
	case 0x81:
		return "protocol violation"
	case 0x82:
		return "ground system out of resources"
	case 0xFF:
		return "other unspecified system reason"
	}
	return "reserved"
}

func uintText(v []byte, unit string) string {
	if len(v) == 0 || len(v) > 4 {
		return hexOf(v)
	}
	n := 0
	for _, b := range v {
		n = n<<8 | int(b)
	}
	return fmt.Sprintf("%d%s", n, unit)
}

func hexOf(v []byte) string {
	var b strings.Builder
	for i, c := range v {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%02X", c)
	}
	return b.String()
}

func printableASCII(v []byte) string {
	out := make([]byte, 0, len(v))
	for _, c := range v {
		if c >= 0x20 && c < 0x7F {
			out = append(out, c)
		} else {
			out = append(out, '.')
		}
	}
	return string(out)
}
