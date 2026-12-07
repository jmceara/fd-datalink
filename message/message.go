// Package message is the message layer shared by every datalink mode: one
// Message type, built from the blocks a physical layer delivers, with
// multi-block reassembly, duplicate suppression and ground-station squitter
// reading. ACARS is the first mode; VDL2, HFDL and satellite links fill the
// same type later.
//
// Every input is hostile: a radio decoder hands over whatever came out of the
// air, including blocks whose check sequence closed by luck. Text fields are
// sanitised on the way in (printable ASCII only), sizes are bounded and no
// function here panics on any input.
package message

import (
	"strconv"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/acars/phy"
)

// Mode is the link a message arrived on.
type Mode uint8

// Link modes.
const (
	ModeUnknown   Mode = iota
	ModeACARS          // VHF ACARS, 2400 bit/s AM-MSK
	ModeVDL2           // VHF data link mode 2
	ModeHFDL           // HF data link
	ModeSatellite      // satellite links
)

// String returns the short name of the mode.
func (m Mode) String() string {
	switch m {
	case ModeACARS:
		return "acars"
	case ModeVDL2:
		return "vdl2"
	case ModeHFDL:
		return "hfdl"
	case ModeSatellite:
		return "satcom"
	}
	return "unknown"
}

// Direction tells who transmitted.
type Direction uint8

// Directions.
const (
	DirUnknown  Direction = iota
	DirDownlink           // aircraft to ground
	DirUplink             // ground to aircraft
)

// String returns "downlink", "uplink" or "unknown".
func (d Direction) String() string {
	switch d {
	case DirDownlink:
		return "downlink"
	case DirUplink:
		return "uplink"
	}
	return "unknown"
}

// Origin tells where the message was heard.
type Origin uint8

// Origins.
const (
	OriginLocal  Origin = iota // this receiver
	OriginRemote               // another site, received over the network
)

// Limits that keep hostile input from growing memory.
const (
	// MaxBlockText bounds the text kept from one block (a block carries at most 220 characters).
	MaxBlockText = 256
	// MaxBlocks bounds the blocks joined into one message (ACARS allows 16).
	MaxBlocks = 16
	// MaxText bounds the text of a whole message.
	MaxText = MaxBlockText * MaxBlocks
)

// Message is one datalink message, complete or reassembled from its blocks.
type Message struct {
	// Time is when the first block was received.
	Time time.Time
	// Mode, Direction identify the link and who sent it.
	Mode      Mode
	Direction Direction
	// Registration is the aircraft registration with the address padding
	// removed; Flight is the flight identifier (downlink only).
	Registration string
	Flight       string
	// ICAO is the aircraft's 24-bit address in hex, when the link carries it (VDL mode 2); empty otherwise.
	ICAO string
	// Label is the two-character message label (DEL is written "d");
	// Sublabel is the two-character sublabel carried by some labels (H1).
	Label    string
	Sublabel string
	// MsgNo is the message sequence number (downlink).
	MsgNo string
	// ModeChar is the ACARS mode character of the block header.
	ModeChar byte
	// BlockID is the identifier of the last block; Ack is the
	// acknowledgement character, 0 for a negative acknowledgement.
	BlockID byte
	Ack     byte
	// Text is the message text, blocks joined in arrival order.
	Text string
	// MoreToCome is true when the block ended with ETB and the rest of the
	// message was not received.
	MoreToCome bool
	// Blocks is the number of blocks joined; Incomplete is set when blocks
	// are known to be missing (a gap in the block identifiers, or a wait that
	// ended before the last block).
	Blocks     int
	Incomplete bool
	// LevelDB is the best signal level among the blocks and Corrected the
	// total of bits flipped to close the check sequences.
	LevelDB   float64
	Corrected int
	// FreqHz is the channel frequency (0 when unknown) and Channel the
	// receiver's own channel number.
	FreqHz  float64
	Channel int
	// Origin and Station say where it was heard: Station names the receiving
	// site (a remote site's name, or empty for the local one).
	Origin  Origin
	Station string
	// Copies counts the receptions merged into this message by the Deduper
	// (1 when it was heard once).
	Copies int
	// App names what a VDL mode 2 message carried above the link when it is
	// not ACARS: "CM", "CPDLC", "ADS-C" (ATN applications) or "XID" (a link
	// management frame that gave the aircraft's position). Empty for ACARS.
	App string
	// Lat and Lon (HasPos) and AltFt (HasAlt) are a position the link or the
	// ATN application gave in binary form. ACARS positions are read from the
	// text by the application layer instead.
	Lat, Lon       float64
	AltFt          int
	HasPos, HasAlt bool
}

