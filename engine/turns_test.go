package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-sdr/driver"
)

// turnDev streams one block per retune, at the centre asked.
type turnDev struct {
	mu      sync.Mutex
	centres []int64
	sink    driver.Sink
	done    chan struct{}
	once    sync.Once
}

func (d *turnDev) Info() driver.Info                 { return driver.Info{ID: "turns"} }
func (d *turnDev) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (d *turnDev) SetSampleRate(int) error           { return nil }
func (d *turnDev) SetGain(driver.GainSpec) error     { return nil }
func (d *turnDev) SetPPM(int) error                  { return nil }
func (d *turnDev) SetBiasTee(bool) error             { return nil }
func (d *turnDev) Close() error                      { return nil }
func (d *turnDev) Done() <-chan struct{}             { return d.done }

func (d *turnDev) push(c int64) {
	d.sink.Push(&driver.Block{Format: driver.FormatCU8, Samples: make([]byte, 4800), Center: c, Rate: 1_200_000})
}

func (d *turnDev) Start(_ context.Context, s driver.Sink) error {
	d.sink = s
	return nil
}

func (d *turnDev) SetCenter(c int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.centres = append(d.centres, c)
	if d.sink != nil {
		d.push(c)
		if len(d.centres) >= 5 {
			d.once.Do(func() { close(d.done) })
		}
	}
	return nil
}

// A feed with two windows retunes between them and keeps the channels of both registered.
func TestDeviceFeed_TakesTurns(t *testing.T) {
	e, _, _ := newEngine(t, nil)
	a, b := int64(131_000_000), int64(136_900_000)
	var tunedTo []int64
	var inputs int
	d := &turnDev{done: make(chan struct{})}
	f := &DeviceFeed{Device: d, Center: a, Rate: 1_200_000, Turns: []int64{a, b}, Dwell: time.Millisecond,
		Channels: []ChannelInfo{{ID: "x", FreqHz: 131_100_000, Mode: message.ModeACARS}, {ID: "y", FreqHz: 136_975_000, Mode: message.ModeVDL2}},
		OnTuned: func(c int64, _ int) {
			tunedTo = append(tunedTo, c)
			if len(tunedTo) >= 3 {
				e.mu.Lock()
				inputs = len(e.inputs)
				e.mu.Unlock()
			}
		}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.Run(ctx, e); err != nil {
		t.Fatal(err)
	}
	if len(tunedTo) < 4 || tunedTo[0] != b || tunedTo[1] != a || inputs != 2 {
		t.Fatalf("tuned to %v with %d inputs", tunedTo, inputs)
	}
}
