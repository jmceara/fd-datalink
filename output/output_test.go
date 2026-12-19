package output

import (
	"bufio"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/message"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func msg() message.Message {
	return message.Message{Time: t0.Add(250 * time.Millisecond), Mode: message.ModeACARS, ModeChar: '2', Direction: message.DirDownlink,
		Registration: "PR-MHZ", Flight: "G31234", Label: "H1", Sublabel: "M1", MsgNo: "M01A", BlockID: '3', Ack: 0,
		Text: "POSN-23.4S046.5W", FreqHz: 131_550_000, Channel: 2, LevelDB: -23.44, Corrected: 1, Blocks: 1, Copies: 1}
}

// goldenLine is the exact line a reader of the acarsdec JSON format must accept. The host application keeps
// the same bytes in its own parser test: change one, change both.
const goldenLine = `{"timestamp":1796558400.25,"station_id":"XX-ICAO-ACARS","channel":2,"freq":131.55,"level":-23.4,"error":1,"mode":"2","label":"H1","block_id":"3","ack":false,"tail":"PR-MHZ","flight":"G31234","msgno":"M01A","sublabel":"M1","text":"POSN-23.4S046.5W"}`

func TestAcarsdecJSONGolden(t *testing.T) {
	if got := string(AcarsdecJSON(msg(), "XX-ICAO-ACARS")); got != goldenLine {
		t.Fatalf("\n got %s\nwant %s", got, goldenLine)
	}
}

// readerJSON is how a strict reader of the acarsdec JSON format sees a line: the types it expects.
type readerJSON struct {
	Timestamp float64         `json:"timestamp"`
	Freq      float64         `json:"freq"`
	Channel   uint32          `json:"channel"`
	Level     float64         `json:"level"`
	Error     uint32          `json:"error"`
	Mode      string          `json:"mode"`
	Label     string          `json:"label"`
	BlockID   string          `json:"block_id"`
	Ack       json.RawMessage `json:"ack"`
	Tail      string          `json:"tail"`
	Flight    string          `json:"flight"`
	MsgNo     string          `json:"msgno"`
	Sublabel  string          `json:"sublabel"`
	Text      string          `json:"text"`
	Assstat   bool            `json:"assstat"`
}

func TestAcarsdecJSONRoundTrip(t *testing.T) {
	m := msg()
	m.Ack, m.MoreToCome = 'K', true
	var j readerJSON
	if err := json.Unmarshal(AcarsdecJSON(m, ""), &j); err != nil {
		t.Fatal(err)
	}
	if j.Tail != m.Registration || j.Flight != m.Flight || j.Label != "H1" || j.BlockID != "3" || j.Text != m.Text || j.Freq != 131.55 ||
		!j.Assstat || string(j.Ack) != `"K"` || j.Channel != 2 || j.Error != 1 || j.Timestamp != 1796558400.25 {
		t.Fatalf("%+v", j)
	}
}

func TestAcarsdecJSONNeverFailsOnOddValues(t *testing.T) {
	m := msg()
	m.LevelDB = nan()
	m.Text = "quote \" backslash \\ tab \t unicode é"
	m.Ack, m.ModeChar = 0, 0
	var j readerJSON
	if err := json.Unmarshal(AcarsdecJSON(m, ""), &j); err != nil || j.Text != m.Text || j.Mode != "2" {
		t.Fatalf("%v %+v", err, j)
	}
}

func nan() float64 { z := 0.0; return z / z }

