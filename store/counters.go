package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// The statistics counters live in tables of their own, apart from the messages: they never follow the retention nor
// the deletion of the records, and only a reset of one family (or of all) empties them. A row is the count of one key
// of one family in one bucket (an hour, or a local day once the hours are rolled up); a family that counts distinct
// things (aircraft, flights) keeps a sketch instead of a number. No identifier is stored: keys are counter names,
// labels and airline codes.

// Counter resolutions.
const (
	ResHour = 0
	ResDay  = 1
)

// CountRow is one counter cell.
type CountRow struct {
	Res    int
	Bucket int64 // Unix seconds of the start of the hour (UTC) or of the local day
	Family string
	Key    string
	N      int64
	Sketch string // "" for a plain count
}

// MergeSketch joins two encoded sketches; the counters package supplies it.
type MergeSketch func(a, b string) string

var counterSchema = []string{
	`CREATE TABLE IF NOT EXISTS counters (
		res SMALLINT NOT NULL, bucket BIGINT NOT NULL, family VARCHAR(16) NOT NULL, ckey VARCHAR(48) NOT NULL,
		n BIGINT NOT NULL, sketch TEXT NOT NULL, PRIMARY KEY (res, bucket, family, ckey))`,
	`CREATE TABLE IF NOT EXISTS counter_marks (name VARCHAR(32) PRIMARY KEY, ts BIGINT NOT NULL)`,
}

