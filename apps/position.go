package apps

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/jmceara/fd-datalink/message"
)

// Position is a position report read from a message.
type Position struct {
	// Lat and Lon are in degrees, south and west negative.
	Lat, Lon float64
	// AltFt is the altitude in feet when HasAlt is true.
	AltFt  int
	HasAlt bool
	// Waypoint is the last or current waypoint, Next the next one, Time the
	// report time "HHMMSS" (UTC) when the message carries them.
	Waypoint string
	Next     string
	Time     string
	// Format names the notation the coordinates came in ("dm-tenths",
	// "dms", "dm-decimal", "decimal"), or the binary source they were
	// decoded from ("adsc", "afn"; on VDL mode 2: "cpdlc", "cm", "xid").
	Format string
}

// Notation names reported in Position.Format.
const (
	FormatDMTenths = "dm-tenths" // S19448W047305: degrees, minutes and tenths
	FormatDMS      = "dms"       // S185319W0481331: degrees, minutes, seconds
	FormatDMDec    = "dm-decimal"
	FormatDecimal  = "decimal"
)

var (
	reDMS      = regexp.MustCompile(`([NS])\s?(\d{2})(\d{2})(\d{2})\s?([EW])\s?(\d{3})(\d{2})(\d{2})(?:\D|$)`)
	reDMTenths = regexp.MustCompile(`([NS])\s?(\d{2})(\d{2})(\d)\s?([EW])\s?(\d{3})(\d{2})(\d)(?:\D|$)`)
	reDMDec    = regexp.MustCompile(`([NS])\s?(\d{2})(\d{2})\.(\d{1,3})\s+([EW])\s?(\d{3})(\d{2})\.(\d{1,3})`)
	reDecimal  = regexp.MustCompile(`([NS])\s?(\d{1,2})\.(\d{1,5})\s*([EW])\s?(\d{1,3})\.(\d{1,5})`)
	// decimal without the point: S20690W 48325 (thousandths of a degree)
	reDecNoDot = regexp.MustCompile(`([NS])\s?(\d{2})(\d{3})\s?([EW])\s?(\d{2,3})(\d{3})(?:\D|$)`)
	reM1Pos    = regexp.MustCompile(`^POS([NS]\d{5}[EW]\d{6}),([A-Z0-9]{1,6}),(\d{6}),(\d{3,5}),([A-Z0-9]{1,6}),(\d{6})`)
	reWP       = regexp.MustCompile(`/WP\s+([A-Z0-9]{2,6})`)
	reAlt      = regexp.MustCompile(`/ALT\s+(\d{3,6})`)
)

// positionLabels are the labels whose text may carry a position.
var positionLabels = map[string]bool{"H1": true, "15": true, "16": true, "22": true, "35": true, "80": true}

// ParsePosition reads a position report from a message: the FMS POS report
// (H1, sublabel M1), the "POS" blocks of airline text and the position labels
// 15, 16, 22 and 35. The second result is false when none is found; the
// coordinates are always range-checked, so noise is not reported.
func ParsePosition(m message.Message) (Position, bool) {
	if !positionLabels[m.Label] {
		return Position{}, false
	}
	text := m.Text
	if m.Label == "H1" {
		text = H1Body(text)
	}
	if len(text) > message.MaxText {
		text = text[:message.MaxText]
	}
	// FMS position report: POS<lat><lon>,<wp>,<hhmmss>,<FL>,<next>,<eta>...
	if g := reM1Pos.FindStringSubmatch(text); g != nil {
		if p, ok := coordPosition(g[1], reDMTenths, FormatDMTenths); ok {
			p.Waypoint = g[2]
			if validTime(g[3]) {
				p.Time = g[3]
			}
			if fl, err := strconv.Atoi(g[4]); err == nil && len(g[4]) == 3 {
				p.AltFt, p.HasAlt = fl*100, true
			}
			p.Next = g[5]
			return p, true
		}
	}
	if m.Label == "H1" && !strings.Contains(text, "POS") {
		return Position{}, false
	}
	var p Position
	var ok bool
	for _, try := range []struct {
		re  *regexp.Regexp
		fmt string
	}{{reDMS, FormatDMS}, {reDMTenths, FormatDMTenths}, {reDMDec, FormatDMDec}, {reDecimal, FormatDecimal}, {reDecNoDot, FormatDecimal}} {
		if try.re == reDecNoDot && m.Label != "16" { // only label 16 writes thousandths without a point
			continue
		}
		if p, ok = coordPosition(text, try.re, try.fmt); ok {
			break
		}
	}
	if !ok {
		return Position{}, false
	}
	if g := reWP.FindStringSubmatch(text); g != nil {
		p.Waypoint = g[1]
	}
	if g := reAlt.FindStringSubmatch(text); g != nil {
		if v, err := strconv.Atoi(g[1]); err == nil && v <= 60000 {
			p.AltFt, p.HasAlt = v, true
		}
	}
	return p, true
}

func validTime(s string) bool {
	if len(s) != 6 {
		return false
	}
	h, m, sec := atoi(s[:2]), atoi(s[2:4]), atoi(s[4:])
	return h < 24 && m < 60 && sec < 60
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// coordPosition applies one coordinate pattern to text and range-checks the
// result.
func coordPosition(text string, re *regexp.Regexp, format string) (Position, bool) {
	g := re.FindStringSubmatch(text)
	if g == nil {
		return Position{}, false
	}
	var lat, lon float64
	switch format {
	case FormatDMS:
		d, mi, s := atoi(g[2]), atoi(g[3]), atoi(g[4])
		d2, mi2, s2 := atoi(g[6]), atoi(g[7]), atoi(g[8])
		if mi > 59 || s > 59 || mi2 > 59 || s2 > 59 {
			return Position{}, false
		}
		lat = float64(d) + float64(mi)/60 + float64(s)/3600
		lon = float64(d2) + float64(mi2)/60 + float64(s2)/3600
	case FormatDMTenths:
		d, mi, t := atoi(g[2]), atoi(g[3]), atoi(g[4])
		d2, mi2, t2 := atoi(g[6]), atoi(g[7]), atoi(g[8])
		if mi > 59 || mi2 > 59 {
			return Position{}, false
		}
		lat = float64(d) + (float64(mi)+float64(t)/10)/60
		lon = float64(d2) + (float64(mi2)+float64(t2)/10)/60
	case FormatDMDec:
		d, mi := atoi(g[2]), atoi(g[3])
		d2, mi2 := atoi(g[6]), atoi(g[7])
		if mi > 59 || mi2 > 59 {
			return Position{}, false
		}
		lat = float64(d) + (float64(mi)+frac(g[4]))/60
		lon = float64(d2) + (float64(mi2)+frac(g[8]))/60
	case FormatDecimal:
		lat = float64(atoi(g[2])) + frac(g[3])
		lon = float64(atoi(g[5])) + frac(g[6])
	}
	if g[1] == "S" {
		lat = -lat
	}
	ew := g[4]
	if format == FormatDMS || format == FormatDMTenths || format == FormatDMDec {
		ew = g[5]
	}
	if ew == "W" {
		lon = -lon
	}
	if math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return Position{}, false
	}
	return Position{Lat: round5(lat), Lon: round5(lon), Format: format}, true
}

// frac turns the digits after a decimal point into a fraction ("976" -> .976).
func frac(digits string) float64 {
	if digits == "" {
		return 0
	}
	v, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return float64(v) / math.Pow10(len(digits))
}

func round5(v float64) float64 { return math.Round(v*1e5) / 1e5 }
