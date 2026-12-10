package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// Dialect holds the few things that differ between SQLite, MariaDB and PostgreSQL.
type Dialect struct {
	Name string
	// Placeholder returns the marker of the n-th (1-based) argument.
	Placeholder func(n int) string
}

// Known dialects.
var (
	DialectSQLite   = Dialect{"sqlite", func(int) string { return "?" }}
	DialectMariaDB  = Dialect{"mariadb", func(int) string { return "?" }}
	DialectPostgres = Dialect{"postgres", func(n int) string { return "$" + strconv.Itoa(n) }}
)

// SQL is a Backend over database/sql. The statements are plain SQL that the
// three databases share; ids are assigned by the caller.
type SQL struct {
	db *sql.DB
	d  Dialect

	mu    sync.Mutex
	ready bool // the schema exists
}

// NewSQL prepares the schema on an open database and returns the backend. It does
// not close db on error.
func NewSQL(db *sql.DB, d Dialect) (*SQL, error) {
	s := &SQL{db: db, d: d}
	if err := s.ensure(); err != nil {
		return nil, err
	}
	return s, nil
}

// NewSQLLazy returns the backend without touching the database: the schema is created by the first call that
// finds it reachable. A database that is down at start therefore does not stop the receiver; its calls fail
// until it is back.
func NewSQLLazy(db *sql.DB, d Dialect) *SQL { return &SQL{db: db, d: d} }

