// Package atn reads the upper layers of the Aeronautical Telecommunication Network carried by a transport
// connection: the short-form session (ITU-T X.225 with its efficiency amendment) and presentation (X.226) units,
// the association control (X.227 ACSE) and the air-ground applications Context Management (CM) and
// Controller-Pilot Data Link Communications (CPDLC, protected mode and plain), all in the unaligned Packed Encoding
// Rules. The type descriptions come from the ASN.1 module texts of ICAO Doc 9705 (internal/asn1gen); the reader
// is the generic one of the per package.
package atn

import (
	"fmt"
	"math"
	"strings"

	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// The registries of the three module groups (names repeat between them: Time is not the same in CM and CPDLC).
var (
	ulcsReg, cmReg, cpdlcReg *per.Registry
	linkErr                  error
)

func init() {
	ulcsReg, cmReg, cpdlcReg = per.NewRegistry(), per.NewRegistry(), per.NewRegistry()
	ulcsReg.Add(ulcsTypes()...)
	cmReg.Add(cmTypes()...)
	cpdlcReg.Add(cpdlcTypes()...)
	for _, r := range []*per.Registry{ulcsReg, cmReg, cpdlcReg} {
		if err := r.Link(); err != nil && linkErr == nil {
			linkErr = err
		}
	}
	for _, r := range adscRegistries() {
		if err := r.Link(); err != nil && linkErr == nil {
			linkErr = err
		}
	}
}

// Registry returns the type descriptions of a module group: "ulcs" (presentation and ACSE), "cm", "cpdlc" or
// "adsc"; nil for another name. Writers of test vectors encode with them.
func Registry(module string) *per.Registry {
	switch module {
	case "ulcs":
		return ulcsReg
	case "cm":
		return cmReg
	case "cpdlc":
		return cpdlcReg
	case "adsc":
		return adscReg
	}
	return nil
}

// Ready reports whether the type descriptions linked; Decode refuses to work otherwise.
func Ready() error { return linkErr }

// Position is where an application message says the aircraft is.
type Position struct {
	Lat, Lon float64
	// AltFt is the level in feet when the message gives one (HasAlt).
	AltFt  int
	HasAlt bool
	// Source names the message element it came from: "CPDLC position report", "ADS-C basic report".
	Source string
}

// format renders the values that read better as one line: positions, dates and times, levels, addresses.
func format(v *per.Value) (string, bool) {
	switch v.T.TypeName() {
	case "Latitude", "Longitude":
		if d, ok := degrees(v); ok {
			return coord(d, v.T.TypeName() == "Latitude"), true
		}
	case "LatitudeLongitude":
		lat, ok1 := degrees(v.Kid("latitude"))
		lon, ok2 := degrees(v.Kid("longitude"))
		if ok1 && ok2 {
			return coord(lat, true) + " " + coord(lon, false), true
		}
	case "Time":
		h, m := v.Kid("hours"), v.Kid("minutes")
		if h != nil && m != nil {
			return fmt.Sprintf("%02d:%02d", h.Int, m.Int), true
		}
	case "Timehhmmss":
		hm, s := v.Kid("hoursminutes"), v.Kid("seconds")
		if t, ok := format(hm); ok && s != nil {
			return fmt.Sprintf("%s:%02d", t, s.Int), true
		}
	case "Date":
		y, mo, d := v.Kid("year"), v.Kid("month"), v.Kid("day")
		if y != nil && mo != nil && d != nil {
			return fmt.Sprintf("%04d-%02d-%02d", y.Int, mo.Int, d.Int), true
		}
	case "DateTime", "DateTimeGroup":
		d, t := v.Kid("date"), v.Kid("time")
		if t == nil {
			t = v.Kid("timehhmmss")
		}
		ds, ok1 := format(d)
		ts, ok2 := format(t)
		if ok1 && ok2 {
			return ds + " " + ts + " UTC", true
		}
	case "LevelType":
		if len(v.Kids) == 1 {
			k := v.Kids[0]
			switch k.Name {
			case "levelFlightLevel":
				return fmt.Sprintf("FL%03d", k.Int), true
			case "levelFlightLevelMetric":
				return fmt.Sprintf("S%04d (metric flight level, tens of metres)", k.Int), true
			}
		}
	}
	if (v.Name == "aRS" || v.Name == "aircraftAddress" || v.T.TypeName() == "AircraftAddress") && v.NBits == 24 && len(v.Bits) == 3 {
		return fmt.Sprintf("%02X%02X%02X", v.Bits[0], v.Bits[1], v.Bits[2]), true
	}
	return "", false
}

// coord writes degrees as "48.1235 N".
func coord(d float64, lat bool) string {
	h := "N"
	if lat && d < 0 {
		h = "S"
	}
	if !lat {
		h = "E"
		if d < 0 {
			h = "W"
		}
	}
	return fmt.Sprintf("%.4f %s", math.Abs(d), h)
}

// degrees reads a Latitude or Longitude value (CPDLC: a type of degrees, minutes or seconds and a direction) as
// signed degrees.
func degrees(v *per.Value) (float64, bool) {
	if v == nil || len(v.Kids) < 2 {
		return 0, false
	}
	typ, dir := v.Kids[0], v.Kids[1]
	if len(typ.Kids) != 1 {
		return 0, false
	}
	k := typ.Kids[0]
	var d float64
	switch {
	case strings.HasSuffix(k.Name, "Degrees"):
		d = float64(k.Int) / 1000
	case strings.HasSuffix(k.Name, "DegreesMinutes"):
		if len(k.Kids) != 2 {
			return 0, false
		}
		d = float64(k.Kids[0].Int) + float64(k.Kids[1].Int)/100/60
	case strings.HasSuffix(k.Name, "DMS"):
		if len(k.Kids) != 3 {
			return 0, false
		}
		d = float64(k.Kids[0].Int) + float64(k.Kids[1].Int)/60 + float64(k.Kids[2].Int)/3600
	default:
		return 0, false
	}
	if dir.Str == "south" || dir.Str == "west" {
		d = -d
	}
	return d, true
}
