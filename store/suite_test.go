package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// runBackendSuite is the one test every Backend must pass: SQLite always, MariaDB and PostgreSQL in the
// integration run (see external_integration_test.go). The backend must be empty.
func runBackendSuite(t *testing.T, be Backend) {
	t.Helper()
	var recs []Record
	for i := 0; i < 40; i++ {
		r := rec(i)
		r.ID = int64(1000 + i)
		recs = append(recs, r)
	}
	recs = append(recs, Record{ID: 5000, Msg: message.Message{Time: t0, Registration: "", Label: "SQ", Text: "no registration", Blocks: 1, Copies: 1}})
	if err := be.InsertBatch(recs); err != nil {
		t.Fatal(err)
	}
	if err := be.InsertBatch(nil); err != nil {
		t.Fatal(err)
	}
	// a second insert of the same id must fail, never duplicate
	if err := be.InsertBatch(recs[:1]); err == nil {
		t.Fatal("a duplicate id was accepted")
	}

	st, err := be.Stats()
	if err != nil || st.Messages != 41 || st.Aircraft != 7 || !st.Oldest.Equal(t0) || !st.Newest.Equal(t0.Add(39*time.Second)) {
		t.Fatalf("%+v %v", st, err)
	}

	cases := []struct {
		name  string
		q     Query
		total int
		first string // Flight of the first item
	}{
		{"default newest first", Query{Limit: 5}, 41, "G30039"},
		{"asc", Query{Sort: "time", Desc: ptr(false), Limit: 3}, 41, "G30000"},
		{"page", Query{Limit: 10, Offset: 35}, 41, ""},
		{"search literal percent", Query{Search: "100% text_x", Limit: 1}, 40, "G30039"},
		{"search underscore is literal", Query{Search: "text-x"}, 0, ""},
		{"search by flight", Query{Search: "g30012"}, 1, "G30012"},
		{"registration", Query{Registration: "pr-003"}, 6, ""},
		{"category", Query{Category: "weather", Limit: 1}, 13, ""},
		{"not category", Query{NotCategory: "weather", Limit: 1}, 28, ""},
		{"label", Query{Label: "SQ"}, 1, ""},
		{"mode", Query{Mode: message.ModeACARS}, 40, ""},
		{"direction", Query{Direction: message.DirUplink}, 0, ""},
		{"window", Query{Since: t0.Add(10 * time.Second), Until: t0.Add(19 * time.Second)}, 10, ""},
		{"sort level asc", Query{Sort: "level", Desc: ptr(false), Limit: 1}, 41, "G30039"},
		{"filter channel", Query{Filter: &Filter{Field: "freq", Op: "eqn", Value: "131.65"}}, 13, ""},
		{"filter or group", Query{Filter: &Filter{Logic: "or", Items: []Filter{{Field: "reg", Op: "eq", Value: "pr-001"}, {Field: "label", Op: "eq", Value: "sq"}}}}, 7, ""},
		{"filter level between", Query{Filter: &Filter{Field: "level", Op: "between", Min: "-5", Max: "-2"}}, 4, ""},
		{"filter has position", Query{Filter: &Filter{Field: "pos", Op: "is_true"}}, 14, ""},
		{"filter text not contains", Query{Filter: &Filter{Field: "text", Op: "not_contains", Value: "message 1"}}, 30, ""},
		{"filter empty value", Query{Filter: &Filter{Field: "reg", Op: "eq"}}, 41, ""},
	}
	for _, c := range cases {
		p, err := be.Query(c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.Total != c.total {
			t.Errorf("%s: total %d, want %d", c.name, p.Total, c.total)
		}
		if c.first != "" && (len(p.Items) == 0 || p.Items[0].Msg.Flight != c.first) {
			t.Errorf("%s: first %+v, want %s", c.name, p.Items, c.first)
		}
	}
	if p, _ := be.Query(Query{Limit: 10, Offset: 35}); len(p.Items) != 6 {
		t.Errorf("last page has %d items", len(p.Items))
	}
	// every field survives the round trip
	p, _ := be.Query(Query{Search: "g30007"})
	if len(p.Items) != 1 {
		t.Fatal("record 7 missing")
	}
	got, want := p.Items[0], recs[7]
	if got.ID != want.ID || !got.Msg.Time.Equal(want.Msg.Time) || got.Msg.Registration != want.Msg.Registration || got.Msg.Text != want.Msg.Text ||
		got.Msg.FreqHz != want.Msg.FreqHz || got.Msg.LevelDB != want.Msg.LevelDB || got.Category != want.Category || got.Country != want.Country ||
		got.Msg.Mode != want.Msg.Mode || got.Msg.Direction != want.Msg.Direction || got.Msg.Blocks != 1 || got.Msg.Copies != 1 {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
	for _, c := range SortColumns {
		if _, err := be.Query(Query{Sort: c, Limit: 1}); err != nil {
			t.Errorf("sort %s: %v", c, err)
		}
	}
	if _, err := be.Query(Query{Sort: "id desc; --"}); !errors.Is(err, ErrBadSort) {
		t.Errorf("bad sort: %v", err)
	}

	ap, err := be.Aircraft(AircraftQuery{Sort: "registration", Desc: ptr(false), Limit: 3})
	if err != nil || ap.Total != 7 || len(ap.Items) != 3 || ap.Items[0].Registration != "PR-000" || ap.Items[0].Messages != 6 {
		t.Fatalf("%+v %v", ap, err)
	}
	if a := ap.Items[0]; a.Flight == "" || a.FreqHz == 0 || a.Label != "H1" || a.Country != "BR" {
		t.Fatalf("aircraft detail %+v", a)
	}
	if ap, _ := be.Aircraft(AircraftQuery{Search: "pr-00_"}); ap.Total != 0 {
		t.Errorf("underscore in an aircraft search must be literal: %d", ap.Total)
	}
	if n, err := be.KnownRegistrations([]string{"PR-000", "PR-001", "NOPE"}); err != nil || n != 2 {
		t.Errorf("known registrations %d %v", n, err)
	}
	if n, _ := be.KnownRegistrations(nil); n != 0 {
		t.Errorf("none: %d", n)
	}

	alerts := []Alert{{ID: 1, Time: t0, MessageID: 1000, Rule: "watch", Match: "PR-000"}, {ID: 2, Time: t0.Add(time.Hour), MessageID: 1001, Rule: "word", Match: "FIRE", Seen: true}}
	if err := be.InsertAlerts(alerts); err != nil {
		t.Fatal(err)
	}
	ap2, err := be.Alerts(0, 10, false)
	if err != nil || ap2.Total != 2 || ap2.Items[0].ID != 2 || !ap2.Items[0].Seen {
		t.Fatalf("%+v %v", ap2, err)
	}
	if un, _ := be.Alerts(0, 10, true); un.Total != 1 || un.Items[0].Match != "PR-000" {
		t.Fatalf("%+v", un)
	}
	if err := be.MarkAlertsSeen(); err != nil {
		t.Fatal(err)
	}
	if un, _ := be.Alerts(0, 10, true); un.Total != 0 {
		t.Fatal("alerts still unseen")
	}

	if err := be.Prune(t0.Add(30*time.Second), t0.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	st, _ = be.Stats()
	if st.Messages != 10 || st.Alerts != 1 {
		t.Fatalf("after prune %+v", st)
	}
	if err := be.Prune(time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	runThreadAndTimeline(t, be)
}

// runThreadAndTimeline checks conversations and flight events: a dialogue, a pair thread found by its first
// message's id, the events of a flight in time order, a window and a page, and retention and deletion taking the
// events with their messages.
func runThreadAndTimeline(t *testing.T, be Backend) {
	t.Helper()
	h := t0.Add(time.Hour)
	msg := func(d time.Duration, label string) message.Message {
		return message.Message{Time: h.Add(d), Registration: "PR-XXX", Label: label, Blocks: 1, Copies: 1}
	}
	const key = "PR-XXX_AD4393"
	conv := []Record{
		{ID: 7000, Msg: msg(0, "BA"), Thread: "cpdlc-PR-XXX-1-D3"},
		{ID: 7001, Msg: msg(time.Minute, "AA"), Thread: "cpdlc-PR-XXX-1-D3"},
		{ID: 7002, Msg: msg(2*time.Minute, "H1")},
		{ID: 7003, Msg: msg(3*time.Minute, "_d"), Thread: "m7002"},
		{ID: 7004, Msg: msg(4*time.Minute, "80"), Events: []FlightEvent{
			{Key: key, Kind: "off", At: h.Add(-time.Minute), Clock: "10:59", Origin: "SBUL", Dest: "SBKP"},
			{Key: key, Kind: "fuel", At: h.Add(4 * time.Minute), Value: "2661", Origin: "SBUL", Dest: "SBKP"},
			{Key: key, Kind: "eta", At: h.Add(70 * time.Minute), Clock: "12:10", Origin: "SBUL", Dest: "SBKP"},
		}},
		{ID: 7005, Msg: msg(-30*time.Minute, "80"), Events: []FlightEvent{{Key: key, Kind: "out", At: h.Add(-32 * time.Minute), Clock: "10:28"}}},
	}
	if err := be.InsertBatch(conv); err != nil {
		t.Fatal(err)
	}
	tp, err := be.Query(Query{Thread: "cpdlc-PR-XXX-1-D3", Sort: "time", Desc: ptr(false)})
	if err != nil || tp.Total != 2 || tp.Items[0].ID != 7000 || tp.Items[1].Thread != "cpdlc-PR-XXX-1-D3" {
		t.Fatalf("thread: %+v %v", tp, err)
	}
	if pp, _ := be.Query(Query{Thread: "m7002", ThreadMessage: 7002, Sort: "time", Desc: ptr(false)}); pp.Total != 2 || pp.Items[0].ID != 7002 {
		t.Fatalf("pair thread: %+v", pp)
	}
	tl, err := be.Timeline(TimelineQuery{Key: key})
	if err != nil || tl.Total != 4 || len(tl.Items) != 4 {
		t.Fatalf("timeline: %+v %v", tl, err)
	}
	var kinds []string
	for _, e := range tl.Items {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "out,off,fuel,eta" {
		t.Errorf("timeline order %v", kinds)
	}
	if e := tl.Items[1]; e.MessageID != 7004 || e.Seq != 0 || e.Clock != "10:59" || e.Origin != "SBUL" || e.Dest != "SBKP" || !e.At.Equal(h.Add(-time.Minute)) {
		t.Errorf("event round trip %+v", e)
	}
	if e := tl.Items[2]; e.Seq != 1 || e.Value != "2661" {
		t.Errorf("fuel event %+v", e)
	}
	if p, _ := be.Timeline(TimelineQuery{Key: key, Since: h, Limit: 1, Offset: 1}); p.Total != 2 || len(p.Items) != 1 || p.Items[0].Kind != "eta" {
		t.Errorf("timeline window and page %+v", p)
	}
	if p, _ := be.Timeline(TimelineQuery{Key: "other"}); p.Total != 0 {
		t.Errorf("other flight %+v", p)
	}
	// retention takes the events with their message (7005 is older than h, its out event goes)
	if err := be.Prune(h, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if p, _ := be.Timeline(TimelineQuery{Key: key}); p.Total != 3 {
		t.Errorf("after prune %d events", p.Total)
	}
	if err := be.Clear(); err != nil {
		t.Fatal(err)
	}
	if p, _ := be.Timeline(TimelineQuery{Key: key}); p.Total != 0 {
		t.Errorf("after clear %d events", p.Total)
	}
}

func TestSQLiteBackendSuite(t *testing.T) {
	runBackendSuite(t, openDisk(t))
}

func TestSQLiteInMemory(t *testing.T) {
	be, err := OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	runBackendSuite(t, be)
}
