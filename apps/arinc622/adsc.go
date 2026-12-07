package arinc622

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ADSC is a decoded ADS-C message: a sequence of tagged groups (RTCA
// DO-258A, ARINC 745). Downlinks are reports and acknowledgements
// (ParseADSC), uplinks contract requests and cancellations
// (ParseADSCUplink).
type ADSC struct {
	Tags []ADSCTag
	// Err is set when the message ended inside a group or held an unknown tag;
	// the tags read before the error are kept.
	Err string
}

// ADSCTag is one group. Data is one of the *ADSC… types below, or nil for a
// group without content.
type ADSCTag struct {
	Tag  int
	Name string
	Data any
}

// ADSCBasic is the basic ADS report group, also carried by the event reports.
type ADSCBasic struct {
	Lat, Lon float64 // degrees
	AltFt    int
	// TimeSec is the time since the start of the hour, in seconds.
	TimeSec float64
	// AccuracyNM is the position accuracy bound in nautical miles; negative
	// means the navigation capability was lost.
	AccuracyNM    float64
	NavRedundancy bool
	TCASOK        bool
}

// ADSCFlightID is the flight identification group.
type ADSCFlightID struct{ FlightID string }

// ADSCAirframe is the airframe identification group (ICAO 24-bit address).
type ADSCAirframe struct{ ICAO string }

// ADSCRef is the earth or air reference group.
type ADSCRef struct {
	HeadingInvalid bool
	// HeadingDeg is the true track (earth) or heading (air), SpeedKt the ground
	// speed or Mach·1000-free speed in knots as sent, VertSpeedFpm the rate.
	HeadingDeg   float64
	SpeedKt      float64
	VertSpeedFpm int
}

// ADSCMeteo is the meteorological group.
type ADSCMeteo struct {
	WindSpeedKt     float64
	WindDirInvalid  bool
	WindDirDeg      float64
	TemperatureCels float64
}

// ADSCPredictedRoute is the predicted route group.
type ADSCPredictedRoute struct {
	LatNext, LonNext         float64
	AltNextFt                int
	ETANextSec               int
	LatNextNext, LonNextNext float64
	AltNextNextFt            int
}

// ADSCProjection is the intermediate or fixed projection group; Lat and Lon
// are set for the fixed projection, DistanceNM and TrackDeg for the
// intermediate one.
type ADSCProjection struct {
	Lat, Lon   float64
	DistanceNM float64
	TrackDeg   float64
	AltFt      int
	ETASec     int
}

// ADSCAck is an acknowledgement (Contract is the request number).
type ADSCAck struct{ Contract int }

// ADSCNack is a negative acknowledgement.
type ADSCNack struct {
	Contract int
	Reason   int
	Text     string
	Ext      int
	HasExt   bool
}

// ADSCNoncompliance is a noncompliance notification.
type ADSCNoncompliance struct {
	Contract int
	Groups   []ADSCNoncompGroup
}

// ADSCNoncompGroup is one group of a noncompliance notification.
type ADSCNoncompGroup struct {
	Tag                   int
	Unrecognized, Unavail bool
	Params                []int
}

var adscDownlinkNames = map[int]string{
	3: "Acknowledgement", 4: "Negative acknowledgement", 5: "Noncompliance notification", 6: "Cancel emergency mode",
	7: "Basic report", 9: "Emergency basic report", 10: "Lateral deviation change event", 12: "Flight ID data",
	13: "Predicted route", 14: "Earth reference data", 15: "Air reference data", 16: "Meteo data", 17: "Airframe ID",
	18: "Vertical rate change event", 19: "Altitude range event", 20: "Waypoint change event",
	22: "Intermediate projection", 23: "Fixed projection",
}

var adscNackReasons = [...]string{"", "Duplicate group tag", "Duplicate reporting interval tag", "Event contract request with no data",
	"Improper operational mode tag", "Cancel request of a contract which does not exist", "Requested contract already exists",
	"Undefined contract request tag", "Undefined error", "Not enough data in request",
	"Invalid altitude range: low limit >= high limit", "Vertical speed threshold is 0",
	"Aircraft intent projection time is 0", "Lateral deviation threshold is 0"}

// ADSCDisconnectReasons are the reason codes of a DIS message.
var ADSCDisconnectReasons = map[int]string{0: "reason not specified", 1: "congestion", 2: "application not available", 8: "normal disconnect"}

// ParseADSC decodes an ADS-C downlink payload (CRC removed). Provenance of the
// field layout: see THIRD_PARTY_NOTICES.md (libacars, MIT).
func ParseADSC(payload []byte) ADSC {
	var a ADSC
	b := payload
	for len(b) > 0 {
		tag := int(b[0])
		name, ok := adscDownlinkNames[tag]
		if !ok {
			a.Err = fmt.Sprintf("unknown tag %d", tag)
			return a
		}
		n, data, err := parseADSCGroup(tag, b[1:])
		if err != nil {
			a.Err = fmt.Sprintf("tag %d: %v", tag, err)
			return a
		}
		a.Tags = append(a.Tags, ADSCTag{Tag: tag, Name: name, Data: data})
		b = b[1+n:]
	}
	return a
}

// ParseADSCDisconnect decodes the payload of a DIS message: one reason code.
func ParseADSCDisconnect(payload []byte) (code int, text string, err error) {
	if len(payload) < 1 {
		return 0, "", errShort
	}
	code = int(payload[0])
	if t, ok := ADSCDisconnectReasons[code]; ok {
		return code, t, nil
	}
	return code, "unknown reason", nil
}

func parseADSCGroup(tag int, b []byte) (int, any, error) {
	need := func(n int) error {
		if len(b) < n {
			return errShort
		}
		return nil
	}
	switch tag {
	case 3:
		if err := need(1); err != nil {
			return 0, nil, err
		}
		return 1, ADSCAck{Contract: int(b[0])}, nil
	case 4:
		if err := need(2); err != nil {
			return 0, nil, err
		}
		n := ADSCNack{Contract: int(b[0]), Reason: int(b[1])}
		if n.Reason >= len(adscNackReasons) {
			return 0, nil, errors.New("bad reason code")
		}
		n.Text = adscNackReasons[n.Reason]
		used := 2
		if n.Reason == 1 || n.Reason == 2 || n.Reason == 7 {
			if err := need(3); err != nil {
				return 0, nil, err
			}
			n.Ext, n.HasExt = int(b[2]), true
			used = 3
		}
		return used, n, nil
	case 5:
		return parseNoncompliance(b)
	case 6:
		return 0, nil, nil
	case 7, 9, 10, 18, 19, 20:
		if err := need(10); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:10]}
		lat, _ := r.bits(21)
		lon, _ := r.bits(21)
		alt, _ := r.bits(16)
		ts, _ := r.bits(15)
		fl, _ := r.bits(7)
		acc := [8]float64{-1, 30, 15, 8, 4, 1, 0.25, 0.05}
		return 10, ADSCBasic{
			Lat: coord(lat, 21, 0xfffff, 19), Lon: coord(lon, 21, 0xfffff, 19),
			AltFt: signExtend(alt, 16) * 4, TimeSec: float64(ts) * 0.125,
			AccuracyNM: acc[(fl>>1)&7], NavRedundancy: fl&1 == 1, TCASOK: (fl>>4)&1 == 1,
		}, nil
	case 12:
		if err := need(6); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:6]}
		var id [8]byte
		for i := range id {
			v, _ := r.bits(6)
			if v&0x20 == 0 {
				v += 0x40
			}
			id[i] = byte(v)
		}
		return 6, ADSCFlightID{FlightID: strings.TrimRight(string(id[:]), " ")}, nil
	case 13:
		if err := need(17); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:17]}
		var f [7]uint32
		for i, w := range [7]int{21, 21, 16, 14, 21, 21, 16} {
			f[i], _ = r.bits(w)
		}
		return 17, ADSCPredictedRoute{
			LatNext: coord(f[0], 21, 0xfffff, 19), LonNext: coord(f[1], 21, 0xfffff, 19), AltNextFt: signExtend(f[2], 16) * 4,
			ETANextSec: int(f[3]), LatNextNext: coord(f[4], 21, 0xfffff, 19), LonNextNext: coord(f[5], 21, 0xfffff, 19),
			AltNextNextFt: signExtend(f[6], 16) * 4,
		}, nil
	case 14, 15:
		if err := need(5); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:5]}
		inv, _ := r.bits(1)
		hdg, _ := r.bits(12)
		spd, _ := r.bits(13)
		vs, _ := r.bits(12)
		return 5, ADSCRef{HeadingInvalid: inv == 1, HeadingDeg: heading(hdg, 12, 0x7ff, 10), SpeedKt: float64(spd) / 2,
			VertSpeedFpm: signExtend(vs, 12) * 16}, nil
	case 16:
		if err := need(4); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:4]}
		ws, _ := r.bits(9)
		inv, _ := r.bits(1)
		wd, _ := r.bits(9)
		tp, _ := r.bits(12)
		temp := (512.0 - 256.0/math.Pow(2, 10)) * float64(signExtend(tp, 12)) / 0x7ff
		return 4, ADSCMeteo{WindSpeedKt: float64(ws) / 2, WindDirInvalid: inv == 1, WindDirDeg: heading(wd, 9, 0xff, 7),
			TemperatureCels: temp}, nil
	case 17:
		if err := need(3); err != nil {
			return 0, nil, err
		}
		return 3, ADSCAirframe{ICAO: fmt.Sprintf("%02X%02X%02X", b[0], b[1], b[2])}, nil
	case 22:
		if err := need(8); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:8]}
		d, _ := r.bits(16)
		_, _ = r.bits(1)
		trk, _ := r.bits(12)
		alt, _ := r.bits(16)
		eta, _ := r.bits(14)
		return 8, ADSCProjection{DistanceNM: float64(d) / 8, TrackDeg: heading(trk, 12, 0x7ff, 10), AltFt: signExtend(alt, 16) * 4, ETASec: int(eta)}, nil
	case 23:
		if err := need(9); err != nil {
			return 0, nil, err
		}
		r := &bitReader{b: b[:9]}
		lat, _ := r.bits(21)
		lon, _ := r.bits(21)
		alt, _ := r.bits(16)
		eta, _ := r.bits(14)
		return 9, ADSCProjection{Lat: coord(lat, 21, 0xfffff, 19), Lon: coord(lon, 21, 0xfffff, 19), AltFt: signExtend(alt, 16) * 4, ETASec: int(eta)}, nil
	}
	return 0, nil, errors.New("unsupported tag")
}

