package atn

import (
	"fmt"

	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// ADS-C over the ATN is version 2 of the application (ATN Baseline 2): demand, event and periodic contracts and
// their reports, with the projected and extended projected profiles. A unit is a protected PDU whose "aDSMessage"
// bit string holds one more PER value; which type it is follows from the kind of PDU.
var adscInnerTypes = map[string]string{
	"aDS-report-PDU":                   "ADSReport",
	"aDS-accepted-PDU":                 "ADSAccept",
	"aDS-rejected-PDU":                 "ADSReject",
	"aDS-ncn-PDU":                      "ADSNonCompliance",
	"aDS-positive-acknowledgement-PDU": "ADSPositiveAcknowledgement",
	"aDS-contract-PDU":                 "ADSRequestContract",
}

// adscReg holds the ADS-C descriptions, set when the package starts.
var adscReg *per.Registry

// adscInner decodes the message inside an ADS-C PDU; nil for the PDUs that carry none (cancels, aborts). It fails
// when the bit string is not exactly one message.
func adscInner(v *per.Value) (*per.Value, error) {
	msg := findKid(v, "aDSMessage")
	if msg == nil {
		return nil, nil
	}
	name := ""
	for alt, t := range adscInnerTypes {
		if findKid(v, alt) != nil {
			name = t
			break
		}
	}
	if name == "" {
		return nil, nil
	}
	m, n, err := per.Decode(adscReg.Get(name), msg.Bits)
	if err != nil {
		return nil, err
	}
	if n != msg.NBits {
		return nil, fmt.Errorf("ADS-C message: %d bits read of %d", n, msg.NBits)
	}
	m.Name = name
	return m, nil
}

// adscPosition reads where a report says the aircraft is.
func adscPosition(a *APDU) *Position {
	r := findType(a.Message, "ADSDataReport")
	if r == nil {
		return nil
	}
	p3 := r.Kid("position")
	if p3 == nil {
		return nil
	}
	lat, ok1 := adscDegrees(p3.Kid("latitude"))
	lon, ok2 := adscDegrees(p3.Kid("longitude"))
	if !ok1 || !ok2 || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return nil
	}
	p := &Position{Lat: round6(lat), Lon: round6(lon), Source: "ADS-C report"}
	if l := p3.Kid("level"); l != nil {
		p.AltFt, p.HasAlt = int(l.Int)*10, true
	}
	return p
}

// adscDegrees reads a version 2 latitude or longitude: direction, degrees, minutes and tenths of seconds.
func adscDegrees(v *per.Value) (float64, bool) {
	if v == nil {
		return 0, false
	}
	dir, d, m, s := v.Kid("direction"), v.Kid("degrees"), v.Kid("minutes"), v.Kid("seconds")
	if dir == nil || d == nil || m == nil || s == nil {
		return 0, false
	}
	deg := float64(d.Int) + float64(m.Int)/60 + float64(s.Int)/36000
	if dir.Str == "south" || dir.Str == "west" {
		deg = -deg
	}
	return deg, true
}
