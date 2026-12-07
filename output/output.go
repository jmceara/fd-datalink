// Package output sends the finished messages out: UDP in the JSON dialect of acarsdec (ACARS Hub,
// PlanePlotter, acars_router), airframes.io, MQTT, a daily JSON-lines file and an external program.
//
// Every output has its own bounded queue and goroutine, so a broker that is down or a program that stalls never
// slows the receiver or another output; when a queue is full the oldest message is dropped and counted.
package output

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/jmceara/fd-datalink/message"
)

// wire is the acarsdec `--output json` object. The field names and types are the ones the common readers of
// this format accept (ACARS Hub, PlanePlotter, acars_router, a host application): timestamp in Unix seconds, freq in MHz, ack false or a character,
// assstat a boolean.
type wire struct {
	Timestamp float64 `json:"timestamp"`
	StationID string  `json:"station_id,omitempty"`
	Channel   int     `json:"channel"`
	Freq      float64 `json:"freq"`
	Level     float64 `json:"level"`
	Error     int     `json:"error"`
	Mode      string  `json:"mode"`
	Label     string  `json:"label"`
	BlockID   string  `json:"block_id"`
	Ack       any     `json:"ack"`
	Tail      string  `json:"tail,omitempty"`
	Flight    string  `json:"flight,omitempty"`
	ICAO      string  `json:"icao,omitempty"`
	MsgNo     string  `json:"msgno,omitempty"`
	Sublabel  string  `json:"sublabel,omitempty"`
	Text      string  `json:"text,omitempty"`
	Assstat   *bool   `json:"assstat,omitempty"`
}

// AcarsdecJSON renders a message as one line of acarsdec JSON (no trailing newline). stationID, when not
// empty, is sent as station_id.
func AcarsdecJSON(m message.Message, stationID string) []byte {
	w := wire{
		Timestamp: float64(m.Time.UnixMilli()) / 1000,
		StationID: stationID,
		Channel:   m.Channel,
		Freq:      round(m.FreqHz/1e6, 6),
		Level:     round(m.LevelDB, 1),
		Error:     m.Corrected,
		Mode:      string(rune(m.ModeChar)),
		Label:     m.Label,
		BlockID:   string(rune(m.BlockID)),
		Tail:      m.Registration,
		Flight:    m.Flight,
		ICAO:      m.ICAO,
		MsgNo:     m.MsgNo,
		Sublabel:  m.Sublabel,
		Text:      m.Text,
	}
	if m.ModeChar == 0 {
		w.Mode = "2"
	}
	if m.Ack == 0 {
		w.Ack = false
	} else {
		w.Ack = string(rune(m.Ack))
	}
	if m.MoreToCome {
		t := true
		w.Assstat = &t
	}
	b, err := json.Marshal(w)
	if err != nil { // only a NaN level could fail; the message is still worth sending
		w.Level = 0
		b, _ = json.Marshal(w)
	}
	return b
}

func round(v float64, places int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

// StationID is the identifier an output sends: the configured one with the mode appended ("XX-ICAO-ACARS").
func StationID(id string, mode message.Mode) string {
	if id == "" {
		return ""
	}
	return id + "-" + strings.ToUpper(mode.String())
}