func TestFilter(t *testing.T) {
	m := msg()
	cases := []struct {
		f    string
		want bool
	}{
		{"", true}, {"label=H1", true}, {"label=h2", false}, {"reg=PR-*", true}, {"reg=PT-*", false},
		{"category=position dir=downlink", true}, {"category=weather", false}, {"posn", true}, {"posn label=H1 flight=G3*", true},
		{"posn label=80", false}, {"mode=acars", true}, {"dir=uplink", false},
	}
	for _, c := range cases {
		f, err := ParseFilter(c.f)
		if err != nil {
			t.Fatalf("%q: %v", c.f, err)
		}
		if got := f.Match(m, "position"); got != c.want {
			t.Errorf("%q = %v, want %v", c.f, got, c.want)
		}
	}
	for _, bad := range []string{"nope=1", "label=", "color=red"} {
		if _, err := ParseFilter(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	var nilf *Filter
	if !nilf.Match(m, "") {
		t.Error("nil filter must match")
	}
}

func fast(int) time.Duration { return time.Millisecond }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestUDPAndAirframesSendTheStationID(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	r := NewRouter(Options{Station: func() string { return "XX-ICAO" }, Backoff: fast})
	defer r.Close()
	r.Apply([]config.Output{
		{ID: "hub", Type: "udp", Enabled: true, Address: pc.LocalAddr().String()},
		{ID: "off", Type: "udp", Enabled: false, Address: pc.LocalAddr().String()},
	})
	r.Send(msg())
	buf := make([]byte, 4096)
	_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buf[:n]), `"station_id":"XX-ICAO-ACARS"`) || !strings.HasSuffix(string(buf[:n]), "}\n") {
		t.Fatalf("%q", buf[:n])
	}
	st := r.Status()
	if len(st) != 2 || st[0].ID != "hub" || st[1].Enabled {
		t.Fatalf("%+v", st)
	}
}

func TestFilterAppliesPerOutputAndAHotReloadReplacesOutputs(t *testing.T) {
	dir := testtmp.Dir(t)
	r := NewRouter(Options{Backoff: fast})
	defer r.Close()
	r.Apply([]config.Output{{ID: "f", Type: "file", Enabled: true, Dir: dir, Filter: "label=80"}})
	r.Send(msg()) // label H1: filtered out
	m := msg()
	m.Label = "80"
	r.Send(m)
	waitFor(t, "the file line", func() bool { return r.Status()[0].Sent == 1 })
	b, _ := os.ReadFile(filepath.Join(dir, "datalink-2026-12-06.jsonl"))
	if strings.Count(string(b), "\n") != 1 || !strings.Contains(string(b), `"label":"80"`) {
		t.Fatalf("%q", b)
	}
	// reload: the output disappears, the file stays
	r.Apply(nil)
	if len(r.Status()) != 0 {
		t.Fatal("the removed output is still listed")
	}
}

// An ATN message is not ACARS: it never goes out in the acarsdec dialect.
func TestATNMessagesStayInTheReceiver(t *testing.T) {
	dir := testtmp.Dir(t)
	r := NewRouter(Options{Backoff: fast})
	defer r.Close()
	r.Apply([]config.Output{{ID: "f", Type: "file", Enabled: true, Dir: dir}})
	m := msg()
	m.App, m.Label = "CPDLC", ""
	r.Send(m)
	r.Send(msg())
	waitFor(t, "the file line", func() bool { return r.Status()[0].Sent == 1 })
	b, _ := os.ReadFile(filepath.Join(dir, "datalink-2026-12-06.jsonl"))
	if strings.Count(string(b), "\n") != 1 || !strings.Contains(string(b), `"label":"H1"`) {
		t.Fatalf("%q", b)
	}
}

func TestBadOutputIsReportedNotFatal(t *testing.T) {
	r := NewRouter(Options{})
	defer r.Close()
	r.Apply([]config.Output{
		{ID: "u", Type: "udp", Enabled: true, Address: "nonsense"},
		{ID: "f", Type: "udp", Enabled: true, Address: "127.0.0.1:9", Filter: "bogus=1"},
		{ID: "m", Type: "mqtt", Enabled: true, Address: "127.0.0.1:1883", Topic: "a/#"},
	})
	st := r.Status()
	if len(st) != 3 {
		t.Fatalf("%+v", st)
	}
	for _, s := range st {
		if s.LastError == "" {
			t.Errorf("%s has no error", s.ID)
		}
	}
	r.Send(msg()) // must not panic with no running output
}

