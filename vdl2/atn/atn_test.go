package atn

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// The vectors are built with the writer of the per package from the type descriptions, value by value, and wrapped
// in the session, presentation and ACSE layers as ETSI EN 303 214 (tables 5 and 6) and the ULCS module describe
// them.

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func enc(t *testing.T, reg *per.Registry, typ string, v *per.Value) ([]byte, int) {
	t.Helper()
	v.T = reg.Get(typ)
	if v.T == nil {
		t.Fatalf("no type %s", typ)
	}
	b, n, err := per.Encode(v)
	if err != nil {
		t.Fatalf("encode %s: %v", typ, err)
	}
	return b, n
}

func oid(t *testing.T, s string) []byte {
	b, err := per.OIDBytes(s, true)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func longTsap(ars []byte) *per.Value {
	return per.V("cMLongTSAP", per.B("rDP", []byte{0x47, 0x00, 0x27, 0x81, 0x42}, 40),
		per.V("shortTsap", per.B("aRS", ars, 24), per.B("locSysNselTsel", []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 1}, 80)))
}

// logonRequest is a CM logon request of flight BAW123 announcing PM-CPDLC version 1.
func logonRequest() *per.Value {
	app := per.V("", per.I("aeQualifier", QualPMCPDLC), per.I("apVersion", 1),
		per.V("apAddress", longTsap([]byte{0xE4, 0x8C, 0x21})))
	app.Kids[2].Kids[0].Name = "longTsap"
	return per.V("", per.V("cmLogonRequest",
		per.S("aircraftFlightIdentification", "BAW123"),
		longTsap([]byte{0xE4, 0x8C, 0x21}),
		per.V("airOnlyInitiatedApplications", per.V("", per.I("aeQualifier", QualPMCPDLC), per.I("apVersion", 1))),
		per.S("facilityDesignation", "EDYY"),
		per.S("airportDeparture", "EGLL"),
		per.S("airportDestination", "LFPG"),
	))
}

// aarq wraps an application unit in an association request with the qualifier, inside SCN + SHORT-CP.
func aarq(t *testing.T, qual int64, data []byte, nbits int) []byte {
	ext := per.V("", per.I("indirect-reference", 3), per.V("encoding", per.B("arbitrary", data, nbits)))
	v := per.V("", per.V("aarq",
		per.B("application-context-name", oid(t, "1.3.27.3.1"), 0),
		per.V("calling-AP-title", per.B("ap-title-form2", oid(t, "1.3.27.0.0.3.1"), 0)),
		per.V("calling-AE-qualifier", per.I("ae-qualifier-form2", qual)),
		per.V("user-information", ext),
	))
	b, _ := enc(t, ulcsReg, "ACSE-apdu", v)
	return append([]byte{0xE8, 0x02}, b...)
}

// fullyEncoded wraps an application unit as presentation data of context 3 (the data transfer phase).
func fullyEncoded(t *testing.T, data []byte, nbits int) []byte {
	v := per.V("", per.V("", per.I("presentation-context-identifier", 3), per.V("presentation-data-values", per.B("arbitrary", data, nbits))))
	b, _ := enc(t, ulcsReg, "Fully-encoded-data", v)
	return b
}

func TestReady(t *testing.T) {
	if err := Ready(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ProtectedAircraftPDUs", "ProtectedGroundPDUs", "AircraftPDUs", "GroundPDUs", "ATCUplinkMessage", "ATCDownlinkMessage"} {
		if cpdlcReg.Get(n) == nil {
			t.Errorf("CPDLC type %s missing", n)
		}
	}
	// Every uplink and downlink element of the version 1 message set is there.
	up := cpdlcReg.Get("ATCUplinkMsgElementId")
	down := cpdlcReg.Get("ATCDownlinkMsgElementId")
	if len(up.Fields) < 183 || len(down.Fields) < 113 {
		t.Fatalf("elements: %d up, %d down", len(up.Fields), len(down.Fields))
	}
	for i, f := range up.Fields {
		if f.Tag != i {
			t.Fatalf("uplink element %d has tag %d", i, f.Tag)
		}
	}
}

