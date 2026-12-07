package api

import (
	"net/http"
	"strings"
	"testing"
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
