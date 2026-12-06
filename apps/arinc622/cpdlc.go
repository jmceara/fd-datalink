package arinc622

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CPDLC is a decoded FANS-1/A CPDLC message (ATCUplinkMessage or
// ATCDownlinkMessage of RTCA DO-258A).
type CPDLC struct {
	// Uplink is true for ground-to-air messages.
	Uplink bool
	// MsgID is the message identification number; MsgRef the number of the
	// message it answers (valid when HasRef). Time is the timestamp "HH:MM:SS"
	// (valid when HasTime).
	MsgID   int
	MsgRef  int
	HasRef  bool
	Time    string
	HasTime bool
	// Elements are the message elements in order (one to five).
	Elements []Element
	// Partial is true when an element's arguments could not all be decoded
	// (the text keeps the [placeholders] of the missing ones).
	Partial bool
	// Err is set when the message could not be decoded at all.
	Err string
}

// Element is one message element: its number (UMn or DMn), its text with the
// decoded arguments, and whether every argument was decoded.
type Element struct {
	Num      int
	Text     string
	Complete bool
}

// Text returns all the elements joined with "; ".
func (c CPDLC) Text() string {
	parts := make([]string, 0, len(c.Elements))
	for _, e := range c.Elements {
		parts = append(parts, e.Text)
	}
	return strings.Join(parts, "; ")
}

// argTypes are the argument type names that appear in the element table, in
// the order used to split the concatenated names (longest first).
var argTypes = func() []string {
	t := []string{"ATISCode", "Altimeter", "Altitude", "BeaconCode", "Degrees", "DistanceOffset", "Direction",
		"ErrorInformation", "FreeText", "Frequency", "HoldClearance", "ICAOfacilitydesignation", "ICAOunitname",
		"Position", "PositionReport", "Predepartureclearance", "ProcedureName", "RemainingFuel", "RemainingSouls",
		"RouteClearance", "Speed", "Time", "ToFrom", "Distance", "Tp4table", "VersionNumber", "VerticalRate"}
	sort.Slice(t, func(i, j int) bool { return len(t[i]) > len(t[j]) })
	return t
}()

// splitArgs splits "TimePositionAltitude" into its argument type names;
// nil for "NULL" and for names it cannot split.
func splitArgs(s string) []string {
	if s == "NULL" || s == "" {
		return nil
	}
	var out []string
	for s != "" {
		found := false
		for _, t := range argTypes {
			if strings.HasPrefix(s, t) {
				out = append(out, t)
				s = s[len(t):]
				found = true
				break
			}
		}
		if !found {
			return append(out, "?"+s)
		}
	}
	return out
}

var (
	uplinkByNum   = indexElements(uplinkElements)
	downlinkByNum = indexElements(downlinkElements)
)

func indexElements(t []element) map[int]*element {
	m := make(map[int]*element, len(t))
	for i := range t {
		m[t[i].num] = &t[i]
	}
	return m
}

// ParseCPDLC decodes a CPDLC payload (without the CRC). uplink selects the
// message set: ground-to-air or air-to-ground.
func ParseCPDLC(payload []byte, uplink bool) CPDLC {
	c := CPDLC{Uplink: uplink}
	if len(payload) == 0 {
		c.Err = "empty payload"
		return c
	}
	if err := c.parse(&bitReader{b: payload}); err != nil {
		c.Err = err.Error()
	}
	return c
}

func (c *CPDLC) parse(r *bitReader) error {
	hasSeq, err := r.flag() // preamble of the message: optional element sequence
	if err != nil {
		return err
	}
	hasRef, err := r.flag() // preamble of the header: optional reference, timestamp
	if err != nil {
		return err
	}
	hasTime, err := r.flag()
	if err != nil {
		return err
	}
	if c.MsgID, err = r.constrained(0, 63); err != nil {
		return err
	}
	if hasRef {
		if c.MsgRef, err = r.constrained(0, 63); err != nil {
			return err
		}
		c.HasRef = true
	}
	if hasTime {
		h, err1 := r.constrained(0, 23)
		m, err2 := r.constrained(0, 59)
		s, err3 := r.constrained(0, 59)
		if err := errors.Join(err1, err2, err3); err != nil {
			return err
		}
		c.Time, c.HasTime = fmt.Sprintf("%02d:%02d:%02d", h, m, s), true
	}
	first, err := c.readElement(r)
	if err != nil {
		return err
	}
	c.Elements = append(c.Elements, first)
	if !hasSeq || !first.Complete {
		if hasSeq && !first.Complete {
			c.Partial = true
		}
		c.Partial = c.Partial || !first.Complete
		return nil
	}
	n, err := r.constrained(1, 4)
	if err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		e, err := c.readElement(r)
		if err != nil {
			c.Partial = true
			return nil // keep what was decoded
		}
		c.Elements = append(c.Elements, e)
		if !e.Complete {
			c.Partial = true
			break
		}
	}
	return nil
}

