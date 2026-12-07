package app

import (
	"context"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
)

// With channels chosen and no dongle switched on, nothing is opened: another program may be using it.
func TestReceiverNeverTakesADongleByItself(t *testing.T) {
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(c *config.Config) error {
		c.Devices = []config.Device{{ID: "off", Driver: "rtlsdr", Serial: "00000002", Gain: "auto"}}
		c.Channels = []config.Channel{{ID: "c1", FreqHz: 131_550_000, Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Config: m, Logf: t.Logf, Opener: OpenerFunc(func(_ context.Context, d config.Device) (driver.Device, error) {
		t.Errorf("asked to open %q", d.ID)
		return nil, driver.ErrNotFound
	})})
	if err != nil {
		t.Fatal(err)
	}
	r.Start(context.Background())
	time.Sleep(300 * time.Millisecond) // nothing is expected to happen: there is no event to wait for
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}