func TestCMLogonInAssociationRequest(t *testing.T) {
	data, n := enc(t, cmReg, "CMAircraftMessage", logonRequest())
	tsdu := aarq(t, QualCM, data, n)
	d := NewDecoder()
	a := d.Decode(tsdu, true, "E48C21/0001", "", now)
	if a == nil || a.Err != "" {
		t.Fatalf("%+v", a)
	}
	if a.Session != "Short Connect (SCN)" || !strings.HasPrefix(a.Presentation, "Short Connect (SHORT-CP)") {
		t.Fatalf("session %q presentation %q", a.Session, a.Presentation)
	}
	if a.ACSEKind != "AARQ" || a.Qualifier != QualCM || a.App != "CM" || a.Flight != "BAW123" {
		t.Fatalf("%s %d %s %q", a.ACSEKind, a.Qualifier, a.App, a.Flight)
	}
	txt := a.Text()
	for _, want := range []string{"X.227 ACSE AARQ", "calling-AE-qualifier: 1 (CM)", "aircraftFlightIdentification: BAW123", "airportDestination: LFPG", "aRS: E48C21"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text lacks %q:\n%s", want, txt)
		}
	}
	if s := a.Summary(); s != "Short Connect / ACSE AARQ / CM cmLogonRequest" {
		t.Errorf("summary %q", s)
	}
}

// positionReport is a protected CPDLC downlink: DM48 POSITION REPORT at 52.5 N 0.25 W, FL350.
func positionReport(t *testing.T) ([]byte, int) {
	lat := per.V("latitude", per.V("latitudeType", per.I("latitudeDegrees", 52500)), per.S("latitudeDirection", "north"))
	lon := per.V("longitude", per.V("longitudeType", per.V("longitudeDegreesMinutes", per.I("longitudeWholeDegrees", 0), per.I("minutesLatLon", 1500))), per.S("longitudeDirection", "west"))
	report := per.V("dM48PositionReport",
		per.V("positioncurrent", per.V("latitudeLongitude", lat, lon)),
		per.V("timeatpositioncurrent", per.I("hours", 11), per.I("minutes", 58)),
		per.V("level", per.V("singleLevel", per.I("levelFlightLevel", 350))),
	)
	msg := per.V("",
		per.V("header", per.I("messageIdNumber", 5),
			per.V("dateTime", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 7)),
				per.V("timehhmmss", per.V("hoursminutes", per.I("hours", 11), per.I("minutes", 59)), per.I("seconds", 30)))),
		per.V("messageData", per.V("elementIds", per.V("", report))),
	)
	inner, n := enc(t, cpdlcReg, "ATCDownlinkMessage", msg)
	pdu := per.V("", per.V("send", per.B("protectedMessage", inner, n), per.B("integrityCheck", []byte{0xDE, 0xAD, 0xBE, 0xEF}, 32)))
	return enc(t, cpdlcReg, "ProtectedAircraftPDUs", pdu)
}

func TestCPDLCPositionReportInDataPhase(t *testing.T) {
	data, n := positionReport(t)
	tsdu := fullyEncoded(t, data, n)
	if tsdu[0] != 0x00 || tsdu[1]&0xF0 != 0xA0 {
		t.Fatalf("fully encoded data starts %x", tsdu[:2])
	}
	a := NewDecoder().Decode(tsdu, true, "", "", now)
	if a == nil || a.Err != "" || a.App != "CPDLC" || a.Message == nil {
		t.Fatalf("%+v", a)
	}
	p := a.Position
	if p == nil || p.Lat != 52.5 || p.Lon != -0.25 || !p.HasAlt || p.AltFt != 35000 {
		t.Fatalf("position %+v", p)
	}
	txt := a.Text()
	for _, want := range []string{"ATN CPDLC (ProtectedAircraftPDUs)", "DM48", "POSITION REPORT", "52.5000 N 0.2500 W", "FL350", "2026-12-07 11:59:30 UTC", "timeatpositioncurrent: 11:58"} {
		if !strings.Contains(txt+a.Summary(), want) {
			t.Errorf("lacks %q:\n%s\n%s", want, a.Summary(), txt)
		}
	}
}

func TestQualifierLearntFromAssociation(t *testing.T) {
	// A CM ground message whose octets also read as a CPDLC uplink would be taken for CPDLC without the connection's
	// memory; the association request says CM.
	d := NewDecoder()
	data, n := enc(t, cmReg, "CMAircraftMessage", logonRequest())
	d.Decode(aarq(t, QualCM, data, n), true, "E48C21/0007", "E48C21/0102", now)
	if e, ok := d.apps["E48C21/0102"]; !ok || e.qual != QualCM {
		t.Fatalf("peer not remembered: %+v", d.apps)
	}
	resp := per.V("", per.V("cmLogonResponse", per.V("airInitiatedApplications", per.V("", per.I("aeQualifier", QualPMCPDLC), per.I("apVersion", 1), per.V("apAddress", per.V("shortTsap", per.B("locSysNselTsel", make([]byte, 10), 80)))))))
	data, n = enc(t, cmReg, "CMGroundMessage", resp)
	a := d.Decode(fullyEncoded(t, data, n), false, "E48C21/0102", "", now)
	if a.App != "CM" || a.AppType != "CMGroundMessage" {
		t.Fatalf("%s %s %s", a.App, a.AppType, a.Err)
	}
}

