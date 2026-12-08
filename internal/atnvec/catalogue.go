package atnvec

import (
	"github.com/jmceara/fd-datalink/vdl2/atn"
	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// Vector is one test transmission: a TSDU, who sends it, and texts its reading must show.
type Vector struct {
	Name    string
	FromAir bool
	Ref     uint16 // transport reference the DT is sent to
	TSDU    []byte
	Want    []string
}

func dateTime(h, m, s int64) *per.Value {
	return per.V("dateTime", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 7)),
		per.V("timehhmmss", per.V("hoursminutes", per.I("hours", h), per.I("minutes", m)), per.I("seconds", s)))
}

func header(id int64, ref int64, ack bool, h, m, s int64) *per.Value {
	v := per.V("header", per.I("messageIdNumber", id))
	if ref >= 0 {
		v.Kids = append(v.Kids, per.I("messageRefNumber", ref))
	}
	v.Kids = append(v.Kids, dateTime(h, m, s))
	if ack {
		v.Kids = append(v.Kids, per.S("logicalAck", "required"))
	}
	return v
}

func longTsap(name string, ars []byte) *per.Value {
	return per.V(name, per.B("rDP", []byte{0x47, 0x00, 0x27, 0x81, 0x42}, 40),
		per.V("shortTsap", per.B("aRS", ars, 24), per.B("locSysNselTsel", []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 1}, 80)))
}

// protected wraps a CPDLC message in a protected unit sent with the alternative alt ("send", "startup").
func protected(uplink bool, alt string, msg *per.Value) (*per.Value, error) {
	typ := "ATCDownlinkMessage"
	if uplink {
		typ = "ATCUplinkMessage"
	}
	inner, n, err := Encode("cpdlc", typ, msg)
	if err != nil {
		return nil, err
	}
	body := []*per.Value{per.B("protectedMessage", inner, n), per.B("integrityCheck", []byte{0x5A, 0x3C, 0x0F, 0x96}, 32)}
	return per.V("", per.V(alt, body...)), nil
}

func encodeApp(module, typ string, v *per.Value) ([]byte, int, error) { return Encode(module, typ, v) }

// Catalogue returns the test transmissions: a CM logon and its response, the start of a protected CPDLC dialogue,
// CPDLC messages of the data transfer phase in both directions, and an ADS-C contract with a report.
func Catalogue() ([]Vector, error) {
	var out []Vector
	add := func(name string, fromAir bool, ref uint16, tsdu []byte, err error, want ...string) error {
		if err != nil {
			return err
		}
		out = append(out, Vector{name, fromAir, ref, tsdu, want})
		return nil
	}

	// CM logon request in an association request.
	logon := per.V("", per.V("cmLogonRequest",
		per.S("aircraftFlightIdentification", "BAW123"),
		longTsap("cMLongTSAP", []byte{0xE4, 0x8C, 0x21}),
		per.V("airOnlyInitiatedApplications", per.V("", per.I("aeQualifier", atn.QualPMCPDLC), per.I("apVersion", 1))),
		per.S("facilityDesignation", "EDYY"),
		per.S("airportDeparture", "EGLL"),
		per.S("airportDestination", "LFPG"),
	))
	b, n, err := encodeApp("cm", "CMAircraftMessage", logon)
	if err != nil {
		return nil, err
	}
	t, err := AARQ(atn.QualCM, b, n)
	if err := add("CM logon request", true, 0x0102, t, err, "BAW123", "EDYY", "LFPG"); err != nil {
		return nil, err
	}

	// CM logon response in an association response.
	resp := per.V("", per.V("cmLogonResponse", per.V("airInitiatedApplications",
		per.V("", per.I("aeQualifier", atn.QualPMCPDLC), per.I("apVersion", 1), per.V("apAddress", longTsap("longTsap", []byte{0x10, 0xA2, 0xC4}))))))
	b, n, err = encodeApp("cm", "CMGroundMessage", resp)
	if err != nil {
		return nil, err
	}
	t, err = AARE(atn.QualCM, b, n)
	if err := add("CM logon response", false, 0x0007, t, err, "cmLogonResponse", "10A2C4"); err != nil {
		return nil, err
	}

	// Protected CPDLC start: the aircraft asks with a startdown carrying only the integrity check.
	sd := per.V("", per.V("startdown", per.V("startDownlinkMessage", per.B("integrityCheck", []byte{0x01, 0x02, 0x03, 0x04}, 32))))
	b, n, err = encodeApp("cpdlc", "ProtectedAircraftPDUs", sd)
	if err != nil {
		return nil, err
	}
	t, err = AARQ(atn.QualPMCPDLC, b, n)
	if err := add("PM-CPDLC start request", true, 0x0103, t, err, "startdown"); err != nil {
		return nil, err
	}

	// Position report: DM48 at 52.5 N 0.25 W, FL350.
	lat := per.V("latitude", per.V("latitudeType", per.I("latitudeDegrees", 52500)), per.S("latitudeDirection", "north"))
	lon := per.V("longitude", per.V("longitudeType", per.V("longitudeDegreesMinutes", per.I("longitudeWholeDegrees", 0), per.I("minutesLatLon", 1500))), per.S("longitudeDirection", "west"))
	report := per.V("", header(5, -1, false, 11, 59, 30), per.V("messageData", per.V("elementIds", per.V("", per.V("dM48PositionReport",
		per.V("positioncurrent", per.V("latitudeLongitude", lat, lon)),
		per.V("timeatpositioncurrent", per.I("hours", 11), per.I("minutes", 58)),
		per.V("level", per.V("singleLevel", per.I("levelFlightLevel", 350))),
		per.V("fixnext", per.V("fixName", per.S("name", "ABBEY"))),
		per.V("timeetaatfixnext", per.I("hours", 12), per.I("minutes", 10)),
	)))))
	if err := addData(add, "CPDLC DM48 position report", true, 0x0103, report, "52.5000 N", "0.2500 W", "FL350", "ABBEY"); err != nil {
		return nil, err
	}

	// Uplinks: climb, proceed direct, contact, free text.
	climb := per.V("", header(12, 5, true, 12, 1, 0), per.V("messageData", per.V("elementIds",
		per.V("", per.V("uM20Level", per.V("singleLevel", per.I("levelFlightLevel", 370)))),
	)))
	if err := addData(add, "CPDLC UM20 climb", false, 0x0008, climb, "FL370", "UM20"); err != nil {
		return nil, err
	}
	direct := per.V("", header(13, -1, false, 12, 2, 0), per.V("messageData", per.V("elementIds",
		per.V("", per.V("uM74Position", per.V("fixName", per.S("name", "LAM")))),
	)))
	if err := addData(add, "CPDLC UM74 proceed direct", false, 0x0008, direct, "LAM", "UM74"); err != nil {
		return nil, err
	}
	contact := per.V("", header(14, -1, false, 12, 3, 0), per.V("messageData", per.V("elementIds",
		per.V("", per.V("uM117UnitNameFrequency",
			per.V("unitName", per.S("facilityDesignation", "EGTT"), per.S("facilityFunction", "center")),
			per.V("frequency", per.I("frequencyvhf", 26970)))),
		per.V("", per.S("uM183FreeText", "WHEN READY")),
	)))
	if err := addData(add, "CPDLC UM117 contact + UM183", false, 0x0008, contact, "EGTT", "134.850", "WHEN READY"); err != nil {
		return nil, err
	}
	wilco := per.V("", header(6, 14, false, 12, 3, 20), per.V("messageData", per.V("elementIds", per.V("", per.V("dM0NULL")))))
	if err := addData(add, "CPDLC DM0 wilco", true, 0x0103, wilco, "DM0", "WILCO"); err != nil {
		return nil, err
	}
	if err := addADSC(add); err != nil {
		return nil, err
	}
	return out, nil
}

