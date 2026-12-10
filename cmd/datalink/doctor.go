package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/diag"
)

// errDiagnosis ends the doctor command with exit code 1; the report has already said what is wrong.
var errDiagnosis = errors.New("the diagnosis found something that stops a dongle from working")

// runDoctor explains why no dongle is found: the library, its architecture, the USB driver (WinUSB on Windows, the
// television driver and access rule on Linux) and what each driver lists. It only reads.
func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("datalink doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", "datalink.json", "configuration file: the drivers of its receivers are the ones checked")
	lib := fs.String("lib", "", "native library file or folder to use instead of the usual places")
	hfplus := fs.Bool("hfplus", false, "also check an Airspy HF+")
	verbose := fs.Bool("v", false, "every place searched for a library, and the environment")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: datalink doctor [options]\n\nExplains why no dongle is found. It reads only: nothing is installed or changed.\nExit code 1 when something stops a wanted dongle from working.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("unexpected argument " + fs.Arg(0))
	}
	rep := diag.Run(ctx, diag.Options{Lib: *lib, Verbose: *verbose, Want: wantedDrivers(*path, *hfplus)})
	if *asJSON {
		if err := rep.WriteJSON(stdout); err != nil {
			return err
		}
	} else {
		rep.WriteText(stdout)
	}
	if rep.Failed() {
		return errDiagnosis
	}
	return nil
}

// wantedDrivers are the drivers the receivers of the configuration use (an RTL-SDR when there is none).
func wantedDrivers(path string, hfplus bool) []string {
	want := map[string]bool{}
	if m, err := config.Open(path); err == nil {
		for _, d := range m.Current().Devices {
			if d.Enabled {
				want[d.Driver] = true
			}
		}
	}
	if len(want) == 0 {
		want["rtlsdr"] = true
	}
	if hfplus {
		want["airspyhf"] = true
	}
	var out []string
	for _, n := range []string{"rtlsdr", "airspy", "airspyhf", "soapy"} {
		if want[n] {
			out = append(out, n)
		}
	}
	return out
}
