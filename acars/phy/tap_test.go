package phy_test

import (
	"math"
	"slices"
	"testing"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/internal/siggen"
)

type tapped struct {
	frames []got
	eyes   []phy.Eye
	lost   []phy.Lost
	stats  phy.Stats
}

func runTap(t testing.TB, iq []complex64, maxFlips int, on bool) (r tapped) {
	t.Helper()
	d, err := phy.New(phy.Config{SampleRate: 12000, MaxFlips: maxFlips, OnFrame: func(f *phy.Frame) {
		r.frames = append(r.frames, got{string(f.Text), string(f.Label[:]), f.Corrected, f.LevelDB})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if on {
		d.SetTap(&phy.Tap{Eye: func(e phy.Eye) { r.eyes = append(r.eyes, e) }, Lost: func(l phy.Lost) { r.lost = append(r.lost, l) }})
	}
	for i := 0; i < len(iq); i += 777 {
		d.ProcessIQ(iq[i:min(i+777, len(iq))])
	}
	r.stats = d.Stats()
	return r
}

func TestTap_DecodingIsTheSameWithAndWithout(t *testing.T) {
	lost, eyes := 0, 0
	for _, snr := range []float64{8, 10, 12, 20} {
		for seed := uint64(1); seed <= 20; seed++ {
			iq := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: snr, Lead: 3000, Tail: 3000, Seed: seed, Offset: float64(seed%7) * 0.29})
			for _, flips := range []int{-1, 0} {
				a, b := runTap(t, iq, flips, false), runTap(t, iq, flips, true)
				if !slices.Equal(a.frames, b.frames) || a.stats != b.stats {
					t.Fatalf("SNR %v seed %d: without %v %+v, with %v %+v", snr, seed, a.frames, a.stats, b.frames, b.stats)
				}
				if len(b.eyes) != len(b.frames) {
					t.Fatalf("%d eyes for %d blocks", len(b.eyes), len(b.frames))
				}
				if len(b.frames) > 0 && len(b.lost) > 0 {
					t.Errorf("SNR %v seed %d: a delivered block also counted as lost", snr, seed)
				}
				lost, eyes = lost+len(b.lost), eyes+len(b.eyes)
			}
		}
	}
	if lost == 0 || eyes == 0 {
		t.Fatalf("lost %d, eyes %d: the test exercised nothing", lost, eyes)
	}
}

func TestTap_EyeAndFrequencyError(t *testing.T) {
	for _, hz := range []float64{-180, 0, 37, 400} {
		iq := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 35, Lead: 3000, Tail: 3000, Seed: 3})
		for i := range iq {
			a := 2 * math.Pi * hz * float64(i) / 12000
			iq[i] *= complex(float32(math.Cos(a)), float32(math.Sin(a)))
		}
		r := runTap(t, iq, 0, true)
		if len(r.eyes) != 1 {
			t.Fatalf("%v Hz: %d eyes", hz, len(r.eyes))
		}
		e := r.eyes[0]
		if !e.HasFreq || math.Abs(e.FreqErrorHz-hz) > 5 {
			t.Errorf("offset %v Hz read as %v", hz, e.FreqErrorHz)
		}
		n := len(e.Traces) / e.Points
		if e.Points != 11 || n < 50 {
			t.Fatalf("%d traces of %d points", n, e.Points)
		}
		open := 0
		for i := range n {
			if v := math.Abs(float64(e.Traces[i*e.Points+5])); v > 0.6 && v < 1.4 {
				open++
			}
		}
		if open < n*9/10 {
			t.Errorf("%v Hz: eye closed at the decision instant: %d of %d traces open", hz, open, n)
		}
	}
}

func TestTap_LostBlockKeepsItsSamples(t *testing.T) {
	for seed := uint64(1); seed < 200; seed++ {
		iq := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 10, Lead: 3000, Tail: 3000, Seed: seed})
		r := runTap(t, iq, -1, true)
		if len(r.lost) == 0 {
			continue
		}
		l := r.lost[0]
		if len(r.lost) != 1 || l.Parity && l.Text == "" || len(l.IQ) <= int(l.EndSample-l.StartSample) {
			t.Fatalf("lost %d, %d samples for a block of %d, text %q", len(r.lost), len(l.IQ), l.EndSample-l.StartSample, l.Text)
		}
		// the snippet holds the whole transmission: the corrector, off above, recovers it or at least finds the sync
		if again := runTap(t, append(make([]complex64, 0), l.IQ...), -1, false); again.stats.SyncHits == 0 && len(l.IQ) > 12000 {
			t.Errorf("no sync word in the snippet")
		}
		return
	}
	t.Fatal("no block was lost")
}
