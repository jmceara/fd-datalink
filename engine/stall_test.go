package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jmceara/fd-sdr/driver"
)

// muteDevice opens and starts but never delivers a block; the methods the feed does not call stay nil.
type muteDevice struct {
	driver.Device
	closed bool
}

func (d *muteDevice) Start(context.Context, driver.Sink) error { return nil }
func (d *muteDevice) Close() error                             { d.closed = true; return nil }

func TestDeviceFeed_EndsWhenNoSamplesArrive_Regression2026(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d := &muteDevice{}
	f := &DeviceFeed{ID: "d", Device: d, Stall: 10 * time.Millisecond}
	if err := f.Run(ctx, nil); !errors.Is(err, ErrNoSamples) || !d.closed {
		t.Fatalf("err %v, closed %v", err, d.closed)
	}
}
