package apps

import (
	"strings"

	"git.jonis.com.br/jmaurin/fd-datalink/apps/arinc622"
	"git.jonis.com.br/jmaurin/fd-datalink/apps/miam"
	"git.jonis.com.br/jmaurin/fd-datalink/message"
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
}

// Analyze runs the application layer over a message. lang is "en", "pt" or
// "es". It never panics, whatever the text.
func Analyze(m message.Message, lang string) Analysis {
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
	} else if mm, ok := miam.Parse(text); ok && strings.HasPrefix(text, "T") && mm.Core != nil {
		a.MIAM = &mm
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
