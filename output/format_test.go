package output

import (
	"bufio"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
)

func hfdlReport() message.Message {
	return message.Message{Time: t0.Add(1500 * time.Millisecond), Mode: message.ModeHFDL, Direction: message.DirDownlink, App: "HFDL",
		ICAO: "E48C21", Flight: "ABC123", FreqHz: 8_942_000, LevelDB: -20.04, Text: "Performance data", HasPos: true,
		Lat: -17.75, Lon: -48.5, AltFt: 35000, HasAlt: true}
}

func lookup(icao string) (aircraft.Info, bool) {
	if icao == "E48C21" {
		return aircraft.Info{Registration: "PR-XYZ", TypeCode: "A320", Operator: "ABC", Owner: "Example Leasing"}, true
	}
	return aircraft.Info{}, false
}

func TestJSONFormatCarriesEveryMessage(t *testing.T) {
	r := newRenderer(config.Output{Type: "udp", Format: FormatJSON}, lookup)
	var w struct {
		Kind, Mode, App, ICAO, Direction, Time string
		Freq                                   float64
		Position                               struct {
			Lat, Lon float64
			AltFt    int `json:"alt_ft"`
		}
		Aircraft aircraft.Info
	}
	b := r.message(hfdlReport(), "XX-HFDL")
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	if w.Kind != "message" || w.Mode != "hfdl" || w.App != "HFDL" || w.Freq != 8.942 || w.Position.Lat != -17.75 ||
		w.Position.AltFt != 35000 || w.Aircraft.TypeCode != "A320" || w.Direction != "downlink" || w.Time != "2026-12-06T12:00:01.5Z" {
		t.Fatalf("%s", b)
	}
	if !strings.Contains(string(b), `"station_id":"XX-HFDL"`) {
		t.Fatalf("%s", b)
	}
	// the acarsdec format leaves it out, as it always did
	if newRenderer(config.Output{Type: "udp"}, nil).message(hfdlReport(), "") != nil {
		t.Fatal("an HFDL report went out as acarsdec JSON")
	}
	if b := newRenderer(config.Output{Type: "airframes", Format: FormatJSON}, nil).message(msg(), ""); string(b) != string(AcarsdecJSON(msg(), "")) {
		t.Fatalf("airframes.io must stay acarsdec: %s", b)
	}
}

func TestTextFormatIsForReading(t *testing.T) {
	m := msg()
	m.ICAO = "E48C21"
	m.Text = "REQ <?xml version=\"1.0\"?><r><a>1</a></r>"
	r := newRenderer(config.Output{Type: "file", Format: FormatText, UTC: true, Milliseconds: true}, lookup)
	got := string(r.message(m, ""))
	want := "[2026-12-06 12:00:00.250 UTC] [131.550 MHz] [-23.4 dB] ACARS downlink\n" +
		"Reg: PR-MHZ  Flight: G31234  ICAO: E48C21  Type: A320  Operator: ABC  Owner: Example Leasing\n" +
		"Label: H1  Sublabel: M1  MsgNo: M01A  Block: 3\n" +
		"REQ\n<?xml version=\"1.0\"?>\n<r>\n  <a>1</a>\n</r>\n"
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	r = newRenderer(config.Output{Type: "file", Format: FormatText, UTC: true}, nil)
	got = string(r.message(hfdlReport(), "XX-HFDL"))
	if !strings.HasPrefix(got, "[2026-12-06 12:00:01 UTC] [8942.0 kHz] [-20.0 dB] [XX-HFDL] HFDL downlink HFDL\n") ||
		!strings.Contains(got, "Position: -17.750000,-48.500000,35000\n") {
		t.Fatalf("%q", got)
	}
}

func TestBaseStationLines(t *testing.T) {
	r := newRenderer(config.Output{Type: "tcp", Format: FormatBaseStation, UTC: true, FreqAsSquawk: true}, nil)
	got := string(r.message(hfdlReport(), ""))
	want := "MSG,3,1,1,E48C21,1,2026/12/06,12:00:01.500,2026/12/06,12:00:01.500,ABC123,35000,,,-17.75000,-48.50000,,8942,,,,\r"
	if got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	if n := strings.Count(got, ","); n != 21 {
		t.Fatalf("%d fields", n+1)
	}
	noAddr := hfdlReport()
	noAddr.ICAO = ""
	noPos := hfdlReport()
	noPos.HasPos = false
	for _, m := range []message.Message{noAddr, noPos, msg()} {
		if b := r.message(m, ""); b != nil {
			t.Errorf("sent %q", b)
		}
	}
	r.o.FreqAsSquawk = false
	if got := string(r.message(hfdlReport(), "")); !strings.Contains(got, ",-48.50000,,,,,,\r") {
		t.Fatalf("%q", got)
	}
}

func frame(ok bool) engine.Frame {
	return engine.Frame{Time: t0, Mode: message.ModeHFDL, FreqHz: 8_942_000, LevelDB: -21, SNRdB: 14.2, OffsetHz: -3.1,
		Rate: "600 bit/s", Uplink: true, Summary: "squitter GS 13", Text: "Squitter\n GS 13", Raw: []byte{0xAB, 0x01}, OK: ok}
}