func parseNoncompliance(b []byte) (int, any, error) {
	if len(b) < 2 {
		return 0, nil, errShort
	}
	n := ADSCNoncompliance{Contract: int(b[0])}
	count := int(b[1])
	used := 2
	rest := b[2:]
	for range count {
		if len(rest) < 2 {
			return 0, nil, errShort
		}
		g := ADSCNoncompGroup{Tag: int(rest[0]), Unrecognized: rest[1]&0x80 != 0, Unavail: rest[1]&0x40 != 0}
		step := 2
		if !g.Unrecognized && !g.Unavail {
			pc := int(rest[1] & 0xf)
			step += pc/2 + pc%2
			if len(rest) < step {
				return 0, nil, errShort
			}
			for i := range pc {
				g.Params = append(g.Params, int(rest[2+i/2]>>(uint((i+1)%2)*4))&0xf)
			}
		}
		n.Groups = append(n.Groups, g)
		rest = rest[step:]
		used += step
	}
	return used, n, nil
}

// signExtend turns the low n bits of v into a signed number.
func signExtend(v uint32, n int) int {
	s := int(v)
	if v&(1<<uint(n-1)) != 0 {
		s -= 1 << uint(n)
	}
	return s
}

// coord converts a signed fixed-point angle (latitude, longitude): the most
// significant bit is worth 90 degrees.
func coord(v uint32, n int, maxR float64, lsbShift int) float64 {
	r := float64(signExtend(v, n))
	return round7((180.0 - 90.0/math.Pow(2, float64(lsbShift))) * r / maxR)
}

// heading converts a heading, track or wind direction field: like a
// coordinate, negative results wrap to 360.
func heading(v uint32, n int, maxR float64, lsbShift int) float64 {
	d := coord(v, n, maxR, lsbShift)
	if d < 0 {
		d += 360
	}
	return d
}

func round7(v float64) float64 { return math.Round(v*1e7) / 1e7 }
