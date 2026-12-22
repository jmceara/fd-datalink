package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/internal/testtmp"
	"github.com/jmceara/fd-sdr/eeprom"
)

func TestDetectedDevices(t *testing.T) {
	scans := 0
	h := New(Options{
		Detected: func() []DetectedDevice {
			return []DetectedDevice{{Key: "rtlsdr:1", Driver: "rtlsdr", ID: "rtlsdr-1", Serial: "00000001", State: "detected"}}
		},
		Rescan: func() { scans++ },
	})
	rec := call(t, h, "GET", "/api/devices", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"serial":"00000001"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := call(t, h, "POST", "/api/devices/rescan", "{}").Code; got != http.StatusAccepted || scans != 1 {
		t.Fatalf("rescan: %d, %d scans", got, scans)
	}
}

func TestDetectedDevicesWithoutAManager(t *testing.T) {
	h := New(Options{})
	if got := call(t, h, "GET", "/api/devices", "").Code; got != http.StatusNotFound {
		t.Fatalf("%d", got)
	}
}

// devices/identity is the SDR library's service behind the same paths; the routes answer only when one is supplied, and
// never in demo mode (no dongle there to rename).
func TestDeviceIdentityRoutes(t *testing.T) {
	h := New(Options{})
	if got := call(t, h, "GET", "/api/devices/identity/status", "").Code; got != http.StatusNotFound {
		t.Fatalf("without a service: %d", got)
	}
	svc := &eeprom.Service{Tool: eeprom.Tool{Run: func(context.Context, string, []string, string) (string, error) {
		return "", errors.New("must not run")
	}}, Dir: testtmp.Dir(t), Units: func() []eeprom.Unit { return nil }}
	h = New(Options{Identity: svc})
	rec := call(t, h, "GET", "/api/devices/identity/status", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = call(t, h, "POST", "/api/devices/identity/check", `{"index":0,"serial":"00000001"}`)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
		t.Fatalf("a dongle that is not listed: %d %s", rec.Code, rec.Body)
	}
	// the {id}/calibrate route is still its own
	if got := call(t, h, "POST", "/api/devices/identity/calibrate", "{}").Code; got == http.StatusOK {
		t.Fatalf("calibrate of an unknown device answered %d", got)
	}
}
