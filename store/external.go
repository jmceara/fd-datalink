package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/lib/pq"
)

// Conn describes the connection to an external database.
type Conn struct {
	Host     string
	Port     int // 0 = the database's default (3306, 5432)
	Name     string
	User     string
	Password string
	// TLS is "" (the server's default), "required" (encrypted, certificate verified) or "skip-verify" (encrypted,
	// certificate not verified).
	TLS string
	// Timeout bounds a connection attempt and each statement (default 10 s).
	Timeout time.Duration
	// MaxConns limits the pool (default 4).
	MaxConns int
}

func (c *Conn) normalize(defPort int) {
	if c.Port == 0 {
		c.Port = defPort
	}
	if c.Timeout <= 0 {
		c.Timeout = 10 * time.Second
	}
	if c.MaxConns <= 0 {
		c.MaxConns = 4
	}
}

// ErrBackend is returned for a backend name that does not exist.
var ErrBackend = errors.New("store: unknown backend")

func openSQLDB(backend string, c Conn) (*sql.DB, Dialect, error) {
	switch backend {
	case "mariadb":
		c.normalize(3306)
		mc := mysql.NewConfig()
		mc.User, mc.Passwd, mc.Net = c.User, c.Password, "tcp"
		mc.Addr, mc.DBName = net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), c.Name
		mc.Timeout, mc.ReadTimeout, mc.WriteTimeout = c.Timeout, c.Timeout, c.Timeout
		mc.Collation = "utf8mb4_general_ci"
		switch c.TLS {
		case "required":
			mc.TLSConfig = "true"
		case "skip-verify":
			mc.TLSConfig = "skip-verify"
		}
		conn, err := mysql.NewConnector(mc)
		if err != nil {
			return nil, Dialect{}, err
		}
		db := sql.OpenDB(conn)
		db.SetMaxOpenConns(c.MaxConns)
		db.SetConnMaxLifetime(30 * time.Minute)
		return db, DialectMariaDB, nil
	case "postgres":
		c.normalize(5432)
		q := url.Values{"connect_timeout": {strconv.Itoa(int(c.Timeout / time.Second))}}
		switch c.TLS {
		case "required":
			q.Set("sslmode", "verify-full")
		case "skip-verify":
			q.Set("sslmode", "require")
		default:
			q.Set("sslmode", "prefer")
		}
		u := url.URL{Scheme: "postgres", User: url.UserPassword(c.User, c.Password), Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
			Path: "/" + c.Name, RawQuery: q.Encode()}
		conn, err := pq.NewConnector(u.String())
		if err != nil {
			return nil, Dialect{}, err
		}
		db := sql.OpenDB(conn)
		db.SetMaxOpenConns(c.MaxConns)
		db.SetConnMaxLifetime(30 * time.Minute)
		return db, DialectPostgres, nil
	}
	return nil, Dialect{}, fmt.Errorf("%w: %q", ErrBackend, backend)
}

// OpenExternal returns the MariaDB or PostgreSQL backend. It does not connect: the first call that reaches the
// database creates the schema, so a database that is down at start only delays the storage (the RAM layer
// holds the messages meanwhile).
func OpenExternal(backend string, c Conn) (Backend, error) {
	db, d, err := openSQLDB(backend, c)
	if err != nil {
		return nil, err
	}
	return NewSQLLazy(db, d), nil
}

// TestConn connects, authenticates and runs a trivial statement, without changing anything in the database. The
// error never contains the password.
func TestConn(ctx context.Context, backend string, c Conn) error {
	db, _, err := openSQLDB(backend, c)
	if err != nil {
		return err
	}
	defer db.Close()
	c.normalize(0)
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return redact(err, c.Password)
	}
	return nil
}

func redact(err error, secret string) error {
	if secret == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "***"))
}
