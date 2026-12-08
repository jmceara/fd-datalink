package atn

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// Application entity qualifiers of the ATN air-ground applications (the calling-AE-qualifier of an association
// request names the application).
const (
	QualADS     = 0
	QualCM      = 1
	QualCPDLC   = 2
	QualATIS    = 3
	QualPMCPDLC = 22
	qualUnknown = -1
)

// QualifierName names an application entity qualifier.
func QualifierName(q int64) string {
	switch q {
	case QualADS:
		return "ADS"
	case QualCM:
		return "CM"
	case QualCPDLC:
		return "CPDLC"
	case QualATIS:
		return "D-ATIS"
	case 10:
		return "ARF"
	case 11:
		return "D-METAR"
	case 12:
		return "GAC"
	case QualPMCPDLC:
		return "PM-CPDLC"
	}
	return fmt.Sprintf("application %d", q)
}

// APDU is what the upper layers of one transport service data unit carried, layer by layer.
type APDU struct {
	// SPDU is the first octet of a short-form session unit (0 in the data transfer phase, where the session layer
	// adds nothing); Session names it.
	SPDU    byte
	Session string
	// Presentation names the short-form presentation unit, or "Fully-encoded data" in the data transfer phase.
	Presentation string
	// ContextID is the presentation context of fully encoded data: 1 = ACSE, 3 = the application.
	ContextID int64
	// ACSE is the association control unit, when there is one; ACSEKind names it ("AARQ", "AARE", "RLRQ", "RLRE",
	// "ABRT").
	ACSE     *per.Value
	ACSEKind string
	// Qualifier is the calling application entity qualifier of an association request (-1 when none).
	Qualifier int64
	// App names the application ("CM", "CPDLC", "ADS-C") whose unit AppValue is (read as type AppType).
	App      string
	AppType  string
	AppValue *per.Value
	// Message is the message a protected unit carries inside its bit string, decoded: a CPDLC ATCUplinkMessage or
	// ATCDownlinkMessage, or an ADS-C contract, report or answer.
	Message *per.Value
	// Flight is an aircraft flight identification the unit carries (a CM logon, a CPDLC forward header).
	Flight string
	// Position is where the aircraft is, when the unit says it.
	Position *Position
	// Raw holds the application octets that could not be read; Err says why.
	Raw []byte
	Err string

	// contexts is the decoder's map of application context names to qualifiers; learnt is the qualifier found
	// through it for this unit.
	contexts map[string]int64
	learnt   int64
}

// Decoder reads transport service data units. It remembers which application each transport connection carries
// (learnt from the association request) so that the units of the data transfer phase, which do not say it, are
// read with the right module. It is not safe for concurrent use.
type Decoder struct {
	apps map[string]appEntry
	// peers pairs the two ends of the transport connections seen being set up.
	peers map[string]appPeer
	// contexts maps the application context names seen in association requests to the AE qualifier those requests
	// named, so that a response or refusal on a connection whose request was not received is still read with the
	// right module (a ground-initiated CM contact is answered by the aircraft on a connection set up by the ground).
	contexts map[string]int64
}

type appPeer struct {
	other string
	last  time.Time
}

type appEntry struct {
	qual int64
	last time.Time
}

// Limits of the connection memory.
const (
	maxConns = 1024
	connTTL  = 2 * time.Hour
)

// NewDecoder returns a decoder.
func NewDecoder() *Decoder {
	return &Decoder{apps: map[string]appEntry{}, peers: map[string]appPeer{}, contexts: map[string]int64{}}
}

// Link tells the decoder that two connection keys are the two ends of one transport connection (seen in a
// connection request and its confirm), so that what is learnt on one serves both.
func (d *Decoder) Link(a, b string, now time.Time) {
	if a == "" || b == "" || a == b {
		return
	}
	if len(d.peers) >= 2*maxConns {
		for k, p := range d.peers {
			if now.Sub(p.last) > connTTL || len(d.peers) >= 2*maxConns {
				delete(d.peers, k)
			}
		}
	}
	d.peers[a] = appPeer{b, now}
	d.peers[b] = appPeer{a, now}
	if e, ok := d.apps[a]; ok {
		d.remember(b, e.qual, now)
	} else if e, ok := d.apps[b]; ok {
		d.remember(a, e.qual, now)
	}
}