// readElement reads one element id and as many arguments as it can.
func (c *CPDLC) readElement(r *bitReader) (Element, error) {
	var el *element
	max := 128
	if c.Uplink {
		max = 182
	}
	num, err := r.constrained(0, max)
	if err != nil {
		return Element{}, err
	}
	if c.Uplink {
		el = uplinkByNum[num]
	} else {
		el = downlinkByNum[num]
	}
	if el == nil {
		return Element{}, fmt.Errorf("unknown element %d", num)
	}
	e := Element{Num: num, Text: el.text, Complete: true}
	for _, t := range splitArgs(el.args) {
		v, ok := readArg(r, t)
		ph := "[" + strings.ToLower(t) + "]"
		if ok {
			e.Text = strings.Replace(e.Text, ph, v, 1)
			continue
		}
		e.Complete = false
		break
	}
	return e, nil
}

// readArg decodes one argument of a known type. It returns false when the
// type is not supported or the data ended; the reader is then unusable for
// further arguments.
func readArg(r *bitReader, typ string) (string, bool) {
	s, err := decodeArg(r, typ)
	return s, err == nil
}

var errUnsupported = errors.New("arinc622: unsupported argument type")

func decodeArg(r *bitReader, typ string) (string, error) {
	switch typ {
	case "Altitude":
		return readAltitude(r)
	case "Time":
		h, err1 := r.constrained(0, 23)
		m, err2 := r.constrained(0, 59)
		if err := errors.Join(err1, err2); err != nil {
			return "", err
		}
		return fmt.Sprintf("%02d:%02d", h, m), nil
	case "Position":
		return readPosition(r)
	case "Speed":
		return readSpeed(r)
	case "Degrees":
		ch, err := r.constrained(0, 1)
		if err != nil {
			return "", err
		}
		d, err := r.constrained(1, 360)
		if err != nil {
			return "", err
		}
		return strconv.Itoa(d) + " deg " + [2]string{"magnetic", "true"}[ch], nil
	case "Direction":
		v, err := r.constrained(0, 10)
		if err != nil {
			return "", err
		}
		return directions[v], nil
	case "DistanceOffset":
		ch, err := r.constrained(0, 1)
		if err != nil {
			return "", err
		}
		if ch == 0 {
			v, err := r.constrained(1, 128)
			return strconv.Itoa(v) + " NM", err
		}
		v, err := r.constrained(1, 256)
		return strconv.Itoa(v) + " KM", err
	case "Distance":
		ch, err := r.constrained(0, 1)
		if err != nil {
			return "", err
		}
		if ch == 0 {
			v, err := r.constrained(0, 9999)
			return fmt.Sprintf("%.1f NM", float64(v)/10), err
		}
		v, err := r.constrained(1, 1024)
		return strconv.Itoa(v) + " KM", err
	case "ToFrom":
		v, err := r.constrained(0, 1)
		if err != nil {
			return "", err
		}
		return [2]string{"TO", "FROM"}[v], nil
	case "Frequency":
		return readFrequency(r)
	case "FreeText":
		n, err := r.constrained(1, 256)
		if err != nil {
			return "", err
		}
		return r.ia5(n)
	case "ErrorInformation":
		v, err := r.constrained(0, 16)
		if err != nil {
			return "", err
		}
		return errorInformation[v], nil
	case "VersionNumber":
		v, err := r.constrained(0, 15)
		if err != nil {
			return "", err
		}
		return "VERSION " + strconv.Itoa(v), nil
	case "ICAOfacilitydesignation":
		return r.ia5(4)
	case "ATISCode":
		return r.ia5(1)
	case "BeaconCode":
		var b strings.Builder
		for range 4 {
			d, err := r.constrained(0, 7)
			if err != nil {
				return "", err
			}
			b.WriteByte(byte('0' + d))
		}
		return b.String(), nil
	case "VerticalRate":
		ch, err := r.constrained(0, 1)
		if err != nil {
			return "", err
		}
		if ch == 0 {
			v, err := r.constrained(0, 60)
			return strconv.Itoa(v*100) + " ft/min", err
		}
		v, err := r.constrained(0, 200)
		return strconv.Itoa(v*10) + " m/min", err
	}
	return "", errUnsupported
}

var directions = [...]string{"LEFT", "RIGHT", "EITHER SIDE", "NORTH", "SOUTH", "EAST", "WEST", "NORTH EAST", "NORTH WEST", "SOUTH EAST", "SOUTH WEST"}