// ensure creates the schema once.
func (s *SQL) ensure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready {
		return nil
	}
	for _, q := range append(schema[:len(schema):len(schema)], counterSchema...) {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("store: schema: %w", err)
		}
	}
	// A table made before a column existed gets it: the query fails only when the column is missing.
	for _, c := range addedColumns {
		if _, err := s.db.Exec("SELECT " + c.name + " FROM messages WHERE 1 = 0"); err == nil {
			continue
		}
		if _, err := s.db.Exec("ALTER TABLE messages ADD COLUMN " + c.name + " " + c.def); err != nil {
			return fmt.Errorf("store: adding column %s: %w", c.name, err)
		}
	}
	for _, q := range afterColumns {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("store: schema: %w", err)
		}
	}
	s.ready = true
	return nil
}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS messages (
		id BIGINT PRIMARY KEY, ts BIGINT NOT NULL, mode SMALLINT NOT NULL, dir SMALLINT NOT NULL,
		reg VARCHAR(16) NOT NULL, flight VARCHAR(16) NOT NULL, label VARCHAR(8) NOT NULL, sublabel VARCHAR(8) NOT NULL,
		msgno VARCHAR(8) NOT NULL, freq DOUBLE PRECISION NOT NULL, channel INTEGER NOT NULL, level DOUBLE PRECISION NOT NULL,
		corrected INTEGER NOT NULL, blocks INTEGER NOT NULL, incomplete SMALLINT NOT NULL, copies INTEGER NOT NULL,
		station VARCHAR(64) NOT NULL, category VARCHAR(16) NOT NULL, country VARCHAR(8) NOT NULL, body TEXT NOT NULL,
		icao VARCHAR(8) NOT NULL DEFAULT '', app VARCHAR(8) NOT NULL DEFAULT '', pos VARCHAR(48) NOT NULL DEFAULT '',
		thread VARCHAR(64) NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS messages_ts ON messages (ts)`,
	`CREATE INDEX IF NOT EXISTS messages_reg ON messages (reg)`,
	`CREATE INDEX IF NOT EXISTS messages_flight ON messages (flight)`,
	`CREATE TABLE IF NOT EXISTS alerts (
		id BIGINT PRIMARY KEY, ts BIGINT NOT NULL, msg_id BIGINT NOT NULL,
		rule VARCHAR(16) NOT NULL, matched VARCHAR(64) NOT NULL, seen SMALLINT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS alerts_ts ON alerts (ts)`,
	`CREATE TABLE IF NOT EXISTS flight_event (
		msg_id BIGINT NOT NULL, seq SMALLINT NOT NULL, fkey VARCHAR(40) NOT NULL, ts BIGINT NOT NULL,
		kind VARCHAR(16) NOT NULL, clock VARCHAR(8) NOT NULL, val VARCHAR(96) NOT NULL,
		orig VARCHAR(8) NOT NULL, dest VARCHAR(8) NOT NULL, PRIMARY KEY (msg_id, seq))`,
	`CREATE INDEX IF NOT EXISTS flight_event_key ON flight_event (fkey, ts)`,
}

// afterColumns are the statements that need the added columns.
var afterColumns = []string{
	`CREATE INDEX IF NOT EXISTS messages_thread ON messages (thread)`,
}

// addedColumns are the columns added after the first schema, with their definition.
var addedColumns = []struct{ name, def string }{
	{"icao", "VARCHAR(8) NOT NULL DEFAULT ''"},
	{"app", "VARCHAR(8) NOT NULL DEFAULT ''"},
	{"pos", "VARCHAR(48) NOT NULL DEFAULT ''"},
	{"thread", "VARCHAR(64) NOT NULL DEFAULT ''"},
}

const msgCols = "id, ts, mode, dir, reg, flight, label, sublabel, msgno, freq, channel, level, corrected, blocks, incomplete, copies, station, category, country, body, icao, app, pos, thread"

// ph builds a numbered argument list.
type ph struct {
	d    Dialect
	args []any
}

func (p *ph) add(v any) string {
	p.args = append(p.args, v)
	return p.d.Placeholder(len(p.args))
}

func likeArg(s string) string {
	r := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return "%" + r.Replace(strings.ToLower(s)) + "%"
}

func (s *SQL) where(q Query, p *ph) string {
	var w []string
	if q.Registration != "" {
		w = append(w, "LOWER(reg) = "+p.add(strings.ToLower(q.Registration)))
	}
	if q.Flight != "" {
		w = append(w, "LOWER(flight) = "+p.add(strings.ToLower(q.Flight)))
	}
	if q.Thread != "" {
		if q.ThreadMessage != 0 {
			w = append(w, "(thread = "+p.add(q.Thread)+" OR id = "+p.add(q.ThreadMessage)+")")
		} else {
			w = append(w, "thread = "+p.add(q.Thread))
		}
	}
	if q.Label != "" {
		w = append(w, "label = "+p.add(q.Label))
	}
	if q.Category != "" {
		w = append(w, "category = "+p.add(q.Category))
	}
	if q.NotCategory != "" {
		w = append(w, "category <> "+p.add(q.NotCategory))
	}
	if q.Mode != message.ModeUnknown {
		w = append(w, "mode = "+p.add(int(q.Mode)))
	}
	if q.Direction != message.DirUnknown {
		w = append(w, "dir = "+p.add(int(q.Direction)))
	}
	if !q.Since.IsZero() {
		w = append(w, "ts >= "+p.add(q.Since.UnixMilli()))
	}
	if !q.Until.IsZero() {
		w = append(w, "ts <= "+p.add(q.Until.UnixMilli()))
	}
	if q.Search != "" {
		a := likeArg(q.Search)
		w = append(w, "(LOWER(body) LIKE "+p.add(a)+" ESCAPE '!' OR LOWER(reg) LIKE "+p.add(a)+" ESCAPE '!' OR LOWER(flight) LIKE "+p.add(a)+" ESCAPE '!')")
	}
	if f := q.Filter.sql(p); f != "" {
		w = append(w, f)
	}
	if len(w) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w, " AND ")
}

var sortSQL = map[string]string{"": "ts", "time": "ts", "registration": "reg", "flight": "flight", "label": "label", "freq": "freq", "level": "level", "category": "category", "country": "country"}

func dir(desc bool) string {
	if desc {
		return " DESC"
	}
	return " ASC"
}

// Query implements Backend.
func (s *SQL) Query(q Query) (Page[Record], error) {
	if err := s.ensure(); err != nil {
		return Page[Record]{}, err
	}
	if !validSort(q.Sort, SortColumns) {
		return Page[Record]{}, ErrBadSort
	}
	off, lim := norm(q.Offset, q.Limit)
	pg := Page[Record]{Offset: off, Limit: lim}
	p := &ph{d: s.d}
	w := s.where(q, p)
	if err := s.db.QueryRow("SELECT COUNT(*) FROM messages"+w, p.args...).Scan(&pg.Total); err != nil {
		return pg, err
	}
	desc := descending(q.Desc, true)
	p2 := &ph{d: s.d}
	w2 := s.where(q, p2)
	order := " ORDER BY " + sortSQL[q.Sort] + dir(desc) + ", id" + dir(desc)
	sqlq := "SELECT " + msgCols + " FROM messages" + w2 + order + " LIMIT " + strconv.Itoa(lim) + " OFFSET " + strconv.Itoa(off)
	rows, err := s.db.Query(sqlq, p2.args...)
	if err != nil {
		return pg, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Record
		var ts int64
		var mode, dr, inc int
		var pos string
		m := &r.Msg
		if err := rows.Scan(&r.ID, &ts, &mode, &dr, &m.Registration, &m.Flight, &m.Label, &m.Sublabel, &m.MsgNo, &m.FreqHz,
			&m.Channel, &m.LevelDB, &m.Corrected, &m.Blocks, &inc, &m.Copies, &m.Station, &r.Category, &r.Country, &m.Text, &m.ICAO, &m.App, &pos, &r.Thread); err != nil {
			return pg, err
		}
		m.Time = time.UnixMilli(ts).UTC()
		m.Mode, m.Direction, m.Incomplete = message.Mode(mode), message.Direction(dr), inc != 0
		m.SetPosText(pos)
		pg.Items = append(pg.Items, r)
	}
	return pg, rows.Err()
}

// InsertBatch implements Backend.
func (s *SQL) InsertBatch(recs []Record) error {
	if err := s.ensure(); err != nil {
		return err
	}
	if len(recs) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	p := &ph{d: s.d}
	var marks []string
	for i := 0; i < strings.Count(msgCols, ",")+1; i++ {
		marks = append(marks, s.d.Placeholder(i+1))
	}
	_ = p
	stmt, err := tx.Prepare("INSERT INTO messages (" + msgCols + ") VALUES (" + strings.Join(marks, ",") + ")")
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	var evStmt *sql.Stmt
	for _, r := range recs {
		m := r.Msg
		if len(r.Events) > 0 && evStmt == nil {
			if evStmt, err = tx.Prepare("INSERT INTO flight_event (" + eventCols + ") VALUES (" + strings.Join(marks[:9], ",") + ")"); err != nil {
				tx.Rollback()
				return err
			}
			defer evStmt.Close()
		}
		for i, e := range r.Events {
			if _, err := evStmt.Exec(r.ID, i, e.Key, e.At.UnixMilli(), e.Kind, e.Clock, e.Value, e.Origin, e.Dest); err != nil {
				tx.Rollback()
				return err
			}
		}
		inc := 0
		if m.Incomplete {
			inc = 1
		}
		if _, err := stmt.Exec(r.ID, m.Time.UnixMilli(), int(m.Mode), int(m.Direction), m.Registration, m.Flight, m.Label, m.Sublabel,
			m.MsgNo, m.FreqHz, m.Channel, m.LevelDB, m.Corrected, m.Blocks, inc, m.Copies, m.Station, r.Category, r.Country, m.Text, m.ICAO, m.App, m.PosText(), r.Thread); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

const eventCols = "msg_id, seq, fkey, ts, kind, clock, val, orig, dest"

// Timeline implements Backend.
func (s *SQL) Timeline(q TimelineQuery) (Page[FlightEvent], error) {
	if err := s.ensure(); err != nil {
		return Page[FlightEvent]{}, err
	}
	off, lim := norm(q.Offset, q.Limit)
	pg := Page[FlightEvent]{Offset: off, Limit: lim}
	p := &ph{d: s.d}
	w := " WHERE fkey = " + p.add(q.Key)
	if !q.Since.IsZero() {
		w += " AND ts >= " + p.add(q.Since.UnixMilli())
	}
	if !q.Until.IsZero() {
		w += " AND ts <= " + p.add(q.Until.UnixMilli())
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM flight_event"+w, p.args...).Scan(&pg.Total); err != nil {
		return pg, err
	}
	rows, err := s.db.Query("SELECT "+eventCols+" FROM flight_event"+w+" ORDER BY ts ASC, msg_id ASC, seq ASC LIMIT "+
		strconv.Itoa(lim)+" OFFSET "+strconv.Itoa(off), p.args...)
	if err != nil {
		return pg, err
	}
	defer rows.Close()
	for rows.Next() {
		var e FlightEvent
		var ts int64
		if err := rows.Scan(&e.MessageID, &e.Seq, &e.Key, &ts, &e.Kind, &e.Clock, &e.Value, &e.Origin, &e.Dest); err != nil {
			return pg, err
		}
		e.At = time.UnixMilli(ts).UTC()
		pg.Items = append(pg.Items, e)
	}
	return pg, rows.Err()
}

// InsertAlerts implements Backend.
func (s *SQL) InsertAlerts(as []Alert) error {
	if err := s.ensure(); err != nil {
		return err
	}
	if len(as) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var marks []string
	for i := 0; i < 6; i++ {
		marks = append(marks, s.d.Placeholder(i+1))
	}
	stmt, err := tx.Prepare("INSERT INTO alerts (id, ts, msg_id, rule, matched, seen) VALUES (" + strings.Join(marks, ",") + ")")
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, a := range as {
		seen := 0
		if a.Seen {
			seen = 1
		}
		if _, err := stmt.Exec(a.ID, a.Time.UnixMilli(), a.MessageID, a.Rule, a.Match, seen); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// Alerts implements Backend.
func (s *SQL) Alerts(offset, limit int, onlyUnseen bool) (Page[Alert], error) {
	if err := s.ensure(); err != nil {
		return Page[Alert]{}, err
	}
	off, lim := norm(offset, limit)
	pg := Page[Alert]{Offset: off, Limit: lim}
	w := ""
	if onlyUnseen {
		w = " WHERE seen = 0"
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM alerts" + w).Scan(&pg.Total); err != nil {
		return pg, err
	}
	rows, err := s.db.Query("SELECT id, ts, msg_id, rule, matched, seen FROM alerts" + w + " ORDER BY ts DESC, id DESC LIMIT " + strconv.Itoa(lim) + " OFFSET " + strconv.Itoa(off))
	if err != nil {
		return pg, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Alert
		var ts int64
		var seen int
		if err := rows.Scan(&a.ID, &ts, &a.MessageID, &a.Rule, &a.Match, &seen); err != nil {
			return pg, err
		}
		a.Time, a.Seen = time.UnixMilli(ts).UTC(), seen != 0
		pg.Items = append(pg.Items, a)
	}
	return pg, rows.Err()
}

// MarkAlertsSeen implements Backend.
func (s *SQL) MarkAlertsSeen() error {
	if err := s.ensure(); err != nil {
		return err
	}
	_, err := s.db.Exec("UPDATE alerts SET seen = 1 WHERE seen = 0")
	return err
}

var aircraftSort = map[string]string{"": "last_ts", "last": "last_ts", "first": "first_ts", "registration": "reg", "messages": "n", "country": "country"}

// Aircraft implements Backend: one row per registration, the last message supplying flight, frequency and label.
func (s *SQL) Aircraft(q AircraftQuery) (Page[Aircraft], error) {
	if err := s.ensure(); err != nil {
		return Page[Aircraft]{}, err
	}
	if !validSort(q.Sort, AircraftSortColumns) {
		return Page[Aircraft]{}, ErrBadSort
	}
	off, lim := norm(q.Offset, q.Limit)
	pg := Page[Aircraft]{Offset: off, Limit: lim}
	p := &ph{d: s.d}
	w := " WHERE reg <> ''"
	if q.Search != "" {
		w += " AND LOWER(reg) LIKE " + p.add(likeArg(q.Search)) + " ESCAPE '!'"
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM (SELECT reg FROM messages"+w+" GROUP BY reg) t", p.args...).Scan(&pg.Total); err != nil {
		return pg, err
	}
	// the flight, frequency and label come from the last message of each aircraft
	sqlq := "SELECT reg, MAX(country) AS country, COUNT(*) AS n, MIN(ts) AS first_ts, MAX(ts) AS last_ts FROM messages" + w + " GROUP BY reg ORDER BY " +
		aircraftSort[q.Sort] + dir(descending(q.Desc, true)) + ", reg ASC LIMIT " + strconv.Itoa(lim) + " OFFSET " + strconv.Itoa(off)
	rows, err := s.db.Query(sqlq, p.args...)
	if err != nil {
		return pg, err
	}
	var items []Aircraft
	for rows.Next() {
		var a Aircraft
		var f, l int64
		if err := rows.Scan(&a.Registration, &a.Country, &a.Messages, &f, &l); err != nil {
			rows.Close()
			return pg, err
		}
		a.First, a.Last = time.UnixMilli(f).UTC(), time.UnixMilli(l).UTC()
		items = append(items, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return pg, err
	}
	for i := range items {
		a := &items[i]
		_ = s.db.QueryRow("SELECT freq, label FROM messages WHERE reg = "+s.d.Placeholder(1)+" ORDER BY ts DESC, id DESC LIMIT 1", a.Registration).Scan(&a.FreqHz, &a.Label)
		_ = s.db.QueryRow("SELECT flight FROM messages WHERE reg = "+s.d.Placeholder(1)+" AND flight <> '' ORDER BY ts DESC, id DESC LIMIT 1", a.Registration).Scan(&a.Flight)
	}
	pg.Items = items
	return pg, nil
}

// Stats implements Backend.
func (s *SQL) Stats() (Stats, error) {
	if err := s.ensure(); err != nil {
		return Stats{}, err
	}
	var st Stats
	var lo, hi sql.NullInt64
	if err := s.db.QueryRow("SELECT COUNT(*), MIN(ts), MAX(ts) FROM messages").Scan(&st.Messages, &lo, &hi); err != nil {
		return st, err
	}
	if lo.Valid {
		st.Oldest, st.Newest = time.UnixMilli(lo.Int64).UTC(), time.UnixMilli(hi.Int64).UTC()
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM (SELECT reg FROM messages WHERE reg <> '' GROUP BY reg) t").Scan(&st.Aircraft); err != nil {
		return st, err
	}
	err := s.db.QueryRow("SELECT COUNT(*) FROM alerts").Scan(&st.Alerts)
	return st, err
}

// KnownRegistrations implements Backend.
func (s *SQL) KnownRegistrations(regs []string) (int, error) {
	if err := s.ensure(); err != nil {
		return 0, err
	}
	total := 0
	for len(regs) > 0 {
		n := min(len(regs), 200)
		p := &ph{d: s.d}
		marks := make([]string, n)
		for i := 0; i < n; i++ {
			marks[i] = p.add(regs[i])
		}
		var c int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM (SELECT reg FROM messages WHERE reg IN ("+strings.Join(marks, ",")+") GROUP BY reg) t", p.args...).Scan(&c); err != nil {
			return 0, err
		}
		total += c
		regs = regs[n:]
	}
	return total, nil
}

// Prune implements Backend.
func (s *SQL) Prune(msgs, alerts time.Time) error {
	if err := s.ensure(); err != nil {
		return err
	}
	if !msgs.IsZero() {
		if _, err := s.db.Exec("DELETE FROM flight_event WHERE msg_id IN (SELECT id FROM messages WHERE ts < "+s.d.Placeholder(1)+")", msgs.UnixMilli()); err != nil {
			return err
		}
		if _, err := s.db.Exec("DELETE FROM messages WHERE ts < "+s.d.Placeholder(1), msgs.UnixMilli()); err != nil {
			return err
		}
	}
	if !alerts.IsZero() {
		if _, err := s.db.Exec("DELETE FROM alerts WHERE ts < "+s.d.Placeholder(1), alerts.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// Clear implements Backend.
func (s *SQL) Clear() error {
	if err := s.ensure(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // a no-op after Commit
	for _, q := range []string{"DELETE FROM flight_event", "DELETE FROM messages", "DELETE FROM alerts"} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Close implements Backend.
func (s *SQL) Close() error { return s.db.Close() }
