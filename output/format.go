package output

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
)

// The formats of an output.
const (
	FormatAcarsdec    = "acarsdec"
	FormatJSON        = "json"
	FormatText        = "text"
	FormatBaseStation = "basestation"
)

// renderer writes messages and frames in the format of one output.
type renderer struct {
	format string
	o      config.Output
	loc    *time.Location
	// lookup gives the aircraft data for json and text; nil when none.
	lookup aircraft.Lookup
}

func newRenderer(o config.Output, lookup aircraft.Lookup) renderer {
	f := o.Format
	if f == "" || o.Type == "airframes" {
		f = FormatAcarsdec
	}
	loc := time.Local
	if o.UTC {
		loc = time.UTC
	}
	return renderer{format: f, o: o, loc: loc, lookup: lookup}
}

// ext is the file name extension of the format.
func (r renderer) ext() string {
	switch r.format {
	case FormatText:
		return ".txt"
	case FormatBaseStation:
		return ".sbs"
	}
	return ".jsonl"
}

// message renders one message, nil when this format has nothing to say about it. stationID is sent as is.
func (r renderer) message(m message.Message, stationID string) []byte {
	switch r.format {
	case FormatJSON:
		return messageJSON(m, stationID, r.info(m.ICAO))
	case FormatText:
		return r.messageText(m, stationID)
	case FormatBaseStation:
		return r.baseStation(m)
	}
	// acarsdec: the messages of the ATN applications, the HFDL reports and the XID positions of VDL mode 2
	// (Message.App set) are not ACARS and have no form in that dialect.
	if m.App != "" {
		return nil
	}
	return AcarsdecJSON(m, stationID)
}

// frame renders one link frame, nil when the output does not take frames or this one.
func (r renderer) frame(f engine.Frame, stationID string) []byte {
	if !r.o.IncludeFrames || !f.OK && !r.o.IncludeCorrupted {
		return nil
	}
	switch r.format {
	case FormatJSON:
		return frameJSON(f, stationID)
	case FormatText:
		return r.frameText(f, stationID)
	}
	return nil
}

func (r renderer) info(icao string) *aircraft.Info {
	if r.lookup == nil || icao == "" {
		return nil
	}
	if i, ok := r.lookup(icao); ok {
		return &i
	}
	return nil
}

// ---- json: every message with what was decoded ----

type positionJSON struct {
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	AltFt *int    `json:"alt_ft,omitempty"`
}

type messageWire struct {
	Kind      string         `json:"kind"` // "message"
	Timestamp float64        `json:"timestamp"`
	Time      string         `json:"time"`
	StationID string         `json:"station_id,omitempty"`
	Mode      string         `json:"mode"`
	Freq      float64        `json:"freq"`
	Channel   int            `json:"channel"`
	Level     float64        `json:"level"`
	Corrected int            `json:"corrected,omitempty"`
	Direction string         `json:"direction"`
	Remote    string         `json:"remote,omitempty"`
	App       string         `json:"app,omitempty"`
	ICAO      string         `json:"icao,omitempty"`
	Tail      string         `json:"tail,omitempty"`
	Flight    string         `json:"flight,omitempty"`
	Label     string         `json:"label,omitempty"`
	Sublabel  string         `json:"sublabel,omitempty"`
	MsgNo     string         `json:"msgno,omitempty"`
	BlockID   string         `json:"block_id,omitempty"`
	Ack       string         `json:"ack,omitempty"`
	More      bool           `json:"more,omitempty"`
	Blocks    int            `json:"blocks,omitempty"`
	Partial   bool           `json:"incomplete,omitempty"`
	Text      string         `json:"text,omitempty"`
	Position  *positionJSON  `json:"position,omitempty"`
	Aircraft  *aircraft.Info `json:"aircraft,omitempty"`
}

func chr(b byte) string {
	if b == 0 {
		return ""
	}
	return string(rune(b))
}

