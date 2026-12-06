package store

import (
	"database/sql"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// OpenSQLite opens (creating it) the SQLite database at path in WAL mode. An empty
// path or ":memory:" gives a private in-memory database.
func OpenSQLite(path string) (*SQL, error) {
	dsn := ":memory:"
	if path != "" && path != ":memory:" {
		dsn = "file:" + filepath.ToSlash(path) + "?" + url.Values{
			"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)", "synchronous(NORMAL)"},
		}.Encode()
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if dsn == ":memory:" {
		db.SetMaxOpenConns(1) // every connection would be its own empty database
	}
	s, err := NewSQL(db, DialectSQLite)
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
