package hfdl

import (
	"strings"

	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/message"
)

// App is the Message.App of the aircraft reports of HFDL (performance and frequency data).
const App = "HFDL"

// Messages turns the segment into datalink messages: each ACARS block (Mode HFDL, the aircraft address when known,
// left to the application layer like every ACARS message) and each aircraft report (performance data, frequency
// data) as a message of App HFDL with the report as text. A report gives the message a position only when the
// aircraft's address is known and the report is at most MaxReportAge from the reception.
func (dd *Decoded) Messages(meta message.Meta) []message.Message {
	if dd.MPDU == nil {
		return nil
	}
	var out []message.Message
	for i := range dd.Units {
		u := &dd.Units[i]
		if u.ACARS != nil {
			out = append(out, *u.ACARS)
			continue
		}
		h := u.HFNPDU
		if h == nil {
			continue
		}
		var p *hfnpdu.Position
		switch {
		case h.Performance != nil:
			p = &h.Performance.Position
		case h.Frequency != nil:
			p = &h.Frequency.Position
		default:
			continue
		}
		m := message.Message{Time: meta.Time, Mode: message.ModeHFDL, Direction: message.DirDownlink, Flight: p.FlightID,
			App: App, FreqHz: meta.FreqHz, Channel: meta.Channel, Origin: meta.Origin, Station: meta.Station, Blocks: 1,
			Copies: 1}
		if dd.MPDU.Uplink {
			m.Direction = message.DirUplink
		}
		var b strings.Builder
		u.write(&b, dd.Table, dd.MPDU.Uplink)
		m.Text = strings.TrimRight(b.String(), "\n")
		if u.HasICAO {
			m.ICAO = icaoText(u.ICAO)
			if Fresh(p.Seconds, meta.Time) && p.Lat >= -90 && p.Lat <= 90 {
				m.Lat, m.Lon, m.HasPos = p.Lat, p.Lon, true
			}
		}
		if len(m.Text) > message.MaxText {
			m.Text = m.Text[:message.MaxText]
		}
		out = append(out, m)
	}
	return out
}
