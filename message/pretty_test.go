package message

import (
	"strings"
	"testing"
)

func TestPrettyLaysOutEmbeddedXMLAndJSON(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"REQ POS\n<?xml version=\"1.0\"?><msg><pos lat=\"1\">N12</pos><alt>350</alt></msg>",
			"REQ POS\n<?xml version=\"1.0\"?>\n<msg>\n  <pos lat=\"1\">N12</pos>\n  <alt>350</alt>\n</msg>", true},
		{`/DATA {"fl":350,"wpt":["ABC","DEF"]}`, "/DATA\n{\n  \"fl\": 350,\n  \"wpt\": [\n    \"ABC\",\n    \"DEF\"\n  ]\n}", true},
		{"<a><b>x</b></a>\r\n", "<a>\n  <b>x</b>\n</a>", true},
		{"POSN 23S046W FL350", "POSN 23S046W FL350", false},
		{"SPEED <250 KT", "SPEED <250 KT", false},
		{"<a><b>x</a>", "<a><b>x</a>", false},
		{"{not json}", "{not json}", false},
		{"[1] REPORT", "[1] REPORT", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := Pretty(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("%q:\n got %q %v\nwant %q %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func FuzzPretty(f *testing.F) {
	for _, s := range []string{"<a>x</a>", `{"a":1}`, "text <b", "[", "<?xml?><a/>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := Pretty(s)
		if !ok && got != s {
			t.Fatalf("changed without a document: %q -> %q", s, got)
		}
		if ok && strings.TrimSpace(got) == "" {
			t.Fatalf("empty result for %q", s)
		}
	})
}
