package app

import (
	"testing"

	"github.com/jmceara/fd-datalink/config"
)

// ACARS and VDL2 never fit in one window: with turns allowed the plan holds every channel and both windows;
// without it the receiver stays on the fullest one and says what is left out.
func TestPlanDevice_TakesTurnsBetweenBands(t *testing.T) {
	chans := []config.Channel{
		{ID: "a", FreqHz: 130_025_000}, {ID: "b", FreqHz: 131_550_000}, {ID: "c", FreqHz: 131_725_000},
		{ID: "v", FreqHz: 136_975_000, Mode: config.ModeVDL2},
	}
	d := config.Device{ID: "d", Driver: "rtlsdr"}
	p, err := PlanDevice(d, chans)
	if err != nil || p.Turns != nil || len(p.Channels) != 3 || len(p.Skipped) != 1 {
		t.Fatalf("without turns: %+v %v", p, err)
	}
	d.AllowTimeShare = true
	p, err = PlanDevice(d, chans)
	if err != nil || len(p.Turns) != 2 || p.Center != p.Turns[0] || len(p.Channels) != 4 || p.Skipped != nil || p.Rate != 2_400_000 {
		t.Fatalf("with turns: %+v %v", p, err)
	}
	if p.Turns[1] == 136_975_000 {
		t.Fatal("the channel sits on the centre of its window")
	}
	d.Driver = "spyserver" // cannot be retuned freely
	if p, _ = PlanDevice(d, chans); p.Turns != nil {
		t.Fatalf("spyserver takes no turns: %+v", p)
	}
}
