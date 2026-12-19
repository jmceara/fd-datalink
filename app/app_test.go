package app

import (
	"context"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-sdr/driver/iqfile"
	"github.com/jmceara/fd-sdr/dsp"
)

func TestPlanDevice(t *testing.T) {
	d := config.Device{ID: "d", Enabled: true}
	ch := func(id string, hz int64) config.Channel { return config.Channel{ID: id, FreqHz: hz, Enabled: true} }
	p, err := PlanDevice(d, []config.Channel{ch("a", 131_550_000), ch("b", 131_725_000), ch("c", 130_025_000)})
	if err != nil || p.Rate != 1_920_000 || p.Center != (130_025_000+131_725_000)/2 || len(p.Channels) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	one, _ := PlanDevice(d, []config.Channel{ch("a", 131_550_000)})
	if one.Rate != 240000 || one.Center != 131_535_000 {
		t.Fatalf("%+v", one)
	}
	wide, err := PlanDevice(d, []config.Channel{ch("a", 118_000_000), ch("b", 136_900_000)})
	if err != nil || len(wide.Skipped) != 1 || len(wide.Channels) != 1 {
		t.Fatalf("channels 19 MHz apart cannot fit: %+v %v", wide, err)
	}
	fixed := config.Device{ID: "d", SampleRate: 250000}
	if _, err := PlanDevice(fixed, []config.Channel{ch("a", 131_550_000)}); err == nil {
		t.Fatal("a rate that is not a multiple of 12 kHz must be refused")
	}
	if _, err := PlanDevice(d, nil); err == nil {
		t.Fatal("no channels")
	}
}

