package store

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// BufferedConfig tunes the RAM layer; zero values select the defaults.
type BufferedConfig struct {
	// FlushEvery is how often the RAM is written to the database (default 5 s).
	FlushEvery time.Duration
	// MaxBuffered is the most records kept in RAM when the database cannot be
	// written (a full disk, a database that is down). Past it the oldest are
	// dropped and counted (default 20000).
	MaxBuffered int
	// FlushAt writes at once when this many records are waiting (default 500).
	FlushAt int
	// Guard, when set, is asked before every write; an error (a disk that is nearly full) keeps the records in RAM.
	Guard func() error
	// Now is the clock (default time.Now); tests inject a fake.
	Now func() time.Time
}

// Buffered is a RAM layer in front of a Backend. Add returns at once; Flush
// (called by the host on a timer through Tick, and on Close) writes the waiting
// records in one transaction. Queries merge what is in RAM with what is in the
// database, so a record is visible from the moment it is added.
type Buffered struct {
	be  Backend
	cfg BufferedConfig

	mu         sync.Mutex
	recs       []Record
	alerts     []Alert
	lastFlush  time.Time
	msgID      int64
	alertID    int64
	lastErr    error
	dropped    atomic.Uint64
	flushingMu sync.Mutex // one flush at a time
}

// NewBuffered wraps a backend. Ids are the microsecond clock, made strictly increasing: they are unique across
// restarts without asking the database (which may be down at start), and they sort like time. One process writes
// to a database at a time.
func NewBuffered(be Backend, cfg BufferedConfig) (*Buffered, error) {
	if cfg.FlushEvery <= 0 {
		cfg.FlushEvery = 5 * time.Second
	}
	if cfg.MaxBuffered <= 0 {
		cfg.MaxBuffered = 20000
	}
	if cfg.FlushAt <= 0 {
		cfg.FlushAt = 500
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Buffered{be: be, cfg: cfg, lastFlush: cfg.Now()}, nil
}

// Add queues a record and returns it with its id assigned.
func (b *Buffered) Add(r Record) Record {
	b.mu.Lock()
	r.ID = nextID(&b.msgID, b.cfg.Now())
	b.recs = append(b.recs, r)
	b.trim()
	full := len(b.recs) >= b.cfg.FlushAt
	b.mu.Unlock()
	if full {
		_ = b.Flush()
	}
	return r
}

// AddAlert queues an alert hit.
func (b *Buffered) AddAlert(a Alert) Alert {
	b.mu.Lock()
	a.ID = nextID(&b.alertID, b.cfg.Now())
	b.alerts = append(b.alerts, a)
	b.mu.Unlock()
	return a
}

// nextID returns the larger of the clock in microseconds and last+1, and records it.
func nextID(last *int64, now time.Time) int64 {
	id := now.UnixMicro()
	if id <= *last {
		id = *last + 1
	}
	*last = id
	return id
}

// trim drops the oldest waiting records past the RAM limit. b.mu is held.
func (b *Buffered) trim() {
	if over := len(b.recs) - b.cfg.MaxBuffered; over > 0 {
		b.recs = append(b.recs[:0:0], b.recs[over:]...)
		b.dropped.Add(uint64(over))
	}
}

// Tick flushes when FlushEvery has passed since the last flush.
func (b *Buffered) Tick() error {
	b.mu.Lock()
	due := b.cfg.Now().Sub(b.lastFlush) >= b.cfg.FlushEvery && (len(b.recs) > 0 || len(b.alerts) > 0)
	b.mu.Unlock()
	if !due {
		return nil
	}
	return b.Flush()
}

// Flush writes everything waiting. On failure the records stay in RAM (up to
// MaxBuffered) and the error is returned; the next flush tries again.
func (b *Buffered) Flush() error {
	b.flushingMu.Lock()
	defer b.flushingMu.Unlock()
	b.mu.Lock()
	recs, alerts := b.recs, b.alerts
	b.mu.Unlock()
	b.mu.Lock()
	b.lastFlush = b.cfg.Now()
	b.mu.Unlock()
	if len(recs) == 0 && len(alerts) == 0 {
		return nil
	}
	var err error
	if b.cfg.Guard != nil {
		err = b.cfg.Guard()
	}
	if err == nil {
		err = b.be.InsertBatch(recs)
	}
	b.mu.Lock()
	if err == nil && len(recs) > 0 {
		b.dropWritten(recs[len(recs)-1].ID)
	}
	b.mu.Unlock()
	if err == nil {
		err = b.be.InsertAlerts(alerts)
		if err == nil && len(alerts) > 0 {
			b.mu.Lock()
			last := alerts[len(alerts)-1].ID
			kept := b.alerts[:0:0]
			for _, a := range b.alerts {
				if a.ID > last {
					kept = append(kept, a)
				}
			}
			b.alerts = kept
			b.mu.Unlock()
		}
	}
	b.mu.Lock()
	b.lastErr = err
	b.mu.Unlock()
	return err
}

// dropWritten removes the records up to id from RAM. b.mu is held.
func (b *Buffered) dropWritten(id int64) {
	kept := b.recs[:0:0]
	for _, r := range b.recs {
		if r.ID > id {
			kept = append(kept, r)
		}
	}
	b.recs = kept
}

// LastError is the error of the last flush (nil when it worked).
func (b *Buffered) LastError() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastErr
}

