package apps

import (
	"strings"

	"github.com/jmceara/fd-datalink/apps/arinc622"
	"github.com/jmceara/fd-datalink/apps/miam"
	"github.com/jmceara/fd-datalink/message"
)

// Analysis is everything the application layer reads from one message. Each
// optional part is nil when the message does not carry it.
type Analysis struct {
	Category Category
	// Description is the label description in the requested language, empty
	// for a label that is not in the table.
	Description string
	Country     *Country
	Position    *Position
	Weather     []WeatherReport
	ARINC622    *arinc622.Result
	MIAM        *miam.Message
	Media       *MediaAdvisory
	OHMA        *OHMA
}

// Analyze runs the application layer over a message. lang is "en", "pt" or
// "es". It never panics, whatever the text.
func Analyze(m message.Message, lang string) Analysis {
	if m.App != "" {
		return analyzeBinary(m)
	}
	a := Analysis{Category: Classify(m), Description: Describe(m.Label, m.Sublabel, lang)}
	if c, ok := CountryOf(m.Registration); ok {
		a.Country = &c
	}
	if p, ok := ParsePosition(m); ok {
		a.Position = &p
	}
	text := m.Text
	if m.Label == "H1" {
		text = H1Body(text)
	}
	if m.Label == "SA" {
		if adv, ok := ParseMediaAdvisory(text); ok {
			a.Media = &adv
		}
		return a
	}
	if r, ok := arinc622.Decode(text, isUplink(m)); ok {
		a.ARINC622 = &r
		a.Category = CatATC
		if r.ADSC != nil && a.Position == nil {
			for _, t := range r.ADSC.Tags {
				if b, ok := t.Data.(arinc622.ADSCBasic); ok {
					a.Position = &Position{Lat: b.Lat, Lon: b.Lon, AltFt: b.AltFt, HasAlt: true, Format: "adsc"}
					break
				}
			}
		}
		if r.AFN != nil && r.AFN.HasPos && a.Position == nil {
			a.Position = &Position{Lat: r.AFN.Lat, Lon: r.AFN.Lon, Format: "afn"}
		}
	} else if mm, ok := miam.Parse(text); ok && (m.Label == "H1" || m.Label == "MA") && (mm.Core != nil || mm.File != nil) {
		// MIAM rides on labels H1 and MA only (as libacars reads it), which keeps short file frames ("A0123")
		// of other labels from being taken for MIAM.
		a.MIAM = &mm
	} else if m.Label == "H1" {
		if o, ok := ParseOHMA(text); ok {
			a.OHMA = &o
		}
	}
	a.Weather = ExtractWeather(text)
	if len(a.Weather) > 0 && a.Category == CatOther {
		a.Category = CatWeather
	}
	return a
}

// isUplink decides the CPDLC message set: the direction when known, else the
// label (AA and A6 are uplinks, BA and B6 downlinks).
func isUplink(m message.Message) bool {
	switch m.Direction {
	case message.DirUplink:
		return true
	case message.DirDownlink:
		return false
	}
	return m.Label == "AA" || m.Label == "A6"
}

// analyzeBinary reads a message of a VDL mode 2 application other than ACARS (an ATN application, or an XID that
// gave the aircraft's position): the link already decoded it, so only the category and the position are set.
func analyzeBinary(m message.Message) Analysis {
	a := Analysis{Category: CatATC}
	if m.App == "XID" || m.App == "HFDL" {
		a.Category = CatLink
	}
	if m.HasPos {
		f := strings.ToLower(strings.ReplaceAll(m.App, "-", ""))
		a.Position = &Position{Lat: m.Lat, Lon: m.Lon, AltFt: m.AltFt, HasAlt: m.HasAlt, Format: f}
	}
	return a
}
