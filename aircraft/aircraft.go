// Package aircraft says what is known of an aircraft by its 24-bit address: registration, type, manufacturer,
// operator and owner. A host application gives its own lookup; standing alone, the receiver reads the Aircraft table
// of a BaseStation.sqb file (the SQLite database of the SBS family of programs), read-only.
package aircraft

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// Info is what is known of one aircraft; any field may be empty.
type Info struct {
	Registration string `json:"registration,omitempty"`
	TypeCode     string `json:"type_code,omitempty"` // ICAO type designator ("A320")
	Type         string `json:"type,omitempty"`      // model as written ("A320-214")
	Manufacturer string `json:"manufacturer,omitempty"`
	Operator     string `json:"operator,omitempty"` // operator code (three letters) or name
	Owner        string `json:"owner,omitempty"`
}

// Empty reports whether nothing is known.
func (i Info) Empty() bool { return i == Info{} }

// Lookup finds an aircraft by its address in six hexadecimal digits; false when unknown.
type Lookup func(icao string) (Info, bool)

// cacheSize bounds the addresses a BaseStation keeps in memory (found or not).
const cacheSize = 4096

// queryTimeout bounds one query, so a locked or slow file never holds a message.
const queryTimeout = 2 * time.Second

// BaseStation reads aircraft from a BaseStation.sqb file. Safe for concurrent use; answers are cached.
type BaseStation struct {
	db *sql.DB
	mu sync.Mutex
	// cache holds the last answers, unknown addresses included; cleared whole when full.
	cache map[string]cached
}

type cached struct {
	info Info
	ok   bool
}

// OpenBaseStation opens path read-only and checks that it has the Aircraft table.
func OpenBaseStation(path string) (*BaseStation, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(abs)+"?mode=ro")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='Aircraft'`).Scan(&n); err != nil || n == 0 {
		db.Close()
		if err == nil {
			err = errors.New("no Aircraft table")
		}
		return nil, fmt.Errorf("%s is not a BaseStation database: %w", path, err)
	}
	return &BaseStation{db: db, cache: map[string]cached{}}, nil
}

// Lookup finds an aircraft by its address.
func (b *BaseStation) Lookup(icao string) (Info, bool) {
	icao = strings.ToUpper(strings.TrimSpace(icao))
	if len(icao) != 6 {
		return Info{}, false
	}
	b.mu.Lock()
	c, hit := b.cache[icao]
	b.mu.Unlock()
	if hit {
		return c.info, c.ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
	defer cancel()
	var reg, code, typ, man, op, owner sql.NullString
	err := b.db.QueryRowContext(ctx, `SELECT Registration, ICAOTypeCode, Type, Manufacturer, OperatorFlagCode, RegisteredOwners
		FROM Aircraft WHERE upper(ModeS) = ? LIMIT 1`, icao).Scan(&reg, &code, &typ, &man, &op, &owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		c = cached{}
	case err != nil:
		return Info{}, false // not cached: the file may be busy for a moment
	default:
		c.info = Info{Registration: clean(reg), TypeCode: clean(code), Type: clean(typ), Manufacturer: clean(man), Operator: clean(op), Owner: clean(owner)}
		c.ok = !c.info.Empty()
	}
	b.mu.Lock()
	if len(b.cache) >= cacheSize {
		clear(b.cache)
	}
	b.cache[icao] = c
	b.mu.Unlock()
	return c.info, c.ok
}

func clean(s sql.NullString) string {
	if !s.Valid {
		return ""
	}
	return strings.TrimSpace(s.String)
}

// Close closes the file.
func (b *BaseStation) Close() error { return b.db.Close() }
