package channels_test

import (
	"testing"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/channels"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-sdr/dsp"
)

// Every device rate in use must decode a channel anywhere in its band, including one so close to the edge that the
// shared filter bank cannot cut it.
func TestSplitterDecodesAtEveryRate(t *testing.T) {
	for _, rate := range []int{192000, 1_920_000, 2_048_000, 2_400_000} {
		offsets := []float64{25000, -float64(rate)/2 + 5000}
		if rate > 1_000_000 {
			offsets = []float64{-675_000, 725_000, float64(rate)/2 - 5000}
		}
		for _, off := range offsets {
			bb := siggen.Baseband(siggen.Block{Mode: '2', Addr: ".PR-SPL", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234SPLIT"},
				siggen.Params{Rate: float64(rate), SNRdB: 30, Lead: rate / 8, Tail: rate / 4})
			nco, err := dsp.NewNCO(float64(rate), off)
			if err != nil {
				t.Fatal(err)
			}
			mix := make([]complex64, len(bb))
			nco.Process(mix, bb)
			got := 0
			dem, err := phy.New(phy.Config{SampleRate: channels.Rate, OnFrame: func(*phy.Frame) { got++ }})
			if err != nil {
				t.Fatal(err)
			}
			s, err := channels.NewSplitter(rate)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Add(off, dem.ProcessIQ); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < len(mix); i += 16384 {
				s.Push(mix[i:min(i+16384, len(mix))])
			}
			if got != 1 {
				t.Errorf("rate %d, offset %.0f Hz: %d frames, want 1", rate, off, got)
			}
		}
	}
}

func TestSplitterRefusesARateBelowTheChannelRate(t *testing.T) {
	if _, err := channels.NewSplitter(8000); err == nil {
		t.Fatal("expected an error")
	}
}

// A dongle's bytes are processed in batches: nothing may be lost at the end of the input.
func TestSplitterFlushDeliversTheLastBytes(t *testing.T) {
	const rate = 1_920_000
	s, err := channels.NewSplitter(rate)
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	if err := s.Add(25000, func(x []complex64) { got += len(x) }); err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 2*rate/20) // half a batch
	if !s.PushCU8(raw) || got != 0 {
		t.Fatalf("expected the samples to wait for a batch, got %d", got)
	}
	s.Flush()
	if got == 0 {
		t.Fatal("Flush delivered nothing")
	}
}
