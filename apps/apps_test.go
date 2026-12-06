package apps

import (
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/message"
)

func TestCountryOf(t *testing.T) {
	cases := map[string]string{
		"PR-MHZ": "BR", "PS-GFE": "BR", "N787AL": "US", "N815NW": "US", "HK-5361": "CO", "LV-GKP": "AR",
		"HI1118": "DO", "JA8089": "JP", "B-HKA": "HK", "B-6123": "CN", "B-16801": "TW", "VT-ANB": "IN",
		"D-AIMA": "DE", "G-EUPT": "GB", "C-GXYZ": "CA", "9V-SMA": "SG", "A6-EDA": "AE",
	}
	for reg, want := range cases {
		c, ok := CountryOf(reg)
		if !ok || c.ISO != want {
			t.Errorf("CountryOf(%q) = %+v %v, want %s", reg, c, ok, want)
		}
	}
	for _, reg := range []string{"", "PSDCL", "FAB2590", "JJ3466", "-", "PR-", "ZZ-ABC", "X"} {
		if c, ok := CountryOf(reg); ok {
			t.Errorf("CountryOf(%q) = %+v, want none", reg, c)
		}
	}
}

func TestLabelTableConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, li := range append(append([]LabelInfo{}, labelTable...), sublabelTable...) {
		if li.Label == "" || !li.Category.Valid() || li.Category == CatOther {
			t.Errorf("bad entry %+v", li)
		}
		for i, d := range li.Desc {
			if d == "" {
				t.Errorf("label %s: empty description %d", li.Label, i)
			}
		}
	}
	for _, li := range labelTable {
		if seen[li.Label] {
			t.Errorf("duplicate label %s", li.Label)
		}
		seen[li.Label] = true
	}
	for _, c := range Categories {
		for _, l := range []string{"en", "pt", "es", "xx"} {
			if c.Name(l) == "" {
				t.Errorf("category %s without name in %s", c, l)
			}
		}
	}
}

func TestClassifyAndDescribe(t *testing.T) {
	cases := []struct {
		m    message.Message
		want Category
	}{
		{message.Message{Label: "_d"}, CatLink},
		{message.Message{Label: "SA"}, CatLink},
		{message.Message{Label: "80"}, CatCompany},
		{message.Message{Label: "5U"}, CatWeather},
		{message.Message{Label: "BA"}, CatATC},
		{message.Message{Label: "H1", Sublabel: "M1", Text: "- #M1BPOSS19448W047305,KOMLU"}, CatPosition},
		{message.Message{Label: "H1", Sublabel: "M1", Text: "- #M1BPER/TS031337"}, CatEngine},
		{message.Message{Label: "H1", Sublabel: "DF", Text: "- #DFB..."}, CatEngine},
		{message.Message{Label: "H1", Sublabel: "CF"}, CatEngine},
		{message.Message{Label: "H1", Sublabel: "ZZ"}, CatCompany},
		{message.Message{Label: "XY"}, CatOther},
	}
	for _, c := range cases {
		if got := Classify(c.m); got != c.want {
			t.Errorf("Classify(%s/%s %.12q) = %s, want %s", c.m.Label, c.m.Sublabel, c.m.Text, got, c.want)
		}
	}
	if d := Describe("_d", "", "pt"); d != "Resposta geral (confirmação)" {
		t.Errorf("Describe pt = %q", d)
	}
	if d := Describe("H1", "DF", "en"); d == "" {
		t.Error("H1/DF should describe the sublabel")
	}
	if Describe("QZ", "", "en") != "" {
		t.Error("unknown label must describe as empty")
	}
}

func TestH1Body(t *testing.T) {
	if got := H1Body("- #M1BPOSS1"); got != "POSS1" {
		t.Errorf("got %q", got)
	}
	if got := H1Body("#M1BPOS"); got != "POS" {
		t.Errorf("got %q", got)
	}
	if got := H1Body("POSS1"); got != "POSS1" {
		t.Errorf("got %q", got)
	}
	if got := H1Body("- #M"); got != "- #M" {
		t.Errorf("got %q", got)
	}
}
