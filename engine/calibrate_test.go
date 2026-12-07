package engine

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/jmceara/fd-sdr/driver"
)

// carrierBlock is 8-bit IQ with one carrier offsetHz from the center, starting at sample n0.
func carrierBlock(rate int, center int64, offsetHz float64, n0, n int) *driver.Block {
	raw := make([]byte, 2*n)
	for i := range n {
		p := 2 * math.Pi * offsetHz * float64(n0+i) / float64(rate)
		raw[2*i] = byte(math.Round(127.5 + 60*math.Cos(p)))
		raw[2*i+1] = byte(math.Round(127.5 + 60*math.Sin(p)))
	}
	return &driver.Block{Samples: raw, Format: driver.FormatCU8, Center: center, Rate: rate}
}

// The calibration measures a known carrier through the running feed, with and without the IQ correction.
func TestMeasureCarrierThroughTheFeed(t *testing.T) {
	for _, correct := range []bool{false, true} {
		e := &Engine{inputs: map[string]*Input{}}
		e.cfg.Logf = t.Logf
		e.cfg.Now = time.Now
		const rate, center, near = 240000, 131500000, 131550000
		s := &blockSink{e: e, f: &DeviceFeed{ID: "d", CorrectIQ: correct, Now: time.Now,
			Channels: []ChannelInfo{{ID: "c", FreqHz: 131525000}}}}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		type result struct {
			m   CarrierMeasurement
			err error
		}
		got := make(chan result, 1)
		go func() {
			m, err := e.MeasureCarrier(ctx, "d", near)
			got <- result{m, err}
		}()
		var r result
	feed:
		for n := 0; ; n += 4800 {
			s.Push(carrierBlock(rate, center, near-center+700, n, 4800))
			select {
			case r = <-got:
				break feed
			default:
			}
		}
		cancel()
		s.drop()
		if r.err != nil || math.Abs(r.m.MeasuredHz-(near+700)) > 5 {
			t.Fatalf("correct=%v: %+v %v", correct, r.m, r.err)
		}
	}
}

func TestMeasureCarrierWithoutAFeed(t *testing.T) {
	e := &Engine{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.MeasureCarrier(ctx, "nobody", 131550000); err != ErrDeviceNotRunning {
		t.Fatal(err)
	}
}
