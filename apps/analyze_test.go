package apps

import (
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/message"
)

func TestMediaAdvisory(t *testing.T) {
	a, ok := ParseMediaAdvisory("0EV040616VS")
	if !ok || !a.Established || a.Current != "VHF ACARS" || a.Time != "04:06:16" || len(a.Available) != 2 || a.Available[1] != "Default SATCOM" {
		t.Fatalf("%+v", a)
	}
	a, ok = ParseMediaAdvisory("0LS101500V/NO COVERAGE")
	if !ok || a.Established || a.Text != "NO COVERAGE" {
		t.Fatalf("%+v", a)
	}
	for _, s := range []string{"", "0EV04061", "1EV040616V", "0XV040616V", "0EZ040616V", "0EV046116V", "0EV040616Z"} {
		if _, ok := ParseMediaAdvisory(s); ok {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestAnalyzeCPDLCAndAFN(t *testing.T) {
	m := message.Message{Label: "BA", Direction: message.DirDownlink, Registration: "PR-XYZ",
		Text: "/BSBCFYA.AT1.PR-XYZ61064DD100C42C"}
	// the CRC above belongs to another registration: nothing is decoded but the envelope is reported
	a := Analyze(m, "en")
	if a.ARINC622 == nil || a.ARINC622.CRCOK || a.Category != CatATC || a.Country == nil || a.Country.ISO != "BR" {
		t.Fatalf("%+v", a)
	}
	m = message.Message{Label: "BA", Direction: message.DirDownlink, Registration: "LV-GKP", Text: "/BSBCFYA.AT1.LV-GKP61064DD100C42C"}
	a = Analyze(m, "pt")
	if a.ARINC622 == nil || a.ARINC622.CPDLC == nil || a.ARINC622.CPDLC.Text() != "WILCO" || a.Description != "CPDLC downlink (FANS-1/A)" {
		t.Fatalf("%+v", a.ARINC622)
	}
	m = message.Message{Label: "B0", Registration: "N787AL", Text: "/SBBS.AFN/FMHAAL906,.N787AL,AAAA92,053745/FPOS20440W048173,1/FCOADS,01/FCOATC,01ED89"}
	a = Analyze(m, "en")
	if a.ARINC622 == nil || a.ARINC622.AFN == nil || a.Position == nil || a.Position.Format != "afn" {
		t.Fatalf("%+v", a)
	}
}

func TestAnalyzeNeverPanics(t *testing.T) {
	for _, l := range []string{"H1", "SA", "BA", "80", "_d", "", "5U"} {
		for _, txt := range []string{"", "/", "T", "0", "/BSBCFYA.AT1.", "- #M1B", "\x00\xff", "METAR SBGR 051200Z"} {
			Analyze(message.Message{Label: l, Text: txt}, "pt")
		}
	}
}

func FuzzAnalyze(f *testing.F) {
	f.Add("H1", "- #M1BPOSS19448W047305,KOMLU,031303,360,SAMGA,031846")
	f.Add("BA", "/BSBCFYA.AT1.LV-GKP61064DD100C42C")
	f.Fuzz(func(t *testing.T, label, text string) {
		Analyze(message.Message{Label: label, Text: text}, "en")
	})
}
