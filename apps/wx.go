package apps

import (
	"regexp"
	"strings"

	"git.jonis.com.br/jmaurin/fd-datalink/apps/wx"
)

// Kinds of weather report found in message text.
const (
	WxMETAR  = "metar"
	WxSPECI  = "speci"
	WxTAF    = "taf"
	WxATIS   = "atis"
	WxSIGMET = "sigmet"
)

// WeatherReport is a weather bulletin found in a message. The raw text is
// always kept; the structured form comes from the apps/wx package.
type WeatherReport struct {
	// Kind is one of the Wx constants, Station the ICAO location indicator
	// (or the FIR for a SIGMET), Raw the text of the bulletin.
	Kind    string
	Station string
	Raw     string
	// Info is the ATIS information letter ("I"), empty for other kinds.
	Info string
}

// maxWxRaw bounds the text kept for one bulletin.
const maxWxRaw = 2048

var (
	reMetarHead = regexp.MustCompile(`\b(METAR|SPECI)\s+(?:COR\s+)?([A-Z]{4})\s+\d{6}Z\b`)
	reTafHead   = regexp.MustCompile(`\bTAF\s+(?:AMD\s+|COR\s+)?([A-Z]{4})\s+\d{6}Z\b`)
	// A bare report line: ICAO, day-time Z, then wind or AUTO/COR.
	reBareMetar  = regexp.MustCompile(`(?m)^[ /]*([A-Z]{4})\s+\d{6}Z\s+(?:AUTO\s+|COR\s+)?(?:\d{3}|VRB)\d{2,3}(?:G\d{2,3})?(?:KT|MPS)\b`)
	reATIS       = regexp.MustCompile(`\b([A-Z]{4})\s+(?:ARR\s+|DEP\s+|ARR/DEP\s+|DEP/ARR\s+)?(?:D-)?ATIS\b(?:\s+(?:INFO(?:RMATION)?\s+)?([A-Z])\b)?`)
	reATISInfo   = regexp.MustCompile(`\bATIS\s+(?:INFO(?:RMATION)?\s+)?([A-Z])\b`)
	reSigmetHead = regexp.MustCompile(`\b([A-Z]{4})\s+SIGMET\s+[A-Z0-9]+\s+VALID\b`)
)

// ExtractWeather finds METAR, SPECI, TAF, ATIS and SIGMET bulletins in a
// message text. It reads the message only: no site is queried. A bulletin ends
// at "=", at the next bulletin or at the end of the text.
func ExtractWeather(text string) []WeatherReport {
	if len(text) > 8192 {
		text = text[:8192]
	}
	type hit struct {
		kind, station string
		start         int
	}
	var hits []hit
	for _, m := range reMetarHead.FindAllStringSubmatchIndex(text, -1) {
		k := WxMETAR
		if text[m[2]:m[3]] == "SPECI" {
			k = WxSPECI
		}
		hits = append(hits, hit{k, text[m[4]:m[5]], m[0]})
	}
	for _, m := range reTafHead.FindAllStringSubmatchIndex(text, -1) {
		hits = append(hits, hit{WxTAF, text[m[2]:m[3]], m[0]})
	}
	for _, m := range reSigmetHead.FindAllStringSubmatchIndex(text, -1) {
		hits = append(hits, hit{WxSIGMET, text[m[2]:m[3]], m[0]})
	}
	for _, m := range reBareMetar.FindAllStringSubmatchIndex(text, -1) {
		s := m[2]
		dup := false
		for _, h := range hits {
			if h.start <= s && s < h.start+40 {
				dup = true
			}
		}
		if !dup {
			hits = append(hits, hit{WxMETAR, text[m[2]:m[3]], m[2]})
		}
	}
	atisStart := -1
	var atis WeatherReport
	if m := reATIS.FindStringSubmatchIndex(text); m != nil {
		atisStart = m[0]
		atis = WeatherReport{Kind: WxATIS, Station: text[m[2]:m[3]]}
		if m[4] >= 0 {
			atis.Info = text[m[4]:m[5]]
		} else if g := reATISInfo.FindStringSubmatch(text); g != nil {
			atis.Info = g[1]
		}
	}
	// order by position
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && hits[j].start < hits[j-1].start; j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	var out []WeatherReport
	for i, h := range hits {
		end := len(text)
		if i+1 < len(hits) {
			end = hits[i+1].start
		}
		out = append(out, WeatherReport{Kind: h.kind, Station: h.station, Raw: clipReport(text[h.start:end])})
	}
	if atisStart >= 0 && len(out) == 0 {
		// An ATIS is the whole text from its first line.
		line := strings.LastIndexAny(text[:atisStart], "\r\n") + 1
		atis.Raw = clipReport(text[line:])
		out = append(out, atis)
	}
	return out
}

// clipReport ends a bulletin at "=", trims it and bounds its size.
func clipReport(s string) string {
	if i := strings.IndexByte(s, '='); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if len(s) > maxWxRaw {
		s = s[:maxWxRaw]
	}
	return s
}

// Decode returns the structured form of the bulletin. SIGMET bulletins have no
// structured form here: the result then holds only the raw text.
func (w WeatherReport) Decode() wx.Report {
	if w.Kind == WxSIGMET {
		return wx.Report{Kind: w.Kind, Raw: w.Raw, Station: w.Station}
	}
	r := wx.Decode(w.Kind, w.Raw)
	if r.Station == "" {
		r.Station = w.Station
	}
	if r.Info == "" {
		r.Info = w.Info
	}
	return r
}
