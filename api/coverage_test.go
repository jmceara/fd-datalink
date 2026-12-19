package api

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/store"
)

func liveCoverage(t *testing.T) (http.Handler, *engine.Coverage) {
	t.Helper()
	be, err := store.OpenSQLite(filepath.Join(testtmp.Dir(t), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.NewBuffered(be, store.BufferedConfig{})
	t.Cleanup(func() { st.Close() })
	ck := &clk{t: d0}
	cv := engine.NewCoverage("", ck.now)
	e, err := engine.New(engine.Config{Store: st, Now: ck.now, Coverage: cv})
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Store: st, Engine: e, Now: ck.now}), cv
}

func TestHFDLPropagationAnswersFromMemory(t *testing.T) {
	h, cv := liveCoverage(t)
	cv.NoteHFDL(13, "Brasilia", 8_977_000, false, 18, d0)
	cv.NoteHFDL(13, "Brasilia", 8_977_000, true, 11, d0)
	got, code := get[propagationJSON](t, h, "/api/hfdl/propagation?days=3")
	if code != http.StatusOK || got.Days != 3 || len(got.Cells) != 1 || got.Cells[0].Messages != 1 ||
		got.Cells[0].Squitters != 1 || got.Cells[0].BestSNRdB != 18 || got.Cells[0].BandMHz != 8 {
		t.Fatalf("%d %+v", code, got)
	}
	if got, _ = get[propagationJSON](t, h, "/api/hfdl/propagation"); got.Days != 7 {
		t.Fatalf("default days %d", got.Days)
	}
}

func TestHFDLPropagationRejectsBadDaysAndNeedsCoverage(t *testing.T) {
	h, _ := liveCoverage(t)
	for _, q := range []string{"days=0", "days=32", "days=x"} {
		if _, code := get[propagationJSON](t, h, "/api/hfdl/propagation?"+q); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, code)
		}
	}
	h2, _, _ := live(t, 0, nil) // an engine with no aggregator
	if _, code := get[propagationJSON](t, h2, "/api/hfdl/propagation"); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
}

func TestCoveragePolarAnswersAndValidates(t *testing.T) {
	h, cv := liveCoverage(t)
	cv.SetStation(func() (float64, float64, bool) { return 0, 0, true })
	cv.NotePosition(true, 0, 1, 35000, true, d0) // about 111 km east
	got, code := get[polarJSON](t, h, "/api/coverage/polar?mode=vdl2&days=5")
	if code != http.StatusOK || got.Mode != "vdl2" || got.Days != 5 || got.Station == nil || len(got.Sectors) != 36 ||
		got.Sectors[9].N != 1 || got.Sectors[9].ByAlt[3].MaxKm < 110 || got.MaxKm != 450 || len(got.AltFt) != 5 {
		t.Fatalf("%d %+v", code, got)
	}
	if got, _ = get[polarJSON](t, h, "/api/coverage/polar"); got.Mode != "all" || got.Days != 30 || got.Sectors[9].N != 1 {
		t.Fatalf("%+v", got)
	}
	if got, _ = get[polarJSON](t, h, "/api/coverage/polar?mode=acars"); got.Sectors[9].N != 0 {
		t.Fatalf("%+v", got.Sectors[9])
	}
	for _, q := range []string{"mode=hfdl", "days=0"} {
		if _, code := get[polarJSON](t, h, "/api/coverage/polar?"+q); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, code)
		}
	}
	h2, _, _ := live(t, 0, nil)
	if _, code := get[polarJSON](t, h2, "/api/coverage/polar"); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
}
