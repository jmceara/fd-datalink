package vdl2

import (
	"fmt"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// Messages turns what the frame carried above the link, other than ACARS, into messages: one per ATN application
// unit (CM, CPDLC, ADS-C) and one for an XID frame that gives the aircraft's position. The messages carry the
// aircraft's address, the flight when the unit names it, and the position in binary form. ACARS blocks are not
// among them (Decoded.ACARS is).
func (dd *Decoded) Messages(meta message.Meta) []message.Message {
	f := dd.Frame
	base := message.Message{
		Time: meta.Time, Mode: message.ModeVDL2, FreqHz: meta.FreqHz, Channel: meta.Channel,
		Origin: meta.Origin, Station: meta.Station, Blocks: 1,
	}
	switch {
	case f.Src.Type == avlc.TypeAircraft:
		base.Direction, base.ICAO = message.DirDownlink, fmt.Sprintf("%06X", f.Src.Addr)
	case f.Dst.Type == avlc.TypeAircraft:
		base.Direction, base.ICAO = message.DirUplink, fmt.Sprintf("%06X", f.Dst.Addr)
	default:
		return nil
	}
	var out []message.Message
	if dd.XID != nil && base.Direction == message.DirDownlink {
		if l, ok := dd.XID.AircraftLocation(); ok && l.Lat >= -90 && l.Lat <= 90 && l.Lon >= -180 && l.Lon <= 180 {
			m := base
			m.App, m.Text = "XID", "XID: "+dd.XIDKind()
			for _, p := range dd.XID.Params {
				m.Text += fmt.Sprintf("\n %s: %s", p.Name(), p.Text())
			}
			m.Lat, m.Lon, m.HasPos = l.Lat, l.Lon, true
			m.AltFt, m.HasAlt = l.AltFt, true
			m.Text = printable(m.Text)
			out = append(out, m)
		}
	}
	if dd.Packet == nil {
		return out
	}
	for _, t := range dd.Packet.TPDUs {
		a := t.APDU
		if a == nil || a.App == "" {
			continue
		}
		m := base
		m.App, m.Flight = a.App, sanitize(a.Flight)
		m.Text = a.Summary() + "\n" + a.Text()
		if len(m.Text) > message.MaxText {
			m.Text = m.Text[:message.MaxText]
		}
		if p := a.Position; p != nil {
			m.Lat, m.Lon, m.HasPos = p.Lat, p.Lon, true
			m.AltFt, m.HasAlt = p.AltFt, p.HasAlt
		}
		out = append(out, m)
	}
	return out
}

// sanitize keeps the printable ASCII of a flight identification, at most 8 characters.
func sanitize(s string) string {
	b := make([]byte, 0, 8)
	for i := 0; i < len(s) && len(b) < 8; i++ {
		if c := s[i]; c > ' ' && c < 0x7F {
			b = append(b, c)
		}
	}
	return string(b)
}

// printable keeps printable ASCII and line breaks (other octets become '.'), at most message.MaxText characters.
func printable(s string) string {
	if len(s) > message.MaxText {
		s = s[:message.MaxText]
	}
	b := []byte(s)
	for i, c := range b {
		if c != '\n' && (c < ' ' || c >= 0x7F) {
			b[i] = '.'
		}
	}
	return string(b)
}
