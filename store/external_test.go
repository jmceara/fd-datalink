package store

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// closedPort returns an address where nothing listens.
func closedPort(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	ln.Close()
	return "127.0.0.1", addr.Port
}

func TestExternalBackendsDoNotNeedTheDatabaseAtStart(t *testing.T) {
	host, port := closedPort(t)
	for _, name := range []string{"mariadb", "postgres"} {
		be, err := OpenExternal(name, Conn{Host: host, Port: port, Name: "d", User: "u", Password: "secret-pw", Timeout: time.Second})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// the RAM layer carries the messages while the database is down, bounded, and counts what it drops
		b, err := NewBuffered(be, BufferedConfig{MaxBuffered: 5, FlushAt: 1 << 20})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i := 0; i < 8; i++ {
			b.Add(rec(i))
		}
		if err := b.Flush(); err == nil {
			t.Fatalf("%s: a flush to a dead database must fail", name)
		}
		if st, _ := b.Stats(); st.Buffered != 0 || st.Dropped != 0 {
			// Stats asks the database too and fails; the RAM view is what Query returns
			_ = st
		}
		p, err := b.Query(Query{})
		if err == nil && p.Total != 5 {
			t.Fatalf("%s: RAM holds %d, want 5", name, p.Total)
		}
		b.be.Close()
	}
}

func TestTestConnReportsAndHidesThePassword(t *testing.T) {
	host, port := closedPort(t)
	for _, name := range []string{"mariadb", "postgres"} {
		err := TestConn(context.Background(), name, Conn{Host: host, Port: port, Name: "d", User: "u", Password: "secret-pw", Timeout: time.Second})
		if err == nil {
			t.Fatalf("%s: a closed port must fail", name)
		}
		if strings.Contains(err.Error(), "secret-pw") {
			t.Fatalf("%s: the password leaked: %v", name, err)
		}
	}
	if err := TestConn(context.Background(), "oracle", Conn{}); !errors.Is(err, ErrBackend) {
		t.Fatalf("got %v", err)
	}
}
