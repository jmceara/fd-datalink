package apps

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// EventKind names what a flight event is.
type EventKind string

// Event kinds. Out, off, on and in are the OOOI times (gate departure, takeoff, landing, gate arrival).
const (
	EventOut         EventKind = "out"
	EventOff         EventKind = "off"
	EventOn          EventKind = "on"
	EventIn          EventKind = "in"
	EventETA         EventKind = "eta"
	EventFuel        EventKind = "fuel"
	EventMaintenance EventKind = "maintenance"
)

// EventKinds lists every kind, in the order of a flight.
var EventKinds = []EventKind{EventOut, EventOff, EventOn, EventIn, EventETA, EventFuel, EventMaintenance}

// FlightEvent is one event of a flight read from a message.
type FlightEvent struct {
	Kind EventKind
	// At is the time of the event in UTC: the reported clock time placed on the day of the message (an OOOI time
	// is in the past of the message, an ETA in its future). For fuel and maintenance it is the message time.
	At time.Time
	// Clock is the time as reported ("HH:MM"), empty for fuel and maintenance.
	Clock string
	// Value is the fuel on board (digits, in the unit the airline uses) or the first line of a maintenance
	// report; empty for the times.
	Value string
	// Origin and Dest are the ICAO airports of the report, when it names them.
	Origin, Dest string
}

// Bounds of what is read from a message.
const (
	maxEvents     = 8
	maxEventValue = 80
)

var (
	// reportHeader is the first line of an airline report: a four-character code, the report name (OUTRP, OFFRP,
	// ONRP, INRP, POSRPT), the flight number and the route "ORIG/DEST".
	reportHeader = regexp.MustCompile(`^\s*[0-9A-Z]{4}\s+(OUT|OFF|ON|IN|POS)RPT?\b`)
	route        = regexp.MustCompile(`\b([A-Z]{4})/([A-Z]{4})\b`)
	etaFree      = regexp.MustCompile(`\bETA ?([0-2][0-9]):?([0-5][0-9])\b`)
)

// FlightEvents reads the events of a flight from a downlink: OOOI times, estimated time of arrival, fuel on
// board and maintenance reports. Formats read, each as seen on the air or as publicly documented:
//
//   - Labels QP, QQ, QR, QS (ARINC 620 OOOI reports): origin and destination (four letters each) then the time
//     "HHMM". The layout follows the public description of these labels in acars-decoder (MIT); not yet seen in
//     the test corpus.
//   - Airline reports with a header "NNNN OUTRP|OFFRP|ONRP|INRP|POSRPT flight/day ORIG/DEST .REG" and fields
//     separated by "/" or line breaks: OT (out), OF (off), ON (on), IN (in), ETA or TA (arrival), FOB, FO or F
//     (fuel). Read from real traffic; ONRP and INRP are read like OUTRP and OFFRP, by analogy.
//   - "ETA HHMM" or "ETAHHMM" anywhere in company and position messages ("ETA RPT", gate requests).
//   - Label H1, sublabel CF (central fault display, ARINC 620 terminal addressing): a maintenance event.
//
// An OOOI report repeats earlier times (an OFFRP carries the out time again): only the time the report is named
// after becomes an event. Nothing is returned for uplinks. It never panics, whatever the text.
func FlightEvents(m message.Message) []FlightEvent {
	if m.Direction == message.DirUplink || m.App != "" {
		return nil
	}
	text := m.Text
	if m.Label == "H1" {
		text = H1Body(text)
		if m.Sublabel == "CF" {
			if v := firstLine(text); v != "" {
				return []FlightEvent{{Kind: EventMaintenance, At: m.Time, Value: v}}
			}
			return nil
		}
	}
	if k, ok := qLabels[m.Label]; ok {
		if ev, ok := parseQReport(text, k, m.Time); ok {
			return []FlightEvent{ev}
		}
		return nil
	}
	var out []FlightEvent
	if h := reportHeader.FindStringSubmatch(text); h != nil {
		out = parseAirlineReport(text, h[1], m.Time)
	}
	if !hasKind(out, EventETA) {
		switch Classify(m) {
		case CatCompany, CatPosition, CatOOOI:
			if s := etaFree.FindStringSubmatch(text); s != nil {
				if ev, ok := clockEvent(EventETA, s[1]+s[2], m.Time); ok {
					out = append(out, ev)
				}
			}
		}
	}
	if len(out) > maxEvents {
		out = out[:maxEvents]
	}
	return out
}

// qLabels are the ARINC 620 OOOI labels.
var qLabels = map[string]EventKind{"QP": EventOut, "QQ": EventOff, "QR": EventOn, "QS": EventIn}

// parseQReport reads "ORIGDESTHHMM" at the start of a QP..QS text.
func parseQReport(text string, k EventKind, ref time.Time) (FlightEvent, bool) {
	t := strings.TrimSpace(text)
	if len(t) < 12 || !isUpperAlpha(t[:8]) {
		return FlightEvent{}, false
	}
	ev, ok := clockEvent(k, t[8:12], ref)
	if !ok {
		return FlightEvent{}, false
	}
	ev.Origin, ev.Dest = t[:4], t[4:8]
	return ev, true
}