// AddCounts adds the rows to the stored cells (n is added, sketches are merged) in one transaction.
func (s *SQL) AddCounts(rows []CountRow, merge MergeSketch) error {
	if err := s.ensure(); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // a no-op after Commit
	for _, r := range rows {
		if err := s.addCount(tx, r, merge); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// addCount reads the cell and writes it back added; the same statements work on the three databases.
func (s *SQL) addCount(tx *sql.Tx, r CountRow, merge MergeSketch) error {
	p := s.d.Placeholder
	where := " WHERE res = " + p(1) + " AND bucket = " + p(2) + " AND family = " + p(3) + " AND ckey = " + p(4)
	var n int64
	var sk string
	err := tx.QueryRow("SELECT n, sketch FROM counters"+where, r.Res, r.Bucket, r.Family, r.Key).Scan(&n, &sk)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec("INSERT INTO counters (res, bucket, family, ckey, n, sketch) VALUES ("+p(1)+","+p(2)+","+p(3)+","+p(4)+","+p(5)+","+p(6)+")",
			r.Res, r.Bucket, r.Family, r.Key, r.N, r.Sketch)
		return err
	case err != nil:
		return err
	}
	if r.Sketch != "" && merge != nil {
		sk = merge(sk, r.Sketch)
	}
	_, err = tx.Exec("UPDATE counters SET n = "+p(1)+", sketch = "+p(2)+" WHERE res = "+p(3)+" AND bucket = "+p(4)+" AND family = "+p(5)+" AND ckey = "+p(6),
		n+r.N, sk, r.Res, r.Bucket, r.Family, r.Key)
	return err
}

// CountSums returns, for the buckets of one resolution in [from, to), the total of every plain count by family and key
// (Bucket and Res of the answer are zero).
func (s *SQL) CountSums(res int, from, to int64) ([]CountRow, error) {
	if err := s.ensure(); err != nil {
		return nil, err
	}
	p := s.d.Placeholder
	rows, err := s.db.Query("SELECT family, ckey, SUM(n) FROM counters WHERE res = "+p(1)+" AND bucket >= "+p(2)+" AND bucket < "+p(3)+
		" AND sketch = '' GROUP BY family, ckey", res, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CountRow
	for rows.Next() {
		var r CountRow
		if err := rows.Scan(&r.Family, &r.Key, &r.N); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountSketches returns the sketch cells of one resolution in [from, to).
func (s *SQL) CountSketches(res int, from, to int64) ([]CountRow, error) {
	return s.countRows("SELECT res, bucket, family, ckey, n, sketch FROM counters WHERE res = "+s.d.Placeholder(1)+" AND bucket >= "+s.d.Placeholder(2)+
		" AND bucket < "+s.d.Placeholder(3)+" AND sketch <> ''", res, from, to)
}

// CountSeries returns the cells of one counter (family and key) of one resolution in [from, to), by bucket.
func (s *SQL) CountSeries(res int, family, key string, from, to int64) ([]CountRow, error) {
	p := s.d.Placeholder
	return s.countRows("SELECT res, bucket, family, ckey, n, sketch FROM counters WHERE res = "+p(1)+" AND family = "+p(2)+" AND ckey = "+p(3)+
		" AND bucket >= "+p(4)+" AND bucket < "+p(5)+" ORDER BY bucket", res, family, key, from, to)
}

func (s *SQL) countRows(q string, args ...any) ([]CountRow, error) {
	if err := s.ensure(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CountRow
	for rows.Next() {
		var r CountRow
		if err := rows.Scan(&r.Res, &r.Bucket, &r.Family, &r.Key, &r.N, &r.Sketch); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// OldestHour is the start of the oldest hourly bucket kept (0 when there is none).
func (s *SQL) OldestHour() (int64, error) {
	if err := s.ensure(); err != nil {
		return 0, err
	}
	var v sql.NullInt64
	err := s.db.QueryRow("SELECT MIN(bucket) FROM counters WHERE res = "+s.d.Placeholder(1), ResHour).Scan(&v)
	return v.Int64, err
}

// ResetCounts deletes every cell of a family and records when, as the mark "reset.<family>", in one transaction.
func (s *SQL) ResetCounts(family string, at int64) error {
	if err := s.ensure(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("DELETE FROM counters WHERE family = "+s.d.Placeholder(1), family); err != nil {
		return err
	}
	if err := s.setMark(tx, "reset."+family, at); err != nil {
		return err
	}
	return tx.Commit()
}

// CounterMarks returns the marks (when counting started, when each family was reset) in Unix seconds.
func (s *SQL) CounterMarks() (map[string]int64, error) {
	if err := s.ensure(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT name, ts FROM counter_marks")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetCounterMark writes one mark.
func (s *SQL) SetCounterMark(name string, ts int64) error {
	if err := s.ensure(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.setMark(tx, name, ts); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQL) setMark(tx *sql.Tx, name string, ts int64) error {
	p := s.d.Placeholder
	var old int64
	err := tx.QueryRow("SELECT ts FROM counter_marks WHERE name = "+p(1), name).Scan(&old)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec("INSERT INTO counter_marks (name, ts) VALUES ("+p(1)+","+p(2)+")", name, ts)
	case err == nil:
		_, err = tx.Exec("UPDATE counter_marks SET ts = "+p(1)+" WHERE name = "+p(2), ts, name)
	}
	return err
}

// rollupSpan is the most hours one RollupCounts call moves (a week).
const rollupSpan = 7 * 24 * 3600

// RollupCounts moves hourly cells older than before into the local days dayOf gives (adding counts, merging sketches)
// and deletes them, at most a week of hours per call, in one transaction. It returns how many cells it moved.
func (s *SQL) RollupCounts(before int64, dayOf func(int64) int64, merge MergeSketch) (int, error) {
	oldest, err := s.OldestHour()
	if err != nil || oldest == 0 || oldest >= before {
		return 0, err
	}
	end := min(before, oldest+rollupSpan)
	p := s.d.Placeholder
	rows, err := s.countRows("SELECT res, bucket, family, ckey, n, sketch FROM counters WHERE res = "+p(1)+" AND bucket >= "+p(2)+" AND bucket < "+p(3),
		ResHour, oldest, end)
	if err != nil {
		return 0, err
	}
	type k struct {
		day      int64
		fam, key string
	}
	days := map[k]*CountRow{}
	var order []k
	for _, r := range rows {
		key := k{dayOf(r.Bucket), r.Family, r.Key}
		d := days[key]
		if d == nil {
			d = &CountRow{Res: ResDay, Bucket: key.day, Family: r.Family, Key: r.Key}
			days[key] = d
			order = append(order, key)
		}
		d.N += r.N
		switch {
		case d.Sketch == "":
			d.Sketch = r.Sketch
		case r.Sketch != "" && merge != nil:
			d.Sketch = merge(d.Sketch, r.Sketch)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, key := range order {
		if err := s.addCount(tx, *days[key], merge); err != nil {
			return 0, fmt.Errorf("store: rolling up counters: %w", err)
		}
	}
	if _, err := tx.Exec("DELETE FROM counters WHERE res = "+p(1)+" AND bucket >= "+p(2)+" AND bucket < "+p(3), ResHour, oldest, end); err != nil {
		return 0, err
	}
	return len(rows), tx.Commit()
}