func (d *Decoder) remember(key string, q int64, now time.Time) {
	if key == "" {
		return
	}
	if len(d.apps) >= maxConns {
		var oldest string
		for k, e := range d.apps {
			if now.Sub(e.last) > connTTL {
				delete(d.apps, k)
				continue
			}
			if oldest == "" || e.last.Before(d.apps[oldest].last) {
				oldest = k
			}
		}
		if len(d.apps) >= maxConns {
			delete(d.apps, oldest)
		}
	}
	d.apps[key] = appEntry{q, now}
}

// Decode reads one TSDU. fromAir is set when the aircraft sent it. conn identifies the transport connection end
// (any stable string, "" when unknown); peer, when not "", is the other end's key.
func (d *Decoder) Decode(p []byte, fromAir bool, conn, peer string, now time.Time) *APDU {
	a := &APDU{Qualifier: qualUnknown, contexts: d.contexts, learnt: qualUnknown}
	if linkErr != nil {
		a.Err = linkErr.Error()
		return a
	}
	if len(p) == 0 {
		return nil
	}
	if p, ok := d.peers[conn]; ok && peer == "" && now.Sub(p.last) <= connTTL {
		peer = p.other
	}
	hint := int64(qualUnknown)
	if e, ok := d.apps[conn]; ok && now.Sub(e.last) <= connTTL {
		hint = e.qual
	}
	if p[0]&0x80 != 0 {
		if !a.session(p) {
			return nil
		}
		if len(p) > 2 {
			a.acse(p[2:], fromAir, hint)
		}
	} else {
		a.fully(p, fromAir, hint)
	}
	q := a.Qualifier
	if q == qualUnknown {
		q = a.learnt
	}
	if q != qualUnknown && conn != "" {
		d.remember(conn, q, now)
		if peer != "" {
			d.remember(peer, q, now)
		}
	}
	a.contexts = nil
	return a
}

// session reads the short-form SPDU and the PPDU octet after it (ETSI EN 303 214 tables 5 and 6); false when the
// first octet is no short-form SPDU.
func (a *APDU) session(p []byte) bool {
	s := p[0]
	a.SPDU = s
	switch s & 0xF8 {
	case 0xE8:
		a.Session = "Short Connect (SCN)"
	case 0xF8:
		a.Session = "Short Connect Continue (SCNC)"
	case 0xF0:
		a.Session = "Short Accept (SAC)"
	case 0xD8:
		a.Session = "Short Accept Continue (SACC)"
	case 0xE0:
		a.Session = "Short Refuse (SRF): " + [...]string{"transport connection kept, transient", "transport connection kept, persistent", "transport connection released, transient", "transport connection released, persistent"}[s&3]
	case 0xA0:
		a.Session = "Short Refuse Continue (SRFC)"
	default:
		return false
	}
	if len(p) < 2 {
		return true
	}
	c := p[1]
	enc := "unaligned PER"
	if c&3 != 2 {
		enc = fmt.Sprintf("encoding %d", c&3)
	}
	switch s & 0xF8 {
	case 0xE8, 0xF8:
		a.Presentation = "Short Connect (SHORT-CP), " + enc
	case 0xF0, 0xD8:
		a.Presentation = "Short Connect Accept (SHORT-CPA), " + enc
	default:
		reasons := []string{"presentation user", "reason not specified (transient)", "temporary congestion (transient)",
			"local limit exceeded (transient)", "called presentation address unknown (permanent)",
			"protocol version not supported (permanent)", "default context not supported (permanent)", "user data not readable (permanent)"}
		a.Presentation = "Short Connect Reject (SHORT-CPR): " + reasons[c>>4&7] + ", " + enc
	}
	return true
}

// fully reads presentation fully encoded data: the data transfer phase, where the session adds no octet. When it
// is not that, the octets may be an ACSE unit alone (an abort carried in a disconnect request).
func (a *APDU) fully(p []byte, fromAir bool, hint int64) {
	v, err := per.DecodeAll(ulcsReg.Get("Fully-encoded-data"), p)
	if err != nil || len(v.Kids) != 1 {
		b := *a
		if b.acse(p, fromAir, hint) && b.Err == "" {
			*a = b
			return
		}
		a.Err = "presentation data not readable"
		a.Raw = p
		return
	}
	pdv := v.Kids[0]
	a.Presentation = "Fully-encoded data"
	if id := pdv.Kid("presentation-context-identifier"); id != nil {
		a.ContextID = id.Int
	}
	data, ok := payload(pdv.Kid("presentation-data-values"))
	if !ok {
		a.Err = "presentation data values not in an arbitrary or open encoding"
		return
	}
	switch a.ContextID {
	case 1:
		a.acse(data, fromAir, hint)
	case 3:
		a.app(data, fromAir, hint, "")
	default:
		a.Err = fmt.Sprintf("presentation context %d unknown", a.ContextID)
		a.Raw = data
	}
}

