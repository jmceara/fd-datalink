package channels_test

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/jmceara/fd-datalink/channels"
)

// TestSplitterAtTheChannelRate takes an input that already runs at the channel rate (a KiwiSDR): the channel is only
// mixed to its centre, every sample kept.
func TestSplitterAtTheChannelRate(t *testing.T) {
	s, err := channels.NewSplitter(channels.Rate)
	if err != nil {
		t.Fatal(err)
	}
	var got []complex64
	if err := s.Add(1000, func(x []complex64) { got = append(got, x...) }); err != nil {
		t.Fatal(err)
	}
	in := make([]complex64, 1200)
	for i := range in {
		in[i] = complex64(cmplx.Exp(complex(0, 2*math.Pi*1000*float64(i)/channels.Rate)))
	}
	s.Push(in)
	if len(got) != len(in) {
		t.Fatalf("%d samples out of %d", len(got), len(in))
	}
	for _, v := range got[1:] {
		if cmplx.Abs(complex128(v-got[0])) > 1e-3 {
			t.Fatalf("the tone is not at 0 Hz: %v then %v", got[0], v)
		}
	}
}
