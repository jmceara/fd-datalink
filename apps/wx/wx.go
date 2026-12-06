// Package wx decodes the weather bulletins that pass over the radio: METAR and
// SPECI, TAF and ATIS. The decoder follows the public code forms (WMO-No. 306,
// FM 15 METAR/SPECI and FM 51 TAF, and ICAO Annex 3); it was written from those
// descriptions only.
//
// The raw text is always kept and is the authority. The structured form carries
// codes and numbers (the interface turns them into pt/en/es text). A group that
// is not understood is listed in Unparsed as it was received; nothing is guessed.
package wx

import (
	"regexp"
	"strconv"
	"strings"
)

// Kinds of bulletin.
const (
	KindMETAR = "metar"
	KindSPECI = "speci"
	KindTAF   = "taf"
	KindATIS  = "atis"
)

// maxTokens bounds the groups read from one bulletin.
const maxTokens = 400

// Report is a decoded bulletin.
type Report struct {
	Kind    string
	Raw     string
	Station string
	// Day, Hour, Minute are the observation (METAR) or issue (TAF) time, UTC; 0 when absent.
	Day, Hour, Minute int
	// Auto, Correction, Amended and Nil are the status words.
	Auto, Correction, Amended, Nil bool
	// ValidFrom/ValidTo are the validity period of a TAF ("dd/hh").
	ValidFrom, ValidTo string
	// Info is the ATIS information letter.
	Info string
	Conditions
	// Trends are the trend groups of a METAR (BECMG, TEMPO) and the change
	// periods of a TAF (BECMG, TEMPO, FM, PROB30/40).
	Trends []Period
	// Runways lists the runways named in an ATIS.
	Runways []string
	// Remarks is the text after RMK.
	Remarks string
	// Unparsed lists the groups that were not understood.
	Unparsed []string
}

// Conditions are the weather elements of one observation, forecast or period.
type Conditions struct {
	Wind        *Wind
	WindVarFrom int // directions of a variable wind (METAR "140V220"), 0 when absent
	WindVarTo   int
	Visibility  *Visibility
	CAVOK       bool
	RVR         []RVR
	Weather     []Phenomenon
	Clouds      []Cloud
	// VerticalVisibilityFt is set for "VV003" (-1 when "VV///").
	VerticalVisibilityFt *int
	NoCloud              string // "NSC", "NCD", "SKC" or "CLR" when stated
	TempC, DewPointC     *int
	QNH                  *Pressure
	Windshear            []string
	// TempMax and TempMin are the TAF "TXnn/ddhhZ" and "TNnn/ddhhZ" groups.
	TempMax, TempMin *TempAt
	Recent           []string
}

// Wind is a wind group. Direction is 0 to 360, or -1 for variable (VRB); Unit is "kt", "mps" or "kmh".
type Wind struct {
	Direction int
	Speed     int
	Gust      int // 0 when absent
	Unit      string
}

// Visibility is a visibility group: Value in Unit ("m" or "sm"; fractions of a
// statute mile are given as a decimal), Less ("M") or More ("P") than the value.
type Visibility struct {
	Value     float64
	Unit      string
	Qualifier string
	// Direction is the compass direction of a directional visibility.
	Direction string
	NoDirVar  bool
}

// RVR is a runway visual range.
type RVR struct {
	Runway    string
	Value     int
	Max       int
	Unit      string // "m" or "ft"
	Qualifier string // "M" less than, "P" more than
	Trend     string // "U", "D", "N"
}

// Phenomenon is a present weather group such as "-RA", "+TSRA", "VCSH", "BR".
type Phenomenon struct {
	Intensity  string // "-", "+" or "VC", empty for moderate
	Descriptor string // MI, PR, BC, DR, BL, SH, TS, FZ
	Phenomena  []string
	Code       string // the group as received
}

// Cloud is a cloud layer: Cover is FEW, SCT, BKN or OVC; HeightFt is -1 when the height is "///".
type Cloud struct {
	Cover    string
	HeightFt int
	Type     string // CB, TCU or ""
}

// Pressure is the QNH: Value in hPa ("hpa") or hundredths of inHg ("inhg").
type Pressure struct {
	Value int
	Unit  string
}

// TempAt is a TAF extreme temperature with its time.
type TempAt struct {
	TempC     int
	Day, Hour int
}

