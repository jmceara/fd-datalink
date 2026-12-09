package counters

import (
	"errors"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

var t0 = time.Date(2026, 3, 14, 9, 0, 0, 0, time.UTC)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newCounter(t *testing.T) (*Counter, *clock, *store.SQL) {
	t.Helper()
	db, err := store.OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ck := &clock{t: t0}
	c, err := New(Options{Store: db, Now: ck.now, Location: time.UTC})
	if err != nil {
		t.Fatal(err)
	}
	return c, ck, db
}

func msg(reg, flight, label string, mode message.Mode, dir message.Direction) message.Message {
	return message.Message{Registration: reg, Flight: flight, Label: label, Mode: mode, Direction: dir, Copies: 1}
}

func query(t *testing.T, c *Counter, from, to time.Time) Result {
	t.Helper()
	r, err := c.Query(from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCountsEveryFamily(t *testing.T) {
	c, ck, _ := newCounter(t)
	ck.t = t0.Add(10 * time.Minute)
	c.Message(msg("PR-AAA", "LA3054", "H1", message.ModeACARS, message.DirDownlink), true, 1)
	c.Message(msg("PR-AAA", "LA3054", "H1", message.ModeVDL2, message.DirDownlink), false, 0)
	m := msg("PT-BBB", "TAM3100", "_d", message.ModeHFDL, message.DirUplink)
	m.Copies = 3
	c.Message(m, false, 0)
	c.GroundStation("SBGR")
	c.GroundStation("sbgr")
	r := query(t, c, t0, t0.Add(time.Hour)) // still in RAM
	want := map[string]map[string]int64{
		Totals:    {"messages": 3, "downlink": 2, "uplink": 1, "positions": 1, "alerts": 1, "aircraft": 2, "flights": 2, "ground_stations": 1},
		Mode:      {"acars": 1, "vdl2": 1, "hfdl": 1},
		Quality:   {"duplicates": 2},
		Labels:    {"H1": 2, "_d": 1},
		Operators: {"LA": 2, "TAM": 1},
	}
	check := func(r Result, what string) {
		t.Helper()
		for f, keys := range want {
			for k, n := range keys {
				if r.Counts[f][k] != n {
					t.Errorf("%s: %s.%s = %d, want %d", what, f, k, r.Counts[f][k], n)
				}
			}
		}
	}
	check(r, "before the write")
	if err := c.Flush(nil); err != nil {
		t.Fatal(err)
	}
	check(query(t, c, t0, t0.Add(time.Hour)), "after the write")
	if got := query(t, c, t0, t0.Add(time.Hour)); !got.Start.Equal(ck.t) || !got.Since[Labels].Equal(ck.t) {
		t.Errorf("start %v since %v, want %v", got.Start, got.Since[Labels], ck.t)
	}
}

func TestPeriodTakesTheHoursThatStartInIt(t *testing.T) {
	c, ck, _ := newCounter(t)
	for h := 0; h < 3; h++ {
		ck.t = t0.Add(time.Duration(h)*time.Hour + 5*time.Minute)
		for i := 0; i <= h; i++ {
			c.Message(msg("PR-AAA", "", "H1", message.ModeACARS, message.DirDownlink), false, 0)
		}
		c.Tick(nil) // the hour changed: written
	}
	cases := []struct {
		from, to time.Time
		want     int64
	}{
		{t0, t0.Add(time.Hour), 1},
		{t0.Add(time.Hour), t0.Add(2 * time.Hour), 2},
		{t0, t0.Add(3 * time.Hour), 6},
		{t0.Add(90 * time.Minute), t0.Add(150 * time.Minute), 5}, // the hour of from counts, and the one starting before to
		{t0.Add(-48 * time.Hour), t0, 0},
	}
	for _, x := range cases {
		if got := query(t, c, x.from, x.to).Counts[Totals]["messages"]; got != x.want {
			t.Errorf("[%v, %v) = %d, want %d", x.from.Format("15:04"), x.to.Format("15:04"), got, x.want)
		}
	}
	r, err := c.Query(t0, t0.Add(3*time.Hour), "hour")
	if err != nil || len(r.Series) != 3 || r.Series[2].N != 3 || !r.Series[1].Time.Equal(t0.Add(time.Hour)) {
		t.Errorf("series %v %+v", err, r.Series)
	}
	if r, _ := c.Query(t0, t0.Add(3*time.Hour), "day"); len(r.Series) != 1 || r.Series[0].N != 6 {
		t.Errorf("series by day %+v", r.Series)
	}
}

func TestResetClearsOnlyItsFamily(t *testing.T) {
	c, ck, _ := newCounter(t)
	for i := 0; i < 4; i++ {
		c.Message(msg("PR-AAA", "G31000", "H1", message.ModeACARS, message.DirDownlink), false, 0)
	}
	if err := c.Flush(nil); err != nil {
		t.Fatal(err)
	}
	c.Message(msg("PR-AAA", "G31000", "H1", message.ModeACARS, message.DirDownlink), false, 0) // still in RAM
	ck.t = t0.Add(20 * time.Minute)
	at, err := c.Reset(Labels)
	if err != nil || !at.Equal(ck.t) {
		t.Fatal(at, err)
	}
	r := query(t, c, t0, t0.Add(time.Hour))
	if r.Counts[Labels]["H1"] != 0 || r.Counts[Totals]["messages"] != 5 || r.Counts[Operators]["G3"] != 5 {
		t.Errorf("after the labels reset: %+v", r.Counts)
	}
	if !r.Since[Labels].Equal(at) || !r.Since[Totals].Equal(t0) {
		t.Errorf("since %+v", r.Since)
	}
	c.Message(msg("PR-AAA", "", "H1", message.ModeACARS, message.DirDownlink), false, 0)
	if got := query(t, c, t0, t0.Add(time.Hour)).Counts[Labels]["H1"]; got != 1 {
		t.Errorf("counting goes on after the reset: %d", got)
	}
	if _, err := c.Reset("all"); err != nil {
		t.Fatal(err)
	}
	r = query(t, c, t0, t0.Add(time.Hour))
	for _, f := range Families {
		for k, n := range r.Counts[f] {
			if n != 0 {
				t.Errorf("after reset all, %s.%s = %d", f, k, n)
			}
		}
	}
	if _, err := c.Reset("everything"); !errors.Is(err, ErrFamily) {
		t.Errorf("unknown family: %v", err)
	}
}

func TestOldHoursBecomeDaysAndKeepTheirTotals(t *testing.T) {
	c, ck, db := newCounter(t)
	day := t0.Truncate(24 * time.Hour)
	for h := 0; h < 24; h += 6 {
		ck.t = day.Add(time.Duration(h) * time.Hour)
		c.Message(msg("PR-AAA", "", "H1", message.ModeACARS, message.DirDownlink), false, 0)
		c.Message(msg("PT-BBB", "", "H1", message.ModeACARS, message.DirDownlink), false, 0)
		if err := c.Flush(nil); err != nil {
			t.Fatal(err)
		}
	}
	before := query(t, c, day, day.Add(24*time.Hour))
	ck.t = day.Add(70 * 24 * time.Hour)
	c.Tick(nil)
	if h, _ := db.OldestHour(); h != 0 {
		t.Fatalf("hours of day 1 still kept by the hour: %d", h)
	}
	after := query(t, c, day, day.Add(24*time.Hour))
	if after.Counts[Totals]["messages"] != 8 || after.Counts[Totals]["aircraft"] != 2 || after.Counts[Labels]["H1"] != 8 {
		t.Errorf("the day after the roll-up: %+v (before %+v)", after.Counts, before.Counts)
	}
	if got := query(t, c, day.Add(6*time.Hour), day.Add(7*time.Hour)).Counts[Totals]["messages"]; got != 0 {
		t.Errorf("an hour of a rolled day has no detail left, got %d", got)
	}
	if got := query(t, c, day.Add(-24*time.Hour), day.Add(48*time.Hour)).Counts[Totals]["messages"]; got != 8 {
		t.Errorf("a period that holds the day: %d", got)
	}
}

func TestPhysicalLayerCountsAreDeltas(t *testing.T) {
	c, _, _ := newCounter(t)
	phy := []Phy{{Channel: "a", Blocks: 10, Corrected: 2, CRCFail: 3}}
	read := func() []Phy { return phy }
	if err := c.Flush(read); err != nil {
		t.Fatal(err)
	}
	phy = []Phy{{Channel: "a", Blocks: 15, Corrected: 3, CRCFail: 3}}
	if err := c.Flush(read); err != nil {
		t.Fatal(err)
	}
	phy = []Phy{{Channel: "a", Blocks: 4, Corrected: 0, CRCFail: 1}} // the channel started again
	if err := c.Flush(read); err != nil {
		t.Fatal(err)
	}
	q := query(t, c, t0, t0.Add(time.Hour)).Counts[Quality]
	if q["crc_ok"] != 8+4+4 || q["corrected"] != 3 || q["lost"] != 4 {
		t.Errorf("quality %+v", q)
	}
}

type failing struct {
	Store
	fail bool
}

func (f *failing) AddCounts(rows []store.CountRow, merge store.MergeSketch) error {
	if f.fail {
		return errors.New("disk full")
	}
	return f.Store.AddCounts(rows, merge)
}

func TestAFailedWriteKeepsTheCounts(t *testing.T) {
	db, err := store.OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f := &failing{Store: db, fail: true}
	c, _ := New(Options{Store: f, Now: (&clock{t0}).now})
	c.Message(msg("PR-AAA", "", "H1", message.ModeACARS, message.DirDownlink), false, 0)
	if c.Flush(nil) == nil {
		t.Fatal("the failure was not reported")
	}
	f.fail = false
	if err := c.Flush(nil); err != nil {
		t.Fatal(err)
	}
	if n := query(t, c, t0, t0.Add(time.Hour)).Counts[Totals]["messages"]; n != 1 {
		t.Errorf("messages %d after the retry", n)
	}
}

func TestOperatorOfAFlightNumber(t *testing.T) {
	for in, want := range map[string]string{"LA3054": "LA", "TAM3054": "TAM", "G31234": "G3", "2Z123": "2Z", " ad4321 ": "AD", "12": "", "123456": "", "": ""} {
		if got := Operator(in); got != want {
			t.Errorf("Operator(%q) = %q, want %q", in, got, want)
		}
	}
}
