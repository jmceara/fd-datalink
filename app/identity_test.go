package app

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/eeprom"
)

func receiverWith(t *testing.T, serial string, enabled bool) *Receiver {
	t.Helper()
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(c *config.Config) error {
		c.Devices = []config.Device{{ID: "d1", Driver: "rtlsdr", Serial: serial, Enabled: enabled, Gain: "auto"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Config: m, Logf: t.Logf, Opener: OpenerFunc(func(context.Context, config.Device) (driver.Device, error) {
		return nil, driver.ErrNotFound
	})})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func TestIdentity_ReleaseSwitchesTheConfiguredDeviceOff(t *testing.T) {
	r := receiverWith(t, "00000001", true)
	if err := r.releaseUnit(context.Background(), eeprom.Unit{Serial: "00000001"}); err != nil {
		t.Fatal(err)
	}
	if r.cfg.Current().Devices[0].Enabled {
		t.Error("the device must be switched off")
	}
	if err := r.releaseUnit(context.Background(), eeprom.Unit{Serial: "99999999"}); err == nil {
		t.Error("a dongle no device names cannot be released")
	}
}

func TestIdentity_RenameIsFollowedByTheConfiguration(t *testing.T) {
	r := receiverWith(t, "00000001", false)
	if got := r.followRename("00000001", "ACARS001"); len(got) != 1 || r.cfg.Current().Devices[0].Serial != "ACARS001" {
		t.Fatalf("%v %+v", got, r.cfg.Current().Devices)
	}
	if r.cfg.Current().Devices[0].Enabled {
		t.Error("following a rename must not switch a device on")
	}
	if got := r.followRename("00000001", "X"); got != nil {
		t.Errorf("nothing named the old serial any more: %v", got)
	}
}

// The receiver mounts the identity routes: the status answers (the service exists even without rtl_eeprom).
func TestIdentity_RoutesAreMounted(t *testing.T) {
	r := receiverWith(t, "00000001", false)
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	if body := get(t, srv.URL+"/api/devices/identity/status"); !strings.Contains(body, `"available"`) {
		t.Fatalf("%s", body)
	}
}

// A serve block without serve.device publishes nothing (the first configured device used to be published).
func TestServeWithoutADeviceStartsNothing_Regression20261222(t *testing.T) {
	r := receiverWith(t, "00000001", true)
	c := r.cfg.Current()
	c.Serve = config.Serve{RTLTCP: "127.0.0.1:0", Allow: []string{"127.0.0.1"}}
	var logged []string
	r.o.Logf = func(f string, a ...any) { logged = append(logged, f) }
	r.startServe(context.Background(), c)
	if len(logged) != 1 || !strings.Contains(logged[0], "without a device") {
		t.Fatalf("logged %v", logged)
	}
}
