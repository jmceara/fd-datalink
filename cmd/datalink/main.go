// Command datalink is the standalone FD Datalink application: its own web server.
//
//	datalink                          serve on 127.0.0.1:8091
//	datalink -listen 0.0.0.0:8091     serve on every IPv4 address
//	datalink --demo                   walk through the interface with fictitious data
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

	"git.jonis.com.br/jmaurin/fd-datalink/api"
	"git.jonis.com.br/jmaurin/fd-datalink/version"
	"git.jonis.com.br/jmaurin/fd-datalink/web"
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
	demo := fs.Bool("demo", false, "show the interface with fictitious data (nothing is received)")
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
	srv := &http.Server{Handler: handler(*demo), ReadHeaderTimeout: 10 * time.Second}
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

// handler is the web server's: the API under /api/, the interface everywhere else.
func handler(demo bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", api.New(api.Options{Demo: demo, Version: version.String()}))
	mux.Handle("/", web.Handler())
	return mux
}