// Close flushes and closes the backend.
func (b *Buffered) Close() error {
	err := b.Flush()
	if e := b.be.Close(); err == nil {
		err = e
	}
	return err
}

func (b *Buffered) snapshot() []Record {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Record(nil), b.recs...)
}

// Query returns one page of the merged RAM and database contents. The result is
// identical to what the database alone would give once the RAM were flushed.
func (b *Buffered) Query(q Query) (Page[Record], error) {
	if !validSort(q.Sort, SortColumns) {
		return Page[Record]{}, ErrBadSort
	}
	off, lim := norm(q.Offset, q.Limit)
	// the RAM rows are not in the database (Flush removes them under the same lock that follows the commit),
	// but a flush racing this query could show a row twice: ids are unique, so drop repeats below.
	ram := b.snapshot()
	var mine []Record
	for _, r := range ram {
		if q.Match(r) {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		return b.be.Query(q)
	}
	sortRecords(mine, q)
	dq := q
	dq.Offset, dq.Limit = 0, off+lim
	if dq.Limit > MaxLimit*4 {
		dq.Limit = MaxLimit * 4
	}
	dp, err := b.be.Query(dq)
	if err != nil {
		return Page[Record]{}, err
	}
	seen := map[int64]bool{}
	merged := make([]Record, 0, len(mine)+len(dp.Items))
	for _, r := range mine {
		seen[r.ID] = true
		merged = append(merged, r)
	}
	dup := 0
	for _, r := range dp.Items {
		if seen[r.ID] {
			dup++
			continue
		}
		merged = append(merged, r)
	}
	sortRecords(merged, q)
	pg := Page[Record]{Total: dp.Total + len(mine) - dup, Offset: off, Limit: lim}
	if off < len(merged) {
		end := off + lim
		if end > len(merged) {
			end = len(merged)
		}
		pg.Items = merged[off:end]
	}
	return pg, nil
}

// Timeline returns one page of the events of a flight, those in RAM merged with those in the database, oldest
// first.
func (b *Buffered) Timeline(q TimelineQuery) (Page[FlightEvent], error) {
	off, lim := norm(q.Offset, q.Limit)
	var mine []FlightEvent
	for _, r := range b.snapshot() {
		for i, e := range r.Events {
			e.MessageID, e.Seq = r.ID, i
			if q.Match(e) {
				mine = append(mine, e)
			}
		}
	}
	if len(mine) == 0 {
		return b.be.Timeline(q)
	}
	dq := q
	dq.Offset, dq.Limit = 0, off+lim
	if dq.Limit > MaxLimit*4 {
		dq.Limit = MaxLimit * 4
	}
	dp, err := b.be.Timeline(dq)
	if err != nil {
		return Page[FlightEvent]{}, err
	}
	type evKey struct {
		id  int64
		seq int
	}
	seen := make(map[evKey]bool, len(mine))
	merged := make([]FlightEvent, 0, len(mine)+len(dp.Items))
	for _, e := range mine {
		seen[evKey{e.MessageID, e.Seq}] = true
		merged = append(merged, e)
	}
	dup := 0
	for _, e := range dp.Items {
		if seen[evKey{e.MessageID, e.Seq}] {
			dup++
			continue
		}
		merged = append(merged, e)
	}
	sort.SliceStable(merged, func(i, j int) bool { return eventLess(merged[i], merged[j]) })
	pg := Page[FlightEvent]{Total: dp.Total + len(mine) - dup, Offset: off, Limit: lim}
	if off < len(merged) {
		pg.Items = merged[off:min(off+lim, len(merged))]
	}
	return pg, nil
}

// Aircraft merges the aircraft of the database with those of the RAM.
func (b *Buffered) Aircraft(q AircraftQuery) (Page[Aircraft], error) {
	if !validSort(q.Sort, AircraftSortColumns) {
		return Page[Aircraft]{}, ErrBadSort
	}
	off, lim := norm(q.Offset, q.Limit)
	ram := b.snapshot()
	if len(ram) == 0 {
		return b.be.Aircraft(q)
	}
	dq := q
	dq.Offset, dq.Limit = 0, 1<<30
	all, err := b.aircraftAll(dq)
	if err != nil {
		return Page[Aircraft]{}, err
	}
	byReg := map[string]*Aircraft{}
	for i := range all {
		byReg[all[i].Registration] = &all[i]
	}
	search := ""
	if q.Search != "" {
		search = lower(q.Search)
	}
	for _, r := range ram {
		m := r.Msg
		if m.Registration == "" || (search != "" && !contains(lower(m.Registration), search)) {
			continue
		}
		a, ok := byReg[m.Registration]
		if !ok {
			all = append(all, Aircraft{Registration: m.Registration, First: m.Time})
			a = &all[len(all)-1]
			byReg = rebuild(all)
		}
		a.Messages++
		if a.Country == "" {
			a.Country = r.Country
		}
		if m.Time.Before(a.First) || a.First.IsZero() {
			a.First = m.Time
		}
		if !m.Time.Before(a.Last) {
			a.Last, a.FreqHz, a.Label = m.Time, m.FreqHz, m.Label
			if m.Flight != "" {
				a.Flight = m.Flight
			}
		}
	}
	desc := descending(q.Desc, true)
	sort.SliceStable(all, func(i, j int) bool {
		x, y := all[i], all[j]
		var c int
		switch q.Sort {
		case "first":
			c = x.First.Compare(y.First)
		case "registration":
			c = cmpS(x.Registration, y.Registration)
		case "messages":
			c = cmpI(int64(x.Messages), int64(y.Messages))
		case "country":
			c = cmpS(x.Country, y.Country)
		default:
			c = x.Last.Compare(y.Last)
		}
		if c == 0 {
			return x.Registration < y.Registration
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
	pg := Page[Aircraft]{Total: len(all), Offset: off, Limit: lim}
	if off < len(all) {
		end := off + lim
		if end > len(all) {
			end = len(all)
		}
		pg.Items = all[off:end]
	}
	return pg, nil
}

func (b *Buffered) aircraftAll(q AircraftQuery) ([]Aircraft, error) {
	var out []Aircraft
	for off := 0; ; off += MaxLimit {
		q.Offset, q.Limit = off, MaxLimit
		p, err := b.be.Aircraft(q)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Items...)
		if len(p.Items) < MaxLimit {
			return out, nil
		}
	}
}

func rebuild(all []Aircraft) map[string]*Aircraft {
	m := make(map[string]*Aircraft, len(all))
	for i := range all {
		m[all[i].Registration] = &all[i]
	}
	return m
}

// Alerts returns a page of alerts; the ones still in RAM come first.
func (b *Buffered) Alerts(offset, limit int, onlyUnseen bool) (Page[Alert], error) {
	off, lim := norm(offset, limit)
	b.mu.Lock()
	var ram []Alert
	for i := len(b.alerts) - 1; i >= 0; i-- {
		if !onlyUnseen || !b.alerts[i].Seen {
			ram = append(ram, b.alerts[i])
		}
	}
	b.mu.Unlock()
	dp, err := b.be.Alerts(0, off+lim, onlyUnseen)
	if err != nil {
		return Page[Alert]{}, err
	}
	all := append(ram, dp.Items...)
	pg := Page[Alert]{Total: dp.Total + len(ram), Offset: off, Limit: lim}
	if off < len(all) {
		end := off + lim
		if end > len(all) {
			end = len(all)
		}
		pg.Items = all[off:end]
	}
	return pg, nil
}

// MarkAlertsSeen marks every alert as read.
func (b *Buffered) MarkAlertsSeen() error {
	b.mu.Lock()
	for i := range b.alerts {
		b.alerts[i].Seen = true
	}
	b.mu.Unlock()
	return b.be.MarkAlertsSeen()
}

// Stats counts the database and the RAM together.
func (b *Buffered) Stats() (Stats, error) {
	st, err := b.be.Stats()
	if err != nil {
		return st, err
	}
	b.mu.Lock()
	regs := map[string]bool{}
	for _, r := range b.recs {
		if r.Msg.Registration != "" {
			regs[r.Msg.Registration] = true
		}
	}
	b.mu.Unlock()
	if len(regs) > 0 {
		list := make([]string, 0, len(regs))
		for r := range regs {
			list = append(list, r)
		}
		known, err := b.be.KnownRegistrations(list)
		if err != nil {
			return st, err
		}
		st.Aircraft += len(list) - known
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st.Messages += len(b.recs)
	st.Alerts += len(b.alerts)
	st.Buffered = len(b.recs)
	st.Dropped = b.dropped.Load()
	for _, r := range b.recs {
		if st.Oldest.IsZero() || r.Msg.Time.Before(st.Oldest) {
			st.Oldest = r.Msg.Time
		}
		if r.Msg.Time.After(st.Newest) {
			st.Newest = r.Msg.Time
		}
	}
	return st, nil
}

// Prune applies the retention to the database.
func (b *Buffered) Prune(msgs, alerts time.Time) error { return b.be.Prune(msgs, alerts) }

// Clear deletes every message and alert, in RAM and in the database. When the database refuses, nothing is lost.
func (b *Buffered) Clear() error {
	b.flushingMu.Lock() // a flush in progress would write back what is being deleted
	defer b.flushingMu.Unlock()
	if err := b.be.Clear(); err != nil {
		return err
	}
	b.mu.Lock()
	b.recs, b.alerts, b.lastErr = nil, nil, nil
	b.mu.Unlock()
	b.dropped.Store(0)
	return nil
}

func lower(s string) string { return stringsToLower(s) }