// adsPDU wraps an ADS-C message in the protected unit named alt, with the PDU time stamp.
func adsPDU(fromAir bool, alt, contract, ic, typ string, msg *per.Value) ([]byte, int, error) {
	inner, n, err := Encode("adsc", typ, msg)
	if err != nil {
		return nil, 0, err
	}
	outer, field := "ADSGroundPDUs", "adsGroundPdu"
	if fromAir {
		outer, field = "ADSAircraftPDUs", "adsAircraftPdu"
	}
	stamp := per.V("timestamp", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 8)),
		per.V("time", per.I("timeHours", 12), per.I("timeMinutes", 30)))
	return Encode("adsc", outer, per.V("", stamp, per.V(field, per.V(alt, per.S("contract-type", contract),
		per.V(ic, per.B("aDSMessage", inner, n), per.B("integrityCheck", []byte{0x5A, 0x3C, 0x0F, 0x96}, 32))))))
}

// addADSC adds a periodic contract request with the projected profile, and a periodic report.
func addADSC(add func(string, bool, uint16, []byte, error, ...string) error) error {
	request := per.V("", per.V("periodic-contract", per.I("contract-number", 7),
		per.V("reporting-rate", per.I("reporting-time-minutes-scale", 5)), per.I("projected-profile-modulus", 1)))
	b, n, err := adsPDU(false, "aDS-contract-PDU", "periodic-contract", "ic-contract-request", "ADSRequestContract", request)
	if err != nil {
		return err
	}
	t, err := AARQ(atn.QualADS, b, n)
	if err := add("ADS-C periodic contract request", false, 0x0009, t, err, "reporting-time-minutes-scale", "projected-profile-modulus"); err != nil {
		return err
	}

	coordinate := func(name, dir string, deg, min, tenths int64) *per.Value {
		return per.V(name, per.S("direction", dir), per.I("degrees", deg), per.I("minutes", min), per.I("seconds", tenths))
	}
	report := per.V("", per.V("periodic-report", per.V("report",
		per.V("position", coordinate("latitude", "north", 48, 7, 300), coordinate("longitude", "east", 11, 30, 0), per.I("level", 3700)),
		per.V("time", per.V("date", per.I("year", 2026), per.I("month", 12), per.I("day", 8)),
			per.V("time", per.I("hours", 12), per.I("minutes", 30), per.I("seconds", 15))),
		per.V("fom", per.I("estimated-position-uncertainty", 5), per.I("multiple-navigational-units-operating", 1), per.I("aais-availability", 1)),
		per.I("contract-number", 7))))
	b, n, err = adsPDU(true, "aDS-report-PDU", "periodic-contract", "ic-report", "ADSReport", report)
	if err != nil {
		return err
	}
	t, err = Data(b, n)
	return add("ADS-C periodic report", true, 0x0104, t, err, "48.1250 N", "11.5000 E", "37000 ft")
}

// addData encodes a CPDLC message, protects it and wraps it as presentation data.
func addData(add func(string, bool, uint16, []byte, error, ...string) error, name string, fromAir bool, ref uint16, msg *per.Value, want ...string) error {
	v, err := protected(!fromAir, "send", msg)
	if err != nil {
		return err
	}
	typ := "ProtectedGroundPDUs"
	if fromAir {
		typ = "ProtectedAircraftPDUs"
	}
	b, n, err := encodeApp("cpdlc", typ, v)
	if err != nil {
		return err
	}
	t, err := Data(b, n)
	return add(name, fromAir, ref, t, err, want...)
}
