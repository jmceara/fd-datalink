package app

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"path/filepath"
	"testing"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/message"
)

func TestFailCap_FollowsTheConfiguration(t *testing.T) {
	if newFailCap("", Options{}) != nil {
		t.Fatal("a configuration in memory has no capture folder")
	}
	cfgPath := filepath.Join(testtmp.Dir(t), "datalink.json")
	fc := newFailCap(cfgPath, Options{})
	if fc.Dir() != filepath.Join(filepath.Dir(cfgPath), config.DefaultFailedIQDir) {
		t.Fatal(fc.Dir())
	}
	configureFailCap(fc, config.FailedIQ{})
	if fc.Wants(message.ModeACARS) {
		t.Fatal("on by default")
	}
	configureFailCap(fc, config.FailedIQ{Enabled: true, Modes: []string{"vdl2"}})
	if !fc.Wants(message.ModeVDL2) || fc.Wants(message.ModeACARS) || fc.Wants(message.ModeHFDL) {
		t.Fatal("modes")
	}
	configureFailCap(fc, config.FailedIQ{Enabled: true})
	if !fc.Wants(message.ModeACARS) || !fc.Wants(message.ModeHFDL) {
		t.Fatal("no modes = all")
	}
}
