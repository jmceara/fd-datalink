package api

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/config"
)

func ptr(v float64) *float64 { return &v }

// hostedConfig is a memory document with a station of its own (its region included).
func hostedConfig(t *testing.T) *config.Manager {
	t.Helper()
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Update(func(c *config.Config) error {
		c.Station = config.Station{ID: "OWN-ID", Region: "eu", Lat: ptr(48.1), Lon: ptr(11.5)}
		c.Web.Auth.Enabled = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// The host's station replaces the configuration's identifier and position everywhere the page reads them; the region
// stays this receiver's, and a save from the page cannot change what the host provides.
func TestHostStationReplacesTheConfiguredOne(t *testing.T) {
	cfg := hostedConfig(t)
	h, _, _ := live(t, 0, func(o *Options) {
		o.Config = cfg
		o.HostStation = &HostStation{ID: "HOST-ID", Lat: ptr(-23.4), Lon: ptr(-46.5)}
	})
	s, _ := get[status](t, h, "/api/status")
	if !slices.Contains(s.Managed, "station") || s.Station == nil || s.Station.Lat != -23.4 || s.Station.Lon != -46.5 {
		t.Fatalf("status: %+v %+v", s.Managed, s.Station)
	}
	c, _ := get[config.Config](t, h, "/api/config")
	if c.Station.ID != "HOST-ID" || *c.Station.Lat != -23.4 || *c.Station.Lon != -46.5 || c.Station.Region != "eu" {
		t.Fatalf("config: %+v", c.Station)
	}
	// the page sends the station back with a new region and an edited identifier: the region is taken, the rest is the host's
	rec := call(t, h, "PUT", "/api/config", `{"station":{"id":"TYPED","region":"sa","lat":1,"lon":2}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	st := cfg.Current().Station
	if st.Region != "sa" || st.ID != "HOST-ID" || *st.Lat != -23.4 || *st.Lon != -46.5 {
		t.Fatalf("saved: %+v", st)
	}
	if !strings.Contains(rec.Body.String(), `"HOST-ID"`) {
		t.Errorf("the answer must show the host's station: %s", rec.Body)
	}
}

// Without a region the suggestions follow the host's position, not the configuration's.
func TestHostStationPositionChoosesTheRegion(t *testing.T) {
	cfg, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Update(func(c *config.Config) error { c.Station = config.Station{Lat: ptr(48.1), Lon: ptr(11.5)}; return nil }); err != nil {
		t.Fatal(err)
	}
	h, _, _ := live(t, 0, func(o *Options) {
		o.Config = cfg
		o.HostStation = &HostStation{Lat: ptr(-23.4), Lon: ptr(-46.5)}
	})
	r, _ := get[struct {
		Region string `json:"region"`
	}](t, h, "/api/frequencies")
	if r.Region != "sa" {
		t.Fatalf("region %q, want the host position's (sa)", r.Region)
	}
}

// Without a host station nothing changes: the configuration's station is the one in force and "station" is not managed.
func TestNoHostStationKeepsTheConfiguredOne(t *testing.T) {
	cfg := hostedConfig(t)
	h, _, _ := live(t, 0, func(o *Options) { o.Config = cfg })
	s, _ := get[status](t, h, "/api/status")
	if slices.Contains(s.Managed, "station") || s.Station == nil || s.Station.Lat != 48.1 {
		t.Fatalf("%+v %+v", s.Managed, s.Station)
	}
	if rec := call(t, h, "PUT", "/api/config", `{"station":{"id":"NEW","lat":1,"lon":2}}`); rec.Code != http.StatusOK || cfg.Current().Station.ID != "NEW" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A host that manages the map: its map is the background whatever the configuration chose, and the section cannot be changed.
func TestManagedMapIsTheHosts(t *testing.T) {
	h := withMap(t, config.Map{Source: "osm"}, Options{Managed: []string{"map"}, HostMapURL: "https://host.example/{z}/{x}/{y}.png"})
	st, _ := get[status](t, h, "/api/status")
	if st.Map.Source != "host" || !slices.Contains(st.Managed, "map") {
		t.Fatalf("%+v %+v", st.Map, st.Managed)
	}
	if rec := call(t, h, "PUT", "/api/config", `{"map":{"source":"dark"}}`); rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