func writeRecording(t *testing.T, dir string) string {
	t.Helper()
	const rate = 48000
	nco, _ := dsp.NewNCO(rate, 10000)
	bb := siggen.Baseband(siggen.Block{Mode: '2', Addr: ".PR-MHZ", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234POSN-23.4S046.5W"},
		siggen.Params{Rate: rate, SNRdB: 200, Lead: 6000, Tail: 12000})
	out := make([]complex64, len(bb))
	nco.Process(out, bb)
	raw := make([]byte, 2*len(out))
	q := func(v float32) byte { return byte(min(max(127.5+v*127, 0), 255)) }
	for i, c := range out {
		raw[2*i], raw[2*i+1] = q(real(c)), q(imag(c))
	}
	path := filepath.Join(dir, "cap.cu8")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	side, _ := json.Marshal(iqfile.Sidecar{CenterHz: 131_450_000, Rate: rate, Format: "cu8", CapturedAt: time.Now()})
	_ = os.WriteFile(filepath.Join(dir, "cap.json"), side, 0o600)
	return path
}

// The whole receiver, standalone: a recording through the device manager's opener path, decoded, stored in the
// SQLite file next to the configuration, served by the API and read back after a restart.
func TestReceiverDecodesARecordingAndKeepsIt(t *testing.T) {
	dir := testtmp.Dir(t)
	rec := writeRecording(t, dir)
	cfgPath := filepath.Join(dir, "datalink.json")
	c := config.Default()
	c.Web.Auth.Enabled = false
	zero := 0
	c.Storage.FlushIntervalSec = &zero
	c.Devices = []config.Device{{ID: "file", Driver: "iqfile", URL: rec, Enabled: true, Gain: "auto"}}
	c.Channels = []config.Channel{{ID: "c1", FreqHz: 131_460_000, Enabled: true}}
	m, err := config.Open(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(x *config.Config) error { *x = *c; return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Config: m, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	var body string
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(srv.URL + "/api/messages")
		if err != nil {
			t.Fatal(err)
		}
		b := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, e := resp.Body.Read(buf)
			b.Write(buf[:n])
			if e != nil {
				break
			}
		}
		resp.Body.Close()
		body = b.String()
		if strings.Contains(body, `"registration":"PR-MHZ"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(body, `"registration":"PR-MHZ"`) || !strings.Contains(body, `"freq_mhz":131.46`) {
		t.Fatalf("the decoded message never appeared: %s", body)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	// a restart sees the message in the database file
	be, err := store.OpenSQLite(filepath.Join(dir, "datalink.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	if st, _ := be.Stats(); st.Messages < 1 {
		t.Fatalf("nothing was written to the database: %+v", st)
	}
	// the statistics counters live in the same database and were written on the way out
	sums, err := be.CountSums(store.ResHour, 0, 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	counted := false
	for _, s := range sums {
		counted = counted || s.Family == "totals" && s.Key == "messages" && s.N >= 1
	}
	if !counted {
		t.Fatalf("the counters were not written: %+v", sums)
	}
}

func TestDemoReceiverStoresNothing(t *testing.T) {
	r, err := New(Options{Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	r.Start(context.Background())
	defer r.Close()
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/messages")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("demo data route = %d", resp.StatusCode)
	}
	if r.Store() != nil || r.Engine() != nil {
		t.Fatal("demo must not open a store")
	}
}

func TestHostStoragePolicyReplacesTheSection(t *testing.T) {
	be, err := store.OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Storage: &StoragePolicy{Backend: be, MaxBuffered: 100}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	req, _ := http.NewRequest("PUT", srv.URL+"/api/config", strings.NewReader(`{"storage":{"backend":"sqlite"}}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("storage change under a host policy = %d", resp.StatusCode)
	}
	if _, err := New(Options{Storage: &StoragePolicy{}}); err == nil {
		t.Fatal("a policy without a backend must be refused")
	}
}

// Hosted, the receiver takes the host's map and station: the status names both as managed (the page hides their
// settings) and the outputs send the host's identifier. Standalone, neither is managed.
func TestHostedReceiverTakesTheHostsMapAndStation(t *testing.T) {
	be, err := store.OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	lat, lon := -23.4, -46.5
	r, err := New(Options{Storage: &StoragePolicy{Backend: be}, Station: &StationPolicy{ID: "HOST-ID", Lat: &lat, Lon: &lon}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if got := r.stationID(); got != "HOST-ID" {
		t.Errorf("outputs send %q", got)
	}
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	st := getBody(t, srv.URL+"/api/status")
	for _, want := range []string{`"map"`, `"storage"`, `"station"`, `"source":"host"`} {
		if !strings.Contains(st, want) {
			t.Errorf("status lacks %s: %s", want, st)
		}
	}
	alone, err := New(Options{Standalone: true, Demo: true})
	if err != nil {
		t.Fatal(err)
	}
	defer alone.Close()
	srv2 := httptest.NewServer(alone.Handler())
	defer srv2.Close()
	if st := getBody(t, srv2.URL+"/api/status"); !strings.Contains(st, `"managed":[]`) {
		t.Errorf("standalone manages nothing: %s", st)
	}
}

func TestExternalBackendOpensWithoutAServer(t *testing.T) {
	c := config.Default()
	c.Storage.Backend = "postgres"
	c.Storage.Database = config.Database{Host: "127.0.0.1", Port: 1, Name: "d", User: "u", TimeoutSec: 1, MaxConns: 1}
	be, err := openBackend(c.Storage, "")
	if err != nil {
		t.Fatalf("a database that is down at start must not stop the receiver: %v", err)
	}
	be.Close()
}

func TestRecordingAddressFlags(t *testing.T) {
	for _, c := range []struct {
		addr     string
		path     string
		rt, loop bool
	}{
		{"cap.cu8", "cap.cu8", false, false},
		{"cap.cu8?realtime", "cap.cu8", true, false},
		{"cap.cu8?realtime&loop", "cap.cu8", true, true},
		{"odd?name.cu8", "odd?name.cu8", false, false},
	} {
		o := recordingOptions(c.addr)
		if o.Path != c.path || o.Realtime != c.rt || o.Loop != c.loop {
			t.Errorf("%s: %+v", c.addr, o)
		}
	}
}

// TestStandalone_InterfaceIsGatedBeforeLogin: a standalone receiver with the login on gives a visitor without a
// session only the sign-in page (first use: the page that chooses the password), never the interface.
func TestStandalone_InterfaceIsGatedBeforeLogin(t *testing.T) {
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Standalone: true, Config: m})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	for _, path := range []string{"/", "/index.html"} {
		rec := httptest.NewRecorder()
		r.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, `data-mode="setup"`) || strings.Contains(body, "x-data") {
			t.Fatalf("GET %s = %d: %.120s", path, rec.Code, body)
		}
	}
	for _, path := range []string{"/js/app.js", "/locales/en.json", "/examples.json"} {
		rec := httptest.NewRecorder()
		r.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
			t.Errorf("GET %s = %d with %d bytes", path, rec.Code, rec.Body.Len())
		}
	}
}