func messageJSON(m message.Message, stationID string, info *aircraft.Info) []byte {
	w := messageWire{Kind: "message", Timestamp: float64(m.Time.UnixMilli()) / 1000, Time: m.Time.UTC().Format(time.RFC3339Nano),
		StationID: stationID, Mode: m.Mode.String(), Freq: round(m.FreqHz/1e6, 6), Channel: m.Channel, Level: round(m.LevelDB, 1),
		Corrected: m.Corrected, Direction: m.Direction.String(), App: m.App, ICAO: m.ICAO, Tail: m.Registration, Flight: m.Flight,
		Label: m.Label, Sublabel: m.Sublabel, MsgNo: m.MsgNo, BlockID: chr(m.BlockID), Ack: chr(m.Ack), More: m.MoreToCome,
		Blocks: m.Blocks, Partial: m.Incomplete, Text: m.Text, Aircraft: info}
	if m.Origin == message.OriginRemote {
		w.Remote = m.Station
	}
	if m.HasPos {
		w.Position = &positionJSON{Lat: round(m.Lat, 6), Lon: round(m.Lon, 6)}
		if m.HasAlt {
			a := m.AltFt
			w.Position.AltFt = &a
		}
	}
	b, err := json.Marshal(w)
	if err != nil { // a NaN somewhere: send what is sure
		w.Level, w.Position = 0, nil
		b, _ = json.Marshal(w)
	}
	return b
}

type frameWire struct {
	Kind      string  `json:"kind"` // "frame"
	Timestamp float64 `json:"timestamp"`
	Time      string  `json:"time"`
	StationID string  `json:"station_id,omitempty"`
	Mode      string  `json:"mode"`
	Freq      float64 `json:"freq"`
	Channel   int     `json:"channel"`
	Level     float64 `json:"level"`
	SNR       float64 `json:"snr,omitempty"`
	OffsetHz  float64 `json:"offset_hz,omitempty"`
	Rate      string  `json:"rate,omitempty"`
	Direction string  `json:"direction"`
	Remote    string  `json:"remote,omitempty"`
	OK        bool    `json:"ok"`
	Summary   string  `json:"summary,omitempty"`
	Text      string  `json:"text,omitempty"`
	Raw       string  `json:"raw"`
}

func direction(uplink bool) string {
	if uplink {
		return message.DirUplink.String()
	}
	return message.DirDownlink.String()
}

func frameJSON(f engine.Frame, stationID string) []byte {
	w := frameWire{Kind: "frame", Timestamp: float64(f.Time.UnixMilli()) / 1000, Time: f.Time.UTC().Format(time.RFC3339Nano),
		StationID: stationID, Mode: f.Mode.String(), Freq: round(f.FreqHz/1e6, 6), Channel: f.Channel, Level: round(f.LevelDB, 1),
		SNR: round(f.SNRdB, 1), OffsetHz: round(f.OffsetHz, 1), Rate: f.Rate, Direction: direction(f.Uplink), Remote: f.Station,
		OK: f.OK, Summary: f.Summary, Text: f.Text, Raw: hex.EncodeToString(f.Raw)}
	b, _ := json.Marshal(w) // every float went through round
	return b
}

// ---- text: for reading, one record per message, a blank line after it ----

func (r renderer) stamp(t time.Time) string {
	layout := "2006-01-02 15:04:05"
	if r.o.Milliseconds {
		layout += ".000"
	}
	return t.In(r.loc).Format(layout + " MST")
}

func freqText(hz float64) string {
	if hz < 30e6 {
		return strconv.FormatFloat(hz/1e3, 'f', 1, 64) + " kHz"
	}
	return strconv.FormatFloat(hz/1e6, 'f', 3, 64) + " MHz"
}

func (r renderer) head(b *strings.Builder, t time.Time, hz float64, level float64, stationID, remote string) {
	fmt.Fprintf(b, "[%s] [%s] [%.1f dB]", r.stamp(t), freqText(hz), level)
	if stationID != "" {
		fmt.Fprintf(b, " [%s]", stationID)
	}
	if remote != "" {
		fmt.Fprintf(b, " [remote %s]", remote)
	}
}

