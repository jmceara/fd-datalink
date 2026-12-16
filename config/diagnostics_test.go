package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidate_FailedIQ(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(cfg); strings.Contains(string(b), "diagnostics") {
		t.Errorf("an unused section is written: %s", b)
	}
	if f := cfg.Diagnostics.FailedIQ; f.MaxBytes() != DefaultFailedIQMaxMB<<20 || f.AgeDays() != DefaultFailedIQMaxAgeDays {
		t.Errorf("defaults %d %d", f.MaxBytes(), f.AgeDays())
	}
	cfg.Diagnostics.FailedIQ = FailedIQ{Enabled: true, MaxMB: 64, MaxAgeDays: 3, Modes: []string{"acars", "hfdl"}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	c := cfg.Clone()
	c.Diagnostics.FailedIQ.Modes[0] = "vdl2"
	if cfg.Diagnostics.FailedIQ.Modes[0] != "acars" {
		t.Error("Clone shares the modes")
	}
	for _, f := range []FailedIQ{{MaxMB: -1}, {MaxMB: maxFailedIQMB + 1}, {MaxAgeDays: 400}, {Modes: []string{"satcom"}}, {Modes: []string{"acars", "acars"}}} {
		cfg.Diagnostics.FailedIQ = f
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "diagnostics.failed_iq.") {
			t.Errorf("%+v: %v", f, err)
		}
	}
}