// Period is a trend or change period.
type Period struct {
	// Type is "BECMG", "TEMPO", "FM", "PROB30", "PROB40", "PROB30 TEMPO", "PROB40 TEMPO", "NOSIG", "BASE".
	Type string
	// From and To are "dd/hh" or "dd/hhmm" for FM; Time carries "hhmm" of a METAR trend (FM/TL/AT).
	From, To string
	Time     []string
	Conditions
	Unparsed []string
}

var (
	reTime    = regexp.MustCompile(`^(\d{2})(\d{2})(\d{2})Z$`)
	reWind    = regexp.MustCompile(`^(VRB|\d{3}|///)(P?\d{2,3}|//)(?:G(P?\d{2,3}))?(KT|MPS|KMH)$`)
	reWindVar = regexp.MustCompile(`^(\d{3})V(\d{3})$`)
	reVisM    = regexp.MustCompile(`^(\d{4})(NDV|[NSEW]{1,2})?$`)
	reVisSM   = regexp.MustCompile(`^([MP]?)(\d+)(?:/(\d+))?SM$`)
	reRVR     = regexp.MustCompile(`^R(\d{2}[LCR]?)/([MP]?)(\d{4})(?:V([MP]?)(\d{4}))?(FT)?([UDN])?$`)
	reWeather = regexp.MustCompile(`^(\+|-|VC)?(MI|PR|BC|DR|BL|SH|TS|FZ)?((?:DZ|RA|SN|SG|IC|PL|GR|GS|UP|BR|FG|FU|VA|DU|SA|HZ|PY|PO|SQ|FC|SS|DS)*)$`)
	reCloud   = regexp.MustCompile(`^(FEW|SCT|BKN|OVC)(\d{3}|///)(CB|TCU|///)?$`)
	reVV      = regexp.MustCompile(`^VV(\d{3}|///)$`)
	reTemp    = regexp.MustCompile(`^(M?\d{2}|//)/(M?\d{2}|//)?$`)
	reQNH     = regexp.MustCompile(`^Q(\d{4})$`)
	reAltim   = regexp.MustCompile(`^A(\d{4})$`)
	reFM      = regexp.MustCompile(`^FM(\d{2})(\d{2})(\d{2})?$`)
	reValid   = regexp.MustCompile(`^(\d{2})(\d{2})/(\d{2})(\d{2})$`)
	reTX      = regexp.MustCompile(`^T([XN])(M?\d{2})/(\d{2})(\d{2})Z$`)
	reTrTime  = regexp.MustCompile(`^(FM|TL|AT)(\d{4})$`)
	reICAO    = regexp.MustCompile(`^[A-Z]{4}$`)
)

// Decode reads a bulletin of the given kind ("metar", "speci", "taf" or
// "atis"; any other kind is treated as METAR). It never panics.
func Decode(kind, raw string) Report {
	r := Report{Kind: kind, Raw: raw}
	text := raw
	if i := strings.IndexByte(text, '='); i >= 0 {
		text = text[:i]
	}
	toks := strings.Fields(text)
	if len(toks) > maxTokens {
		toks = toks[:maxTokens]
	}
	switch kind {
	case KindTAF:
		decodeTAF(&r, toks)
	case KindATIS:
		decodeATIS(&r, text)
	default:
		decodeMETAR(&r, toks)
	}
	return r
}