// payload returns the octets of an EXTERNAL or presentation data value encoding (arbitrary bit string or open
// type).
func payload(enc *per.Value) ([]byte, bool) {
	if enc == nil || len(enc.Kids) != 1 {
		return nil, false
	}
	k := enc.Kids[0]
	switch k.Name {
	case "arbitrary", "single-ASN1-type", "octet-aligned":
		return k.Bits, true
	}
	return nil, false
}

// acse reads an ACSE unit and the application unit its user information carries. It reports false when the octets
// are not an ACSE unit.
func (a *APDU) acse(p []byte, fromAir bool, hint int64) bool {
	v, err := per.DecodeAll(ulcsReg.Get("ACSE-apdu"), p)
	if err != nil || len(v.Kids) != 1 {
		if a.Session != "" {
			a.Err = "ACSE unit not readable"
			if err != nil {
				a.Err += ": " + err.Error()
			}
			a.Raw = p
		}
		return false
	}
	a.ACSE = v
	k := v.Kids[0]
	a.ACSEKind = strings.ToUpper(k.Name)
	name := ""
	if c := k.Kid("application-context-name"); c != nil {
		name = c.Scalar()
	}
	if q := k.Path("calling-AE-qualifier", "ae-qualifier-form2"); q != nil && a.ACSEKind == "AARQ" {
		a.Qualifier = q.Int
		hint = q.Int
		a.learnContext(name, q.Int)
	} else if hint == qualUnknown && name != "" {
		if q, ok := a.contexts[name]; ok && q != qualUnknown {
			hint, a.learnt = q, q
		}
	}
	ui := k.Kid("user-information")
	if ui == nil || len(ui.Kids) == 0 {
		return true
	}
	data, ok := payload(ui.Kids[0].Kid("encoding"))
	if !ok {
		return true
	}
	a.app(data, fromAir, hint, a.ACSEKind)
	return true
}

// maxContexts bounds the context name memory: a handful of names exist, so more means hostile input.
const maxContexts = 32

// learnContext records the qualifier an association request names for its context; a name seen with two
// qualifiers is never used again.
func (a *APDU) learnContext(name string, q int64) {
	if name == "" || a.contexts == nil {
		return
	}
	old, ok := a.contexts[name]
	switch {
	case !ok && len(a.contexts) < maxContexts:
		a.contexts[name] = q
	case ok && old != q:
		a.contexts[name] = qualUnknown
	}
}

// candidate is one way to read an application unit.
type candidate struct {
	app, typ string
	reg      *per.Registry
	qual     []int64
}

// candidates lists the application units by direction, in the order they are tried when the connection's
// application is not known.
func candidates(fromAir bool) []candidate {
	if fromAir {
		return []candidate{
			{"CPDLC", "ProtectedAircraftPDUs", cpdlcReg, []int64{QualPMCPDLC}},
			{"CPDLC", "AircraftPDUs", cpdlcReg, []int64{QualCPDLC}},
			{"CM", "CMAircraftMessage", cmReg, []int64{QualCM}},
			{"ADS-C", "ADSAircraftPDUs", adscReg, []int64{QualADS}},
		}
	}
	return []candidate{
		{"CPDLC", "ProtectedGroundPDUs", cpdlcReg, []int64{QualPMCPDLC}},
		{"CPDLC", "GroundPDUs", cpdlcReg, []int64{QualCPDLC}},
		{"CM", "CMGroundMessage", cmReg, []int64{QualCM}},
		{"ADS-C", "ADSGroundPDUs", adscReg, []int64{QualADS}},
	}
}

// app reads an application unit: with the module of the known application first, then every other one, and keeps
// the first reading that uses the octets exactly.
func (a *APDU) app(p []byte, fromAir bool, hint int64, acseKind string) {
	cs := candidates(fromAir)
	if hint != qualUnknown {
		var first, rest []candidate
		for _, c := range cs {
			if c.qual[0] == hint {
				first = append(first, c)
			} else {
				rest = append(rest, c)
			}
		}
		cs = append(first, rest...)
		if hint == QualADS {
			cs = first // never read an ADS-C unit as another application's, which could work by chance
		}
	}
	for _, c := range cs {
		if c.reg == nil {
			continue
		}
		t := c.reg.Get(c.typ)
		if t == nil {
			continue
		}
		v, err := per.DecodeAll(t, p)
		if err != nil {
			continue
		}
		inner, ierr := innerMessage(c, v)
		if ierr != nil {
			continue
		}
		a.App, a.AppType, a.AppValue, a.Message = c.app, c.typ, v, inner
		a.extract()
		return
	}
	a.Err = "application data not readable as CPDLC, CM or ADS-C"
	a.Raw = p
}

