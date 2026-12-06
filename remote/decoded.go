package remote

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// A site's decoder hands over one JSON object per message ("secondary_demod"). The programs behind it name the
// fields differently, so several names are read; what is not there stays empty.

var typeLabel = regexp.MustCompile(`(?i)label \[(.{1,2})\]`)

// siteMessage turns one decoded object into a Message; ok is false when the object carries nothing of a message
// (a status line, another decoder's output).
func siteMessage(raw json.RawMessage, mode, station string, freqHz int64, now time.Time) (message.Message, bool) {
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return message.Message{}, false
	}
	str := func(keys ...string) string {
		for _, k := range keys {
			switch x := v[k].(type) {
			case string:
				if x != "" {
					return x
				}
			case float64:
				return strconv.FormatFloat(x, 'f', -1, 64)
			}
		}
		return ""
	}
	r := message.Remote{
		Mode:         modeOf(mode),
		Registration: strings.ToUpper(str("aircraft", "reg", "tail", "registration", "reg_number")),
		Flight:       str("flight", "callsign", "flight_number"),
		Label:        str("label"),
		MsgNo:        str("msgno", "msg_no", "msgn"),
		BlockID:      str("block_id", "bid", "block"),
		Text:         str("message", "text", "msg"),
		FreqHz:       float64(freqHz),
		Station:      station,
		Time:         now,
	}
	kind := str("type")
	if r.Label == "" {
		if m := typeLabel.FindStringSubmatch(kind); m != nil {
			r.Label = m[1]
		}
	}
	switch strings.ToLower(str("direction")) {
	case "downlink", "air2gnd", "d":
		r.Direction = message.DirDownlink
	case "uplink", "gnd2air", "u":
		r.Direction = message.DirUplink
	}
	for _, k := range []string{"level", "rssi"} {
		if x, ok := v[k].(float64); ok {
			r.LevelDB = x
			break
		}
	}
	if r.Registration == "" && r.Flight == "" && r.Text == "" && r.Label == "" {
		return message.Message{}, false
	}
	return message.FromRemote(r), true
}

func modeOf(s string) message.Mode {
	switch s {
	case "vdl2":
		return message.ModeVDL2
	case "hfdl":
		return message.ModeHFDL
	}
	return message.ModeACARS
}