// decodeMETAR reads a METAR or SPECI.
func decodeMETAR(r *Report, toks []string) {
	i := 0
	if i < len(toks) && (toks[i] == "METAR" || toks[i] == "SPECI") {
		if toks[i] == "SPECI" {
			r.Kind = KindSPECI
		}
		i++
	}
	if i < len(toks) && toks[i] == "COR" {
		r.Correction = true
		i++
	}
	if i < len(toks) && reICAO.MatchString(toks[i]) {
		r.Station = toks[i]
		i++
	}
	if i < len(toks) {
		if m := reTime.FindStringSubmatch(toks[i]); m != nil {
			r.Day, r.Hour, r.Minute = atoi(m[1]), atoi(m[2]), atoi(m[3])
			i++
		}
	}
	for ; i < len(toks) && (toks[i] == "AUTO" || toks[i] == "COR" || toks[i] == "NIL"); i++ {
		switch toks[i] {
		case "AUTO":
			r.Auto = true
		case "COR":
			r.Correction = true
		case "NIL":
			r.Nil = true
		}
	}
	rest := toks[i:]
	n := 0
	for n < len(rest) && rest[n] != "RMK" && rest[n] != "BECMG" && rest[n] != "TEMPO" && rest[n] != "NOSIG" {
		n++
	}
	un := readConditions(&r.Conditions, rest[:n])
	r.Unparsed = append(r.Unparsed, un...)
	rest = rest[n:]
	// trends
	for len(rest) > 0 && rest[0] != "RMK" {
		p := Period{Type: rest[0]}
		j := 1
		if rest[0] == "NOSIG" {
			r.Trends = append(r.Trends, p)
			rest = rest[1:]
			continue
		}
		for j < len(rest) && rest[j] != "RMK" && rest[j] != "BECMG" && rest[j] != "TEMPO" && rest[j] != "NOSIG" {
			j++
		}
		body := rest[1:j]
		k := 0
		for k < len(body) {
			if m := reTrTime.FindStringSubmatch(body[k]); m != nil {
				p.Time = append(p.Time, m[1]+m[2])
				k++
				continue
			}
			break
		}
		p.Unparsed = readConditions(&p.Conditions, body[k:])
		r.Trends = append(r.Trends, p)
		rest = rest[j:]
	}
	if len(rest) > 0 && rest[0] == "RMK" {
		r.Remarks = strings.Join(rest[1:], " ")
	}
}

