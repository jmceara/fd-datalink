package phy_test

import (
	"fmt"
	"testing"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/internal/siggen"
)

var testBlock = siggen.Block{Mode: '2', Addr: ".N123AB", Ack: 0x15, Label: "H1", BlockID: '3',
	Text: "M01AXYZ123/POS N40123W073456,FL350,TAS450\r\n"}

// wantText is what the decoder returns for testBlock: the message number and the
// flight id lead the downlink text and are split off.
var wantText = testBlock.Text[10:]

type got struct {
	text, label string
	corrected   int
	level       float64
}

func run(t testing.TB, rate float64, iq []complex64, maxFlips int) ([]got, phy.Stats) {
	t.Helper()
	var out []got
	d, err := phy.New(phy.Config{SampleRate: rate, MaxFlips: maxFlips, OnFrame: func(f *phy.Frame) {
		out = append(out, got{string(f.Text), string(f.Label[:]), f.Corrected, f.LevelDB})
	}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(iq); i += 777 { // odd chunking on purpose
		d.ProcessIQ(iq[i:min(i+777, len(iq))])
	}
	return out, d.Stats()
}

func TestCRC16_KnownVector(t *testing.T) {
	// CRC-16/KERMIT check value of "123456789".
	if c := phy.CRC16(0, []byte("123456789")); c != 0x2189 {
		t.Fatalf("crc = %#04x, want 0x2189", c)
	}
}

func TestRoundTrip_CleanSignal(t *testing.T) {
	for _, rate := range []float64{12000, 24000} {
		for _, off := range []float64{0, 0.7, 1.3, 2.9} {
			iq := siggen.Baseband(testBlock, siggen.Params{Rate: rate, SNRdB: 200, Lead: 4000, Tail: 4000, Offset: off})
			frames, st := run(t, rate, iq, 0)
			if len(frames) != 1 || frames[0].text != wantText || frames[0].label != "H1" || frames[0].corrected != 0 {
				t.Errorf("rate %v offset %v: frames=%v stats=%+v", rate, off, frames, st)
			}
		}
	}
}

func TestRoundTrip_NoTextAndETB(t *testing.T) {
	b := siggen.Block{Addr: ".N1", Label: "_\x7f", BlockID: 'A', ETB: true}
	iq := siggen.Baseband(b, siggen.Params{Rate: 12000, SNRdB: 200, Lead: 2000, Tail: 2000})
	frames, st := run(t, 12000, iq, 0)
	if len(frames) != 1 || frames[0].text != "" {
		t.Fatalf("frames=%v stats=%+v", frames, st)
	}
}

func TestBackToBackBlocksAreBothDelivered(t *testing.T) {
	a := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 30, Lead: 3000, Seed: 1})
	b := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 30, Lead: 3000, Tail: 3000, Seed: 2, Offset: 2.2})
	frames, st := run(t, 12000, append(a, b...), 0)
	if len(frames) != 2 {
		t.Fatalf("%d frames, stats=%+v", len(frames), st)
	}
}

func TestClockErrorIsTracked(t *testing.T) {
	for _, ppm := range []float64{-100, -5, 5, 100, 400} {
		ok := 0
		for seed := uint64(1); seed <= 10; seed++ {
			iq := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 25, ClockPPM: ppm, Lead: 3000, Tail: 3000, Seed: seed, Offset: float64(seed) * 0.37})
			if f, _ := run(t, 12000, iq, 0); len(f) == 1 && f[0].text == wantText {
				ok++
			}
		}
		t.Logf("clock %+4.0f ppm: %d/10", ppm, ok)
		if ppm >= -100 && ppm <= 100 && ok < 9 {
			t.Errorf("clock %+.0f ppm: %d/10 blocks, want ≥ 9", ppm, ok)
		}
	}
}

// TestNoiseOnlyNeverDelivers is the "zero false blocks" guard on pure noise.
func TestNoiseOnlyNeverDelivers(t *testing.T) {
	b := siggen.Block{}
	iq := siggen.Baseband(b, siggen.Params{Rate: 12000, SNRdB: -60, Lead: 12000 * 60, Seed: 9})
	// the block itself is buried 60 dB below the noise: nothing may come out
	frames, _ := run(t, 12000, iq, 0)
	if len(frames) != 0 {
		t.Fatalf("%d false blocks on noise", len(frames))
	}
}