// reportKinds maps the report name of the header to the OOOI time it is named after.
var reportKinds = map[string]EventKind{"OUT": EventOut, "OFF": EventOff, "ON": EventOn, "IN": EventIn}

// oooiFields maps a field name of an airline report to the OOOI time it carries.
var oooiFields = map[string]EventKind{"OT": EventOut, "OF": EventOff, "ON": EventOn, "IN": EventIn}

// parseAirlineReport reads the fields of an OUTRP/OFFRP/ONRP/INRP/POSRPT report. name is the report name without
// "RP" ("OUT", "OFF", "ON", "IN", "POS").
func parseAirlineReport(text, name string, ref time.Time) []FlightEvent {
	first := firstLine(text)
	var orig, dest string
	if r := route.FindStringSubmatch(first); r != nil {
		orig, dest = r[1], r[2]
	}
	own := reportKinds[name]
	var out []FlightEvent
	body := text[len(first):]
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		body = text[i:]
	}
	for _, tok := range strings.FieldsFunc(body, func(r rune) bool { return r == '/' || r == '\r' || r == '\n' }) {
		f := strings.Fields(tok)
		if len(f) < 2 {
			continue
		}
		key, val := f[0], f[len(f)-1]
		switch {
		case oooiFields[key] != "" && oooiFields[key] == own:
			if ev, ok := clockEvent(own, val, ref); ok && !hasKind(out, own) {
				out = append(out, ev)
			}
		case key == "ETA" || key == "TA":
			if ev, ok := clockEvent(EventETA, val, ref); ok && !hasKind(out, EventETA) {
				out = append(out, ev)
			}
		case key == "FOB" || key == "FO" || (key == "F" && own != ""):
			if v, ok := fuelValue(val); ok && !hasKind(out, EventFuel) {
				out = append(out, FlightEvent{Kind: EventFuel, At: ref, Value: v})
			}
		}
		if len(out) >= maxEvents {
			break
		}
	}
	for i := range out {
		out[i].Origin, out[i].Dest = orig, dest
	}
	return out
}

// clockEvent reads "HHMM", "HH:MM" or "HH:MM.s" and places it in time around ref.
func clockEvent(k EventKind, s string, ref time.Time) (FlightEvent, bool) {
	s = strings.ReplaceAll(s, ":", "")
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	if len(s) != 4 || !isDigits(s) {
		return FlightEvent{}, false
	}
	hh, _ := strconv.Atoi(s[:2])
	mm, _ := strconv.Atoi(s[2:])
	if hh > 23 || mm > 59 {
		return FlightEvent{}, false
	}
	return FlightEvent{Kind: k, Clock: s[:2] + ":" + s[2:], At: placeClock(ref, hh, mm, k == EventETA)}, true
}

// placeClock puts a reported clock time on a day: an estimate within two hours before and 22 hours after ref, a
// past event on the last day that is not more than an hour after ref. A zero ref gives the clock
// on day zero.
func placeClock(ref time.Time, hh, mm int, future bool) time.Time {
	if ref.IsZero() {
		return time.Date(1, 1, 1, hh, mm, 0, 0, time.UTC)
	}
	r := ref.UTC()
	c := time.Date(r.Year(), r.Month(), r.Day(), hh, mm, 0, 0, time.UTC)
	if future {
		switch {
		case c.Before(r.Add(-2 * time.Hour)):
			c = c.Add(24 * time.Hour)
		case c.After(r.Add(22 * time.Hour)):
			c = c.Add(-24 * time.Hour)
		}
		return c
	}
	if c.After(r.Add(time.Hour)) {
		c = c.Add(-24 * time.Hour)
	}
	return c
}

// fuelValue keeps the digits of a fuel quantity ("N014730" is 14730); at most seven digits.
func fuelValue(s string) (string, bool) {
	s = strings.TrimPrefix(s, "N")
	if s == "" || len(s) > 7 {
		return "", false
	}
	if !isDigits(s) {
		return "", false
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		s = "0"
	}
	return s, true
}

// firstLine returns the first non-empty line of s, trimmed, with only printable ASCII, at most maxEventValue
// characters.
func firstLine(s string) string {
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\r' || r == '\n' }) {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		b := make([]byte, 0, len(l))
		for i := 0; i < len(l) && len(b) < maxEventValue; i++ {
			if c := l[i]; c >= ' ' && c < 0x7F {
				b = append(b, c)
			}
		}
		return string(b)
	}
	return ""
}

func hasKind(evs []FlightEvent, k EventKind) bool {
	for _, e := range evs {
		if e.Kind == k {
			return true
		}
	}
	return false
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isUpperAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

// FlightKey names the flight a message belongs to: the aircraft (the registration without its leading dot, or
// the ICAO address when there is no registration), an underscore and the flight identifier (which may be empty).
// Only letters, digits and "-" are kept. It is empty when the message names no aircraft.
func FlightKey(m message.Message) string {
	ac := keyPart(strings.TrimLeft(m.Registration, "."))
	if ac == "" {
		ac = keyPart(m.ICAO)
	}
	if ac == "" {
		return ""
	}
	return ac + "_" + keyPart(m.Flight)
}

// keyPart keeps the upper-case letters, digits and "-" of s, at most 16 characters.
func keyPart(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s) && len(b) < 16; i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			b = append(b, c)
		}
	}
	return string(b)
}
