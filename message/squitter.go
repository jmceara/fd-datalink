package message

// Squitter is a ground station announcing itself: label SQ, sent by the
// ground network about every 30 minutes on each of its frequencies. The text
// starts with a four-character preamble (version "0n", network and kind), then
// the station's three-letter IATA and four-letter ICAO location codes, its
// position and the other frequencies it serves, as described publicly in
// ARINC Specification 618. Fields not present in the text stay zero.
//
// The layout is read tolerantly: the codes are taken from the letters right
// after the preamble, the position and the frequency list are looked for by
// their own shape. Anything not understood is left out, never guessed.
type Squitter struct {
	// Preamble is the first four characters of the text.
	Preamble string
	// Version is the digit after the leading "0".
	Version byte
	// IATA and ICAO are the location codes of the station ("" when absent).
	IATA string
	ICAO string
	// HasPosition tells that Lat and Lon (degrees, north and east positive) were read.
	HasPosition bool
	Lat, Lon    float64
	// FreqsMHz are the other frequencies the station advertises.
	FreqsMHz []float64
}

// ParseSquitter reads a squitter from a message with label SQ. It reports
// false when the message is not one (another label, text too short or not
// starting with the "0n" preamble).
func ParseSquitter(m Message) (Squitter, bool) {
	var s Squitter
	t := m.Text
	if m.Label != "SQ" || len(t) < 4 || t[0] != '0' || t[1] < '0' || t[1] > '9' {
		return s, false
	}
	s.Preamble = t[:4]
	s.Version = t[1]
	rest := t[4:]
	if n := letters(rest, 3); n == 3 {
		s.IATA = rest[:3]
		rest = rest[3:]
		if letters(rest, 4) == 4 {
			s.ICAO = rest[:4]
			rest = rest[4:]
		}
	}
	for i := 0; i+13 <= len(rest); i++ {
		if lat, lon, ok := position(rest[i : i+13]); ok {
			s.HasPosition, s.Lat, s.Lon = true, lat, lon
			rest = rest[i+13:]
			break
		}
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] != 'V' {
			continue
		}
		// "V" then six-digit frequencies in kHz, separated by "/".
		j := i + 1
		for j+6 <= len(rest) && digits(rest[j:j+6]) && len(s.FreqsMHz) < 16 {
			var khz int
			for _, c := range rest[j : j+6] {
				khz = khz*10 + int(c-'0')
			}
			if khz >= 118000 && khz <= 137000 {
				s.FreqsMHz = append(s.FreqsMHz, float64(khz)/1000)
			}
			j += 6
			if j < len(rest) && rest[j] == '/' {
				j++
			}
		}
		break
	}
	return s, true
}

// letters returns n when the first n bytes of s are upper-case letters.
func letters(s string, n int) int {
	if len(s) < n {
		return 0
	}
	for i := range n {
		if s[i] < 'A' || s[i] > 'Z' {
			return 0
		}
	}
	return n
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// position reads "N45123W123456": hemisphere, degrees and minutes with one
// decimal (ddmmm), hemisphere, degrees and minutes with one decimal (dddmmm).
func position(s string) (lat, lon float64, ok bool) {
	if len(s) != 13 || (s[0] != 'N' && s[0] != 'S') || (s[6] != 'E' && s[6] != 'W') ||
		!digits(s[1:6]) || !digits(s[7:13]) {
		return 0, 0, false
	}
	num := func(a string) float64 {
		var n int
		for i := 0; i < len(a); i++ {
			n = n*10 + int(a[i]-'0')
		}
		return float64(n)
	}
	latD, latM := num(s[1:3]), num(s[3:6])/10
	lonD, lonM := num(s[7:10]), num(s[10:13])/10
	if latD > 90 || lonD > 180 || latM >= 60 || lonM >= 60 || latD == 90 && latM > 0 || lonD == 180 && lonM > 0 {
		return 0, 0, false
	}
	lat = latD + latM/60
	lon = lonD + lonM/60
	if s[0] == 'S' {
		lat = -lat
	}
	if s[6] == 'W' {
		lon = -lon
	}
	return lat, lon, true
}