// readConditions reads the elements of one observation or period from the
// tokens and returns the tokens it did not understand.
func readConditions(c *Conditions, toks []string) []string {
	var unparsed []string
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t == "CAVOK":
			c.CAVOK = true
		case reWind.MatchString(t):
			m := reWind.FindStringSubmatch(t)
			if m[1] == "///" || m[2] == "//" {
				unparsed = append(unparsed, t)
				continue
			}
			w := &Wind{Speed: atoi(strings.TrimPrefix(m[2], "P")), Unit: map[string]string{"KT": "kt", "MPS": "mps", "KMH": "kmh"}[m[4]]}
			if m[1] == "VRB" {
				w.Direction = -1
			} else {
				w.Direction = atoi(m[1])
			}
			if m[3] != "" {
				w.Gust = atoi(strings.TrimPrefix(m[3], "P"))
			}
			c.Wind = w
		case reWindVar.MatchString(t):
			m := reWindVar.FindStringSubmatch(t)
			c.WindVarFrom, c.WindVarTo = atoi(m[1]), atoi(m[2])
		case reRVR.MatchString(t):
			m := reRVR.FindStringSubmatch(t)
			v := RVR{Runway: m[1], Value: atoi(m[3]), Qualifier: m[2], Trend: m[7], Unit: "m"}
			if m[5] != "" {
				v.Max = atoi(m[5])
			}
			if m[6] != "" {
				v.Unit = "ft"
			}
			c.RVR = append(c.RVR, v)
		case reVisSM.MatchString(t):
			m := reVisSM.FindStringSubmatch(t)
			val := float64(atoi(m[2]))
			if m[3] != "" && atoi(m[3]) != 0 {
				val = val / float64(atoi(m[3]))
				// "1 1/2SM": whole part in the previous token
				if i > 0 && isDigits(toks[i-1]) && c.Visibility != nil && c.Visibility.Unit == "" {
					val += c.Visibility.Value
				}
			}
			c.Visibility = &Visibility{Value: val, Unit: "sm", Qualifier: m[1]}
		case isDigits(t) && len(t) == 1 || isDigits(t) && len(t) == 2 && i+1 < len(toks) && reVisSM.MatchString(toks[i+1]) && strings.Contains(toks[i+1], "/"):
			// whole miles before a fraction: keep it for the next token
			c.Visibility = &Visibility{Value: float64(atoi(t))}
		case reVisM.MatchString(t) && c.Visibility == nil || reVisM.MatchString(t) && (c.Visibility != nil && c.Visibility.Direction == "" && c.Visibility.Unit == "m"):
			m := reVisM.FindStringSubmatch(t)
			v := &Visibility{Value: float64(atoi(m[1])), Unit: "m"}
			if m[2] == "NDV" {
				v.NoDirVar = true
			} else {
				v.Direction = m[2]
			}
			if c.Visibility == nil || v.Direction == "" {
				c.Visibility = v
			}
		case reCloud.MatchString(t):
			m := reCloud.FindStringSubmatch(t)
			cl := Cloud{Cover: m[1], HeightFt: -1, Type: m[3]}
			if cl.Type == "///" {
				cl.Type = ""
			}
			if m[2] != "///" {
				cl.HeightFt = atoi(m[2]) * 100
			}
			c.Clouds = append(c.Clouds, cl)
		case reVV.MatchString(t):
			v := -1
			if s := t[2:]; s != "///" {
				v = atoi(s) * 100
			}
			c.VerticalVisibilityFt = &v
		case t == "NSC" || t == "NCD" || t == "SKC" || t == "CLR":
			c.NoCloud = t
		case reQNH.MatchString(t):
			c.QNH = &Pressure{Value: atoi(t[1:]), Unit: "hpa"}
		case reAltim.MatchString(t):
			c.QNH = &Pressure{Value: atoi(t[1:]), Unit: "inhg"}
		case reTemp.MatchString(t) && strings.Contains(t, "/") && !strings.HasPrefix(t, "R"):
			m := reTemp.FindStringSubmatch(t)
			if v, ok := temp(m[1]); ok {
				c.TempC = &v
			}
			if v, ok := temp(m[2]); ok {
				c.DewPointC = &v
			}
		case reTX.MatchString(t):
			m := reTX.FindStringSubmatch(t)
			v, _ := temp(m[2])
			ta := &TempAt{TempC: v, Day: atoi(m[3]), Hour: atoi(m[4])}
			if m[1] == "X" {
				c.TempMax = ta
			} else {
				c.TempMin = ta
			}
		case t == "WS":
			j := i + 1
			for j < len(toks) && (toks[j] == "ALL" || toks[j] == "RWY" || strings.HasPrefix(toks[j], "R") && len(toks[j]) <= 4) {
				j++
			}
			c.Windshear = append(c.Windshear, strings.Join(toks[i:j], " "))
			i = j - 1
		case strings.HasPrefix(t, "RE") && len(t) >= 4 && isWeatherCode(t[2:]):
			c.Recent = append(c.Recent, t[2:])
		case isWeatherCode(t):
			m := reWeather.FindStringSubmatch(t)
			p := Phenomenon{Intensity: m[1], Descriptor: m[2], Code: t}
			for s := m[3]; len(s) >= 2; s = s[2:] {
				p.Phenomena = append(p.Phenomena, s[:2])
			}
			c.Weather = append(c.Weather, p)
		default:
			unparsed = append(unparsed, t)
		}
	}
	// a leftover whole-mile placeholder that never met its fraction is not a visibility
	if c.Visibility != nil && c.Visibility.Unit == "" {
		c.Visibility = nil
	}
	return unparsed
}

