package engine

import (
	"math"
	"testing"
	"time"

	"github.com/jmceara/fd-sdr/dsp/spectrum"
)

// A tone 100 kHz above the centre shows up at the bin the frame header says it is: the datalink spectrum is the plot
// kit's engine, so the frame carries the same scale as the airband's.
func TestSpectrumTapPutsATone(t *testing.T) {
	const rate, tone = 1_200_000, 100_000.0
	tap, err := newSpecTap(rate, 131_450_000)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{}
	w, err := e.WatchSpectrum("d0", MaxSpectrumFPS)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if !e.spec.wanted("d0") || e.spec.wanted("other") {
		t.Fatal("the lease must be per device")
	}
	in := make([]complex64, 4*tap.eng.Config().Size)
	var seed uint32
	for i := range in {
		ph := 2 * math.Pi * tone * float64(i) / rate
		seed = seed*1664525 + 1013904223 // a little noise, as a real receiver has
		n := float32(int32(seed)>>8) / (1 << 23) * 0.01
		in[i] = complex(float32(0.5*math.Cos(ph))+n, float32(0.5*math.Sin(ph))-n)
	}
	tap.process("d0", in, &e.spec, time.Now())
	var f SpectrumFrame
	select {
	case f = <-w.C():
	default:
		t.Fatal("no frame")
	}
	peak := 0
	for i, v := range f.Bins {
		if v > f.Bins[peak] {
			peak = i
		}
	}
	got := (float64(peak) - float64(len(f.Bins))/2) * f.SpanHz / float64(len(f.Bins))
	if math.Abs(got-tone) > 2*f.SpanHz/float64(len(f.Bins)) {
		t.Errorf("peak at %.0f Hz, want %.0f", got, tone)
	}
	if db := float64(spectrum.DequantizeDB(f.Bins[peak]) + f.ShiftDB); math.Abs(db-(-6)) > 2 { // amplitude 0.5 = -6 dBFS
		t.Errorf("peak level %.1f dBFS, want about -6", db)
	}
	if f.CentreHz != 131_450_000 || f.SpanHz != rate {
		t.Errorf("%+v", f)
	}
}

func TestSpectrumLeaseEnds(t *testing.T) {
	e := &Engine{}
	if _, err := e.WatchSpectrum("d0", 0); err == nil {
		t.Error("a rate of 0 must be refused")
	}
	w, _ := e.WatchSpectrum("d0", 10)
	w.Close()
	w.Close() // closing twice is harmless
	if e.spec.wanted("d0") || e.spec.n.Load() != 0 {
		t.Error("the lease was not released")
	}
}
