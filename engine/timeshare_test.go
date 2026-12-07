package engine

import (
	"testing"
	"time"
)

// A receiver heard only in slices must date what it hears by the clock, not by the samples counted: messages were
// stamped minutes in the past.
func TestStreamTimeFollowsTheClockAcrossGaps_Regression2026(t *testing.T) {
	e, _, _ := newEngine(t, nil)
	in, err := e.Input(ChannelInfo{ID: "c", FreqHz: 131550000, SampleRate: ChannelRate})
	if err != nil {
		t.Fatal(err)
	}
	second := make([]complex64, ChannelRate)
	in.IQ(second, t0)
	in.IQ(second, t0.Add(10*time.Second)) // nine seconds nobody delivered
	if got, want := in.at(ChannelRate), t0.Add(10*time.Second); !got.Equal(want) {
		t.Fatalf("the second block starts at %s, want %s", got, want)
	}
	in.IQ(second, t0.Add(9*time.Second)) // faster than the clock (a recording): the count rules
	if got, want := in.at(2*ChannelRate), t0.Add(11*time.Second); !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}