func (r renderer) messageText(m message.Message, stationID string) []byte {
	var b strings.Builder
	remote := ""
	if m.Origin == message.OriginRemote {
		remote = m.Station
	}
	r.head(&b, m.Time, m.FreqHz, m.LevelDB, stationID, remote)
	fmt.Fprintf(&b, " %s %s", strings.ToUpper(m.Mode.String()), m.Direction)
	if m.App != "" {
		b.WriteString(" " + m.App)
	}
	b.WriteByte('\n')
	var ids []string
	for _, kv := range [][2]string{{"Reg", m.Registration}, {"Flight", m.Flight}, {"ICAO", m.ICAO}} {
		if kv[1] != "" {
			ids = append(ids, kv[0]+": "+kv[1])
		}
	}
	if info := r.info(m.ICAO); info != nil {
		for _, kv := range [][2]string{{"Type", first(info.TypeCode, info.Type)}, {"Operator", info.Operator}, {"Owner", info.Owner}} {
			if kv[1] != "" {
				ids = append(ids, kv[0]+": "+kv[1])
			}
		}
		if m.Registration == "" && info.Registration != "" {
			ids = append([]string{"Reg: " + info.Registration}, ids...)
		}
	}
	if len(ids) > 0 {
		b.WriteString(strings.Join(ids, "  ") + "\n")
	}
	var block []string
	for _, kv := range [][2]string{{"Label", m.Label}, {"Sublabel", m.Sublabel}, {"MsgNo", m.MsgNo}, {"Block", chr(m.BlockID)}, {"Ack", chr(m.Ack)}} {
		if kv[1] != "" {
			block = append(block, kv[0]+": "+kv[1])
		}
	}
	if m.Blocks > 1 {
		block = append(block, "Blocks: "+strconv.Itoa(m.Blocks))
	}
	if m.Incomplete {
		block = append(block, "INCOMPLETE")
	}
	if len(block) > 0 {
		b.WriteString(strings.Join(block, "  ") + "\n")
	}
	if p := m.PosText(); p != "" {
		b.WriteString("Position: " + p + "\n")
	}
	if m.Text != "" {
		text, _ := message.Pretty(m.Text)
		b.WriteString(strings.TrimRight(text, "\r\n") + "\n")
	}
	return []byte(b.String())
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (r renderer) frameText(f engine.Frame, stationID string) []byte {
	var b strings.Builder
	r.head(&b, f.Time, f.FreqHz, f.LevelDB, stationID, f.Station)
	fmt.Fprintf(&b, " %s frame %s", strings.ToUpper(f.Mode.String()), direction(f.Uplink))
	if f.Rate != "" {
		fmt.Fprintf(&b, ", %s, SNR %.1f dB, offset %+.1f Hz", f.Rate, f.SNRdB, f.OffsetHz)
	}
	if !f.OK {
		b.WriteString(", CHECK FAILED")
	}
	b.WriteByte('\n')
	if f.Text != "" {
		b.WriteString(strings.TrimRight(f.Text, "\r\n") + "\n")
	}
	b.WriteString(strings.ToUpper(hex.EncodeToString(f.Raw)) + "\n")
	return []byte(b.String())
}

// ---- basestation: an SBS MSG,3 line per position with an address ----

func (r renderer) baseStation(m message.Message) []byte {
	if !m.HasPos || len(m.ICAO) != 6 {
		return nil
	}
	t := m.Time.In(r.loc)
	d, c := t.Format("2006/01/02"), t.Format("15:04:05.000")
	alt := ""
	if m.HasAlt {
		alt = strconv.Itoa(m.AltFt)
	}
	squawk := ""
	if r.o.FreqAsSquawk {
		squawk = strconv.FormatInt(int64(m.FreqHz/1e3+0.5), 10)
	}
	// MSG,3,session,aircraft,hex,flight id,generated date,time,logged date,time,callsign,altitude,ground speed,track,
	// lat,lon,vertical rate,squawk,alert,emergency,spi,on ground; CR LF ends it (the sink adds the LF).
	return fmt.Appendf(nil, "MSG,3,1,1,%s,1,%s,%s,%s,%s,%s,%s,,,%s,%s,,%s,,,,\r", strings.ToUpper(m.ICAO), d, c, d, c,
		strings.TrimSpace(m.Flight), alt, strconv.FormatFloat(m.Lat, 'f', 5, 64), strconv.FormatFloat(m.Lon, 'f', 5, 64), squawk)
}
