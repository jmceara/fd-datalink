package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctor_PrintsTheReportAndNothingElse(t *testing.T) {
	for _, args := range [][]string{{"doctor"}, {"-check"}, {"--check"}} {
		var out, errOut bytes.Buffer
		err := run(context.Background(), append(args, "-config", filepath.Join(testtmp.Dir(t), "datalink.json")), &out, &errOut, nil)
		if err != nil && !errors.Is(err, errDiagnosis) {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out.String(), "SDR diagnostic") || !strings.Contains(out.String(), "Nothing was installed or changed") {
			t.Fatalf("%v: %s", args, out.String())
		}
	}
}

func TestDoctor_JSONAndUsageErrors(t *testing.T) {
	var out bytes.Buffer
	cfg := filepath.Join(testtmp.Dir(t), "datalink.json")
	_ = run(context.Background(), []string{"doctor", "-json", "-config", cfg}, &out, &out, nil)
	if !strings.Contains(out.String(), `"items"`) {
		t.Fatal(out.String())
	}
	if err := run(context.Background(), []string{"doctor", "extra"}, &out, &out, nil); err == nil {
		t.Fatal("an unexpected argument must be refused")
	}
}

func TestDoctor_DoesNotCreateTheConfigurationFile(t *testing.T) {
	cfg := filepath.Join(testtmp.Dir(t), "datalink.json")
	var out bytes.Buffer
	_ = run(context.Background(), []string{"doctor", "-config", cfg}, &out, &out, nil)
	if _, err := os.Stat(cfg); err == nil {
		t.Fatal("doctor must not write the configuration")
	}
}

func TestWantedDriversDefaultsToTheRTLSDR(t *testing.T) {
	got := wantedDrivers(filepath.Join(testtmp.Dir(t), "none.json"), true)
	if strings.Join(got, ",") != "rtlsdr,airspyhf" {
		t.Fatalf("%v", got)
	}
}

// TestHelpListsEveryCommandAndOption: the help is the user's only manual; a command or option missing from it is a bug.
func TestHelpListsEveryCommandAndOption(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}} {
		var out, errOut bytes.Buffer
		if err := run(context.Background(), args, &out, &errOut, nil); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("%v: %v", args, err)
		}
		for _, want := range []string{"datalink setup", "datalink doctor", "-check", "-config", "-listen", "-demo", "-no-setup-check", "-version", "first start"} {
			if !strings.Contains(strings.ToLower(errOut.String()), strings.ToLower(want)) {
				t.Errorf("%v: help lacks %q:\n%s", args, want, errOut.String())
			}
		}
	}
	for _, sub := range [][]string{{"doctor", "-h"}, {"setup", "-h"}} {
		var out, errOut bytes.Buffer
		if err := run(context.Background(), sub, &out, &errOut, nil); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("%v: %v", sub, err)
		}
		if !strings.Contains(errOut.String(), "Usage: datalink "+sub[0]) {
			t.Errorf("%v: %s", sub, errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	_ = run(context.Background(), []string{"doctor", "-h"}, &out, &errOut, nil)
	for _, want := range []string{"-config", "-lib", "-hfplus", "-json", "-v"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("doctor help lacks %q", want)
		}
	}
}