// innerMessage decodes the CPDLC message a protected unit carries in its bit string; it fails when the bit string
// is not exactly one message.
func innerMessage(c candidate, v *per.Value) (*per.Value, error) {
	if c.app == "ADS-C" {
		return adscInner(v)
	}
	if c.typ != "ProtectedAircraftPDUs" && c.typ != "ProtectedGroundPDUs" {
		return nil, nil
	}
	pm := findKid(v, "protectedMessage")
	if pm == nil {
		return nil, nil
	}
	name := "ATCUplinkMessage"
	if c.typ == "ProtectedAircraftPDUs" {
		name = "ATCDownlinkMessage"
	}
	// Version 2 is backwards compatible with version 1 and reads both; version 1 is the fallback.
	var err error
	for _, r := range []*per.Registry{cpdlc2Reg, cpdlcReg} {
		m, n, e := per.Decode(r.Get(name), pm.Bits)
		if e == nil && n != pm.NBits {
			e = fmt.Errorf("protected message: %d bits read of %d", n, pm.NBits)
		}
		if e == nil {
			m.Name = name
			return m, nil
		}
		err = e
	}
	return nil, err
}

// findKid searches the tree, depth first, for a value of that name.
func findKid(v *per.Value, name string) *per.Value {
	if v == nil {
		return nil
	}
	if v.Name == name {
		return v
	}
	for _, k := range v.Kids {
		if f := findKid(k, name); f != nil {
			return f
		}
	}
	return nil
}

// findType searches the tree, depth first, for a value of that type.
func findType(v *per.Value, typ string) *per.Value {
	if v == nil {
		return nil
	}
	if v.T != nil && v.T.TypeName() == typ {
		return v
	}
	for _, k := range v.Kids {
		if f := findType(k, typ); f != nil {
			return f
		}
	}
	return nil
}

// extract fills Flight and Position from the application unit.
func (a *APDU) extract() {
	for _, v := range []*per.Value{a.AppValue, a.Message} {
		if a.Flight == "" {
			if f := findKid(v, "aircraftFlightIdentification"); f != nil {
				a.Flight = f.Str
			} else if f := findKid(v, "aircraftID"); f != nil {
				a.Flight = f.Str
			}
		}
		if a.Position == nil {
			if pr := findType(v, "PositionReport"); pr != nil {
				a.Position = reportPosition(pr)
			}
		}
	}
	if a.Position == nil && a.App == "ADS-C" {
		a.Position = adscPosition(a)
	}
}

// reportPosition reads the current position and level of a CPDLC position report, when the position is given as
// latitude and longitude.
func reportPosition(pr *per.Value) *Position {
	ll := findType(pr.Kid("positioncurrent"), "LatitudeLongitude")
	if ll == nil {
		return nil
	}
	lat, ok1 := degrees(ll.Kid("latitude"))
	lon, ok2 := degrees(ll.Kid("longitude"))
	if !ok1 || !ok2 || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return nil
	}
	p := &Position{Lat: round6(lat), Lon: round6(lon), Source: "CPDLC position report"}
	if lt := findType(pr.Kid("level"), "LevelType"); lt != nil && len(lt.Kids) == 1 {
		k := lt.Kids[0]
		switch levelKind(k.Name) {
		case "feet":
			p.AltFt, p.HasAlt = int(k.Int)*10, true
		case "flightlevel":
			p.AltFt, p.HasAlt = int(k.Int)*100, true
		case "meters":
			p.AltFt, p.HasAlt = int(float64(k.Int)/0.3048+0.5), true
		case "flightlevelmetric":
			p.AltFt, p.HasAlt = int(float64(k.Int)*10/0.3048+0.5), true
		}
	}
	return p
}

func round6(v float64) float64 {
	if v < 0 {
		return -round6(-v)
	}
	return float64(int64(v*1e6+0.5)) / 1e6
}

