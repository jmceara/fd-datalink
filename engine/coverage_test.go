package engine

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"github.com/jmceara/fd-datalink/message"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestCoveragePropagationSumsCellsAndKeepsBestSNR(t *testing.T) {
	c := NewCoverage("", func() time.Time { return t0 })
	c.NoteHFDL(13, "Brasilia", 8_977_000, false, 12.5, t0)
	c.NoteHFDL(13, "Brasilia", 8_942_000, false, 20, t0.Add(time.Minute)) // same band 8, same hour
	c.NoteHFDL(13, "Brasilia", 8_977_000, true, 9, t0.Add(2*time.Minute))
	c.NoteHFDL(1, "", 21_934_000, false, 5, t0.Add(-25*time.Hour)) // yesterday, hour 11
	got := c.Propagation(1)
	if len(got) != 1 || got[0].Station != 13 || got[0].BandMHz != 8 || got[0].Hour != 12 ||
		got[0].Messages != 2 || got[0].Squitters != 1 || got[0].BestSNRdB != 20 || got[0].Name != "Brasilia" {
		t.Fatalf("%+v", got)
	}
	got = c.Propagation(2)
	if len(got) != 2 || got[0].Station != 1 || got[0].BandMHz != 21 || got[0].Hour != 11 {
		t.Fatalf("%+v", got)
	}
}

func TestCoverageIgnoresNoSNRAndClampsDays(t *testing.T) {
	c := NewCoverage("", func() time.Time { return t0 })
	c.NoteHFDL(2, "", 5_720_000, false, math.NaN(), t0)
	c.NoteHFDL(2, "", 0, false, 1, t0) // no frequency: nothing to place
	got := c.Propagation(9999)
	if len(got) != 1 || got[0].Messages != 1 || got[0].BestSNRdB != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestCoverageSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "coverage.json")
	now := t0
	c := NewCoverage(path, func() time.Time { return now })
	c.NoteHFDL(13, "Brasilia", 8_977_000, false, 14, t0)
	c.NoteHFDL(7, "", 3_455_000, true, math.NaN(), t0) // no SNR: must come back as none
	if err := c.Save(now, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(now, false); err != nil { // nothing changed: no second write needed
		t.Fatal(err)
	}
	d := NewCoverage(path, func() time.Time { return now })
	got := d.Propagation(1)
	if len(got) != 2 || got[0].Station != 7 || got[0].Squitters != 1 || got[0].BestSNRdB != 0 ||
		got[1].Name != "Brasilia" || got[1].BestSNRdB != 14 {
		t.Fatalf("%+v", got)
	}
}

func TestCoveragePrunesOldDays(t *testing.T) {
	c := NewCoverage("", func() time.Time { return t0 })
	c.NoteHFDL(1, "", 8_977_000, false, 1, t0.AddDate(0, 0, -40))
	c.NoteHFDL(1, "", 8_977_000, false, 1, t0) // opening today's day drops what is older than the window
	if len(c.prop) != 1 {
		t.Fatalf("%d days kept", len(c.prop))
	}
}

// station at 0N 0E: a point d km due east is at longitude d/111.195 degrees.
func polarStation(c *Coverage) {
	c.SetStation(func() (float64, float64, bool) { return 0, 0, true })
}

func TestPolarSectorAltitudeAndLimit(t *testing.T) {
	c := NewCoverage("", func() time.Time { return t0 })
	polarStation(c)
	east := func(km float64) float64 { return km / 111.195 }
	c.NotePosition(false, 0, east(100), 35000, true, t0) // east: bearing 90, sector 9, band 30-40k
	c.NotePosition(false, 0, east(200), 35000, true, t0) // farther in the same cell
	c.NotePosition(false, 0, east(150), 0, false, t0)    // unknown altitude
	c.NotePosition(true, east(120), 0, 5000, true, t0)   // north-east-ish, VDL2, below 10k
	c.NotePosition(false, 0, east(451), 35000, true, t0) // beyond the limit: dropped
	c.NotePosition(false, 91, 0, 35000, true, t0)        // outside the globe: dropped
	p := c.Polar("acars", 1)
	s := p.Sectors[9]
	if !p.HasStation || s.N != 3 || s.MaxKm < 199 || s.MaxKm > 201 || s.ByAlt[3].N != 2 || s.ByAlt[PolarAlts-1].N != 1 {
		t.Fatalf("%+v", s)
	}
	for i, o := range p.Sectors {
		if i != 9 && o.N != 0 {
			t.Fatalf("sector %d: %+v", i, o)
		}
	}
	var total uint32
	for _, o := range c.Polar("", 1).Sectors {
		total += o.N
	}
	if total != 4 {
		t.Fatalf("total %d", total)
	}
	if v := c.Polar("vdl2", 1); v.Sectors[0].N != 1 || v.Sectors[0].ByAlt[0].N != 1 { // due north, below 10000 ft
		t.Fatalf("%+v", v.Sectors[0])
	}
}

func TestPolarNeedsStationAndKeepsDaysApart(t *testing.T) {
	c := NewCoverage("", func() time.Time { return t0 })
	c.NotePosition(false, 0, 1, 0, false, t0) // no station yet
	if c.Polar("", 1).HasStation {
		t.Fatal("station")
	}
	polarStation(c)
	c.NotePosition(false, 0, 1, 0, false, t0.AddDate(0, 0, -3))
	var n uint32
	for _, s := range c.Polar("", 1).Sectors {
		n += s.N
	}
	for _, s := range c.Polar("", 4).Sectors {
		n += s.N
	}
	if n != 1 { // only the 4-day window sees the old day, and the unknown-station one was dropped
		t.Fatalf("%d", n)
	}
}

func TestPolarSaveAndLoad(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "c.json")
	c := NewCoverage(path, func() time.Time { return t0 })
	polarStation(c)
	c.NotePosition(true, 0, 1, 31000, true, t0)
	if err := c.Save(t0, true); err != nil {
		t.Fatal(err)
	}
	d := NewCoverage(path, func() time.Time { return t0 })
	polarStation(d)
	s := d.Polar("vdl2", 1).Sectors[9]
	if s.N != 1 || s.MaxKm < 110 || s.MaxKm > 112 || s.ByAlt[3].N != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestIngestedPositionFeedsThePolarOfLocalMessagesOnly(t *testing.T) {
	cv := NewCoverage("", func() time.Time { return t0 })
	polarStation(cv)
	e, _, ck := newEngine(t, func(c *Config) { c.Coverage = cv })
	m := message.Message{Time: t0, Mode: message.ModeVDL2, Direction: message.DirDownlink, ICAO: "E48C12", Label: "H1", BlockID: '1',
		Text: "x", Blocks: 1, Copies: 1, MsgNo: "M01A", Lat: 0, Lon: 0.9, AltFt: 36000, HasPos: true, HasAlt: true}
	e.Ingest(m)
	m2 := m
	m2.MsgNo, m2.Origin, m2.Station = "M02A", message.OriginRemote, "far"
	e.Ingest(m2)
	ck.t = ck.t.Add(time.Minute)
	e.Tick()
	var n uint32
	for _, s := range cv.Polar("vdl2", 1).Sectors {
		n += s.N
	}
	if n != 1 {
		t.Fatalf("%d positions counted, want 1 (the remote one is another antenna's)", n)
	}
}
