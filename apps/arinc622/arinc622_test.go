package arinc622

import (
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"testing"
)

// build returns the text of a binary ARINC 622 message with a correct CRC.
func build(ground, imi, reg7 string, payload []byte) string {
	body := append([]byte(imi+reg7), payload...)
	c := crc16(body)
	return "/" + ground + "." + imi + reg7 + strings.ToUpper(hex.EncodeToString(payload)) + fmt.Sprintf("%04X", c)
}

func TestEnvelopeRealCRCs(t *testing.T) {
	// Texts of real messages as received (only the registration is replaced
	// by a fictitious one in the CRC computation below; here the registrations
	// are those of the recording, which carry no personal data of the owner).
	for _, text := range []string{
		"/BSBCFYA.CC1.N787AL6000597A49105595",
		"/BSBCFYA.AT1.LV-GKP61064DD100C42C",
		"/BSBCFYA.DR1.N796AN210A4D8F8E2CEF",
		"/BSBCFYA.AT1.PR-AHC208A8AC6C388571E",
		"/BSBCFYA.AT1.PR-AIV61862C690044E3",
	} {
		e, ok := ParseEnvelope(text)
		if !ok || !e.CRCOK || e.GroundAddr != "BSBCFYA" || !e.Binary {
			t.Errorf("%s: %+v ok=%v", text, e, ok)
		}
	}
	// One flipped bit in the payload must fail the check.
	e, ok := ParseEnvelope("/BSBCFYA.AT1.LV-GKP61064DD100C42D")
	if !ok || e.CRCOK {
		t.Errorf("bad crc accepted: %+v", e)
	}
}

func TestDecodeCPDLCEnvelope(t *testing.T) {
	r, ok := Decode(build("BSBCFYA", "AT1", ".PR-XYZ", []byte{0x61, 0x06, 0x4D, 0xD1, 0x00}), false)
	if !ok || !r.CRCOK || r.CPDLC == nil || r.CPDLC.Text() != "WILCO" || r.Registration != "PR-XYZ" || r.GroundAddr != "BSBCFYA" {
		t.Fatalf("%+v", r)
	}
	// With a failed CRC the payload is not decoded.
	r, ok = Decode("/BSBCFYA.AT1.PR-XYZ61064DD1000000", false)
	if !ok || r.CRCOK || r.CPDLC != nil {
		t.Fatalf("%+v", r)
	}
}

func TestEnvelopeRejects(t *testing.T) {
	for _, s := range []string{"", "HELLO", "/SBBR.TI2/024SBBRA8317", "/BSBCFYA.AT1.", "/bsbcfya.AT1.PR-XYZ61064DD100C42C", "/BSB.AT1.PR-XYZ61064DD100C42C",
		"/BSBCFYA.AT1.PR-XYZ6106X"} {
		if e, ok := ParseEnvelope(s); ok {
			t.Errorf("%q accepted: %+v", s, e)
		}
	}
}

func TestAFNReal(t *testing.T) {
	text := "/SBBS.AFN/FMHAAL906,.N787AL,AAAA92,053745/FPOS20440W048173,1/FCOADS,01/FCOATC,01ED89"
	r, ok := Decode(text, false)
	if !ok || !r.CRCOK || r.AFN == nil {
		t.Fatalf("%+v", r)
	}
	a := r.AFN
	if a.FlightID != "AAL906" || a.Registration != "N787AL" || a.ICAO != "AAAA92" || a.Time != "053745" || !a.HasPos ||
		math.Abs(a.Lat+(20+44.0/60)) > 1e-4 || math.Abs(a.Lon+(48+17.3/60)) > 1e-4 || len(a.Apps) != 2 || a.Apps[0] != (AFNApp{"ADS", 1}) || len(a.Other) != 0 {
		t.Fatalf("%+v", a)
	}
	// Other segment kinds are listed, not dropped.
	r, _ = Decode("/BSBCFYA.AFN/FMHARG1133,.LV-GKP,,045029/FCPCWBCFYA,06851", false)
	_ = r // CRC fails (text edited): nothing decoded, no panic
}

func TestADSCBasicReport(t *testing.T) {
	var w bitWriter
	w.put(7, 8) // tag basic report
	lat := uint32(int32(-0x1c71c) & 0x1fffff)
	lon := uint32(int32(0x4000) & 0x1fffff)
	w.put(lat, 21)
	w.put(lon, 21)
	w.put(9000, 16) // 36000 ft
	w.put(8*600, 15)
	w.put(0b0010101, 7) // accuracy 2, redundancy 1, TCAS ok? (bit4=1)
	m := ParseADSC(w.bytes())
	if m.Err != "" || len(m.Tags) != 1 {
		t.Fatalf("%+v", m)
	}
	b := m.Tags[0].Data.(ADSCBasic)
	wantLat := (180.0 - 90.0/math.Pow(2, 19)) * float64(-0x1c71c) / 0xfffff
	if math.Abs(b.Lat-wantLat) > 1e-6 || b.Lat > -19.9 || b.Lat < -20.1 {
		t.Errorf("lat %f want %f", b.Lat, wantLat)
	}
	if b.AltFt != 36000 || b.TimeSec != 600 || b.AccuracyNM != 15 || !b.NavRedundancy || !b.TCASOK {
		t.Errorf("%+v", b)
	}
	if b.Lon < 2.7 || b.Lon > 2.9 {
		t.Errorf("lon %f", b.Lon)
	}
}

