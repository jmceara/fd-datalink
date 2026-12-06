package apps

import (
	"math"
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/message"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestParsePosition(t *testing.T) {
	cases := []struct {
		name      string
		m         message.Message
		lat, lon  float64
		wp, next  string
		alt       int
		timeStamp string
		format    string
	}{
		{"fms pos", message.Message{Label: "H1", Sublabel: "M1", Text: "- #M1BPOSS19448W047305,KOMLU,031303,360,SAMGA,031846,VULPA,M46,25834,202/TS031303,1205264EA2"},
			-(19 + 44.8/60), -(47 + 30.5/60), "KOMLU", "SAMGA", 36000, "031303", FormatDMTenths},
		{"airline pos tenths", message.Message{Label: "80", Text: "3N02 POSRPT 4054/05 SBBE/SBKP .PR-XXX\r\n/POS S21468W046374/WP ENTIT/ALT 34751/MCH 0690/FOB   3319/ETA 0759"},
			-(21 + 46.8/60), -(46 + 37.4/60), "ENTIT", "", 34751, "", FormatDMTenths},
		{"airline pos dms", message.Message{Label: "80", Text: "1002 OUTRP  4393/05 SBUL/SBKP .PR-XXX\r\nPOS S185319W0481331/OT 0821/F 2700"},
			-(18 + 53.0/60 + 19.0/3600), -(48 + 13.0/60 + 31.0/3600), "", "", 0, "", FormatDMS},
		{"label 16 decimal", message.Message{Label: "16", Text: "034922,33057,0944, 362,S 20.976 W 48.069"}, -20.976, -48.069, "", "", 0, "", FormatDecimal},
		{"label 16 no dot", message.Message{Label: "16", Text: "POSA1S20690W 48325,OPN-07 ,053016,339,VUP-08"}, -20.690, -48.325, "", "", 0, "", FormatDecimal},
		{"label 35 ddmm.mm", message.Message{Label: "35", Text: "POS01,2590,122412,37008,1253, 8660,S2103.42 W04652.38"},
			-(21 + 3.42/60), -(46 + 52.38/60), "", "", 0, "", FormatDMDec},
		{"north east", message.Message{Label: "80", Text: "POS N51280E000271"}, 51 + 28.0/60, 0 + 27.1/60, "", "", 0, "", FormatDMTenths},
	}
	for _, c := range cases {
		p, ok := ParsePosition(c.m)
		if !ok {
			t.Errorf("%s: no position", c.name)
			continue
		}
		if !near(p.Lat, c.lat) || !near(p.Lon, c.lon) || p.Waypoint != c.wp || p.Next != c.next || p.Time != c.timeStamp || p.Format != c.format {
			t.Errorf("%s: got %+v", c.name, p)
		}
		if c.alt != 0 && (!p.HasAlt || p.AltFt != c.alt) {
			t.Errorf("%s: alt %+v want %d", c.name, p, c.alt)
		}
	}
}

func TestParsePositionRejectsNoise(t *testing.T) {
	for _, m := range []message.Message{
		{Label: "80", Text: "GATE"},
		{Label: "80", Text: "ETARPT\r\nETA 0627"},
		{Label: "H1", Sublabel: "M1", Text: "- #M1BRESREQ/AK,1158AF6"},
		{Label: "SA", Text: "0EV040616VS"},
		{Label: "80", Text: "POS S99999W999999"},
		{Label: "80", Text: "POS S19899W047305"}, // 89.9 minutes
		{Label: "H1", Text: "S19448W047305"},     // H1 without POS
	} {
		if p, ok := ParsePosition(m); ok {
			t.Errorf("%q: unexpected position %+v", m.Text, p)
		}
	}
}

func FuzzParsePosition(f *testing.F) {
	f.Add("POSS19448W047305,KOMLU,031303,360,SAMGA,031846")
	f.Add("S 20.976 W 48.069")
	f.Fuzz(func(t *testing.T, s string) {
		for _, l := range []string{"H1", "80", "16", "35"} {
			if p, ok := ParsePosition(message.Message{Label: l, Text: s}); ok {
				if math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 {
					t.Fatalf("out of range %+v", p)
				}
			}
		}
	})
}
