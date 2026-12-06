package apps

import "strings"

// MediaAdvisory is a decoded ACARS media advisory (label SA): the state of the
// link the aircraft is using and the links available. Format from ARINC 618
// (see THIRD_PARTY_NOTICES.md for the reference read).
type MediaAdvisory struct {
	// Established is true when the link was established, false when lost;
	// Current is the link the report is about.
	Established bool
	Current     string
	// Time is "HH:MM:SS" (UTC) of the state change.
	Time string
	// Available lists the links available, by name.
	Available []string
	// Text is the free text after "/" when present.
	Text string
}

var mediaLinks = map[byte]string{'V': "VHF ACARS", 'S': "Default SATCOM", 'H': "HF", 'G': "Global Star Satcom",
	'C': "ICO Satcom", '2': "VDL2", 'X': "Inmarsat Aero H/H+/I/L", 'I': "Iridium Satcom"}

// ParseMediaAdvisory reads the text of a label SA message: version "0",
// state E or L, the current link code, the time HHMMSS and the codes of the
// available links, optionally followed by "/" and free text.
func ParseMediaAdvisory(text string) (MediaAdvisory, bool) {
	if len(text) < 10 || text[0] != '0' || (text[1] != 'E' && text[1] != 'L') {
		return MediaAdvisory{}, false
	}
	cur, ok := mediaLinks[text[2]]
	if !ok {
		return MediaAdvisory{}, false
	}
	for i := 3; i < 9; i++ {
		if text[i] < '0' || text[i] > '9' {
			return MediaAdvisory{}, false
		}
	}
	if !validTime(text[3:9]) {
		return MediaAdvisory{}, false
	}
	m := MediaAdvisory{Established: text[1] == 'E', Current: cur, Time: text[3:5] + ":" + text[5:7] + ":" + text[7:9]}
	rest := text[9:]
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		m.Text = strings.TrimSpace(rest[i+1:])
		rest = rest[:i]
	}
	for i := 0; i < len(rest); i++ {
		name, ok := mediaLinks[rest[i]]
		if !ok {
			return MediaAdvisory{}, false
		}
		m.Available = append(m.Available, name)
	}
	return m, true
}
