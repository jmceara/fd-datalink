package engine

import (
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
	path := filepath.Join(t.TempDir(), "coverage.json")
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
