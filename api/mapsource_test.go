package api

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/internal/pmtiles/pmtest"
)

var pngHeader = []byte("\x89PNG\r\n\x1a\n")

func tileSource(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.HasSuffix(r.URL.Path, "/9.png") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("a tile request must carry a User-Agent")
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(append(pngHeader, r.URL.Path...))
	}))
	t.Cleanup(s.Close)
	return s
}

func withMap(t *testing.T, m config.Map, o Options) http.Handler {
	t.Helper()
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Update(func(c *config.Config) error { c.Map = m; c.Web.Auth.Enabled = false; return nil }); err != nil {
		t.Fatal(err)
	}
	o.Config = cfg
	return New(o)
}

func TestTilesAreFetchedOnceAndCached(t *testing.T) {
	var hits atomic.Int32
	src := tileSource(t, &hits)
	h := withMap(t, config.Map{Source: "url", URL: src.URL + "/{z}/{x}/{y}.png"}, Options{Standalone: true, HTTPClient: src.Client()})
	for i := 0; i < 3; i++ {
		rec := call(t, h, "GET", "/api/map/tiles/3/2/5", "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Body.String(), string(pngHeader)) {
			t.Fatalf("%d %q", rec.Code, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Body.String(), "/3/2/5.png") {
			t.Fatalf("the tile address was not filled: %q", rec.Body.String())
		}
	}
	if hits.Load() != 1 {
		t.Errorf("source asked %d times, want 1", hits.Load())
	}
	st, _ := get[status](t, h, "/api/status")
	if st.Map.Source != "url" || !st.Map.Tiles || st.Map.Attribution != "" {
		t.Errorf("%+v", st.Map)
	}
}

func TestTileRequestsAreChecked(t *testing.T) {
	var hits atomic.Int32
	src := tileSource(t, &hits)
	h := withMap(t, config.Map{Source: "url", URL: src.URL + "/{z}/{x}/{y}.png"}, Options{Standalone: true, HTTPClient: src.Client()})
	for path, want := range map[string]int{
		"/api/map/tiles/2/4/0":      http.StatusBadRequest, // x outside the world at zoom 2
		"/api/map/tiles/20/0/0":     http.StatusBadRequest,
		"/api/map/tiles/a/0/0":      http.StatusBadRequest,
		"/api/map/tiles/2/-1/0":     http.StatusBadRequest,
		"/api/map/tiles/4/1/9":      http.StatusBadGateway, // the source answered 404
		"/api/map/tiles/4/1/10":     http.StatusOK,
		"/api/map/tiles/4/1/10.png": http.StatusOK,
	} {
		if got := call(t, h, "GET", path, "").Code; got != want {
			t.Errorf("%s = %d, want %d", path, got, want)
		}
	}
}

func TestNoTilesWhenTheBackgroundIsDrawn(t *testing.T) {
	h := withMap(t, config.Map{Source: "dark"}, Options{Standalone: true})
	if got := call(t, h, "GET", "/api/map/tiles/1/0/0", "").Code; got != http.StatusNotFound {
		t.Errorf("dark source = %d", got)
	}
	st, _ := get[status](t, h, "/api/status")
	if st.Map.Source != "dark" || st.Map.Tiles {
		t.Errorf("%+v", st.Map)
	}
}

func TestDefaultSourceFollowsHosting(t *testing.T) {
	for _, c := range []struct {
		name string
		o    Options
		want string
	}{
		{"standalone", Options{Standalone: true}, "osm"},
		{"hosted with a map", Options{HostMapURL: "https://host.example/{z}/{x}/{y}.png"}, "host"},
		{"hosted without a tile address", Options{}, "host"}, // the page asks the host to draw it
	} {
		st, _ := get[status](t, withMap(t, config.Map{}, c.o), "/api/status")
		if st.Map.Source != c.want {
			t.Errorf("%s: %q, want %q", c.name, st.Map.Source, c.want)
		}
		if c.want == "osm" && !strings.Contains(st.Map.Attribution, "OpenStreetMap") {
			t.Errorf("the OSM layer needs its attribution: %+v", st.Map)
		}
	}
}

// The provider's address lives in mapsource.go only: no other file of the module may name it.
func TestMapProviderAddressIsInOneFile(t *testing.T) {
	root := ".."
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if !strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, ".js") && !strings.HasSuffix(p, ".html") && !strings.HasSuffix(p, ".json") {
			return nil
		}
		if filepath.Base(p) == "mapsource.go" || filepath.Base(p) == "mapsource_test.go" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(strings.ToLower(string(b)), "tile.openstreetmap.org") {
			t.Errorf("%s names the tile provider", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTilesComeFromAPMTilesFile(t *testing.T) {
	file := filepath.Join(testtmp.Dir(t), "m.pmtiles")
	if err := pmtest.Write(file, []pmtest.Tile{{ID: 0, Data: []byte("\x89PNGworld")}}, pmtest.Options{Gzip: true, Metadata: `{"attribution":"Someone"}`, MaxZoom: 1}); err != nil {
		t.Fatal(err)
	}
	h := withMap(t, config.Map{Source: "pmtiles", File: file}, Options{Standalone: true})
	rec := call(t, h, "GET", "/api/map/tiles/0/0/0", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Body.String() != "\x89PNGworld" {
		t.Fatalf("%d %q", rec.Code, rec.Body)
	}
	if got := call(t, h, "GET", "/api/map/tiles/1/0/0", "").Code; got != http.StatusNotFound {
		t.Errorf("a tile the file lacks = %d", got)
	}
	s, _ := get[status](t, h, "/api/status")
	if s.Map.Source != "pmtiles" || !s.Map.Tiles || s.Map.Attribution != "Someone" || s.Map.MaxZoom != 1 || s.Map.Error != "" {
		t.Fatalf("%+v", s.Map)
	}
	if err := os.WriteFile(file, []byte("replaced by something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, _ = get[status](t, h, "/api/status"); s.Map.Tiles || s.Map.Error == "" {
		t.Fatalf("a damaged file must say why: %+v", s.Map)
	}
	if got := call(t, h, "GET", "/api/map/tiles/0/0/0", "").Code; got != http.StatusBadGateway {
		t.Errorf("damaged file = %d", got)
	}
}
