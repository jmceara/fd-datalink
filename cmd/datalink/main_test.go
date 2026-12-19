package main

import (
	"context"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunServesThePageAndStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "--demo"}, io.Discard, io.Discard, func(a net.Addr) { addr <- a })
	}()
	var base string
	select {
	case a := <-addr:
		base = "http://" + a.String()
	case err := <-done:
		t.Fatal(err)
	}
	res, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "FD Datalink") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	res, err = http.Get(base + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), `"demo":true`) {
		t.Fatalf("status = %s", b)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A first run asks for a password and writes no file until something changes.
func TestRunAsksForAPasswordAtFirst(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	addr := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "-config", path}, io.Discard, io.Discard, func(a net.Addr) { addr <- a })
	}()
	var base string
	select {
	case a := <-addr:
		base = "http://" + a.String()
	case err := <-done:
		t.Fatal(err)
	}
	res, err := http.Get(base + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || !strings.Contains(string(b), "setup_required") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file was written: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunRefusesABrokenConfig(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	if err := os.WriteFile(path, []byte(`{"chanels":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"-config", path}, io.Discard, io.Discard, nil); err == nil {
		t.Fatal("a misspelt file was accepted")
	}
}

func TestRunVersionFlag(t *testing.T) {
	var out strings.Builder
	if err := run(context.Background(), []string{"-version"}, &out, io.Discard, nil); err != nil || !strings.HasPrefix(out.String(), "FD Datalink ") {
		t.Fatalf("%q %v", out.String(), err)
	}
}