// A CM contact started by a ground station is answered by the aircraft with a refused association response on a
// connection whose request may not have been received. Its one octet also reads as a CPDLC provider abort; the
// application context name, learnt from an earlier logon of a known qualifier, says CM. Seen on the air.
func TestContextNameLearntFromLogon_RegressionCMContact(t *testing.T) {
	resp := per.V("", per.S("cmContactResponse", "contactSuccess"))
	data, n := enc(t, cmReg, "CMAircraftMessage", resp)
	ext := per.V("", per.I("indirect-reference", 3), per.V("encoding", per.B("arbitrary", data, n)))
	v := per.V("", per.V("aare",
		per.B("application-context-name", oid(t, "1.3.27.3.1"), 0),
		per.I("result", 1),
		per.V("result-source-diagnostic", per.I("acse-service-user", 0)),
		per.V("user-information", ext),
	))
	b, _ := enc(t, ulcsReg, "ACSE-apdu", v)
	refuse := append([]byte{0xE3, 0x02}, b...)

	// Without anything learnt, the octets are taken for the first module that reads them.
	if a := NewDecoder().Decode(refuse, true, "C038A3/0005", "", now); a.App != "CPDLC" {
		t.Fatalf("baseline: %s %s", a.App, a.Err)
	}
	d := NewDecoder()
	logon, ln := enc(t, cmReg, "CMAircraftMessage", logonRequest())
	d.Decode(aarq(t, QualCM, logon, ln), true, "C038A3/0006", "", now)
	a := d.Decode(refuse, true, "C038A3/0005", "", now)
	if a.App != "CM" || a.AppType != "CMAircraftMessage" || !strings.Contains(a.Text(), "cmContactResponse: contactSuccess") {
		t.Fatalf("%s %s %s: %s", a.App, a.AppType, a.Err, a.Text())
	}
	if e, ok := d.apps["C038A3/0005"]; !ok || e.qual != QualCM {
		t.Fatalf("connection not remembered: %+v", d.apps)
	}
	if a.Summary() != "Short Refuse / ACSE AARE / CM cmContactResponse" {
		t.Errorf("summary %q", a.Summary())
	}
	// A name seen with two qualifiers is no longer trusted.
	d.Decode(aarq(t, QualPMCPDLC, logon, ln), true, "C038A3/0007", "", now)
	if a := d.Decode(refuse, true, "C038A3/0008", "", now); a.App != "CPDLC" {
		t.Fatalf("ambiguous name still used: %s", a.App)
	}
}

func TestUplinkClimbInClear(t *testing.T) {
	msg := per.V("", per.V("send",
		per.V("header", per.I("messageIdNumber", 12), per.I("messageRefNumber", 5),
			per.V("dateTime", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 7)),
				per.V("timehhmmss", per.V("hoursminutes", per.I("hours", 12), per.I("minutes", 1)), per.I("seconds", 0))),
			per.S("logicalAck", "required")),
		per.V("messageData", per.V("elementIds", per.V("", per.V("uM20Level", per.V("singleLevel", per.I("levelFlightLevel", 370)))))),
	))
	data, n := enc(t, cpdlcReg, "GroundPDUs", msg)
	a := NewDecoder().Decode(fullyEncoded(t, data, n), false, "", "", now)
	if a.App != "CPDLC" || !strings.Contains(a.Summary(), "UM20") || !strings.Contains(a.Text(), "CLIMB TO [level]") || !strings.Contains(a.Text(), "FL370") {
		t.Fatalf("%s\n%s", a.Summary(), a.Text())
	}
}

func adsDateTime(name string) *per.Value {
	return per.V(name, per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 8)),
		per.V("time", per.I("hours", 12), per.I("minutes", 30), per.I("seconds", 15)))
}

