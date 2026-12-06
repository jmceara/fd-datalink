// Command datalink is the standalone FD Datalink application: its own web server.
//
//	datalink                          serve on 127.0.0.1:8091 with ./datalink.json
//	datalink -config /path/file.json  another configuration file
//	datalink -listen 0.0.0.0:8091     serve on every IPv4 address (overrides web.listen)
//	datalink --demo                   walk through the interface with fictitious data (no file, no login)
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
	"git.jonis.com.br/jmaurin/fd-datalink/config"
	"git.jonis.com.br/jmaurin/fd-datalink/version"
	"git.jonis.com.br/jmaurin/fd-datalink/web"
)

const shutdownGrace = 5 * time.Second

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
	path := fs.String("config", "datalink.json", "configuration file (created on the first change)")
	listen := fs.String("listen", "", "address to serve on (default: web.listen of the configuration)")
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
	if *demo {
		*path = "" // the demonstration reads and writes nothing
	}
	conf, err := config.Open(*path)
	if err != nil {
		return fmt.Errorf("configuration %s: %w", *path, err)
	}
	if *listen == "" {
		*listen = conf.Current().Web.Listen
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", *listen, err)
	}
	watched := make(chan struct{})
	wctx, stopWatch := context.WithCancel(ctx)
	defer func() { stopWatch(); <-watched }()
	logger := log.New(stderr, "", log.LstdFlags)
	go func() {
		defer close(watched)
		defer func() {
			if p := recover(); p != nil {
				logger.Printf("configuration watcher panic: %v", p)
			}
		}()
		if err := conf.Watch(wctx, func(err error) { logger.Printf("configuration not reloaded: %v", err) }); err != nil {
			logger.Printf("configuration changes made outside are not followed: %v", err)
		}
	}()
	srv := &http.Server{Handler: handler(api.Options{Demo: *demo, Version: version.String(), Config: conf, Standalone: true,
		Logf: logger.Printf}), ReadHeaderTimeout: 10 * time.Second}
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
func handler(o api.Options) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", api.New(o))
	mux.Handle("/", web.Handler())
	return mux
}