// PosText writes the binary position for storage: "lat,lon" or
// "lat,lon,alt", "" when there is none.
func (m *Message) PosText() string {
	if !m.HasPos {
		return ""
	}
	s := strconv.FormatFloat(m.Lat, 'f', 6, 64) + "," + strconv.FormatFloat(m.Lon, 'f', 6, 64)
	if m.HasAlt {
		s += "," + strconv.Itoa(m.AltFt)
	}
	return s
}

// SetPosText reads what PosText wrote; anything else leaves no position.
func (m *Message) SetPosText(s string) {
	m.HasPos, m.HasAlt, m.Lat, m.Lon, m.AltFt = false, false, 0, 0, 0
	parts := strings.Split(s, ",")
	if len(parts) < 2 || len(parts) > 3 {
		return
	}
	lat, err1 := strconv.ParseFloat(parts[0], 64)
	lon, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return
	}
	m.Lat, m.Lon, m.HasPos = lat, lon, true
	if len(parts) == 3 {
		if a, err := strconv.Atoi(parts[2]); err == nil {
			m.AltFt, m.HasAlt = a, true
		}
	}
}

// Meta is what the receiver knows about a block beyond the block itself.
type Meta struct {
	Time    time.Time
	FreqHz  float64
	Channel int
	Origin  Origin
	Station string
}

// ACARS control characters that matter here.
const (
	etb = 0x17
	nak = 0x15
)

// FromFrame turns one ACARS block into a Message. The frame is valid only
// during its OnFrame call: everything kept is copied.
func FromFrame(f *phy.Frame, meta Meta) Message {
	m := Message{
		Time:         meta.Time,
		Mode:         ModeACARS,
		Registration: cleanToken(f.Addr[:], true),
		Flight:       cleanToken(f.Flight[:], false),
		Label:        cleanLabel(f.Label[:]),
		MsgNo:        cleanToken(f.MsgNo[:], false),
		ModeChar:     printable(f.Mode),
		BlockID:      printable(f.BlockID),
		Ack:          f.Ack,
		MoreToCome:   f.Terminator == etb,
		Blocks:       1,
		LevelDB:      f.LevelDB,
		Corrected:    f.Corrected,
		FreqHz:       meta.FreqHz,
		Channel:      meta.Channel,
		Origin:       meta.Origin,
		Station:      meta.Station,
		Copies:       1,
	}
	if f.Ack == nak || f.Ack < 0x20 || f.Ack > 0x7E {
		m.Ack = 0
	}
	switch {
	case f.Downlink():
		m.Direction = DirDownlink
	case f.BlockID >= 'A' && f.BlockID <= 'Z' || f.BlockID >= 'a' && f.BlockID <= 'z':
		m.Direction = DirUplink
	}
	text := f.Text
	if len(text) > MaxBlockText {
		text = text[:MaxBlockText]
	}
	m.Text = cleanText(text)
	m.Sublabel = sublabel(m.Label, m.Text)
	return m
}

// sublabel reads the sublabel of a message: label H1 carries it after "- #"
// (or "#") at the start of the text (ARINC 620).
func sublabel(label, text string) string {
	if label != "H1" {
		return ""
	}
	if len(text) >= 3 && text[:3] == "- #" {
		text = text[3:]
	} else if len(text) >= 1 && text[0] == '#' {
		text = text[1:]
	} else {
		return ""
	}
	if len(text) < 3 { // sublabel (2) and the message function letter
		return ""
	}
	for i := range 2 {
		c := text[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z') {
			return ""
		}
	}
	return text[:2]
}

// printable returns c when it is visible ASCII, else 0.
func printable(c byte) byte {
	if c > 0x20 && c < 0x7F {
		return c
	}
	return 0
}

// cleanToken keeps the visible ASCII of an address, flight or message number
// and drops padding: spaces, NULs and (for addresses) the leading dots.
func cleanToken(b []byte, trimDots bool) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c > 0x20 && c < 0x7F {
			out = append(out, c)
		}
	}
	if trimDots {
		i := 0
		for i < len(out) && out[i] == '.' {
			i++
		}
		out = out[i:]
	}
	return string(out)
}

// cleanLabel returns the two label characters as visible ASCII: DEL is the
// legitimate second character of the "general response" label and is written
// "d"; any other unprintable becomes "?". A label is never used unsanitised.
func cleanLabel(b []byte) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		switch {
		case c == 0x7F:
			out = append(out, 'd')
		case c > 0x20 && c < 0x7F:
			out = append(out, c)
		default:
			out = append(out, '?')
		}
	}
	return string(out)
}

// cleanText keeps visible ASCII, space, CR, LF and tab; other bytes are dropped.
func cleanText(b []byte) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c >= 0x20 && c < 0x7F || c == '\r' || c == '\n' || c == '\t' {
			out = append(out, c)
		}
	}
	return string(out)
}
