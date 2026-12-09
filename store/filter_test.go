package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

func TestParseFilterRefusesWhatItCannotRun(t *testing.T) {
	if f, err := ParseFilter("  "); f != nil || err != nil {
		t.Fatalf("empty: %v %v", f, err)
	}
	ok := `{"logic":"or","items":[{"field":"reg","op":"contains","value":"PR"},{"logic":"and","items":[{"field":"freq","op":"between","min":"131","max":"132"},{"field":"pos","op":"is_true"}]}]}`
	if _, err := ParseFilter(ok); err != nil {
		t.Fatalf("valid tree refused: %v", err)
	}
	deep := `{"field":"reg","op":"eq","value":"x"}`
	for i := 0; i < MaxFilterDepth; i++ {
		deep = `{"items":[` + deep + `]}`
	}
	many := `{"items":[` + strings.TrimSuffix(strings.Repeat(`{"field":"reg","op":"eq","value":"x"},`, MaxFilterConditions+1), ",") + `]}`
	for name, s := range map[string]string{
		"not json":         `{`,
		"unknown field":    `{"field":"password","op":"eq","value":"x"}`,
		"op of other kind": `{"field":"reg","op":"gt","value":"1"}`,
		"eq is not neq":    `{"field":"freq","op":"eq","value":"1"}`,
		"enum value":       `{"field":"mode","op":"eq","value":"morse"}`,
		"number":           `{"field":"level","op":"gt","value":"loud"}`,
		"logic":            `{"logic":"xor","items":[]}`,
		"group with op":    `{"op":"eq","items":[]}`,
		"too deep":         deep,
		"too many":         many,
		"long value":       `{"field":"text","op":"contains","value":"` + strings.Repeat("a", MaxFilterValue+1) + `"}`,
	} {
		if _, err := ParseFilter(s); !errors.Is(err, ErrBadFilter) {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
}

// filterRecords varies every field a condition can name.
func filterRecords() []Record {
	var out []Record
	modes := []message.Mode{message.ModeACARS, message.ModeVDL2, message.ModeHFDL}
	cats := []string{"position", "weather", "atc", "link"}
	for i := 0; i < 48; i++ {
		m := message.Message{
			Time: t0.Add(time.Duration(i) * time.Second), Mode: modes[i%3], Direction: message.Direction(1 + i%2),
			Registration: fmt.Sprintf("PR-%c%02d", 'A'+i%4, i%5), Flight: fmt.Sprintf("LA%d", 3300+i%6), Label: []string{"H1", "_d", "SQ", "5Z"}[i%4],
			Text: fmt.Sprintf("Report %d 50%% done", i), FreqHz: []float64{131.55e6, 136.975e6, 8.927e6}[i%3], LevelDB: -float64(i % 30),
			Blocks: 1 + i%4, Copies: 1, Corrected: i % 3 / 2, Station: []string{"", "kiwi.example"}[i%2],
		}
		if i%5 == 0 {
			m.ICAO, m.HasPos, m.Lat, m.Lon = "E48C01", true, -23.4, -46.5
		}
		if i%7 == 0 {
			m.Registration = ""
		}
		out = append(out, Record{ID: int64(i + 1), Msg: m, Category: cats[i%4], Country: []string{"BR", "AR"}[i%2]})
	}
	return out
}

// The database and the RAM layer must agree on every operator of every kind of field.
func TestFilterIsTheSameInSQLAndInMemory(t *testing.T) {
	recs := filterRecords()
	be := openDisk(t)
	if err := be.InsertBatch(recs); err != nil {
		t.Fatal(err)
	}
	c := func(field, op, v string) Filter { return Filter{Field: field, Op: op, Value: v} }
	trees := []Filter{
		c("reg", "contains", "pr-b"), c("reg", "not_contains", "B"), c("reg", "eq", "pr-a00"), c("reg", "neq", "PR-A00"),
		c("reg", "starts", "PR-C"), c("reg", "is_set", ""), c("reg", "is_not_set", ""), c("label", "eq", "_d"),
		c("text", "contains", "50% d"), c("text", "contains", "50_"), c("icao", "is_set", ""), c("station", "contains", "kiwi"),
		c("country", "eq", "ar"), c("category", "eq", "weather"), c("category", "neq", "link"), c("mode", "eq", "hfdl"),
		c("mode", "neq", "acars"), c("dir", "eq", "up"), c("dir", "neq", "up"), c("crc", "eq", "fixed"), c("crc", "eq", "ok"),
		c("crc", "neq", "ok"), c("pos", "is_true", ""), c("pos", "is_false", ""), c("freq", "eqn", "136.975"),
		c("freq", "gt", "100"), c("freq", "lt", "100"), c("level", "lt", "-20"), c("blocks", "eqn", "3"),
		{Field: "level", Op: "between", Min: "-10", Max: "-5"}, {Field: "level", Op: "between", Min: "-3"},
		{Field: "freq", Op: "between", Max: "131.55"}, c("reg", "contains", ""), // empty: no filter
		{Logic: "or", Items: []Filter{c("label", "eq", "SQ"), c("mode", "eq", "vdl2")}},
		{Items: []Filter{c("label", "eq", "H1"), {Logic: "or", Items: []Filter{c("dir", "eq", "up"), c("pos", "is_true", "")}}}},
		{Logic: "or", Items: []Filter{c("reg", "eq", ""), c("label", "eq", "5Z")}}, // the empty one is skipped
		{Logic: "or", Items: []Filter{{Items: []Filter{c("reg", "eq", "")}}}},      // nothing active anywhere
	}
	for i := range trees {
		f := &trees[i]
		b, _ := json.Marshal(f)
		if _, err := ParseFilter(string(b)); err != nil {
			t.Fatalf("tree %d does not parse: %v", i, err)
		}
		want := 0
		for _, r := range recs {
			if (Query{Filter: f}).Match(r) {
				want++
			}
		}
		p, err := be.Query(Query{Filter: f, Limit: MaxLimit})
		if err != nil {
			t.Fatalf("tree %d %s: %v", i, b, err)
		}
		if p.Total != want {
			t.Errorf("tree %d %s: database %d, memory %d", i, b, p.Total, want)
		}
	}
	// a few results checked by hand, so both sides cannot be wrong together
	for _, x := range []struct {
		f    Filter
		want int
	}{
		{c("mode", "eq", "hfdl"), 16}, {c("pos", "is_true", ""), 12 + 10 - 3}, {c("reg", "contains", ""), 48},
		{Filter{Logic: "or", Items: []Filter{c("label", "eq", "SQ"), c("mode", "eq", "vdl2")}}, 12 + 16 - 4},
	} {
		if p, _ := be.Query(Query{Filter: &x.f, Limit: 1}); p.Total != x.want {
			t.Errorf("%+v: %d, want %d", x.f, p.Total, x.want)
		}
	}
}
