package store

import (
	"sort"
	"testing"
	"time"
)

// runCounterSuite checks the counter tables of an SQL backend whose counters are empty: SQLite always, MariaDB and
// PostgreSQL in the integration run.
func runCounterSuite(t *testing.T, s *SQL) {
	t.Helper()
	join := func(a, b string) string { return a + "+" + b }
	h0, h1 := int64(1_773_478_800), int64(1_773_482_400) // two hours
	rows := []CountRow{
		{ResHour, h0, "totals", "messages", 3, ""},
		{ResHour, h0, "labels", "H1", 2, ""},
		{ResHour, h0, "totals", "aircraft", 0, "a"},
		{ResHour, h1, "totals", "messages", 4, ""},
	}
	if err := s.AddCounts(rows, join); err != nil {
		t.Fatal(err)
	}
	if err := s.AddCounts([]CountRow{{ResHour, h0, "totals", "messages", 1, ""}, {ResHour, h0, "totals", "aircraft", 0, "b"}}, join); err != nil {
		t.Fatal(err)
	}
	sums, err := s.CountSums(ResHour, h0, h1+3600)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, r := range sums {
		got[r.Family+"."+r.Key] = r.N
	}
	if len(got) != 2 || got["totals.messages"] != 8 || got["labels.H1"] != 2 {
		t.Errorf("sums %+v", got)
	}
	if only, _ := s.CountSums(ResHour, h1, h1+3600); len(only) != 1 || only[0].N != 4 {
		t.Errorf("the second hour alone: %+v", only)
	}
	sk, err := s.CountSketches(ResHour, h0, h1+3600)
	if err != nil || len(sk) != 1 || sk[0].Sketch != "a+b" {
		t.Errorf("sketches %+v %v", sk, err)
	}
	ser, err := s.CountSeries(ResHour, "totals", "messages", h0, h1+3600)
	if err != nil || len(ser) != 2 || ser[0].Bucket != h0 || ser[0].N != 4 || ser[1].N != 4 {
		t.Errorf("series %+v %v", ser, err)
	}
	if h, err := s.OldestHour(); err != nil || h != h0 {
		t.Errorf("oldest hour %d %v", h, err)
	}

	// the hours before h1 become the day 1000 (the caller's local day)
	n, err := s.RollupCounts(h1, func(int64) int64 { return 1000 }, join)
	if err != nil || n != 3 {
		t.Fatalf("rolled %d %v", n, err)
	}
	if h, _ := s.OldestHour(); h != h1 {
		t.Errorf("oldest hour after the roll-up: %d", h)
	}
	days, _ := s.CountSums(ResDay, 0, 2000)
	sort.Slice(days, func(i, j int) bool { return days[i].Key < days[j].Key })
	if len(days) != 2 || days[0].Key != "H1" || days[1].N != 4 {
		t.Errorf("days %+v", days)
	}
	if dsk, _ := s.CountSketches(ResDay, 0, 2000); len(dsk) != 1 || dsk[0].Sketch != "a+b" {
		t.Errorf("day sketches %+v", dsk)
	}

	if err := s.SetCounterMark("start", 42); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCounterMark("start", 43); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetCounts("totals", 99); err != nil {
		t.Fatal(err)
	}
	marks, err := s.CounterMarks()
	if err != nil || marks["start"] != 43 || marks["reset.totals"] != 99 {
		t.Errorf("marks %+v %v", marks, err)
	}
	left, _ := s.CountSums(ResDay, 0, 2000)
	if len(left) != 1 || left[0].Family != "labels" {
		t.Errorf("after the totals reset: %+v", left)
	}
	if h, _ := s.CountSums(ResHour, 0, h1+3600); len(h) != 0 {
		t.Errorf("hours of totals after the reset: %+v", h)
	}
}

func TestSQLiteCounterSuite(t *testing.T) {
	s, err := OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runCounterSuite(t, s)
}

// Deleting the records leaves the counters alone.
func TestClearKeepsTheCounters(t *testing.T) {
	s, err := OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.AddCounts([]CountRow{{ResHour, 3600, "totals", "messages", 5, ""}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	far := time.Now().AddDate(10, 0, 0)
	if err := s.Prune(far, far); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.CountSums(ResHour, 0, 7200); len(r) != 1 || r[0].N != 5 {
		t.Errorf("counters after Clear and Prune: %+v", r)
	}
}