func TestFileRotationAndRetention(t *testing.T) {
	dir := testtmp.Dir(t)
	for _, d := range []string{"2026-11-01", "2026-12-04"} {
		_ = os.WriteFile(filepath.Join(dir, "datalink-"+d+".jsonl"), []byte("x\n"), 0o600)
	}
	_ = os.WriteFile(filepath.Join(dir, "other.txt"), []byte("keep"), 0o600)
	s, err := newFile(dir, 7, false, ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for i, day := range []time.Time{t0, t0.Add(24 * time.Hour)} {
		if err := s.send([]byte(`{"n":`+string(rune('1'+i))+`}`), day); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"datalink-2026-11-01.jsonl": false, "datalink-2026-12-04.jsonl": true,
		"datalink-2026-12-06.jsonl": true, "datalink-2026-12-07.jsonl": true, "other.txt": true} {
		_, err := os.Stat(filepath.Join(dir, name))
		if (err == nil) != want {
			t.Errorf("%s exists=%v want %v", name, err == nil, want)
		}
	}
}

func TestSlowOutputDropsTheOldestAndNeverBlocks(t *testing.T) {
	// a listener that accepts but never reads: the program sink writes into a pipe nobody drains
	r := NewRouter(Options{Backoff: fast})
	defer r.Close()
	dir := testtmp.Dir(t)
	blocker := filepath.Join(dir, "blocked")
	if err := os.Mkdir(blocker, 0o700); err != nil { // a directory where the file should go: every write fails
		t.Fatal(err)
	}
	r.Apply([]config.Output{{ID: "f", Type: "file", Enabled: true, Dir: dir}})
	if err := os.Mkdir(filepath.Join(dir, "datalink-2026-12-06.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for i := 0; i < QueueSize*2; i++ {
			r.Send(msg())
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Send blocked on a failing output")
	}
	waitFor(t, "the drops", func() bool { return r.Status()[0].Dropped > 0 && r.Status()[0].Errors > 0 })
}

func TestMQTTConnectsAndPublishes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		hdr, _ := br.ReadByte()
		if hdr != 0x10 {
			return
		}
		n := readLen(br)
		conn := make([]byte, n)
		_, _ = io.ReadFull(br, conn)
		_, _ = c.Write([]byte{0x20, 2, 0, 0})
		hdr, _ = br.ReadByte()
		if hdr != 0x30 {
			return
		}
		n = readLen(br)
		pub := make([]byte, n)
		_, _ = io.ReadFull(br, pub)
		got <- append(append([]byte{}, conn...), pub...)
	}()
	r := NewRouter(Options{Backoff: fast})
	defer r.Close()
	r.Apply([]config.Output{{ID: "mq", Type: "mqtt", Enabled: true, Address: ln.Addr().String(), Topic: "datalink/acars", Username: "u", Password: "pw"}})
	r.Send(msg())
	select {
	case b := <-got:
		s := string(b)
		for _, want := range []string{"MQTT", "u", "pw", "datalink/acars", `"tail":"PR-MHZ"`} {
			if !strings.Contains(s, want) {
				t.Errorf("missing %q in %q", want, s)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the broker received nothing")
	}
}

func readLen(br *bufio.Reader) int {
	n, mul := 0, 1
	for {
		b, _ := br.ReadByte()
		n += int(b&0x7f) * mul
		if b&0x80 == 0 {
			return n
		}
		mul *= 128
	}
}

func TestMQTTRemainingLength(t *testing.T) {
	for n, want := range map[int][]byte{0: {0}, 127: {127}, 128: {0x80, 1}, 16383: {0xff, 0x7f}, 16384: {0x80, 0x80, 1}} {
		if got := mqttRemaining(n); string(got) != string(want) {
			t.Errorf("%d: %v want %v", n, got, want)
		}
	}
}

func TestProgramReceivesLinesOnStdin(t *testing.T) {
	if os.Getenv("FD_OUTPUT_HELPER") != "" {
		return
	}
	out := filepath.Join(testtmp.Dir(t), "out.txt")
	t.Setenv("FD_OUTPUT_HELPER", out)
	exe, _ := os.Executable()
	s, err := newProgram(exe + " -test.run=TestHelperProcess")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err := s.send([]byte(`{"a":1}`), t0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the helper output", func() bool { b, _ := os.ReadFile(out); return strings.Contains(string(b), `{"a":1}`) })
}

// TestHelperProcess is the external program of TestProgramReceivesLinesOnStdin: it copies stdin to a file.
func TestHelperProcess(t *testing.T) {
	out := os.Getenv("FD_OUTPUT_HELPER")
	if out == "" || os.Getenv("FD_OUTPUT_CHILD") != "" {
		return
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		_, _ = f.WriteString(sc.Text() + "\n")
	}
}

var _ = exec.Command