func TestFramesOnlyWhenAsked(t *testing.T) {
	cases := []struct {
		o         config.Output
		good, bad bool
	}{
		{config.Output{Format: FormatJSON}, false, false},
		{config.Output{Format: FormatJSON, IncludeFrames: true}, true, false},
		{config.Output{Format: FormatText, IncludeFrames: true, IncludeCorrupted: true}, true, true},
		{config.Output{Format: FormatBaseStation, IncludeFrames: true}, false, false},
		{config.Output{IncludeFrames: true}, false, false}, // acarsdec has no frames
	}
	for _, c := range cases {
		r := newRenderer(c.o, nil)
		if got := r.frame(frame(true), "") != nil; got != c.good {
			t.Errorf("%+v good frame: %v", c.o, got)
		}
		if got := r.frame(frame(false), "") != nil; got != c.bad {
			t.Errorf("%+v corrupted frame: %v", c.o, got)
		}
	}
	var w struct {
		Kind, Raw, Direction, Rate string
		OK                         bool
		SNR                        float64
	}
	b := newRenderer(config.Output{Format: FormatJSON, IncludeFrames: true}, nil).frame(frame(true), "")
	if err := json.Unmarshal(b, &w); err != nil || w.Kind != "frame" || w.Raw != "ab01" || w.Direction != "uplink" || !w.OK || w.SNR != 14.2 {
		t.Fatalf("%v %s", err, b)
	}
	text := string(newRenderer(config.Output{Format: FormatText, IncludeFrames: true, IncludeCorrupted: true, UTC: true}, nil).frame(frame(false), ""))
	if text != "[2026-12-06 12:00:00 UTC] [8942.0 kHz] [-21.0 dB] HFDL frame uplink, 600 bit/s, SNR 14.2 dB, offset -3.1 Hz, CHECK FAILED\nSquitter\n GS 13\nAB01\n" {
		t.Fatalf("%q", text)
	}
}

func TestRouterSendsFramesAndTracksWhoWantsThem(t *testing.T) {
	dir := testtmp.Dir(t)
	r := NewRouter(Options{Backoff: fast, Aircraft: lookup})
	defer r.Close()
	r.Apply([]config.Output{{ID: "f", Type: "file", Enabled: true, Dir: dir, Format: FormatJSON, IncludeFrames: true}})
	if !r.frames.Load() {
		t.Fatal("frames not asked for")
	}
	r.SendFrame(frame(true))
	r.SendFrame(frame(false)) // corrupted: not taken
	r.Send(hfdlReport())
	waitFor(t, "two lines", func() bool { return r.Status()[0].Sent == 2 })
	b, _ := os.ReadFile(filepath.Join(dir, "datalink-2026-12-06.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"kind":"frame"`) || !strings.Contains(lines[1], `"owner":"Example Leasing"`) {
		t.Fatalf("%q", b)
	}
	r.Apply([]config.Output{{ID: "f", Type: "file", Enabled: true, Dir: dir, Format: FormatJSON}})
	if r.frames.Load() {
		t.Fatal("frames still asked for")
	}
}

func TestTCPOutputReconnects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	r := NewRouter(Options{Backoff: fast})
	defer r.Close()
	r.Apply([]config.Output{{ID: "sbs", Type: "tcp", Enabled: true, Address: ln.Addr().String(), Format: FormatBaseStation, UTC: true}})
	r.Send(hfdlReport())
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "MSG,3,1,1,E48C21,") || !strings.HasSuffix(line, "\r\n") {
		t.Fatalf("%v %q", err, line)
	}
	c.Close()
	// the reader went away: the next messages reconnect
	done := make(chan struct{})
	defer close(done)
	go func() {
		tk := time.NewTicker(10 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-done:
				return
			case <-tk.C:
				r.Send(hfdlReport())
			}
		}
	}()
	_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
	c2, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c2.Close()
}

func TestHourlyFilesKeepTheirFormat(t *testing.T) {
	dir := testtmp.Dir(t)
	for _, n := range []string{"datalink-2026-11-01-05.txt", "datalink-2026-11-01-05.jsonl", "datalink-2026-12-05-23.txt"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x\n"), 0o600)
	}
	s, err := newFile(dir, 7, true, ".txt")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for _, at := range []time.Time{t0, t0.Add(30 * time.Minute), t0.Add(time.Hour)} {
		if err := s.send([]byte("line"), at); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"datalink-2026-12-06-12.txt": true, "datalink-2026-12-06-13.txt": true,
		"datalink-2026-11-01-05.txt": false, "datalink-2026-11-01-05.jsonl": true, "datalink-2026-12-05-23.txt": true} {
		_, err := os.Stat(filepath.Join(dir, name))
		if (err == nil) != want {
			t.Errorf("%s exists=%v want %v", name, err == nil, want)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "datalink-2026-12-06-12.txt"))
	if string(b) != "line\nline\n" {
		t.Fatalf("%q", b)
	}
}
