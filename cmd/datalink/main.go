// Command datalink is the standalone FD Datalink application: its own web server.
//
//	datalink                          serve on 127.0.0.1:8091 with ./datalink.json
//	datalink -config /path/file.json  another configuration file
//	datalink -listen 0.0.0.0:8091     serve on every IPv4 address (overrides web.listen)
//	datalink --demo                   walk through the interface with fictitious data (no file, no login)
//	datalink -no-setup-check          do not check the dongle drivers when starting (see below)
//	datalink doctor [-v] [-json]      why no dongle is found: library, USB driver, access rules (reads only); -check is the same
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

	"github.com/jmceara/fd-datalink/app"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/setup"
	"github.com/jmceara/fd-datalink/version"
	"github.com/jmceara/fd-sdr/diag"
	"github.com/jmceara/fd-sdr/driver/airspyhf"
	"github.com/jmceara/fd-sdr/driver/rtlsdr"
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
	if len(args) > 0 && (args[0] == "doctor" || args[0] == "-check" || args[0] == "--check") {
		return runDoctor(ctx, args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "setup" {
		sf := flag.NewFlagSet("datalink setup", flag.ContinueOnError)
		sf.SetOutput(stderr)
		sf.Usage = func() {
			fmt.Fprint(stderr, "Usage: datalink setup [options]\n\nChecks what a local dongle needs; on Debian-like Linux, as root, installs the missing parts.\nExit code 1 when something required is missing.\n\nOptions:\n")
			sf.PrintDefaults()
		}
		check := sf.Bool("check", false, "report only; change nothing")
		hfplus := sf.Bool("hfplus", false, "also check what an Airspy HF+ needs")
		if err := sf.Parse(args[1:]); err != nil {
			return err
		}
		host := setup.Host(runtime.GOOS, rtlsdr.Available, stdout)
		if *hfplus {
			host.HFPlus = airspyhf.Available
		}
		ok, err := setup.Run(ctx, host, *check, stdout)
		if err == nil && !ok {
			err = errors.New("something required is missing")
		}
		return err
	}
	fs := flag.NewFlagSet("datalink", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", "datalink.json", "configuration file (created on the first change)")
	listen := fs.String("listen", "", "address to serve on (default: web.listen of the configuration)")
	demo := fs.Bool("demo", false, "show the interface with fictitious data (nothing is received)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	noCheck := fs.Bool("no-setup-check", false, "do not check the dongle drivers when starting")
	fs.Usage = func() { usage(stderr, fs) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (see datalink -h)", fs.Arg(0))
	}
	if *showVersion {
		fmt.Fprintf(stdout, "FD Datalink %s (%s %s/%s)\n", version.String(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return nil
	}
	if *demo {
		*path = "" // the demonstration reads and writes nothing
	}
	_, statErr := os.Stat(*path)
	firstStart := *path != "" && errors.Is(statErr, os.ErrNotExist)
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
	rcv, err := app.New(app.Options{Config: conf, Standalone: true, Demo: *demo, Version: version.String(), Logf: logger.Printf})
	if err != nil {
		ln.Close()
		return err
	}
	rcv.Start(ctx)
	defer func() {
		if err := rcv.Close(); err != nil {
			logger.Printf("closing: %v", err)
		}
	}()
	srv := &http.Server{Handler: rcv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				served <- fmt.Errorf("server goroutine panic: %v", p)
			}
		}()
		served <- srv.Serve(ln)
	}()
	if !*noCheck && !*demo {
		sc := startCheck{First: firstStart, Terminal: isTerminal(os.Stdin) && isTerminal(os.Stdout), OS: runtime.GOOS, In: os.Stdin, Out: stdout,
			Logf: logger.Printf, Diagnose: func(c context.Context) diag.Report {
				return diag.Run(c, diag.Options{Want: wantedDrivers(*path, false)})
			}, Setup: func(c context.Context) (bool, error) {
				return setup.Run(c, setup.Host(runtime.GOOS, rtlsdr.Available, stdout), false, stdout)
			}}
		if firstStart {
			sc.run(ctx) // before the address is printed: the person reads it, then sees where to go
		} else {
			go sc.run(ctx)
		}
	}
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
