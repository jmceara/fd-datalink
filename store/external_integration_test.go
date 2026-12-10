//go:build integration

package store

import (
	"net/url"
	"os"
	"strconv"
	"testing"
)

// The external backends run the same suite as SQLite against a real server. Set the connection in the
// environment (an empty database; its messages, alerts and counter tables are emptied first):
//
//	FD_DATALINK_TEST_MARIADB=host:port/database?user=...&password=...
//	FD_DATALINK_TEST_POSTGRES=host:port/database?user=...&password=...
//
// Without the variable the test says it did not run.

func connFromEnv(t *testing.T, key string) Conn {
	t.Helper()
	v := os.Getenv(key)
	if v == "" {
		t.Skipf("%s is not set: the %s integration test did not run", key, key)
	}
	c, err := parseTestDSN(v)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return c
}

func runExternal(t *testing.T, backend, key string) {
	c := connFromEnv(t, key)
	be, err := OpenExternal(backend, c)
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	s := be.(*SQL)
	if err := s.ensure(); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"flight_event", "messages", "alerts", "counters", "counter_marks"} {
		if _, err := s.db.Exec("DELETE FROM " + tbl); err != nil {
			t.Fatal(err)
		}
	}
	runBackendSuite(t, be)
	runCounterSuite(t, s)
}

func TestMariaDBBackendSuite(t *testing.T)  { runExternal(t, "mariadb", "FD_DATALINK_TEST_MARIADB") }
func TestPostgresBackendSuite(t *testing.T) { runExternal(t, "postgres", "FD_DATALINK_TEST_POSTGRES") }

func TestTestConnOnARealServer(t *testing.T) {
	for backend, key := range map[string]string{"mariadb": "FD_DATALINK_TEST_MARIADB", "postgres": "FD_DATALINK_TEST_POSTGRES"} {
		if os.Getenv(key) == "" {
			t.Logf("%s not set: %s connection test did not run", key, backend)
			continue
		}
		c := connFromEnv(t, key)
		if err := TestConn(t.Context(), backend, c); err != nil {
			t.Errorf("%s: %v", backend, err)
		}
		c.Password += "x"
		if err := TestConn(t.Context(), backend, c); err == nil {
			t.Errorf("%s: a wrong password was accepted", backend)
		}
	}
}

// parseTestDSN reads host:port/database?user=..&password=...
func parseTestDSN(v string) (Conn, error) {
	u, err := url.Parse("tcp://" + v)
	if err != nil {
		return Conn{}, err
	}
	port, _ := strconv.Atoi(u.Port())
	q := u.Query()
	return Conn{Host: u.Hostname(), Port: port, Name: u.Path[1:], User: q.Get("user"), Password: q.Get("password"), TLS: q.Get("tls")}, nil
}
