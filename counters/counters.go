// Package counters keeps the statistics counters of the receiver "forever": counts only, by hour and, once the hours
// are older than HourlyKeep, by local day, in tables of their own (see store.CountRow). They do not follow the message
// retention nor the deletion of the records; each family is set back to zero only by its own reset.
//
// Families and their keys:
//
//	totals     messages, downlink, uplink, positions, alerts; distinct: aircraft, flights, ground_stations
//	mode       acars, vdl2, hfdl (messages per link)
//	quality    crc_ok, corrected, lost (blocks, from the physical layer), duplicates (copies merged)
//	labels     the message label
//	operators  the airline code of the flight number
//
// Counts gather in RAM and are written once a minute (and when the hour changes), so a busy channel never waits for the
// disk; a query sees the RAM too.
package counters

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

// Families, in the order the interface shows them.
const (
	Totals    = "totals"
	Mode      = "mode"
	Quality   = "quality"
	Labels    = "labels"
	Operators = "operators"
)

// Families lists every family.
var Families = []string{Totals, Mode, Quality, Labels, Operators}

// distinct are the keys counted with a sketch.
var distinct = map[string]bool{Totals + ".aircraft": true, Totals + ".flights": true, Totals + ".ground_stations": true}

// ErrFamily is returned for a family that does not exist.
var ErrFamily = errors.New("counters: unknown family")

// Store keeps the cells; *store.SQL is one (the database of the messages, or an SQLite of its own).
type Store interface {
	AddCounts(rows []store.CountRow, merge store.MergeSketch) error
	CountSums(res int, from, to int64) ([]store.CountRow, error)
	CountSketches(res int, from, to int64) ([]store.CountRow, error)
	CountSeries(res int, family, key string, from, to int64) ([]store.CountRow, error)
	OldestHour() (int64, error)
	ResetCounts(family string, at int64) error
	CounterMarks() (map[string]int64, error)
	SetCounterMark(name string, ts int64) error
	RollupCounts(before int64, dayOf func(int64) int64, merge store.MergeSketch) (int, error)
}

// Options configure New.
type Options struct {
	// Store is required.
	Store Store
	// Location gives the local days (default time.Local).
	Location *time.Location
	// FlushEvery is how often the RAM is written (default one minute).
	FlushEvery time.Duration
	// HourlyKeep is how long the hours are kept before they become days (default 62 days).
	HourlyKeep time.Duration
	// Now is the clock (default time.Now).
	Now func() time.Time
	// Logf reports write errors; nil discards them.
	Logf func(string, ...any)
}

// Phy is what the physical layer of one channel counted since it started.
type Phy struct {
	Channel                    string
	Blocks, Corrected, CRCFail uint64
}

type cellKey struct {
	bucket   int64
	fam, key string
}

type cell struct {
	n  int64
	sk *sketch
}

// maxPending bounds the cells kept in RAM while the database refuses them.
const maxPending = 50000

// Counter gathers the counts. It is safe for concurrent use.
type Counter struct {
	o Options

	flushMu sync.Mutex // one write, reset or query of the store at a time (a query must not see a cell twice)

	mu      sync.Mutex
	pend    map[cellKey]*cell
	phyLast map[string]Phy
	first   time.Time // when the first count of this process arrived
	last    time.Time // of the last flush
	rolled  time.Time // of the last rollup
	marks   map[string]int64
}

