package engine

import (
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/store"
)

// Clear leaves no message and no alert, neither written nor waiting in memory, and the engine keeps working.
func TestClearDeletesEverything(t *testing.T) {
	e, st, ck := newEngine(t, func(c *Config) {
		c.Alerts = func() config.Alerts { return config.Alerts{Words: []string{"FIRE"}} }
	})
	add := func(reg string) {
		e.Ingest(blk(reg, "G31234", "H1", "1", "ENGINE FIRE"))
		ck.t = ck.t.Add(time.Minute)
		e.Tick()
		e.Flush()
	}
	add("PR-AAA")
	if err := st.Flush(); err != nil { // one in the database...
		t.Fatal(err)
	}
	add("PR-BBB") // ...and one still in memory
	count := func() (int, int, int) {
		s, err := st.Stats()
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.Aircraft(store.AircraftQuery{})
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages, s.Alerts, a.Total
	}
	if m, a, _ := count(); m != 2 || a != 2 {
		t.Fatalf("before: %d messages, %d alerts", m, a)
	}
	if err := e.Clear(); err != nil {
		t.Fatal(err)
	}
	if m, a, n := count(); m != 0 || a != 0 || n != 0 || len(e.GroundStations()) != 0 {
		t.Fatalf("after: %d messages, %d alerts, %d aircraft", m, a, n)
	}
	add("PR-CCC")
	if m, _, _ := count(); m != 1 {
		t.Fatalf("after clearing nothing more is stored: %d", m)
	}
}
