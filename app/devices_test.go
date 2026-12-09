package app

import (
	"testing"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
)

func TestSoapyEntriesOfNativeDriversAreNotListedTwice(t *testing.T) {
	infos := []driver.Info{
		{ID: "soapy:driver=airspyhf,serial=1"},
		{ID: "soapy:driver=rtlsdr,serial=2"},
		{ID: "soapy:driver=sdrplay"},
	}
	got := withoutNativeUnits(infos, map[string]bool{"airspyhf": true, "rtlsdr": false})
	if len(got) != 2 || got[0].ID != infos[1].ID || got[1].ID != infos[2].ID {
		t.Fatalf("%+v", got)
	}
}

func TestPlanner_UsesTheRatesOfTheReceiver(t *testing.T) {
	hf := driver.Capabilities{SampleRates: []int{192000, 228000, 256000, 384000, 456000, 768000, 912000}}
	mini := driver.Capabilities{SampleRates: []int{3000000, 6000000}}
	rtl := driver.Capabilities{SampleRates: []int{250000, 2048000}, RateMin: 225001, RateMax: 3200000}
	one := []config.Channel{{ID: "a", FreqHz: 131_550_000, Enabled: true}}
	two := []config.Channel{{ID: "a", FreqHz: 131_450_000, Enabled: true}, {ID: "b", FreqHz: 131_950_000, Enabled: true}}
	wide := []config.Channel{{ID: "a", FreqHz: 129_125_000, Enabled: true}, {ID: "b", FreqHz: 136_975_000, Enabled: true}}
	for _, c := range []struct {
		name  string
		caps  driver.Capabilities
		chans []config.Channel
		rate  int
	}{
		{"HF+ one channel", hf, one, 192000},
		{"HF+ two channels", hf, two, 768000},
		{"HF+ too wide", hf, wide, 912000},
		{"Airspy Mini", mini, two, 3000000},
		{"RTL keeps the planner's rates", rtl, one, 240000},
	} {
		p, err := planWith(config.Device{ID: "d"}, c.chans, ratesFor(c.caps), true)
		if err != nil || p.Rate != c.rate {
			t.Errorf("%s: rate %d (%v), want %d", c.name, p.Rate, err, c.rate)
		}
	}
}
