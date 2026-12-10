package apps

import (
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

func TestFlightEvents(t *testing.T) {
	ref := time.Date(2026, 12, 5, 8, 30, 0, 0, time.UTC)
	type ev struct {
		kind         EventKind
		clock, value string
	}
	cases := []struct {
		name         string
		m            message.Message
		want         []ev
		orig, dest   string
		wantAtFirst  time.Time
		checkAtFirst bool
	}{
		{"outrp with fuel in kg", message.Message{Label: "80", Text: "1002 OUTRP  4393/05 SBUL/SBKP .PR-XXX\r\nPOS S185319W0481331/OT 0821/F 2700/UP       /KG/TYP A1/DC 0817"},
			[]ev{{EventOut, "08:21", ""}, {EventFuel, "", "2700"}}, "SBUL", "SBKP", time.Date(2026, 12, 5, 8, 21, 0, 0, time.UTC), true},
		{"offrp repeats the out time", message.Message{Label: "80", Text: "1102 OFFRP  4393/05 SBUL/SBKP .PR-XXX\r\nOT 0821/OF 0827/F 2661/ETA 0939"},
			[]ev{{EventOff, "08:27", ""}, {EventFuel, "", "2661"}, {EventETA, "09:39", ""}}, "SBUL", "SBKP", time.Time{}, false},
		{"offrp other airline", message.Message{Label: "80", Text: "1101 OFFRP  1531/   SBRP/SBGR .PR-XXX\r\n/OT 0944/OF 0956/E1 0949/E2 0948/FO  13680/TA           1048"},
			[]ev{{EventOff, "09:56", ""}, {EventFuel, "", "13680"}, {EventETA, "10:48", ""}}, "SBRP", "SBGR", time.Time{}, false},
		{"onrp by analogy", message.Message{Label: "80", Text: "1202 ONRP   4393/05 SBUL/SBKP .PR-XXX\r\nOF 0827/ON 0931/F 1900"},
			[]ev{{EventOn, "09:31", ""}, {EventFuel, "", "1900"}}, "SBUL", "SBKP", time.Time{}, false},
		{"inrp by analogy", message.Message{Label: "80", Text: "1302 INRP   4393/05 SBUL/SBKP .PR-XXX\r\nON 0931/IN 0938/F 1850"},
			[]ev{{EventIn, "09:38", ""}, {EventFuel, "", "1850"}}, "SBUL", "SBKP", time.Time{}, false},
		{"posrpt fuel and eta", message.Message{Label: "80", Text: "3N02 POSRPT 4054/05 SBBE/SBKP .PR-XXX\r\n/POS S21468W046374/WP ENTIT/ALT 34751/MCH 0690/FOB   3319/ETA 0759"},
			[]ev{{EventFuel, "", "3319"}, {EventETA, "07:59", ""}}, "SBBE", "SBKP", time.Time{}, false},
		{"posrpt fob with N and eta with colon", message.Message{Label: "80", Text: "3N01 POSRPT 0248/06 SBGR/SKBO .N000XX/01F 04:25\r\n/NWYP RODAD /HDG 328/MCH 782\r\n/POS S2130.9W04821.2/FL 340/FOB N014730/ETA 09:29.4 "},
			[]ev{{EventFuel, "", "14730"}, {EventETA, "09:29", ""}}, "SBGR", "SKBO", time.Time{}, false},
		{"eta report", message.Message{Label: "33", Text: "ETA RPT\r\nETA 0857"}, []ev{{EventETA, "08:57", ""}}, "", "", time.Time{}, false},
		{"eta in a gate request", message.Message{Label: "5Z", Text: "04SBGL REQUEST GATE ASSIGNMENT ETA0615"},
			[]ev{{EventETA, "06:15", ""}}, "", "", time.Date(2026, 12, 6, 6, 15, 0, 0, time.UTC), true},
		{"arinc 620 out", message.Message{Label: "QP", Text: "SBGRSBRJ0812"}, []ev{{EventOut, "08:12", ""}}, "SBGR", "SBRJ", time.Time{}, false},
		{"arinc 620 in", message.Message{Label: "QS", Text: "SBGRSBRJ0945"}, []ev{{EventIn, "09:45", ""}}, "SBGR", "SBRJ", time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC), true},
		{"arinc 620 bad time", message.Message{Label: "QQ", Text: "SBGRSBRJ2575"}, nil, "", "", time.Time{}, false},
		{"maintenance", message.Message{Label: "H1", Sublabel: "CF", Text: "- #CFB.1/WRN/WN2612050811  361100506AIR ENG 1 HPV NOT OPEN"},
			[]ev{{EventMaintenance, "", ".1/WRN/WN2612050811  361100506AIR ENG 1 HPV NOT OPEN"}}, "", "", time.Time{}, false},
		{"uplink ignored", message.Message{Label: "33", Direction: message.DirUplink, Text: "ETA 0857"}, nil, "", "", time.Time{}, false},
		{"weather is not an eta", message.Message{Label: "H2", Text: "METAR SBGR 050800Z ETA 0857"}, nil, "", "", time.Time{}, false},
		{"plain text", message.Message{Label: "80", Text: "GATE"}, nil, "", "", time.Time{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.m.Time = ref
			got := FlightEvents(c.m)
			if len(got) != len(c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			for i, w := range c.want {
				g := got[i]
				if g.Kind != w.kind || g.Clock != w.clock || g.Value != w.value || g.Origin != c.orig || g.Dest != c.dest {
					t.Errorf("event %d: got %+v, want %+v (%s/%s)", i, g, w, c.orig, c.dest)
				}
			}
			if c.checkAtFirst && !got[0].At.Equal(c.wantAtFirst) {
				t.Errorf("at %v, want %v", got[0].At, c.wantAtFirst)
			}
		})
	}
}

func TestPlaceClock(t *testing.T) {
	ref := time.Date(2026, 12, 5, 23, 50, 0, 0, time.UTC)
	if got := placeClock(ref, 0, 20, true); !got.Equal(time.Date(2026, 12, 6, 0, 20, 0, 0, time.UTC)) {
		t.Errorf("eta past midnight: %v", got)
	}
	if got := placeClock(ref, 23, 40, false); !got.Equal(time.Date(2026, 12, 5, 23, 40, 0, 0, time.UTC)) {
		t.Errorf("out just before: %v", got)
	}
	early := time.Date(2026, 12, 6, 0, 5, 0, 0, time.UTC)
	if got := placeClock(early, 23, 55, false); !got.Equal(time.Date(2026, 12, 5, 23, 55, 0, 0, time.UTC)) {
		t.Errorf("off before midnight seen after it: %v", got)
	}
	if got := placeClock(early, 23, 55, true); !got.Equal(time.Date(2026, 12, 5, 23, 55, 0, 0, time.UTC)) {
		t.Errorf("eta a few minutes late: %v", got)
	}
}

func TestFlightKey(t *testing.T) {
	cases := []struct {
		m    message.Message
		want string
	}{
		{message.Message{Registration: ".PR-XXX", Flight: "AD4393"}, "PR-XXX_AD4393"},
		{message.Message{Registration: "pr-xxx"}, "PR-XXX_"},
		{message.Message{ICAO: "E4A7AE", Flight: "AZU 4451"}, "E4A7AE_AZU4451"},
		{message.Message{Flight: "AD4393"}, ""},
	}
	for _, c := range cases {
		if got := FlightKey(c.m); got != c.want {
			t.Errorf("FlightKey(%+v) = %q, want %q", c.m, got, c.want)
		}
	}
}

// FuzzFlightEvents feeds arbitrary text to every reader.
func FuzzFlightEvents(f *testing.F) {
	f.Add("80", "", "1102 OFFRP  4393/05 SBUL/SBKP .PR-XXX\r\nOT 0821/OF 0827/F 2661/ETA 0939")
	f.Add("QP", "", "SBGRSBRJ0812")
	f.Add("H1", "CF", "- #CFB\r\n")
	f.Add("33", "", "ETA 99:99")
	f.Fuzz(func(t *testing.T, label, sub, text string) {
		evs := FlightEvents(message.Message{Label: label, Sublabel: sub, Text: text, Time: time.Unix(1e9, 0)})
		if len(evs) > maxEvents {
			t.Fatalf("%d events", len(evs))
		}
		for _, e := range evs {
			if len(e.Value) > maxEventValue {
				t.Fatalf("value of %d characters", len(e.Value))
			}
		}
	})
}
