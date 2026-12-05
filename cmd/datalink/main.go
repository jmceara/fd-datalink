// Command datalink is the standalone FD Datalink application: its own web server.
//
//	datalink                          serve on 127.0.0.1:8091
//	datalink -listen 0.0.0.0:8091     serve on every IPv4 address
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"git.jonis.com.br/jmaurin/fd-datalink/version"
)

const (
	defaultListen = "127.0.0.1:8091"
	shutdownGrace = 5 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr, nil)
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	default:
		log.Printf("%v", err)
		os.Exit(1)
	}
}

// run parses args and serves until ctx ends. onListen, when set, receives the bound address.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, onListen func(net.Addr)) error {
	fs := flag.NewFlagSet("datalink", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", defaultListen, "address to serve on")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *showVersion {
		fmt.Fprintf(stdout, "FD Datalink %s (%s %s/%s)\n", version.String(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return nil
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", *listen, err)
	}
	srv := &http.Server{Handler: handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				served <- fmt.Errorf("server goroutine panic: %v", p)
			}
		}()
		served <- srv.Serve(ln)
	}()
	fmt.Fprintf(stdout, "FD Datalink %s: http://%s\n", version.String(), ln.Addr())
	if onListen != nil {
		onListen(ln.Addr())
	}
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	return srv.Shutdown(sctx)
}

// handler is the web server's: a provisional page until the interface exists.
func handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		fmt.Fprintf(w, "<!doctype html><meta charset=\"utf-8\"><title>FD Datalink</title><h1>FD Datalink %s</h1><p>Early development: the interface is not here yet.</p>\n", version.String())
	})
	return mux
}
