package arinc622

import (
	"strconv"
	"strings"
)

// AFN is a decoded ATS facility notification (the logon of FANS-1/A): which
// aircraft, where it is and which data link applications it supports.
type AFN struct {
	// FlightID, Registration, ICAO (24-bit address, hex) and Time ("HHMMSS")
	// come from the contact segment.
	FlightID     string
	Registration string
	ICAO         string
	Time         string
	// Lat, Lon is the position when HasPos.
	Lat, Lon float64
	HasPos   bool
	// Apps are the applications offered ("ADS", "ATC") with their versions.
	Apps []AFNApp
	// Other lists the segments that were not understood, as received.
	Other []string
}

// AFNApp is an application and version of an AFN message.
type AFNApp struct {
	Name    string
	Version int
}

// ParseAFN reads the text of an AFN message (the part after "AFN"): segments
// introduced by "/", each starting with a three-letter tag: FMH (flight,
// registration, address, time), FPO (position), FCO (application and version).
func ParseAFN(text string) AFN {
	var a AFN
	for _, seg := range strings.Split(text, "/") {
		if len(seg) < 3 {
			continue
		}
		tag, body := seg[:3], seg[3:]
		switch tag {
		case "FMH":
			f := strings.Split(body, ",")
			if len(f) >= 4 {
				a.FlightID = f[0]
				a.Registration = strings.TrimLeft(f[1], ".")
				a.ICAO = f[2]
				a.Time = f[3]
				continue
			}
			a.Other = append(a.Other, seg)
		case "FPO":
			if lat, lon, ok := afnPosition(body); ok {
				a.Lat, a.Lon, a.HasPos = lat, lon, true
				continue
			}
			a.Other = append(a.Other, seg)
		case "FCO":
			f := strings.Split(body, ",")
			if len(f) == 2 {
				if v, err := strconv.Atoi(f[1]); err == nil {
					a.Apps = append(a.Apps, AFNApp{Name: f[0], Version: v})
					continue
				}
			}
			a.Other = append(a.Other, seg)
		default:
			a.Other = append(a.Other, seg)
		}
	}
	return a
}

// afnPosition reads "S22246W047344,1": hemisphere, degrees, minutes and tenths.
func afnPosition(s string) (lat, lon float64, ok bool) {
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	if len(s) != 13 || (s[0] != 'N' && s[0] != 'S') || (s[6] != 'E' && s[6] != 'W') {
		return 0, 0, false
	}
	num := func(x string) (int, bool) {
		n, err := strconv.Atoi(x)
		return n, err == nil && x[0] >= '0' && x[0] <= '9'
	}
	ld, ok1 := num(s[1:3])
	lm, ok2 := num(s[3:6])
	od, ok3 := num(s[7:10])
	om, ok4 := num(s[10:13])
	if !(ok1 && ok2 && ok3 && ok4) || ld > 90 || od > 180 || lm > 599 || om > 599 {
		return 0, 0, false
	}
	lat = round7(float64(ld) + float64(lm)/600)
	lon = round7(float64(od) + float64(om)/600)
	if s[0] == 'S' {
		lat = -lat
	}
	if s[6] == 'W' {
		lon = -lon
	}
	return lat, lon, true
}
