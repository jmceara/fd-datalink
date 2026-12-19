package app

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
)

var hfT0 = time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)

func hf(id string, khz int64) config.Channel {
	return config.Channel{ID: id, FreqHz: khz * 1000, Enabled: true}
}

// hfChannels are HFDL frequencies of three bands, as a station lists them.
func hfChannels() []config.Channel {
	return []config.Channel{hf("a", 8927), hf("b", 8942), hf("c", 13270), hf("d", 13303), hf("e", 17919), hf("f", 17934)}
}

// TestPlanHFDLHopsBetweenBands plans HFDL channels that no window of an Airspy HF+ holds together: the plan lists
// the bands for the band planner, every channel kept, each centred on the carriers.
func TestPlanHFDLHopsBetweenBands(t *testing.T) {
	d := config.Device{ID: "hf", Driver: "airspyhf"}
	p, err := planWith(d, hfChannels(), []int{192000, 384000, 768000, 912000}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Hop || len(p.Turns) != 3 || len(p.Channels) != 6 || len(p.Skipped) != 0 || p.Rate != 912000 {
		t.Fatalf("%+v", p)
	}
	for _, c := range p.Channels {
		if c.Mode != message.ModeHFDL {
			t.Errorf("%+v", c)
		}
	}
	bands := bandsOf(p)
	want := [][]int64{{8_927_000, 8_942_000}, {13_270_000, 13_303_000}, {17_919_000, 17_934_000}}
	slices.SortFunc(bands, func(a, b []int64) int { return int(a[0] - b[0]) })
	for i := range want {
		if !slices.Equal(bands[i], want[i]) {
			t.Errorf("bands %v, want %v", bands, want)
		}
	}
	// planner off: the window with the most channels, the rest said
	p, err = planWith(d, hfChannels(), []int{912000}, false)
	if err != nil || p.Hop || p.Turns != nil || len(p.Skipped) != 4 {
		t.Fatalf("%+v %v", p, err)
	}
	// one band fits: no hopping
	p, _ = planWith(d, hfChannels()[:2], []int{192000, 912000}, true)
	if p.Hop || p.Turns != nil || p.Rate != 192000 || abs(p.Center-8_928_440) < keepOffHz || abs(p.Center-8_943_440) > p.Half {
		t.Fatalf("%+v", p)
	}
}

// TestHFDLChannelsGoToTheHFReceivers gives the HFDL channels pinned to no receiver to every receiver that takes HF
// and carries no VHF channel, and adds the system table's frequencies there.
func TestHFDLChannelsGoToTheHFReceivers(t *testing.T) {
	c := config.Default()
	c.Devices = []config.Device{{ID: "vhf", Driver: "rtlsdr", Enabled: true}, {ID: "hfplus", Driver: "airspyhf", Enabled: true},
		{ID: "v3", Driver: "rtlsdr", Enabled: true}, {ID: "r2", Driver: "airspy", Enabled: true}}
	acars := config.Channel{ID: "acars", FreqHz: 131_550_000, Enabled: true, Device: "vhf"}
	c.Channels = append([]config.Channel{acars}, hfChannels()[:2]...)
	extra := []config.Channel{hf("t1", 8927), hf("t2", 11384)}
	ids := func(d string) []string {
		var out []string
		for _, ch := range channelsFor(c, config.Device{ID: d, Driver: c.Devices[slices.IndexFunc(c.Devices, func(x config.Device) bool { return x.ID == d })].Driver}, extra) {
			out = append(out, ch.ID)
		}
		return out
	}
	if got := ids("vhf"); !slices.Equal(got, []string{"acars"}) {
		t.Errorf("vhf %v", got)
	}
	for _, d := range []string{"hfplus", "v3"} {
		if got := ids(d); !slices.Equal(got, []string{"a", "b", "t2"}) { // t1 is channel a again
			t.Errorf("%s %v", d, got)
		}
	}
	if got := ids("r2"); len(got) != 0 {
		t.Errorf("r2 (no HF) %v", got)
	}
}

// TestBandPlannerLearnsTheHours tries every band at an hour first, then keeps the best, visits the least recent
// every exploreEvery dwells, and leaves to another receiver the band it holds.
func TestBandPlannerLearnsTheHours(t *testing.T) {
	bands := [][]int64{{8_927_000, 8_942_000}, {13_270_000}, {17_919_000}}
	p := newBandPlanner("")
	now := hfT0
	seen := map[int]bool{}
	for range 3 {
		i := p.choose("rx", bands, now)
		seen[i] = true
		heard := map[int64]uint64{}
		for _, f := range bands[i] {
			heard[f] = map[int]uint64{0: 2, 1: 5, 2: 40}[i]
		}
		now = now.Add(10 * time.Minute)
		p.learn(heard, 10*time.Minute, now)
	}
	if len(seen) != 3 {
		t.Fatalf("not every band tried: %v", seen)
	}
	var picks []int
	for range 8 {
		picks = append(picks, p.choose("rx", bands, now))
	}
	best := 0
	for _, i := range picks {
		if i == 2 {
			best++
		}
	}
	if best < 5 || best == 8 {
		t.Errorf("picks %v: the best band most of the time, another now and then", picks)
	}
	// another receiver does not take the band in hand
	p.held["rx"] = bands[2]
	if i := p.choose("rx2", bands, now); i == 2 {
		t.Errorf("rx2 took the band rx holds")
	}
	// a new hour starts the trying again
	if i := p.choose("rx", bands, now.Add(5*time.Hour)); i == 2 && p.turns["rx"]%exploreEvery != 0 {
		_, n, _ := p.bandScore(bands[i], now.Add(5*time.Hour).Hour())
		if n != 0 {
			t.Errorf("hour %d: chose a band already tried", now.Add(5*time.Hour).Hour())
		}
	}
}

func TestBandPlannerKeepsWhatItLearnt(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), bandsFile)
	p := newBandPlanner(path)
	p.learn(map[int64]uint64{8_927_500: 30}, 10*time.Minute, hfT0)
	if err := p.save(hfT0, false); err != nil {
		t.Fatal(err)
	}
	q := newBandPlanner(path)
	s := q.snapshot()
	if len(s) != 1 || s[0].FreqHz != 8_927_500 || s[0].Hour != 15 || s[0].PerMin != 3 || s[0].Dwells != 1 {
		t.Fatalf("%+v", s)
	}
	// a dwell under a minute teaches nothing
	q.learn(map[int64]uint64{8_927_500: 30}, 30*time.Second, hfT0)
	if s := q.snapshot(); s[0].Dwells != 1 {
		t.Errorf("%+v", s)
	}
}

