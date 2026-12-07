package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
)

// settingsDev records the settings it receives; Start fails, so one run of the supervisor is one record.
type settingsDev struct {
	driver.Device
	calls   []string
	started chan []string
}

func (d *settingsDev) SetGain(g driver.GainSpec) error {
	d.calls = append(d.calls, fmt.Sprintf("gain %d %g", g.Mode, g.DB))
	return nil
}
func (d *settingsDev) SetPPM(v int) error {
	d.calls = append(d.calls, fmt.Sprintf("ppm %d", v))
	return errors.New("refused") // a refused setting is reported, the device still starts
}
func (d *settingsDev) SetBiasTee(on bool) error {
	d.calls = append(d.calls, fmt.Sprintf("bias %v", on))
	return nil
}
func (d *settingsDev) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (d *settingsDev) SetSampleRate(int) error           { return nil }
func (d *settingsDev) SetCenter(int64) error             { return nil }
func (d *settingsDev) Close() error                      { return nil }
func (d *settingsDev) Start(context.Context, driver.Sink) error {
	select {
	case d.started <- d.calls:
	default:
	}
	return errors.New("stop here")
}

func TestDeviceSettingsReachTheReceiver(t *testing.T) {
	for _, c := range []struct {
		name string
		dev  config.Device
		want []string
	}{
		{"defaults", config.Device{Driver: "rtlsdr", Gain: "auto"}, []string{fmt.Sprintf("gain %d 0", driver.GainAuto)}},
		{"all set", config.Device{Driver: "rtlsdr", Gain: "38.6", PPM: -3, BiasTee: true},
			[]string{fmt.Sprintf("gain %d 38.6", driver.GainDB), "ppm -3", "bias true"}},
		{"a server keeps its bias-tee unless told", config.Device{Driver: "rtltcp", URL: "x:1", Gain: "auto"},
			[]string{fmt.Sprintf("gain %d 0", driver.GainAuto), "bias false"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			started := make(chan []string, 1)
			r, err := New(Options{Logf: t.Logf, Opener: OpenerFunc(func(context.Context, config.Device) (driver.Device, error) {
				return &settingsDev{started: started}, nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			ctx, cancel := context.WithCancel(context.Background())
			d := c.dev
			d.ID = "d"
			done := make(chan struct{})
			go func() {
				defer close(done)
				r.runDevice(ctx, d, []config.Channel{{ID: "c", FreqHz: 131_550_000}})
			}()
			defer func() { cancel(); <-done }()
			select {
			case got := <-started:
				if !slices.Equal(got, c.want) {
					t.Fatalf("got %q, want %q", got, c.want)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the device never started")
			}
		})
	}
}
