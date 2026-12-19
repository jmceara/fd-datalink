package app

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
)

func TestAircraftDataPrefersTheHostAndFollowsTheFile(t *testing.T) {
	host := newAircraftData(func(icao string) (aircraft.Info, bool) { return aircraft.Info{Operator: "HOST"}, icao == "ABCDEF" }, nil)
	host.follow("/does/not/matter.sqb") // a host's data wins: the file is never opened
	if i, ok := host.lookup("ABCDEF"); !ok || i.Operator != "HOST" {
		t.Fatalf("%+v %v", i, ok)
	}
	var logs []string
	a := newAircraftData(nil, func(f string, v ...any) { logs = append(logs, f) })
	missing := filepath.Join(testtmp.Dir(t), "BaseStation.sqb")
	a.follow(missing)
	a.follow(missing)
	if len(logs) != 1 || !strings.Contains(logs[0], "aircraft data") {
		t.Fatalf("one log line per failing file: %q", logs)
	}
	if _, ok := a.lookup("ABCDEF"); ok {
		t.Fatal("found without a file")
	}
	a.follow("")
	a.close()
}

func TestAircraftPathIsBesideTheConfiguration(t *testing.T) {
	c := &config.Config{AircraftDB: "BaseStation.sqb"}
	if got := aircraftPath(c, filepath.Join("etc", "datalink.json")); got != filepath.Join("etc", "BaseStation.sqb") {
		t.Fatal(got)
	}
	if got := aircraftPath(c, ""); got != "BaseStation.sqb" {
		t.Fatal(got)
	}
	if got := aircraftPath(&config.Config{}, "x.json"); got != "" {
		t.Fatal(got)
	}
}
