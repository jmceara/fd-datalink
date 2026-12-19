package pmtiles

import (
	"errors"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmceara/fd-datalink/internal/pmtiles/pmtest"
)

func TestTileID_FollowsTheSpecification(t *testing.T) {
	for _, c := range []struct {
		z       int
		x, y, w uint64
	}{{0, 0, 0, 0}, {1, 0, 0, 1}, {1, 0, 1, 2}, {1, 1, 1, 3}, {1, 1, 0, 4}, {2, 0, 0, 5}, {12, 3423, 1763, 19078479}} {
		if got := tileID(c.z, c.x, c.y); got != c.w {
			t.Errorf("%d/%d/%d = %d, want %d", c.z, c.x, c.y, got, c.w)
		}
	}
}

func TestTilesAreRead(t *testing.T) {
	for _, o := range []pmtest.Options{{}, {Gzip: true}, {Gzip: true, Leaf: true}, {Leaf: true, Type: 3}} {
		o.MaxZoom, o.Metadata = 2, `{"attribution":"<a href=\"x\">&copy; Someone</a>"}`
		p := filepath.Join(testtmp.Dir(t), "m.pmtiles")
		if err := pmtest.Write(p, []pmtest.Tile{{ID: 0, Data: []byte("world")}, {ID: 1, Data: []byte("nw")}, {ID: 3, Data: []byte("se")}, {ID: 5, Data: []byte("z2")}}, o); err != nil {
			t.Fatal(err)
		}
		a, err := Open(p)
		if err != nil {
			t.Fatalf("%+v: %v", o, err)
		}
		if a.Attribution != "© Someone" || a.MaxZoom != 2 || a.Changed() {
			t.Errorf("%q %d", a.Attribution, a.MaxZoom)
		}
		for _, c := range []struct {
			z, x, y int
			want    string
		}{{0, 0, 0, "world"}, {1, 0, 0, "nw"}, {1, 1, 1, "se"}, {2, 0, 0, "z2"}} {
			if b, err := a.Tile(c.z, c.x, c.y); err != nil || string(b) != c.want {
				t.Errorf("%+v tile %d/%d/%d = %q %v", o, c.z, c.x, c.y, b, err)
			}
		}
		for _, c := range [][3]int{{1, 0, 1}, {2, 3, 3}, {3, 0, 0}} {
			if _, err := a.Tile(c[0], c[1], c[2]); !errors.Is(err, ErrNotFound) {
				t.Errorf("missing tile %v: %v", c, err)
			}
		}
	}
}

func TestOpenRefusesWhatItCannotShow(t *testing.T) {
	dir := testtmp.Dir(t)
	v := filepath.Join(dir, "v.pmtiles")
	if err := pmtest.Write(v, nil, pmtest.Options{Type: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(v); !errors.Is(err, ErrVector) {
		t.Errorf("vector: %v", err)
	}
	junk := filepath.Join(dir, "junk")
	os.WriteFile(junk, []byte("not a map"), 0o644)
	if _, err := Open(junk); !errors.Is(err, ErrFormat) {
		t.Errorf("junk: %v", err)
	}
	if _, err := Open(filepath.Join(dir, "none")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("absent: %v", err)
	}
}

// A damaged archive must give an error, never a crash.
func FuzzOpen(f *testing.F) {
	p := filepath.Join(testtmp.Dir(f), "s.pmtiles")
	pmtest.Write(p, []pmtest.Tile{{ID: 0, Data: []byte("world")}}, pmtest.Options{Gzip: true, Leaf: true})
	seed, _ := os.ReadFile(p)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, b []byte) {
		p := filepath.Join(testtmp.Dir(t), "f.pmtiles")
		os.WriteFile(p, b, 0o644)
		if a, err := Open(p); err == nil {
			a.Tile(a.MinZoom, 0, 0)
		}
	})
}
