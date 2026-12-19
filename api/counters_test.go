package api

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/counters"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

// withCounters returns a handler over an engine that keeps counters, with n messages ingested.
func withCounters(t *testing.T, n int) (http.Handler, *engine.Engine, *clk) {
	t.Helper()
	be, err := store.OpenSQLite(filepath.Join(testtmp.Dir(t), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.NewBuffered(be, store.BufferedConfig{})
	t.Cleanup(func() { st.Close() })
	ck := &clk{t: d0}
	cnt, err := counters.New(counters.Options{Store: be, Now: ck.now, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(engine.Config{Store: st, Now: ck.now, Counters: cnt})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		e.Ingest(message.Message{Time: d0.Add(time.Duration(i) * time.Second), Mode: message.ModeACARS, Direction: message.DirDownlink,
			Registration: []string{"PR-AAA", "PT-BBB"}[i%2], Flight: "LA3054", Label: "H1", BlockID: '1', Text: "HELLO", FreqHz: 131.55e6,
			Blocks: 1, Copies: 1, MsgNo: "M" + string(rune('A'+i)) + "A"})
	}
	ck.t = ck.t.Add(10 * time.Second)
	e.Tick()
	return New(Options{Store: st, Engine: e, Counters: cnt, Now: ck.now}), e, ck
}

const dayQuery = "/api/counters?from=2026-12-06T00:00:00Z&to=2026-12-07T00:00:00Z"

func TestCountersAnswerThePeriod(t *testing.T) {
	h, _, _ := withCounters(t, 6)
	c, code := get[countersJSON](t, h, dayQuery+"&series=hour")
	if code != 200 {
		t.Fatal(code)
	}
	if c.Totals["messages"] != 6 || c.Totals["aircraft"] != 2 || c.Totals["flights"] != 1 || c.Mode["acars"] != 6 || c.Mode["vdl2"] != 0 {
		t.Errorf("totals %+v mode %+v", c.Totals, c.Mode)
	}
	if len(c.Labels) != 1 || c.Labels[0] != (countItem{"H1", 6}) || len(c.Operators) != 1 || c.Operators[0].Name != "LA" {
		t.Errorf("labels %+v operators %+v", c.Labels, c.Operators)
	}
	if _, ok := c.Quality["lost"]; !ok || c.Start == nil || c.Since["labels"] == nil {
		t.Errorf("quality %+v start %v since %+v", c.Quality, c.Start, c.Since)
	}
	if len(c.Series) != 1 || c.Series[0].Messages != 6 {
		t.Errorf("series %+v", c.Series)
	}
	empty, _ := get[countersJSON](t, h, "/api/counters?from=2025-01-01T00:00:00Z&to=2025-01-02T00:00:00Z")
	if empty.Totals["messages"] != 0 || len(empty.Labels) != 0 {
		t.Errorf("a period before counting: %+v", empty)
	}
}

func TestCountersRefuseABadPeriod(t *testing.T) {
	h, _, _ := withCounters(t, 1)
	for _, q := range []string{"", "?from=2026-12-06T00:00:00Z", "?from=2026-12-07T00:00:00Z&to=2026-12-06T00:00:00Z", "?from=yesterday&to=today",
		dayQuery[len("/api/counters"):] + "&series=week"} {
		if rec := call(t, h, "GET", "/api/counters"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%q = %d", q, rec.Code)
		}
	}
	if rec := call(t, New(Options{}), "GET", dayQuery, ""); rec.Code != http.StatusNotFound {
		t.Errorf("without counters = %d", rec.Code)
	}
}

func TestResetNeedsTheTypedWordAndClearsOneFamily(t *testing.T) {
	h, _, ck := withCounters(t, 4)
	before, _ := get[countersJSON](t, h, dayQuery) // cached now: the reset must drop the cache
	for _, body := range []string{`{"family":"labels"}`, `{"family":"labels","confirm":"reset"}`, `{"family":"labels","confirm":""}`} {
		if rec := call(t, h, "POST", "/api/counters/reset", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", body, rec.Code)
		}
	}
	if c, _ := get[countersJSON](t, h, dayQuery); c.Labels[0].Count != 4 {
		t.Fatal("a refused reset changed the counters")
	}
	if rec := call(t, h, "POST", "/api/counters/reset", `{"family":"everything","confirm":"RESET"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown family = %d", rec.Code)
	}
	ck.t = ck.t.Add(time.Minute)
	rec := call(t, h, "POST", "/api/counters/reset", `{"family":"labels","confirm":"RESET"}`)
	if rec.Code != 200 {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body)
	}
	after, _ := get[countersJSON](t, h, dayQuery)
	if len(after.Labels) != 0 || after.Totals["messages"] != before.Totals["messages"] || after.Operators[0].Count != 4 {
		t.Errorf("after the labels reset: labels %+v totals %+v operators %+v", after.Labels, after.Totals, after.Operators)
	}
	if after.Since["labels"] == nil || !after.Since["labels"].Equal(ck.t) || !after.Since["totals"].Equal(*before.Since["totals"]) {
		t.Errorf("since %+v", after.Since)
	}
	if rec := call(t, h, "POST", "/api/counters/reset", `{"family":"all","confirm":"RESET"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if c, _ := get[countersJSON](t, h, dayQuery); c.Totals["messages"] != 0 || c.Operators == nil || len(c.Operators) != 0 {
		t.Errorf("after reset all: %+v", c)
	}
}

func TestClearingTheRecordsKeepsTheCounters(t *testing.T) {
	h, e, _ := withCounters(t, 3)
	if err := e.Clear(); err != nil {
		t.Fatal(err)
	}
	if c, _ := get[countersJSON](t, h, dayQuery); c.Totals["messages"] != 3 {
		t.Errorf("messages after deleting the records: %d", c.Totals["messages"])
	}
}
