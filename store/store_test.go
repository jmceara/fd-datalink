package store

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func rec(i int) Record {
	return Record{
		Msg: message.Message{
			Time: t0.Add(time.Duration(i) * time.Second), Mode: message.ModeACARS, Direction: message.DirDownlink,
			Registration: fmt.Sprintf("PR-%03d", i%7), Flight: fmt.Sprintf("G3%04d", i), Label: "H1",
			Text: fmt.Sprintf("message %d with 100%% text_x", i), FreqHz: 131.55e6 + float64(i%3)*1e5, LevelDB: -float64(i), Blocks: 1, Copies: 1,
		},
		Category: []string{"position", "weather", "atc"}[i%3], Country: "BR",
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func openDisk(t *testing.T) *SQL {
	t.Helper()
	s, err := OpenSQLite(filepath.Join(testtmp.Dir(t), "d.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestFlushWaitsForTheInterval(t *testing.T) {
	be := openDisk(t)
	ck := &clock{t: t0}
	b, err := NewBuffered(be, BufferedConfig{FlushEvery: 5 * time.Second, Now: ck.now})
	if err != nil {
		t.Fatal(err)
	}
	b.Add(rec(1))
	b.Add(rec(2))
	ck.add(2 * time.Second)
	_ = b.Tick()
	if st, _ := be.Stats(); st.Messages != 0 {
		t.Fatalf("disk has %d rows before the interval", st.Messages)
	}
	ck.add(4 * time.Second)
	if err := b.Tick(); err != nil {
		t.Fatal(err)
	}
	if st, _ := be.Stats(); st.Messages != 2 {
		t.Fatalf("disk has %d rows after the interval, want 2", st.Messages)
	}
	if st, _ := b.Stats(); st.Buffered != 0 || st.Messages != 2 {
		t.Fatalf("%+v", st)
	}
}

func TestCloseWritesEverything(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "d.db")
	be, _ := OpenSQLite(path)
	b, _ := NewBuffered(be, BufferedConfig{})
	var last int64
	for i := 0; i < 10; i++ {
		last = b.Add(rec(i)).ID
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	be2, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer be2.Close()
	if st, _ := be2.Stats(); st.Messages != 10 {
		t.Fatalf("%d rows after close", st.Messages)
	}
	b2, _ := NewBuffered(be2, BufferedConfig{})
	if r := b2.Add(rec(11)); r.ID <= last {
		t.Fatalf("ids must keep growing across a restart: %d after %d", r.ID, last)
	}
	// even with a clock that went backwards
	back, _ := NewBuffered(be2, BufferedConfig{Now: func() time.Time { return t0.AddDate(-1, 0, 0) }})
	a, c := back.Add(rec(1)), back.Add(rec(2))
	if c.ID != a.ID+1 {
		t.Fatalf("ids within one process are strictly increasing: %d, %d", a.ID, c.ID)
	}
}

// the same page whether the data is in RAM, on disk, or split between them
func TestPageIsTheSameInRAMAndOnDisk(t *testing.T) {
	queries := []Query{
		{},
		{Sort: "registration", Limit: 7, Offset: 3},
		{Sort: "level", Limit: 5},
		{Category: "weather", Limit: 4, Offset: 2},
		{Search: "100% text_x", Limit: 100},
		{Search: "MESSAGE 1", Sort: "freq"},
		{Registration: "pr-003"},
		{Since: t0.Add(10 * time.Second), Until: t0.Add(20 * time.Second)},
		{Filter: &Filter{Logic: "or", Items: []Filter{{Field: "freq", Op: "eqn", Value: "131.75"}, {Field: "reg", Op: "starts", Value: "pr-00"}}}, Limit: 9},
		{Category: "atc", Filter: &Filter{Field: "level", Op: "lt", Value: "-12"}, Sort: "level"},
	}
	build := func(split int) *Buffered {
		be := openDisk(t)
		b, _ := NewBuffered(be, BufferedConfig{FlushAt: 1 << 20})
		for i := 0; i < 40; i++ {
			b.Add(rec(i))
			if i+1 == split {
				if err := b.Flush(); err != nil {
					t.Fatal(err)
				}
			}
		}
		return b
	}
	allRAM, allDisk, mixed := build(0), build(40), build(25)
	for qi, q := range queries {
		w, err := allDisk.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		for name, b := range map[string]*Buffered{"ram": allRAM, "mixed": mixed} {
			g, err := b.Query(q)
			if err != nil {
				t.Fatal(err)
			}
			if g.Total != w.Total || len(g.Items) != len(w.Items) {
				t.Fatalf("query %d %s: total %d/%d items %d/%d", qi, name, g.Total, w.Total, len(g.Items), len(w.Items))
			}
			for i := range g.Items {
				if g.Items[i].Msg.Flight != w.Items[i].Msg.Flight {
					t.Fatalf("query %d %s item %d: %s want %s", qi, name, i, g.Items[i].Msg.Flight, w.Items[i].Msg.Flight)
				}
			}
		}
	}
	if w, _ := allDisk.Query(Query{Search: "100% text_x"}); w.Total != 40 {
		t.Fatalf("a %% in the search must be literal: %d", w.Total)
	}
	if w, _ := allDisk.Query(Query{Search: "100x"}); w.Total != 0 {
		t.Fatal("literal search matched")
	}
}

func TestSortColumnsAreAllowListed(t *testing.T) {
	b, _ := NewBuffered(openDisk(t), BufferedConfig{})
	b.Add(rec(1))
	if _, err := b.Query(Query{Sort: "id; DROP TABLE messages"}); !errors.Is(err, ErrBadSort) {
		t.Fatalf("got %v", err)
	}
	for _, c := range SortColumns {
		if _, err := b.Query(Query{Sort: c}); err != nil {
			t.Fatalf("%s: %v", c, err)
		}
	}
	for _, c := range AircraftSortColumns {
		if _, err := b.Aircraft(AircraftQuery{Sort: c}); err != nil {
			t.Fatalf("%s: %v", c, err)
		}
	}
	if _, err := b.Aircraft(AircraftQuery{Sort: "x"}); !errors.Is(err, ErrBadSort) {
		t.Fatal(err)
	}
}

func TestAircraftMergesRAMAndDisk(t *testing.T) {
	be := openDisk(t)
	b, _ := NewBuffered(be, BufferedConfig{FlushAt: 1 << 20})
	for i := 0; i < 14; i++ {
		b.Add(rec(i))
	}
	_ = b.Flush()
	for i := 14; i < 21; i++ {
		b.Add(rec(i))
	}
	p, err := b.Aircraft(AircraftQuery{Sort: "messages", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 7 || len(p.Items) != 3 || p.Items[0].Messages != 3 {
		t.Fatalf("%+v", p)
	}
	ref := openDisk(t)
	rb, _ := NewBuffered(ref, BufferedConfig{})
	for i := 0; i < 21; i++ {
		rb.Add(rec(i))
	}
	_ = rb.Flush()
	w, _ := rb.Aircraft(AircraftQuery{Sort: "registration", Desc: ptr(false)})
	g, _ := b.Aircraft(AircraftQuery{Sort: "registration", Desc: ptr(false)})
	for i := range w.Items {
		if g.Items[i] != w.Items[i] {
			t.Fatalf("aircraft %d: %+v want %+v", i, g.Items[i], w.Items[i])
		}
	}
}

func ptr[T any](v T) *T { return &v }

type failing struct {
	Backend
	err error
}

func (f *failing) InsertBatch(r []Record) error {
	if f.err != nil {
		return f.err
	}
	return f.Backend.InsertBatch(r)
}

func TestFullDiskKeepsRAMUpToTheCapThenRecovers(t *testing.T) {
	f := &failing{Backend: openDisk(t), err: errors.New("disk full")}
	b, _ := NewBuffered(f, BufferedConfig{MaxBuffered: 10, FlushAt: 1 << 20})
	for i := 0; i < 25; i++ {
		b.Add(rec(i))
	}
	if err := b.Flush(); err == nil || b.LastError() == nil {
		t.Fatal("expected the flush error")
	}
	st, _ := b.Stats()
	if st.Buffered != 10 || st.Dropped != 15 {
		t.Fatalf("%+v", st)
	}
	p, _ := b.Query(Query{})
	if p.Total != 10 {
		t.Fatalf("queries still see the RAM: %d", p.Total)
	}
	f.err = nil
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.Backend.Stats(); st.Messages != 10 {
		t.Fatalf("%d rows after recovery", st.Messages)
	}
}

func TestAlertsAndRetention(t *testing.T) {
	be := openDisk(t)
	b, _ := NewBuffered(be, BufferedConfig{})
	r := b.Add(rec(1))
	b.AddAlert(Alert{Time: t0, MessageID: r.ID, Rule: "watch", Match: "PR-001"})
	b.AddAlert(Alert{Time: t0.Add(time.Hour), MessageID: r.ID, Rule: "word", Match: "FIRE"})
	_ = b.Flush()
	b.AddAlert(Alert{Time: t0.Add(2 * time.Hour), MessageID: r.ID, Rule: "word", Match: "MAYDAY"})
	p, _ := b.Alerts(0, 2, true)
	if p.Total != 3 || len(p.Items) != 2 || p.Items[0].Match != "MAYDAY" {
		t.Fatalf("%+v", p)
	}
	_ = b.MarkAlertsSeen()
	if p, _ := b.Alerts(0, 10, true); p.Total != 0 {
		t.Fatalf("unseen %d", p.Total)
	}
	if err := b.Prune(t0.Add(2*time.Second), t0.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	st, _ := be.Stats()
	if st.Messages != 0 || st.Alerts != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestConcurrentAddAndQuery(t *testing.T) {
	b, _ := NewBuffered(openDisk(t), BufferedConfig{FlushAt: 50})
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				b.Add(rec(i))
				if i%20 == 0 {
					if _, err := b.Query(Query{Limit: 10}); err != nil {
						t.Error(err)
					}
				}
			}
		}()
	}
	wg.Wait()
	_ = b.Flush()
	if p, _ := b.Query(Query{}); p.Total != 800 {
		t.Fatalf("total %d", p.Total)
	}
}

func TestGuardKeepsRecordsInRAM(t *testing.T) {
	be := openDisk(t)
	full := errors.New("less than the minimum free space")
	var guard error = full
	b, _ := NewBuffered(be, BufferedConfig{Guard: func() error { return guard }})
	b.Add(rec(1))
	if err := b.Flush(); !errors.Is(err, full) {
		t.Fatalf("got %v", err)
	}
	if st, _ := be.Stats(); st.Messages != 0 {
		t.Fatal("wrote despite the guard")
	}
	guard = nil
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	if st, _ := be.Stats(); st.Messages != 1 {
		t.Fatal("did not write once the guard allowed it")
	}
}

func TestFreeDiskMB(t *testing.T) {
	mb, err := FreeDiskMB(filepath.Join(testtmp.Dir(t), "x.db"))
	if err != nil || mb <= 0 {
		t.Fatalf("%d %v", mb, err)
	}
}

func TestStatsCountAircraftOnceAcrossRAMAndDisk(t *testing.T) {
	b, _ := NewBuffered(openDisk(t), BufferedConfig{FlushAt: 1 << 20})
	for i := 0; i < 7; i++ {
		b.Add(rec(i)) // 7 registrations
	}
	_ = b.Flush()
	for i := 7; i < 21; i++ {
		b.Add(rec(i)) // the same 7 again, in RAM
	}
	b.Add(Record{Msg: message.Message{Time: t0, Registration: "N999ZZ"}})
	st, err := b.Stats()
	if err != nil || st.Aircraft != 8 || st.Messages != 22 {
		t.Fatalf("%+v %v", st, err)
	}
}

// A database made before the icao, app, pos and thread columns existed gets them on open, keeps its rows and
// stores the address, the application, the position and the thread from then on.
func TestOldDatabaseGetsTheICAOColumn_RegressionMissingColumn(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "old.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schema[0], ",\n\t\ticao VARCHAR(8) NOT NULL DEFAULT '', app VARCHAR(8) NOT NULL DEFAULT '', pos VARCHAR(48) NOT NULL DEFAULT '',\n\t\tthread VARCHAR(64) NOT NULL DEFAULT '')", ")", 1)
	if old == schema[0] {
		t.Fatal("the test no longer builds the old table")
	}
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO messages VALUES (1, 1, 1, 1, 'PR-ABC', '', 'H1', '', '', 0, 0, 0, 0, 1, 0, 1, '', '', '', 'old')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := rec(2)
	r.ID, r.Msg.Mode, r.Msg.ICAO = 2, message.ModeVDL2, "E48C21"
	r.Msg.App, r.Msg.Lat, r.Msg.Lon, r.Msg.AltFt, r.Msg.HasPos, r.Msg.HasAlt = "CPDLC", 52.5, -0.25, 35000, true, true
	r.Thread = "cpdlc-E48C21-x"
	r.Events = []FlightEvent{{Key: "E48C21_", Kind: "eta", At: t0, Clock: "10:00"}}
	if err := s.InsertBatch([]Record{r}); err != nil {
		t.Fatal(err)
	}
	if pg, err := s.Query(Query{Thread: "cpdlc-E48C21-x"}); err != nil || pg.Total != 1 || pg.Items[0].Thread != "cpdlc-E48C21-x" {
		t.Fatalf("thread on an old database: %v %+v", err, pg)
	}
	if tl, err := s.Timeline(TimelineQuery{Key: "E48C21_"}); err != nil || tl.Total != 1 {
		t.Fatalf("timeline on an old database: %v %+v", err, tl)
	}
	pg, err := s.Query(Query{Sort: "time"})
	if err != nil || pg.Total != 2 {
		t.Fatalf("%v %d", err, pg.Total)
	}
	got := map[int64]string{}
	for _, it := range pg.Items {
		got[it.ID] = it.Msg.ICAO + "|" + it.Msg.App + "|" + it.Msg.PosText()
	}
	if got[1] != "||" || got[2] != "E48C21|CPDLC|52.500000,-0.250000,35000" {
		t.Errorf("%v", got)
	}
}

// The RAM layer shows flight events and threads before the flush, merges them with the database after a partial
// flush, and gives the same pages once everything is written.
func TestBufferedTimelineAndThreadMergeRAMAndDisk(t *testing.T) {
	b, _ := NewBuffered(openDisk(t), BufferedConfig{FlushAt: 1 << 20})
	defer b.Close()
	ev := func(kind string, d time.Duration) []FlightEvent {
		return []FlightEvent{{Key: "PR-XXX_G30001", Kind: kind, At: t0.Add(d)}}
	}
	first := rec(1)
	first.Events, first.Thread = ev("out", 0), "adsc-PR-XXX-1"
	b.Add(first)
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	second := rec(2)
	second.Events, second.Thread = ev("off", 10*time.Minute), "adsc-PR-XXX-1"
	second = b.Add(second)
	third := rec(3)
	third.Events = ev("in", 90*time.Minute)
	third = b.Add(third)
	check := func(stage string) {
		t.Helper()
		tl, err := b.Timeline(TimelineQuery{Key: "PR-XXX_G30001"})
		if err != nil || tl.Total != 3 || len(tl.Items) != 3 || tl.Items[0].Kind != "out" || tl.Items[1].Kind != "off" || tl.Items[2].Kind != "in" {
			t.Fatalf("%s: timeline %+v %v", stage, tl, err)
		}
		if tl.Items[1].MessageID != second.ID {
			t.Errorf("%s: event message id %d, want %d", stage, tl.Items[1].MessageID, second.ID)
		}
		if p, _ := b.Timeline(TimelineQuery{Key: "PR-XXX_G30001", Offset: 1, Limit: 1}); p.Total != 3 || len(p.Items) != 1 || p.Items[0].Kind != "off" {
			t.Errorf("%s: page %+v", stage, p)
		}
		th, err := b.Query(Query{Thread: "adsc-PR-XXX-1"})
		if err != nil || th.Total != 2 {
			t.Fatalf("%s: thread %+v %v", stage, th, err)
		}
		if p, _ := b.Query(Query{Thread: "m" + fmt.Sprint(third.ID), ThreadMessage: third.ID}); p.Total != 1 {
			t.Errorf("%s: pair opener %+v", stage, p)
		}
	}
	check("half in RAM")
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	check("all on disk")
}
