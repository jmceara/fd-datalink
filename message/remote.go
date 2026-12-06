package message

import (
	"strings"
	"time"
)

// Remote is a message another receiver already decoded, as far as its site tells it. Fields that are unknown
// stay empty.
type Remote struct {
	Time         time.Time
	Mode         Mode
	Direction    Direction
	Registration string
	Flight       string
	Label        string
	MsgNo        string
	BlockID      string
	Text         string
	LevelDB      float64
	FreqHz       float64
	// Station names the site.
	Station string
}

// FromRemote builds a Message from what a site sent, sanitised and bounded like a decoded block: a site is as
// untrusted as the air.
func FromRemote(r Remote) Message {
	cut := func(s string, n int) []byte {
		if len(s) > n {
			s = s[:n]
		}
		return []byte(s)
	}
	m := Message{
		Time:         r.Time,
		Mode:         r.Mode,
		Direction:    r.Direction,
		Registration: cleanToken(cut(r.Registration, 16), true),
		Flight:       cleanToken(cut(r.Flight, 16), false),
		MsgNo:        cleanToken(cut(r.MsgNo, 8), false),
		Text:         cleanText(cut(r.Text, MaxText)),
		LevelDB:      r.LevelDB,
		FreqHz:       r.FreqHz,
		Origin:       OriginRemote,
		Station:      string(cleanToken(cut(r.Station, 64), false)),
		Blocks:       1,
		Copies:       1,
	}
	if l := strings.TrimSpace(r.Label); l != "" {
		m.Label = cleanLabel(cut(l, 2))
	}
	if id := cleanToken(cut(r.BlockID, 1), false); id != "" {
		m.BlockID = id[0]
	}
	if m.Direction == DirUnknown && m.BlockID != 0 {
		switch c := m.BlockID; {
		case c >= '0' && c <= '9':
			m.Direction = DirDownlink
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			m.Direction = DirUplink
		}
	}
	m.Sublabel = sublabel(m.Label, m.Text)
	return m
}