// TestHopperLearnsFromTheChannels feeds a hopper counters as the engine would and checks that the band in hand is
// credited with what its channels decoded during the dwell.
func TestHopperLearnsFromTheChannels(t *testing.T) {
	d := config.Device{ID: "hf", Driver: "airspyhf"}
	plan, err := planWith(d, hfChannels(), []int{912000}, true)
	if err != nil || !plan.Hop {
		t.Fatalf("%+v %v", plan, err)
	}
	counts := map[string]uint64{}
	status := func() engine.Status {
		var st engine.Status
		for _, c := range plan.Channels {
			st.Channels = append(st.Channels, engine.ChannelStatus{ID: c.ID, Mode: c.Mode, HFDL: engine.HFDLStats{Squitters: counts[c.ID]}})
		}
		return st
	}
	p := newBandPlanner("")
	h := newHopper("hf", plan, p, status, nil)
	centre := h.next(hfT0)
	held := p.heldBand("hf")
	for _, c := range plan.Channels {
		if slices.Contains(held, c.FreqHz) {
			counts[c.ID] += 20
		}
	}
	h.next(hfT0.Add(10 * time.Minute))
	s := p.snapshot()
	if len(s) != len(held) || s[0].PerMin != 2 {
		t.Fatalf("learnt %+v for band %v at %d", s, held, centre)
	}
}

func TestTableChannels(t *testing.T) {
	c := config.Default()
	tab := &systable.Table{Version: 1, Stations: []systable.Station{{ID: 4, Name: "Test GS", FreqsKHz: []float64{8927, 13270, 8927}},
		{ID: 5, FreqsKHz: []float64{21997}}}}
	if got := tableChannels(c, tab); got != nil {
		t.Fatalf("off: %v", got)
	}
	c.HFDL.TableChannels = true
	got := tableChannels(c, tab)
	if len(got) != 3 || got[0].ID != "hfdl-8927" || got[0].Label != "Test GS" || got[2].Label != "GS 5" || got[1].FreqHz != 13_270_000 {
		t.Fatalf("%+v", got)
	}
	if err := (func() error { c.Channels = got; return c.Validate() })(); err != nil {
		t.Errorf("table channels do not validate: %v", err)
	}
}
