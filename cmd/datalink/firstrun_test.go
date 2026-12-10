package main

import (
	"bufio"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jmceara/fd-sdr/diag"
)

type probe struct {
	logs   []string
	out    bytes.Buffer
	setups int
}

func (p *probe) check(first, terminal bool, goos, input string, rep diag.Report) startCheck {
	return startCheck{First: first, Terminal: terminal, OS: goos, In: strings.NewReader(input), Out: &p.out,
		Logf:     func(f string, a ...any) { p.logs = append(p.logs, strings.TrimSpace(strings.ReplaceAll(f, "%v", "x"))) },
		Diagnose: func(context.Context) diag.Report { return rep },
		Setup:    func(context.Context) (bool, error) { p.setups++; return true, nil }}
}

var (
	healthy = diag.Report{OS: "linux", Arch: "amd64", Devices: []diag.Device{{Driver: "rtlsdr", ID: "rtl-1"}}}
	broken  = diag.Report{OS: "linux", Arch: "amd64", Items: []diag.Item{{Level: diag.Fail, Title: "RTL-SDR: library not found"}}}
	empty   = diag.Report{OS: "linux", Arch: "amd64"}
)

func TestFirstStartWithoutTerminalOnlyLogsOneLineAndNeverAsks(t *testing.T) {
	var p probe
	p.check(true, false, "linux", "y\n", broken).run(context.Background())
	if len(p.logs) != 1 || !strings.Contains(p.logs[0], "first start") || !strings.Contains(p.logs[0], "datalink doctor") || p.out.Len() != 0 || p.setups != 0 {
		t.Fatalf("%v %q %d", p.logs, p.out.String(), p.setups)
	}
}

func TestFirstStartOnATerminalSaysSoAndShowsTheReport(t *testing.T) {
	var p probe
	p.check(true, true, "linux", "n\n", healthy).run(context.Background())
	for _, want := range []string{"first time FD Datalink starts", "SDR diagnostic", "choose the administrator password"} {
		if !strings.Contains(p.out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, p.out.String())
		}
	}
	if p.setups != 0 || strings.Contains(p.out.String(), "Run the setup now") {
		t.Fatal("a healthy computer is not asked anything")
	}
}

func TestFirstStartOnLinuxOffersTheSetupAndEnterMeansYes(t *testing.T) {
	var p probe
	p.check(true, true, "linux", "\n", broken).run(context.Background())
	if p.setups != 1 || !strings.Contains(p.out.String(), "Run the setup now") {
		t.Fatalf("%d %s", p.setups, p.out.String())
	}
	var q probe
	q.check(true, true, "linux", "n\n", broken).run(context.Background())
	if q.setups != 0 || !strings.Contains(q.out.String(), "sudo datalink setup") {
		t.Fatalf("%d %s", q.setups, q.out.String())
	}
	var r probe
	r.check(true, true, "linux", "", broken).run(context.Background()) // input ended: no
	if r.setups != 0 {
		t.Fatal("the end of the input means no")
	}
}

func TestFirstStartOnWindowsExplainsAndStartsAnyway(t *testing.T) {
	var p probe
	p.check(true, true, "windows", "y\n", broken).run(context.Background())
	if p.setups != 0 || !strings.Contains(p.out.String(), "datalink doctor") || !strings.Contains(p.out.String(), "starts anyway") {
		t.Fatalf("%d %s", p.setups, p.out.String())
	}
}

func TestLaterStartsLogOnlyWhenSomethingIsWrong(t *testing.T) {
	var ok, bad, none probe
	ok.check(false, true, "linux", "", healthy).run(context.Background())
	bad.check(false, true, "linux", "", broken).run(context.Background())
	none.check(false, true, "linux", "", empty).run(context.Background())
	if len(ok.logs) != 0 || ok.out.Len() != 0 {
		t.Fatalf("healthy start must be silent: %v", ok.logs)
	}
	if len(bad.logs) != 1 || !strings.Contains(bad.logs[0], "WARNING") || bad.out.Len() != 0 {
		t.Fatalf("%v", bad.logs)
	}
	if len(none.logs) != 1 || !strings.Contains(none.logs[0], "no dongle found") {
		t.Fatalf("%v", none.logs)
	}
}

func TestConfirmAnswers(t *testing.T) {
	for in, want := range map[string]bool{"\n": true, "y\n": true, "Sim\n": true, "n\n": false, "no\n": false, "": false, "maybe\n": false} {
		got := confirm(context.Background(), bufio.NewReader(strings.NewReader(in)), &bytes.Buffer{}, "q")
		if got != want {
			t.Errorf("%q = %v, want %v", in, got, want)
		}
	}
}