// New returns a Counter.
func New(o Options) (*Counter, error) {
	if o.Store == nil {
		return nil, errors.New("counters: a store is required")
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	if o.FlushEvery <= 0 {
		o.FlushEvery = time.Minute
	}
	if o.HourlyKeep <= 0 {
		o.HourlyKeep = 62 * 24 * time.Hour
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	return &Counter{o: o, pend: map[cellKey]*cell{}, phyLast: map[string]Phy{}, last: o.Now()}, nil
}

func hourOf(t time.Time) int64 { return t.Unix() - t.Unix()%3600 }

// addN adds to a plain count. c.mu is held.
func (c *Counter) addN(bucket int64, fam, key string, n int64) {
	if n == 0 || key == "" {
		return
	}
	k := cellKey{bucket, fam, cut(key)}
	x := c.pend[k]
	if x == nil {
		x = &cell{}
		c.pend[k] = x
	}
	x.n += n
}

// addDistinct notes a value of a distinct count. c.mu is held.
func (c *Counter) addDistinct(bucket int64, fam, key, v string) {
	if v == "" {
		return
	}
	k := cellKey{bucket, fam, key}
	x := c.pend[k]
	if x == nil {
		x = &cell{sk: new(sketch)}
		c.pend[k] = x
	}
	x.sk.add(v)
}

func cut(s string) string {
	if len(s) > 48 {
		return s[:48]
	}
	return s
}

// Message counts one finished message: hasPos when it gave a position, alerts the rules it hit.
func (c *Counter) Message(m message.Message, hasPos bool, alerts int) {
	now := c.o.Now()
	b := hourOf(now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.first.IsZero() {
		c.first = now
	}
	c.addN(b, Totals, "messages", 1)
	switch m.Direction {
	case message.DirDownlink:
		c.addN(b, Totals, "downlink", 1)
	case message.DirUplink:
		c.addN(b, Totals, "uplink", 1)
	}
	if hasPos {
		c.addN(b, Totals, "positions", 1)
	}
	c.addN(b, Totals, "alerts", int64(alerts))
	ac := m.Registration
	if ac == "" {
		ac = m.ICAO
	}
	c.addDistinct(b, Totals, "aircraft", strings.ToUpper(ac))
	if m.Flight != "" {
		// a flight number flies again every day: the day tells two flights apart
		c.addDistinct(b, Totals, "flights", strings.ToUpper(m.Flight)+"|"+now.UTC().Format("2006-01-02"))
	}
	if m.Mode != message.ModeUnknown {
		c.addN(b, Mode, m.Mode.String(), 1)
	}
	if m.Copies > 1 {
		c.addN(b, Quality, "duplicates", int64(m.Copies-1))
	}
	c.addN(b, Labels, m.Label, 1)
	c.addN(b, Operators, Operator(m.Flight), 1)
}

// GroundStation notes a ground station heard (its address or name).
func (c *Counter) GroundStation(id string) {
	now := c.o.Now()
	c.mu.Lock()
	c.addDistinct(hourOf(now), Totals, "ground_stations", strings.ToUpper(id))
	c.mu.Unlock()
}

// Operator is the airline code of a flight number: three letters (ICAO, "TAM3054") or two characters (IATA, "LA3054",
// "G31234"); "" when the flight does not look like one.
func Operator(flight string) string {
	f := strings.ToUpper(strings.TrimSpace(flight))
	if len(f) < 3 {
		return ""
	}
	letter := func(b byte) bool { return b >= 'A' && b <= 'Z' }
	alnum := func(b byte) bool { return letter(b) || b >= '0' && b <= '9' }
	if len(f) >= 4 && letter(f[0]) && letter(f[1]) && letter(f[2]) && f[3] >= '0' && f[3] <= '9' {
		return f[:3]
	}
	if alnum(f[0]) && alnum(f[1]) && (letter(f[0]) || letter(f[1])) {
		return f[:2]
	}
	return ""
}

// phy adds what the channels' physical layers counted since the last call. c.mu is held.
func (c *Counter) phy(list []Phy, b int64) {
	seen := map[string]bool{}
	for _, p := range list {
		seen[p.Channel] = true
		l := c.phyLast[p.Channel]
		c.phyLast[p.Channel] = p
		d := func(now, before uint64) int64 {
			if now < before { // the channel started again
				return int64(now)
			}
			return int64(now - before)
		}
		blocks, corr := d(p.Blocks, l.Blocks), d(p.Corrected, l.Corrected)
		c.addN(b, Quality, "crc_ok", max(0, blocks-corr))
		c.addN(b, Quality, "corrected", corr)
		c.addN(b, Quality, "lost", d(p.CRCFail, l.CRCFail))
	}
	for id := range c.phyLast {
		if !seen[id] {
			delete(c.phyLast, id)
		}
	}
}

// Tick writes the RAM when FlushEvery passed or the hour changed, and rolls old hours into days once an hour. phy (nil
// for none) is read only when a write is due.
func (c *Counter) Tick(phy func() []Phy) {
	now := c.o.Now()
	c.mu.Lock()
	due := now.Sub(c.last) >= c.o.FlushEvery || hourOf(now) != hourOf(c.last)
	roll := now.Sub(c.rolled) >= time.Hour
	if roll {
		c.rolled = now
	}
	c.mu.Unlock()
	if due {
		if err := c.Flush(phy); err != nil {
			c.o.Logf("counters: %v", err)
		}
	}
	if roll {
		c.rollup(now)
	}
}

func (c *Counter) dayOf(bucket int64) int64 {
	t := time.Unix(bucket, 0).In(c.o.Location)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, c.o.Location).Unix()
}

func (c *Counter) rollup(now time.Time) {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	before := c.dayOf(now.Add(-c.o.HourlyKeep).Unix()) // whole local days only
	for i := 0; i < 16; i++ {
		n, err := c.o.Store.RollupCounts(before, c.dayOf, MergeSketches)
		if err != nil {
			c.o.Logf("counters: rolling hours into days: %v", err)
			return
		}
		if n == 0 {
			return
		}
	}
}

// Flush writes what is in RAM (with the physical layer's counts, phy may be nil). On failure the counts stay in RAM,
// up to a bound, and the next flush tries again.
func (c *Counter) Flush(phy func() []Phy) error {
	var list []Phy
	if phy != nil {
		list = phy()
	}
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	now := c.o.Now()
	c.mu.Lock()
	c.phy(list, hourOf(now))
	pend, first := c.pend, c.first
	c.pend, c.last = map[cellKey]*cell{}, now
	c.mu.Unlock()
	if len(pend) == 0 {
		return nil
	}
	rows := make([]store.CountRow, 0, len(pend))
	for k, x := range pend {
		r := store.CountRow{Res: store.ResHour, Bucket: k.bucket, Family: k.fam, Key: k.key, N: x.n}
		if x.sk != nil {
			r.Sketch = x.sk.encode()
		}
		rows = append(rows, r)
	}
	err := c.o.Store.AddCounts(rows, MergeSketches)
	if err != nil {
		lost := 0
		c.mu.Lock()
		for k, x := range pend {
			if y := c.pend[k]; y != nil {
				y.n += x.n
				if x.sk != nil {
					if y.sk == nil {
						y.sk = new(sketch)
					}
					y.sk.merge(x.sk)
				}
			} else if len(c.pend) < maxPending {
				c.pend[k] = x
			} else {
				lost++
			}
		}
		c.mu.Unlock()
		if lost > 0 {
			return fmt.Errorf("%w (%d counter cells dropped: too many waiting)", err, lost)
		}
		return err
	}
	if err := c.loadMarks(); err != nil {
		return err
	}
	if _, ok := c.marks["start"]; !ok && !first.IsZero() {
		if err := c.o.Store.SetCounterMark("start", first.Unix()); err != nil {
			return err
		}
		c.marks["start"] = first.Unix()
	}
	return nil
}

// loadMarks reads the marks once. c.flushMu is held.
func (c *Counter) loadMarks() error {
	if c.marks != nil {
		return nil
	}
	m, err := c.o.Store.CounterMarks()
	if err != nil {
		return err
	}
	c.marks = m
	return nil
}

// Reset sets one family ("all" for every one) back to zero from now. It returns when.
func (c *Counter) Reset(family string) (time.Time, error) {
	fams := []string{family}
	if family == "all" {
		fams = Families
	} else if !known(family) {
		return time.Time{}, ErrFamily
	}
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	now := c.o.Now()
	c.mu.Lock()
	for k := range c.pend {
		for _, f := range fams {
			if k.fam == f {
				delete(c.pend, k)
			}
		}
	}
	c.mu.Unlock()
	if err := c.loadMarks(); err != nil {
		return time.Time{}, err
	}
	for _, f := range fams {
		if err := c.o.Store.ResetCounts(f, now.Unix()); err != nil {
			return time.Time{}, err
		}
		c.marks["reset."+f] = now.Unix()
	}
	return now, nil
}

func known(f string) bool {
	for _, x := range Families {
		if x == f {
			return true
		}
	}
	return false
}

// Point is the number of messages of one step of a series.
type Point struct {
	Time time.Time
	N    int64
}

// Result is what was counted in a period.
type Result struct {
	From, To time.Time
	// Start is when counting began (zero before the first count was written); Since says, per family, from when its
	// counts run: its last reset, or Start.
	Start time.Time
	Since map[string]time.Time
	// HourlySince is the oldest hour still kept by the hour; before it only whole local days are known.
	HourlySince time.Time
	// Counts are family -> key -> number (distinct counts estimated from their sketches).
	Counts map[string]map[string]int64
	// Series are the messages per step, when a step was asked.
	Series []Point
}

// Query returns what was counted in [from, to): the hours that start in it (the hour of from included) and the local
// days that start in it, RAM included. step ("hour", "day", "month" or "") adds the series of messages.
func (c *Counter) Query(from, to time.Time, step string) (Result, error) {
	res := Result{From: from, To: to, Since: map[string]time.Time{}, Counts: map[string]map[string]int64{}}
	for _, f := range Families {
		res.Counts[f] = map[string]int64{}
	}
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	if err := c.loadMarks(); err != nil {
		return res, err
	}
	hf, t := hourOf(from), to.Unix()
	sketches := map[string]*sketch{}
	addRow := func(r store.CountRow) {
		if r.Sketch != "" || distinct[r.Family+"."+r.Key] {
			k := r.Family + "." + r.Key
			if sketches[k] == nil {
				sketches[k] = new(sketch)
			}
			sketches[k].mergeText(r.Sketch)
			return
		}
		if m := res.Counts[r.Family]; m != nil {
			m[r.Key] += r.N
		}
	}
	for _, q := range []struct {
		res      int
		from, to int64
	}{{store.ResHour, hf, t}, {store.ResDay, from.Unix(), t}} {
		sums, err := c.o.Store.CountSums(q.res, q.from, q.to)
		if err != nil {
			return res, err
		}
		sks, err := c.o.Store.CountSketches(q.res, q.from, q.to)
		if err != nil {
			return res, err
		}
		for _, r := range append(sums, sks...) {
			addRow(r)
		}
	}
	var series map[int64]int64
	if step != "" {
		series = map[int64]int64{}
		for _, r := range []int{store.ResHour, store.ResDay} {
			lo := hf
			if r == store.ResDay {
				lo = from.Unix()
			}
			rows, err := c.o.Store.CountSeries(r, Totals, "messages", lo, t)
			if err != nil {
				return res, err
			}
			for _, x := range rows {
				series[c.stepOf(x.Bucket, step)] += x.N
			}
		}
	}
	c.mu.Lock()
	for k, x := range c.pend {
		if k.bucket < hf || k.bucket >= t {
			continue
		}
		r := store.CountRow{Family: k.fam, Key: k.key, N: x.n}
		if x.sk != nil {
			if sketches[k.fam+"."+k.key] == nil {
				sketches[k.fam+"."+k.key] = new(sketch)
			}
			sketches[k.fam+"."+k.key].merge(x.sk)
		} else {
			addRow(r)
			if series != nil && k.fam == Totals && k.key == "messages" {
				series[c.stepOf(k.bucket, step)] += x.n
			}
		}
	}
	c.mu.Unlock()
	for k, s := range sketches {
		fam, key, _ := strings.Cut(k, ".")
		res.Counts[fam][key] = s.estimate()
	}
	for k := range distinct {
		fam, key, _ := strings.Cut(k, ".")
		if _, ok := res.Counts[fam][key]; !ok {
			res.Counts[fam][key] = 0
		}
	}
	if series != nil {
		res.Series = []Point{}
		for b, n := range series {
			res.Series = append(res.Series, Point{time.Unix(b, 0).UTC(), n})
		}
		sort.Slice(res.Series, func(i, j int) bool { return res.Series[i].Time.Before(res.Series[j].Time) })
	}
	if s, ok := c.marks["start"]; ok {
		res.Start = time.Unix(s, 0).UTC()
	} else if !c.first.IsZero() {
		res.Start = c.first.UTC()
	}
	for _, f := range Families {
		since := res.Start
		if r, ok := c.marks["reset."+f]; ok && (since.IsZero() || r > since.Unix()) {
			since = time.Unix(r, 0).UTC()
		}
		res.Since[f] = since
	}
	if h, err := c.o.Store.OldestHour(); err == nil && h > 0 {
		res.HourlySince = time.Unix(h, 0).UTC()
	} else if !res.Start.IsZero() {
		res.HourlySince = res.Start
	}
	return res, nil
}

func (c *Counter) stepOf(bucket int64, step string) int64 {
	t := time.Unix(bucket, 0).In(c.o.Location)
	switch step {
	case "day":
		return c.dayOf(bucket)
	case "month":
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, c.o.Location).Unix()
	}
	return bucket - bucket%3600
}
