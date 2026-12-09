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
func (d *settingsDev) SetAntenna(n string) error {
	d.calls = append(d.calls, "antenna "+n)
	return nil
}
func (d *settingsDev) WriteSetting(k, v string) error {
	d.calls = append(d.calls, "setting "+k+"="+v)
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
		{"soapy: stages, settings in key order, antenna", config.Device{Driver: "soapy", Gain: "auto", Soapy: &config.Soapy{
			Antenna: "Hi-Z", Gains: map[string]float64{"LNA": 20}, Settings: map[string]string{"z": "1", "a": "2"}}},
			[]string{fmt.Sprintf("gain %d 0", driver.GainStages), "setting a=2", "setting z=1", "antenna Hi-Z"}},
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
				r.runDevice(ctx, d, []config.Channel{{ID: "c", FreqHz: 131_550_000}}, hopping{})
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

type directDevice struct {
	driver.Device
	has  bool
	sent []int
}

func (d *directDevice) Capabilities() driver.Capabilities {
	return driver.Capabilities{DirectSample: d.has}
}
func (d *directDevice) SetDirectSampling(m int) error { d.sent = append(d.sent, m); return nil }
func (d *directDevice) DirectSamplingFor(hz int64) int {
	if hz < driver.DirectSamplingBelowHz {
		return driver.DirectQ
	}
	return driver.DirectOff
}

func TestDirectSampling_AutomaticAndForced(t *testing.T) {
	r := &Receiver{o: Options{Logf: func(string, ...any) {}}}
	for _, c := range []struct {
		name, drv, mode string
		has             bool
		center          int64
		want            []int
	}{
		{"automatic HF", "rtlsdr", "", true, 8_942_000, []int{driver.DirectQ}},
		{"automatic VHF", "rtlsdr", "", true, 131_550_000, nil},
		{"automatic VHF on a server that may have kept HF", "rtltcp", "", true, 131_550_000, []int{driver.DirectOff}},
		{"off", "rtlsdr", "off", true, 8_942_000, nil},
		{"forced I", "rtlsdr", "i", true, 8_942_000, []int{driver.DirectI}},
		{"forced Q", "rtltcp", "q", true, 131_550_000, []int{driver.DirectQ}},
		{"unknown center", "rtlsdr", "", true, 0, nil},
		{"a receiver without the input", "airspy", "", false, 8_942_000, nil},
	} {
		d := &directDevice{has: c.has}
		r.applyDirectSampling(d, config.Device{ID: "a", Driver: c.drv, DirectSampling: c.mode}, c.center)
		if !slices.Equal(d.sent, c.want) {
			t.Errorf("%s: sent %v, want %v", c.name, d.sent, c.want)
		}
	}
}

func TestHFPlusGain(t *testing.T) {
	def := hfPlusGain(nil)
	if def.Mode != driver.GainStages || def.Stages["AGC"] != 1 || def.Stages["LNA"] != 0 || def.Stages["AGC_THRESHOLD"] != 0 {
		t.Fatalf("default %+v", def)
	}
	if _, ok := def.Stages["ATT"]; ok {
		t.Fatal("an attenuation would switch the AGC off")
	}
	man := hfPlusGain(&config.HFPlus{AGCOff: true, AttenuationDB: 18, LNA: true, AGCThresholdHigh: true})
	if man.Stages["AGC"] != 0 || man.Stages["ATT"] != 18 || man.Stages["LNA"] != 6 || man.Stages["AGC_THRESHOLD"] != 1 {
		t.Fatalf("manual %+v", man)
	}
}
