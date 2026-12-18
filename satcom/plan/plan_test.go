package plan

import "testing"

var rtl = Receiver{Name: "RTL-SDR", MinHz: 24e6, MaxHz: 1.766e9, SampleRateHz: 2.4e6}

func TestLBandFeasibleWithAntennaWarning(t *testing.T) {
	p := For(1545e6, 10.5e3, rtl)
	if !p.Feasible || p.Band != LBand || len(p.Warnings) == 0 {
		t.Fatalf("%+v", p)
	}
}

func TestCBandNeedsConverter(t *testing.T) {
	p := For(3.8e9, 20e3, rtl)
	if p.Feasible || p.Band != CBand {
		t.Fatalf("%+v", p)
	}
	rx := rtl
	rx.ConverterLOHz, rx.ConverterLowSd = 5.15e9, false // typical C-band LNB: IF = LO - RF
	p = For(3.8e9, 20e3, rx)
	if !p.Feasible || p.TuneHz != 1.35e9 {
		t.Fatalf("%+v", p)
	}
}

func TestOutsideBandsAndTooWide(t *testing.T) {
	if p := For(2.4e9, 1e3, rtl); p.Feasible || p.Band != "" {
		t.Fatalf("%+v", p)
	}
	if p := For(1545e6, 5e6, rtl); p.Feasible {
		t.Fatal("5 MHz channel accepted at 2.4 MS/s")
	}
}
