package systable_test

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/internal/hfdlvec"
)

func same(t *testing.T, got, want *systable.Table) {
	t.Helper()
	if got.Version != want.Version || len(got.Stations) != len(want.Stations) {
		t.Fatalf("version %d, %d stations", got.Version, len(got.Stations))
	}
	for i, s := range want.Stations {
		g := got.Stations[i]
		if g.ID != s.ID || g.UTCSync != s.UTCSync || g.SPDUVersion != s.SPDUVersion || len(g.FreqsKHz) != len(s.FreqsKHz) ||
			math.Abs(g.Lat-s.Lat) > 1e-3 || math.Abs(g.Lon-s.Lon) > 1e-3 || g.Name != s.Name {
			t.Fatalf("station %d: %+v", i, g)
		}
		for k := range s.FreqsKHz {
			if g.FreqsKHz[k] != s.FreqsKHz[k] || len(s.Slots) > 0 && g.Slots[k] != s.Slots[k] {
				t.Fatalf("station %d frequency %d: %v", i, k, g)
			}
		}
	}
}

func parts(t *testing.T, n int) []*hfnpdu.SystablePart {
	var out []*hfnpdu.SystablePart
	for _, p := range hfdlvec.SystableParts(hfdlvec.Table(), n) {
		h, err := hfnpdu.Parse(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, h.Systable)
	}
	return out
}

func TestEncodeDecode(t *testing.T) {
	want := hfdlvec.Table()
	got, err := systable.Decode(want.Version, append(want.Encode(), 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	same(t, got, want)
	if _, err := systable.Decode(1, want.Encode()[:20]); err == nil {
		t.Fatal("a cut station passed")
	}
}

// The parts are joined into one stream: stations may be cut anywhere, and the parts may arrive in any order.
func TestAssemblerOutOfOrder(t *testing.T) {
	ps := parts(t, 4)
	var a systable.Assembler
	for _, i := range []int{2, 0, 3} {
		if tb, err := a.Add(ps[i]); tb != nil || err != nil {
			t.Fatal("complete too early")
		}
	}
	tb, err := a.Add(ps[1])
	if err != nil || tb == nil {
		t.Fatal(err)
	}
	same(t, tb, hfdlvec.Table())
}

func TestMergeKeepsNames(t *testing.T) {
	old := hfdlvec.Table()
	old.Stations[0].Name, old.Stations[1].Name, old.Stations[2].Name = "Alpha", "Bravo", "Charlie"
	next := hfdlvec.Table()
	next.Version = 62
	next.Stations[1].Lat += 0.9
	next.Stations[2].Lon += 1.5 // moved: a new station
	m := systable.Merge(old, next)
	if m.Name(1) != "Alpha" || m.Name(13) != "Bravo" || m.Name(17) != "" || m.Version != 62 {
		t.Fatalf("%+v", m.Stations)
	}
	if next.Stations[0].Name != "" {
		t.Fatal("Merge changed its input")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		v, cur uint16
		want   bool
	}{{53, 52, true}, {52, 52, false}, {51, 52, false}, {0, 4095, true}, {4095, 0, false}, {2000, 100, true}} {
		if systable.Newer(c.v, c.cur) != c.want {
			t.Fatalf("Newer(%d, %d)", c.v, c.cur)
		}
	}
}

func TestStoreUpdatesFromTheAir(t *testing.T) {
	old := hfdlvec.Table()
	old.Version = 60
	old.Stations[1].Name = "Bravo"
	var saved *systable.Table
	s := systable.NewStore(old, func(t *systable.Table) { saved = t })
	ps := parts(t, 2)
	if tb, _ := s.Add(ps[0]); tb != nil {
		t.Fatal("one part made a table")
	}
	tb, err := s.Add(ps[1])
	if err != nil || tb == nil || saved != tb || s.Table() != tb || tb.Version != 61 || tb.Name(13) != "Bravo" {
		t.Fatalf("%v %+v", err, tb)
	}
	// the same version again changes nothing
	for _, p := range ps {
		if tb, _ := s.Add(p); tb != nil {
			t.Fatal("same version replaced the table")
		}
	}
	if f, ok := s.Table().FreqKHz(17, 2); !ok || f != 13303 {
		t.Fatal(f)
	}
	if st := s.Table().StationOfFreq(17916); st == nil || st.ID != 13 {
		t.Fatal("StationOfFreq")
	}
}

func TestSaveLoadJSON(t *testing.T) {
	want := hfdlvec.Table()
	want.Stations[0].Name = "Alpha"
	name := filepath.Join(testtmp.Dir(t), "systable.json")
	if err := want.Save(name); err != nil {
		t.Fatal(err)
	}
	got, err := systable.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	same(t, got, want)
}

const conf = `# a table in the libconfig-style text
version = 52;
stations = (
  {
    id = 1;
    name = "Alpha, Somewhere";
    lat = 37.5;
    lon = -122.25;
    frequencies = ( 21934.0, 17919.0, 13276.0 );
  },
  {
    id = 13; // comment
    name = "Bravo";
    lat = -17.75;
    lon = -63.125;
    frequencies = ( 21997.0, 17916.0 );
    extra = ( 1, 2 );
  } );
`

func TestLoadConf(t *testing.T) {
	name := filepath.Join(testtmp.Dir(t), "systable.conf")
	if err := os.WriteFile(name, []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	tb, err := systable.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	if tb.Version != 52 || len(tb.Stations) != 2 || tb.Name(1) != "Alpha, Somewhere" || tb.Station(13).FreqsKHz[1] != 17916 {
		t.Fatalf("%+v", tb)
	}
	if _, err := systable.ParseConf("version = 1; stations = ( { id = 0; lat = 0; lon = 0; frequencies = (5000.0); } );"); err == nil {
		t.Fatal("station 0 accepted")
	}
}

func TestValidate(t *testing.T) {
	bad := hfdlvec.Table()
	bad.Stations[0].FreqsKHz[1] = 30000
	if bad.Validate() == nil {
		t.Fatal("frequencies out of order accepted")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(hfdlvec.Table().Encode())
	f.Fuzz(func(t *testing.T, data []byte) { systable.Decode(1, data) })
}

func FuzzParseConf(f *testing.F) {
	f.Add(conf)
	f.Fuzz(func(t *testing.T, s string) { systable.ParseConf(s) })
}
