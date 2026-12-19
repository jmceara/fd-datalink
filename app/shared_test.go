package app

import (
	"context"
	"errors"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/iqfile"
	"github.com/jmceara/fd-sdr/share"
)

// hostLease plays the other receiver of the host application: it owns a "dongle" (a recording) and hands copies of
// its blocks to the lease, like the airband receiver's provider does.
type hostLease struct {
	hub  *share.Hub
	sub  *share.Sub
	dev  *iqfile.Device
	mode share.Mode
	frac float64
}

func (l *hostLease) Offer() share.Offer {
	return share.Offer{Mode: l.mode, Device: "voice-dongle", Center: 131_450_000, Rate: 48000, Reason: "the voice receiver scans"}
}
func (l *hostLease) Blocks() <-chan *driver.Block { return l.sub.Blocks() }
func (l *hostLease) Dropped() uint64              { return l.sub.Dropped() }
func (l *hostLease) Fraction() float64            { return l.frac }
func (l *hostLease) Close()                       { l.sub.Close(); _ = l.dev.Close() }

type publisher struct{ hub *share.Hub }

func (p publisher) Push(b *driver.Block) { p.hub.Publish("voice-dongle", b); b.Release() }

func recordingProvider(t *testing.T, rec string, got *share.Request) share.Provider {
	return recordingProviderMode(t, rec, got, share.Simultaneous, 1)
}

func recordingProviderMode(t *testing.T, rec string, got *share.Request, mode share.Mode, frac float64) share.Provider {
	return share.ProviderFunc(func(req share.Request) (share.Lease, error) {
		*got = req
		hub := share.NewHub()
		sub := hub.Subscribe("voice-dongle", 4096)
		dev, err := iqfile.Open(recordingOptions(rec))
		if err != nil {
			return nil, err
		}
		if err := dev.Start(context.Background(), publisher{hub}); err != nil {
			return nil, err
		}
		return &hostLease{hub: hub, sub: sub, dev: dev, mode: mode, frac: frac}, nil
	})
}

func sharedConfig(t *testing.T, dir string) *config.Manager {
	c := config.Default()
	c.Web.Auth.Enabled = false
	zero := 0
	c.Storage.FlushIntervalSec = &zero
	c.Devices = []config.Device{{ID: "shared0", Driver: SharedDriver, Enabled: true, Gain: "auto"}}
	c.Channels = []config.Channel{{ID: "c1", FreqHz: 131_460_000, Enabled: true}}
	m, err := config.Open(filepath.Join(dir, "datalink.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(x *config.Config) error { *x = *c; return nil }); err != nil {
		t.Fatal(err)
	}
	return m
}

func getBody(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// A device of driver "shared" decodes what the host's other receiver's dongle carries, with no dongle of its own,
// and the status says it is a share.
func TestSharedDeviceDecodesFromTheHostsDongle(t *testing.T) {
	dir := testtmp.Dir(t)
	rec := writeRecording(t, dir)
	var asked share.Request
	r, err := New(Options{Config: sharedConfig(t, dir), Shared: recordingProvider(t, rec, &asked), Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	var msgs string
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if msgs = getBody(t, srv.URL+"/api/messages"); strings.Contains(msgs, `"registration":"PR-MHZ"`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(msgs, `"registration":"PR-MHZ"`) {
		t.Fatalf("nothing decoded from the shared dongle: %s", msgs)
	}
	if asked.Name != "datalink" || len(asked.FreqsHz) != 1 || asked.FreqsHz[0] != 131_460_000 || asked.AllowTimeShare {
		t.Fatalf("request %+v", asked)
	}
	st := getBody(t, srv.URL+"/api/status")
	if !strings.Contains(st, `"shared":"simultaneous"`) || !strings.Contains(st, `"shared_with":"voice-dongle"`) || !strings.Contains(st, `"shared_available":true`) {
		t.Fatalf("status does not say the dongle is shared: %s", st)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

// Without a host (the standalone program) the driver cannot work, the status says sharing is not available, and
// a refused request is retried and reported, never fatal.
func TestSharedDeviceNeedsAHostAndReportsARefusal(t *testing.T) {
	dir := testtmp.Dir(t)
	r, err := New(Options{Config: sharedConfig(t, dir), Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(getBody(t, httptest.NewServer(r.Handler()).URL+"/api/status"), `"shared_available":false`) {
		t.Fatal("a standalone receiver must not offer sharing")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ds := r.deviceStates(); len(ds) == 1 && ds[0].State == "retrying" && strings.Contains(ds[0].Error, "not available") {
			_ = r.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("states %+v", r.deviceStates())
}

func TestSharedRefusalIsRetried(t *testing.T) {
	dir := testtmp.Dir(t)
	refuse := share.ProviderFunc(func(share.Request) (share.Lease, error) {
		return nil, errors.Join(share.ErrRefused, errors.New("the voice receiver scans"))
	})
	r, err := New(Options{Config: sharedConfig(t, dir), Shared: refuse, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ds := r.deviceStates(); len(ds) == 1 && ds[0].State == "retrying" && strings.Contains(ds[0].Error, "scans") {
			_ = r.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("states %+v", r.deviceStates())
}

// A time-shared device reports the measured fraction, the reason and the stretch it was time-shared, and only
// runs when the configuration allows it.
func TestTimeSharedDeviceReportsFractionAndPeriod(t *testing.T) {
	dir := testtmp.Dir(t)
	rec := writeRecording(t, dir)
	var asked share.Request
	m := sharedConfig(t, dir)
	if _, err := m.Update(func(c *config.Config) error { c.Devices[0].AllowTimeShare = true; return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Config: m, Shared: recordingProviderMode(t, rec, &asked, share.TimeShared, 0.31), Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	deadline := time.Now().Add(15 * time.Second)
	var st string
	for time.Now().Before(deadline) {
		if st = getBody(t, srv.URL+"/api/status"); strings.Contains(st, `"shared":"time-shared"`) && strings.Contains(st, `"shared_fraction":0.31`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(st, `"shared_fraction":0.31`) || !strings.Contains(st, `"shared_reason":"the voice receiver scans"`) || !strings.Contains(st, `"shared_periods":[{"start":`) {
		t.Fatalf("status of a time-shared device: %s", st)
	}
	if !asked.AllowTimeShare {
		t.Fatalf("the configuration allows it, the request must say so: %+v", asked)
	}
	_ = r.Close()
}