// TestSNRCurve logs the delivery rate against SNR (not an assertion of the
// curve, only a floor at a comfortable SNR).
func TestSNRCurve(t *testing.T) {
	for _, rate := range []float64{12000, 24000} {
		for _, snr := range []float64{6, 8, 10, 12, 14, 16, 20} {
			okN, fixed, wrong := 0, 0, 0
			const trials = 40
			for seed := uint64(1); seed <= trials; seed++ {
				iq := siggen.Baseband(testBlock, siggen.Params{Rate: rate, SNRdB: snr, Lead: 3000, Tail: 3000, Seed: seed * 7, Offset: float64(seed%11) * 0.31})
				f, _ := run(t, rate, iq, 0)
				for _, g := range f {
					if g.text == wantText {
						okN++
						if g.corrected > 0 {
							fixed++
						}
					} else {
						wrong++
					}
				}
			}
			t.Logf("rate %5.0f SNR %4.1f dB: %2d/%d delivered (%d corrected), %d wrong", rate, snr, okN, trials, fixed, wrong)
			if wrong > 0 {
				t.Errorf("rate %v SNR %v: %d blocks with wrong text", rate, snr, wrong)
			}
			if snr >= 16 && okN < trials*9/10 {
				t.Errorf("rate %v SNR %v: only %d/%d delivered", rate, snr, okN, trials)
			}
		}
	}
}

func TestConfigRejectsBadRates(t *testing.T) {
	for _, r := range []float64{0, 4800, 11000, 12001} {
		if _, err := phy.New(phy.Config{SampleRate: r, OnFrame: func(*phy.Frame) {}}); err == nil {
			t.Errorf("rate %v accepted", r)
		}
	}
	if _, err := phy.New(phy.Config{SampleRate: 12000}); err == nil {
		t.Error("nil OnFrame accepted")
	}
	_ = fmt.Sprint
}

// benchIQ is 1 s of channel at 12 kHz with one 0.65 s block in it (a busy
// channel); BenchmarkProcessIQ12kSilent is the idle channel that dominates a
// real station, and BenchmarkProcessIQ12kAlwaysOn the cost with the gate off.
func benchIQ(b *testing.B, alwaysOn bool, withBlock bool) {
	p := siggen.Params{Rate: 12000, SNRdB: 20, Lead: 1500, Tail: 12000 - 8000 - 1500, Seed: 3}
	var iq []complex64
	if withBlock {
		iq = siggen.Baseband(testBlock, p)
	} else {
		iq = siggen.Baseband(siggen.Block{}, siggen.Params{Rate: 12000, SNRdB: 20, Lead: 12000, Seed: 3})[:12000]
	}
	d, _ := phy.New(phy.Config{SampleRate: 12000, AlwaysOn: alwaysOn, OnFrame: func(*phy.Frame) {}})
	d.ProcessIQ(iq) // warm the noise floor
	b.ReportAllocs()
	for b.Loop() {
		d.ProcessIQ(iq)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(len(iq)), "ns/sample")
}

func BenchmarkProcessIQ12kBusy(b *testing.B)     { benchIQ(b, false, true) }
func BenchmarkProcessIQ12kSilent(b *testing.B)   { benchIQ(b, false, false) }
func BenchmarkProcessIQ12kAlwaysOn(b *testing.B) { benchIQ(b, true, true) }

// The counters are read by other goroutines (the status page, the statistics counters) while the feeding goroutine
// decodes: the read must be safe and see whole calls.
func TestStatsReadWhileDecoding_Regression2026(t *testing.T) {
	iq := siggen.Baseband(testBlock, siggen.Params{Rate: 12000, SNRdB: 200, Lead: 2000, Tail: 2000})
	d, err := phy.New(phy.Config{SampleRate: 12000, OnFrame: func(*phy.Frame) {}})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for r := 0; r < 4; r++ {
			for i := 0; i < len(iq); i += 777 {
				d.ProcessIQ(iq[i:min(i+777, len(iq))])
			}
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
			_ = d.Stats()
		}
	}
	if st := d.Stats(); st.Blocks != 4 || st.Samples != uint64(4*len(iq)) {
		t.Errorf("after four passes: %+v", st)
	}
}
