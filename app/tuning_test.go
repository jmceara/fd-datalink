package app

import (
	"context"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-sdr/driver"
)

type tunedDev struct {
	driver.Device
	gains chan float64
	ppm   chan int
}

func (d *tunedDev) Capabilities() driver.Capabilities {
	return driver.Capabilities{GainsDB: []float64{0, 10, 25, 40}, PPM: true}
}
func (d *tunedDev) SetGain(g driver.GainSpec) error { d.gains <- g.DB; return nil }
func (d *tunedDev) SetPPM(v int) error              { d.ppm <- v; return nil }

// The switches of the device start the smart gain and the drift tracking, and a steady error moves the correction.
func TestTuningFollowsTheSwitches(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := &Receiver{o: Options{Logf: t.Logf, Now: func() time.Time { return now }}}
	d := &tunedDev{gains: make(chan float64, 8), ppm: make(chan int, 8)}
	tu := r.newTuning(d, config.Device{ID: "d", Driver: "rtlsdr", Gain: "auto", PPM: 5})
	defer tu.close()
	if db := <-d.gains; db != 25 {
		t.Fatalf("smart gain starts at %g", db)
	}
	for range 48 { // a day of transmissions 3 ppm high
		now = now.Add(30 * time.Minute)
		tu.carrier(3, time.Second)
	}
	if v := <-d.ppm; v != 4 {
		t.Fatalf("first step %d, want 4", v)
	}
	off := false
	fixed := r.newTuning(d, config.Device{ID: "d", Driver: "rtlsdr", Gain: "28", PPMTracking: &off})
	defer fixed.close()
	if _, smart, _ := fixed.live(); smart || fixed.drift != nil {
		t.Fatal("a fixed gain and tracking off must change nothing")
	}
}

// A shared dongle and a recording keep the link of each channel: VDL2 was decoded as ACARS there.
func TestSharedAndRecordedChannelsKeepTheirMode_Regression2026(t *testing.T) {
	got := make(chan engine.Status, 1)
	var r *Receiver
	r, err := New(Options{Logf: t.Logf, Opener: OpenerFunc(func(context.Context, config.Device) (driver.Device, error) {
		return &oneBlockDev{started: func() { got <- r.eng.Status() }}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r.runDevice(ctx, config.Device{ID: "d", Driver: "iqfile", URL: "x"}, []config.Channel{{ID: "v", FreqHz: 136_975_000}}, hopping{})
	st := <-got
	if len(st.Channels) != 1 || st.Channels[0].Mode != message.ModeVDL2 {
		t.Fatalf("%+v", st.Channels)
	}
}

// oneBlockDev delivers one block of silence, reports, and ends like a recording.
type oneBlockDev struct {
	driver.Device
	started func()
}

func (d *oneBlockDev) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (d *oneBlockDev) SetGain(driver.GainSpec) error     { return nil }
func (d *oneBlockDev) Close() error                      { return nil }
func (d *oneBlockDev) Done() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}
func (d *oneBlockDev) Start(_ context.Context, s driver.Sink) error {
	s.Push(&driver.Block{Format: driver.FormatCU8, Samples: make([]byte, 4800), Center: 136_900_000, Rate: 1_200_000})
	d.started()
	return nil
}