func isWeatherCode(t string) bool {
	m := reWeather.FindStringSubmatch(t)
	return m != nil && (m[2] != "" || m[3] != "") && t != "" && !(m[1] == "" && m[2] == "" && m[3] == "")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func temp(s string) (int, bool) {
	if s == "" || s == "//" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "M")
	n := atoi(strings.TrimPrefix(s, "M"))
	if neg {
		n = -n
	}
	return n, true
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// decodeTAF reads a TAF.
func decodeTAF(r *Report, toks []string) {
	i := 0
	if i < len(toks) && toks[i] == "TAF" {
		i++
	}
	for i < len(toks) && (toks[i] == "AMD" || toks[i] == "COR") {
		if toks[i] == "AMD" {
			r.Amended = true
		} else {
			r.Correction = true
		}
		i++
	}
	if i < len(toks) && reICAO.MatchString(toks[i]) {
		r.Station = toks[i]
		i++
	}
	if i < len(toks) {
		if m := reTime.FindStringSubmatch(toks[i]); m != nil {
			r.Day, r.Hour, r.Minute = atoi(m[1]), atoi(m[2]), atoi(m[3])
			i++
		}
	}
	if i < len(toks) && toks[i] == "NIL" {
		r.Nil = true
		return
	}
	if i < len(toks) {
		if m := reValid.FindStringSubmatch(toks[i]); m != nil {
			r.ValidFrom, r.ValidTo = m[1]+"/"+m[2], m[3]+"/"+m[4]
			i++
		}
	}
	// split the rest into the base forecast and the change groups
	isChange := func(t string) bool {
		return t == "BECMG" || t == "TEMPO" || t == "PROB30" || t == "PROB40" || reFM.MatchString(t)
	}
	j := i
	for j < len(toks) && !isChange(toks[j]) {
		j++
	}
	base := Period{Type: "BASE"}
	base.Unparsed = readConditions(&base.Conditions, toks[i:j])
	r.Conditions = base.Conditions
	r.Unparsed = base.Unparsed
	for j < len(toks) {
		k := j + 1
		p := Period{Type: toks[j]}
		if m := reFM.FindStringSubmatch(toks[j]); m != nil {
			p.Type = "FM"
			p.From = m[1] + "/" + m[2] + m[3]
		}
		if (toks[j] == "PROB30" || toks[j] == "PROB40") && k < len(toks) && toks[k] == "TEMPO" {
			p.Type += " TEMPO"
			k++
		}
		if p.Type != "FM" && k < len(toks) {
			if m := reValid.FindStringSubmatch(toks[k]); m != nil {
				p.From, p.To = m[1]+"/"+m[2], m[3]+"/"+m[4]
				k++
			}
		}
		e := k
		for e < len(toks) && !isChange(toks[e]) {
			e++
		}
		p.Unparsed = readConditions(&p.Conditions, toks[k:e])
		r.Trends = append(r.Trends, p)
		j = e
	}
}

var (
	reATISInfo    = regexp.MustCompile(`\bATIS\s+(?:INFO(?:RMATION)?\s+)?([A-Z])\b`)
	reATISStation = regexp.MustCompile(`\b([A-Z]{4})\s+(?:ARR\s+|DEP\s+|ARR/DEP\s+|DEP/ARR\s+)?(?:D-)?ATIS\b`)
	reATISTime    = regexp.MustCompile(`\b(\d{2})(\d{2})Z\b`)
	reRunway      = regexp.MustCompile(`\bRWY\s+(\d{2}[LCR]?)\b`)
	reATISQNH     = regexp.MustCompile(`\bQNH\s*(\d{4})\b`)
	reATISWind    = regexp.MustCompile(`\b(VRB|\d{3})/(\d{2,3})\s?KT\b`)
	reATISTemp    = regexp.MustCompile(`\b(?:TEMP|T)\s*(M?\d{2})\b`)
	reATISDew     = regexp.MustCompile(`\b(?:DEW\s*POINT|DP)\s*(M?\d{2})\b`)
)

// decodeATIS reads the elements an ATIS states in common wording: information
// letter, time, runways in use, wind, QNH, temperature and dew point. The
// wording of an ATIS is not standard, so only these are read; the rest stays in
// the raw text.
func decodeATIS(r *Report, text string) {
	if m := reATISInfo.FindStringSubmatch(text); m != nil {
		r.Info = m[1]
	}
	if m := reATISStation.FindStringSubmatch(text); m != nil {
		r.Station = m[1]
	}
	if m := reATISTime.FindStringSubmatch(text); m != nil {
		r.Hour, r.Minute = atoi(m[1]), atoi(m[2])
	}
	seen := map[string]bool{}
	for _, m := range reRunway.FindAllStringSubmatch(text, 8) {
		if !seen[m[1]] {
			seen[m[1]] = true
			r.Runways = append(r.Runways, m[1])
		}
	}
	if m := reATISQNH.FindStringSubmatch(text); m != nil {
		r.QNH = &Pressure{Value: atoi(m[1]), Unit: "hpa"}
	}
	if m := reATISWind.FindStringSubmatch(text); m != nil {
		w := &Wind{Speed: atoi(m[2]), Unit: "kt"}
		if m[1] == "VRB" {
			w.Direction = -1
		} else {
			w.Direction = atoi(m[1])
		}
		r.Wind = w
	}
	if m := reATISTemp.FindStringSubmatch(text); m != nil {
		if v, ok := temp(m[1]); ok {
			r.TempC = &v
		}
	}
	if m := reATISDew.FindStringSubmatch(text); m != nil {
		if v, ok := temp(m[1]); ok {
			r.DewPointC = &v
		}
	}
}