// adsReportUnit is a periodic report inside its protected PDU, as an aircraft sends it.
func adsReportUnit(t *testing.T) ([]byte, int) {
	t.Helper()
	coordinate := func(name, dir string, deg, min, tenths int64) *per.Value {
		return per.V(name, per.S("direction", dir), per.I("degrees", deg), per.I("minutes", min), per.I("seconds", tenths))
	}
	report := per.V("", per.V("periodic-report", per.V("report",
		per.V("position", coordinate("latitude", "north", 48, 7, 300), coordinate("longitude", "east", 11, 30, 0), per.I("level", 3700)),
		adsDateTime("time"),
		per.V("fom", per.I("estimated-position-uncertainty", 5), per.I("multiple-navigational-units-operating", 1), per.I("aais-availability", 1)),
		per.I("contract-number", 7))))
	inner, n := enc(t, adscReg, "ADSReport", report)
	pdu := per.V("", adsPMTime(), per.V("adsAircraftPdu", per.V("aDS-report-PDU", per.S("contract-type", "periodic-contract"),
		per.V("ic-report", per.B("aDSMessage", inner, n), per.B("integrityCheck", []byte{0, 0, 0, 0}, 32)))))
	return enc(t, adscReg, "ADSAircraftPDUs", pdu)
}

func adsPMTime() *per.Value {
	return per.V("timestamp", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 8)),
		per.V("time", per.I("timeHours", 12), per.I("timeMinutes", 30)))
}

func TestADSCPeriodicReport(t *testing.T) {
	d := NewDecoder()
	data, n := adsReportUnit(t)
	a := d.Decode(aarq(t, QualADS, data, n), true, "A/0102", "", now)
	if a.App != "ADS-C" || a.Message == nil || a.Message.Name != "ADSReport" {
		t.Fatalf("%+v\n%s", a, a.Text())
	}
	p := a.Position
	if p == nil || p.Lat != 48.125 || p.Lon != 11.5 || p.AltFt != 37000 || p.Source != "ADS-C report" {
		t.Fatalf("position %+v\n%s", p, a.Text())
	}
	for _, want := range []string{"ATN ADS-C v2", "48.1250 N", "11.5000 E", "37000 ft", "12:30:15", "0.05 nm"} {
		if !strings.Contains(a.Text(), want) {
			t.Errorf("no %q in\n%s", want, a.Text())
		}
	}
	// A CPDLC position report on the same connection is not read as CPDLC.
	data, n = positionReport(t)
	if a = d.Decode(fullyEncoded(t, data, n), true, "A/0102", "", now); a.App == "CPDLC" {
		t.Fatalf("%+v", a)
	}
}

func TestHostileADSCNeverPanics(t *testing.T) {
	d := NewDecoder()
	data, n := adsReportUnit(t)
	d.Decode(aarq(t, QualADS, data, n), true, "k", "", now)
	unit := fullyEncoded(t, data, n)
	rng := rand.New(rand.NewSource(9))
	for i := 0; i < 20000; i++ {
		p := append([]byte(nil), unit[:1+rng.Intn(len(unit))]...)
		p[rng.Intn(len(p))] ^= byte(1 + rng.Intn(255))
		if a := d.Decode(p, true, "k", "", now); a != nil {
			_ = a.Text()
			_ = a.Summary()
		}
	}
}

func TestShortRefuseAndUnknownData(t *testing.T) {
	a := NewDecoder().Decode([]byte{0xE3, 0x72}, false, "", "", now)
	if !strings.Contains(a.Session, "released, persistent") || !strings.Contains(a.Presentation, "user data not readable") {
		t.Fatalf("%q %q", a.Session, a.Presentation)
	}
	a = NewDecoder().Decode([]byte{0x00, 0xA0, 0x8A, 0xB0}, true, "", "", now)
	if a.App != "" || a.Err == "" || len(a.Raw) != 1 {
		t.Fatalf("%+v", a)
	}
}

func TestHostileTSDUsNeverPanic(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	d := NewDecoder()
	seeds := [][]byte{{0xE8, 0x02}, {0xF0, 0x02}, {0x00, 0xA0}, {0x00, 0x20}}
	for i := 0; i < 20000; i++ {
		p := make([]byte, rng.Intn(80))
		rng.Read(p)
		if len(p) > 2 && i%2 == 0 {
			copy(p, seeds[rng.Intn(len(seeds))])
		}
		a := d.Decode(p, i%3 == 0, "k", "", now)
		if a != nil {
			_ = a.Text()
			_ = a.Summary()
		}
	}
}