var errorInformation = [...]string{"APPLICATION ERROR", "DUPLICATE MESSAGE IDENTIFICATION NUMBER", "UNRECOGNIZED MESSAGE REFERENCE NUMBER",
	"END SERVICE WITH PENDING MESSAGES", "END SERVICE WITH NO VALID RESPONSE", "INSUFFICIENT MESSAGE STORAGE CAPACITY",
	"NO AVAILABLE MESSAGE IDENTIFICATION NUMBER", "COMMANDED TERMINATION", "INSUFFICIENT DATA", "UNEXPECTED DATA", "INVALID DATA",
	"RESERVED ERROR 1", "RESERVED ERROR 2", "RESERVED ERROR 3", "RESERVED ERROR 4", "RESERVED ERROR 5", "RESERVED ERROR 6"}

func readAltitude(r *bitReader) (string, error) {
	ch, err := r.constrained(0, 7)
	if err != nil {
		return "", err
	}
	type spec struct {
		lb, ub, mult int
		unit         string
	}
	specs := [8]spec{{0, 2500, 10, " ft QNH"}, {0, 16000, 1, " m QNH"}, {0, 2100, 10, " ft QFE"}, {0, 7000, 1, " m QFE"},
		{0, 150000, 1, " ft GNSS"}, {0, 50000, 1, " m GNSS"}, {30, 600, 1, "FL"}, {100, 2000, 10, " m"}}
	sp := specs[ch]
	v, err := r.constrained(sp.lb, sp.ub)
	if err != nil {
		return "", err
	}
	if ch == 6 {
		return "FL" + strconv.Itoa(v), nil
	}
	return strconv.Itoa(v*sp.mult) + sp.unit, nil
}

func readSpeed(r *bitReader) (string, error) {
	ch, err := r.constrained(0, 7)
	if err != nil {
		return "", err
	}
	type spec struct {
		lb, ub int
		f      func(int) string
	}
	kt := func(v int) string { return strconv.Itoa(v*10) + " kt" }
	kmh := func(v int) string { return strconv.Itoa(v*10) + " km/h" }
	mach := func(v int) string { return fmt.Sprintf("M%.2f", float64(v)/100) }
	specs := [8]spec{{7, 38, kt}, {10, 137, kmh}, {7, 70, kt}, {10, 137, kmh}, {7, 70, kt}, {10, 265, kmh}, {61, 92, mach}, {93, 604, mach}}
	v, err := r.constrained(specs[ch].lb, specs[ch].ub)
	if err != nil {
		return "", err
	}
	return specs[ch].f(v), nil
}

func readFrequency(r *bitReader) (string, error) {
	ch, err := r.constrained(0, 3)
	if err != nil {
		return "", err
	}
	switch ch {
	case 0:
		v, err := r.constrained(2850, 28000)
		return strconv.Itoa(v) + " kHz", err
	case 1:
		v, err := r.constrained(117000, 138000)
		return fmt.Sprintf("%.3f MHz", float64(v)/1000), err
	case 2:
		v, err := r.constrained(225000, 399975)
		return fmt.Sprintf("%.3f MHz", float64(v)/1000), err
	}
	return "", errUnsupported
}

// readPosition reads the named positions (fix, navaid, airport) and latitude/
// longitude; the place/bearing/distance position is not decoded.
func readPosition(r *bitReader) (string, error) {
	ch, err := r.constrained(0, 4)
	if err != nil {
		return "", err
	}
	if ch == 3 {
		return readLatLon(r)
	}
	var lo, hi int
	switch ch {
	case 0:
		lo, hi = 1, 5
	case 1:
		lo, hi = 1, 4
	case 2:
		lo, hi = 4, 4
	default:
		return "", errUnsupported
	}
	n := lo
	if hi > lo {
		if n, err = r.constrained(lo, hi); err != nil {
			return "", err
		}
	}
	return r.ia5(n)
}

// readLatLon reads a latitude and a longitude (degrees, tenths of a minute,
// hemisphere) and writes them as "S22 24.6 W047 34.4".
func readLatLon(r *bitReader) (string, error) {
	ld, err1 := r.constrained(0, 90)
	lm, err2 := r.constrained(0, 599)
	ldir, err3 := r.constrained(0, 1)
	od, err4 := r.constrained(0, 180)
	om, err5 := r.constrained(0, 599)
	odir, err6 := r.constrained(0, 1)
	if err := errors.Join(err1, err2, err3, err4, err5, err6); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%02d %04.1f %s%03d %04.1f", [2]string{"N", "S"}[ldir], ld, float64(lm)/10,
		[2]string{"E", "W"}[odir], od, float64(om)/10), nil
}
