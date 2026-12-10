package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctor_PrintsTheReportAndNothingElse(t *testing.T) {
	for _, args := range [][]string{{"doctor"}, {"-check"}, {"--check"}} {
		var out, errOut bytes.Buffer
		err := run(context.Background(), append(args, "-config", filepath.Join(t.TempDir(), "datalink.json")), &out, &errOut, nil)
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
	cfg := filepath.Join(t.TempDir(), "datalink.json")
	_ = run(context.Background(), []string{"doctor", "-json", "-config", cfg}, &out, &out, nil)
	if !strings.Contains(out.String(), `"items"`) {
		t.Fatal(out.String())
	}
	if err := run(context.Background(), []string{"doctor", "extra"}, &out, &out, nil); err == nil {
		t.Fatal("an unexpected argument must be refused")
	}
}

func TestDoctor_DoesNotCreateTheConfigurationFile(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "datalink.json")
	var out bytes.Buffer
	_ = run(context.Background(), []string{"doctor", "-config", cfg}, &out, &out, nil)
	if _, err := os.Stat(cfg); err == nil {
		t.Fatal("doctor must not write the configuration")
	}
}

func TestWantedDriversDefaultsToTheRTLSDR(t *testing.T) {
	got := wantedDrivers(filepath.Join(t.TempDir(), "none.json"), true)
	if strings.Join(got, ",") != "rtlsdr,airspyhf" {
		t.Fatalf("%v", got)
	}
}