// Summary names the layers: "SCN / AARQ / CM cmLogonRequest", "CPDLC send: dM48PositionReport".
func (a *APDU) Summary() string {
	var s []string
	if a.Session != "" {
		s = append(s, strings.SplitN(a.Session, " (", 2)[0])
	}
	if a.ACSEKind != "" {
		s = append(s, "ACSE "+a.ACSEKind)
	}
	if a.App != "" {
		s = append(s, strings.TrimSpace(a.App+" "+a.what()))
	}
	return strings.Join(s, " / ")
}

// what names the application unit: the chosen alternative, and the message elements of a CPDLC message.
func (a *APDU) what() string {
	v := a.AppValue
	if v == nil || len(v.Kids) == 0 {
		return ""
	}
	w := v.Str
	if w == "" {
		w = v.Kids[len(v.Kids)-1].Name
	}
	if ids := elementIDs(a.messageValue()); len(ids) > 0 {
		w += ": " + strings.Join(ids, ", ")
	}
	return w
}

// messageValue is the CPDLC message of the unit: the inner one of a protected unit, or the one sent in clear.
func (a *APDU) messageValue() *per.Value {
	if a.Message != nil {
		return a.Message
	}
	for _, n := range []string{"ATCUplinkMessage", "ATCDownlinkMessage"} {
		if m := findType(a.AppValue, n); m != nil {
			return m
		}
	}
	return nil
}

// elementIDs names the message elements of a CPDLC message ("UM20", "DM48").
func elementIDs(m *per.Value) []string {
	ids := findKid(m, "elementIds")
	if ids == nil {
		return nil
	}
	var out []string
	for _, e := range ids.Kids {
		if len(e.Kids) == 1 {
			n := e.Kids[0].Name
			if len(n) > 2 && (n[0] == 'u' || n[0] == 'd') && n[1] == 'M' {
				j := 2
				for j < len(n) && n[j] >= '0' && n[j] <= '9' {
					j++
				}
				n = strings.ToUpper(n[:2]) + n[2:j]
			}
			out = append(out, n)
		}
	}
	return out
}

// Text describes every layer, one item per line, the application units as indented trees.
func (a *APDU) Text() string {
	var b strings.Builder
	if a.Session != "" {
		fmt.Fprintf(&b, "X.225 Session: %s\n", a.Session)
	}
	if a.Presentation != "" {
		fmt.Fprintf(&b, "X.226 Presentation: %s", a.Presentation)
		if a.ContextID != 0 {
			fmt.Fprintf(&b, ", context %d", a.ContextID)
		}
		b.WriteString("\n")
	}
	if a.ACSE != nil {
		fmt.Fprintf(&b, "X.227 ACSE %s:\n", a.ACSEKind)
		if len(a.ACSE.Kids) == 1 {
			for _, k := range a.ACSE.Kids[0].Kids {
				if k.Name == "user-information" {
					continue
				}
				b.WriteString(indent(k.Text(acseFormat), 1))
				b.WriteString("\n")
			}
		}
	}
	if a.AppValue != nil {
		fmt.Fprintf(&b, "%s (%s):\n", appTitle(a.App), a.AppType)
		b.WriteString(indent(a.AppValue.Text(format), 1))
		b.WriteString("\n")
	}
	if a.Message != nil {
		fmt.Fprintf(&b, " %s:\n", a.Message.Name)
		for _, k := range a.Message.Kids {
			b.WriteString(indent(k.Text(format), 2))
			b.WriteString("\n")
		}
	}
	if a.Err != "" {
		fmt.Fprintf(&b, "%s\n", a.Err)
	}
	if len(a.Raw) > 0 {
		fmt.Fprintf(&b, " Data (%d octets): %s\n", len(a.Raw), hex.EncodeToString(a.Raw))
	}
	return strings.TrimRight(b.String(), "\n")
}

func appTitle(app string) string {
	switch app {
	case "CM":
		return "ATN Context Management"
	case "CPDLC":
		return "ATN CPDLC"
	case "ADS-C":
		return "ATN ADS-C v2"
	}
	return app
}

// acseFormat renders the qualifier of an association by the application it names.
func acseFormat(v *per.Value) (string, bool) {
	if v.T.TypeName() == "AE-qualifier" && len(v.Kids) == 1 && v.Kids[0].Name == "ae-qualifier-form2" {
		q := v.Kids[0].Int
		return fmt.Sprintf("%d (%s)", q, QualifierName(q)), true
	}
	return "", false
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}