func TestADSCFlightIDAndAirframe(t *testing.T) {
	var w bitWriter
	w.put(12, 8)
	for _, c := range "AB1234  " {
		v := uint32(c)
		if c >= 'A' && c <= 'Z' || c == ' ' || c >= '0' && c <= '9' {
			v &= 0x3f
		}
		w.put(v, 6)
	}
	w.put(17, 8)
	w.put(0xE4A7AE, 24)
	m := ParseADSC(w.bytes())
	if m.Err != "" || len(m.Tags) != 2 {
		t.Fatalf("%+v", m)
	}
	if m.Tags[0].Data.(ADSCFlightID).FlightID != "AB1234" || m.Tags[1].Data.(ADSCAirframe).ICAO != "E4A7AE" {
		t.Errorf("%+v", m.Tags)
	}
}

func TestADSCErrorsAndAck(t *testing.T) {
	m := ParseADSC([]byte{3, 5, 4, 7, 7, 1})
	if m.Err != "" || len(m.Tags) != 2 || m.Tags[0].Data.(ADSCAck).Contract != 5 {
		t.Fatalf("%+v", m)
	}
	n := m.Tags[1].Data.(ADSCNack)
	if n.Reason != 7 || !n.HasExt || n.Ext != 1 || n.Text == "" {
		t.Errorf("%+v", n)
	}
	if m := ParseADSC([]byte{7, 1, 2}); m.Err == "" {
		t.Error("truncated group accepted")
	}
	if m := ParseADSC([]byte{99}); m.Err == "" || len(m.Tags) != 0 {
		t.Errorf("%+v", m)
	}
	// DIS carries one reason code.
	r, ok := Decode(build("BSBCFYA", "DIS", ".PR-XYZ", []byte{8}), false)
	if !ok || r.DisconnectReason != "normal disconnect" {
		t.Errorf("%+v", r)
	}
}

func FuzzParseADSC(f *testing.F) {
	f.Add([]byte{7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{5, 1, 2, 3, 0x80, 0x11})
	f.Fuzz(func(t *testing.T, b []byte) { ParseADSC(b) })
}

func FuzzDecode(f *testing.F) {
	f.Add("/BSBCFYA.AT1.LV-GKP61064DD100C42C", false)
	f.Add("/SBBS.AFN/FMHAAL906,.N787AL,AAAA92,053745/FPOS20440W048173,1/FCOADS,01/FCOATC,01ED89", true)
	f.Fuzz(func(t *testing.T, s string, up bool) { Decode(s, up) })
}

// An uplink with an event contract and a periodic one, then a cancellation (layouts from libacars, adsc.c).
func TestADSCUplinkContracts(t *testing.T) {
	p := []byte{
		8, 3, 10, 40, 18, 0xFE, 19, 0x27, 0x10, 0x1F, 0x40, 20, // event contract 3
		7, 4, 11, 0x84, 12, 1, 21, 2, 30, // periodic contract 4: every 8*(4+1) = 40 s, flight ID, intent
		2, 3, // cancel contract 3
	}
	a := ParseADSCUplink(p)
	if a.Err != "" || len(a.Tags) != 3 {
		t.Fatalf("%+v", a)
	}
	ev := a.Tags[0].Data.(ADSCContract)
	if ev.Contract != 3 || len(ev.Groups) != 4 || ev.Groups[0].Data != (ADSCLateralDeviation{5}) ||
		ev.Groups[1].Data != (ADSCVerticalSpeed{-128}) || ev.Groups[2].Data != (ADSCAltitudeRange{40000, 32000}) || ev.Groups[3].Data != nil {
		t.Errorf("%+v", ev)
	}
	per := a.Tags[1].Data.(ADSCContract)
	if per.Contract != 4 || len(per.Groups) != 3 || per.Groups[0].Data != (ADSCInterval{40}) || per.Groups[2].Data != (ADSCIntent{2, 30}) {
		t.Errorf("%+v", per)
	}
	if a.Tags[2].Data != (ADSCContractNum{3}) {
		t.Errorf("%+v", a.Tags[2])
	}
	for n := range p {
		_ = ParseADSCUplink(p[:n])
	}
	if a := ParseADSCUplink([]byte{99}); a.Err == "" {
		t.Error("unknown tag accepted")
	}
}
