package api

import (
	lru "container/list"
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/internal/pmtiles"
)

// This file is the only place that names a map provider. The page never contacts one: it asks this server for tiles
// (GET /api/map/tiles/{z}/{x}/{y}), which fetches them from the chosen source, so the page keeps its strict content
// policy and the provider sees the server, not the reader. A test keeps the address out of every other file.

// osmTemplate is the standard OpenStreetMap layer (tile usage policy: a clear User-Agent, caching, attribution).
const osmTemplate = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// osmAttribution must be shown wherever the OSM layer is.
const osmAttribution = "© OpenStreetMap contributors"

var errNotATile = errors.New("the tile source did not return a tile")

func (h *handler) client() *http.Client {
	if h.o.HTTPClient != nil {
		return h.o.HTTPClient
	}
	return http.DefaultClient
}

const (
	maxTileZoom   = 19
	maxTileBytes  = 1 << 20
	tileCacheSize = 512
	tileTTL       = 6 * time.Hour
	tileTimeout   = 10 * time.Second
)

type mapStatus struct {
	// Source is the one in use: osm, dark, url, pmtiles or host.
	Source string `json:"source"`
	// Tiles is true when /api/map/tiles answers; false means the drawn background.
	Tiles       bool   `json:"tiles"`
	Attribution string `json:"attribution,omitempty"`
	// MaxZoom is the deepest zoom the source holds, when it is known: the page enlarges those tiles beyond it.
	MaxZoom int `json:"max_zoom,omitempty"`
	// Error says why the chosen archive cannot be shown (the page draws its own background then).
	Error string `json:"error,omitempty"`
}

type stationPos struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// mapSource resolves the chosen source to its tile template ("" for none).
func (h *handler) mapSource() (source, template string) {
	c := h.o.Config.Current().Map
	source = c.Source
	if h.isManaged("map") {
		source = "host" // the host provides the map: its background, whatever the section says
	}
	if source == "" {
		switch {
		case h.o.Standalone:
			source = "osm"
		default:
			source = "host" // hosted: the map of the host; no outside service unless the operator chose one
		}
	}
	switch source {
	case "osm":
		return source, osmTemplate
	case "url":
		return source, c.URL
	case "pmtiles":
		return source, "" // read from the file, not fetched
	case "host":
		// Without a tile address the page asks the host to draw it (a vector map has no tiles to fetch).
		if h.o.Standalone {
			return "dark", ""
		}
		return source, h.o.HostMapURL
	}
	return "dark", ""
}

func (h *handler) mapStatus() mapStatus {
	src, tpl := h.mapSource()
	st := mapStatus{Source: src, Tiles: tpl != "" && !h.o.Demo}
	if (src == "osm" || tpl == osmTemplate) && st.Tiles {
		st.Attribution = osmAttribution
	}
	if src == "pmtiles" && !h.o.Demo {
		a, err := h.archive()
		if err != nil {
			st.Error = err.Error()
		} else {
			st.Tiles, st.Attribution, st.MaxZoom = true, a.Attribution, a.MaxZoom
		}
	}
	return st
}

type tileEntry struct {
	key     string
	body    []byte
	ctype   string
	expires time.Time
}

// tileCache is a small in-memory LRU: tiles are never written to disk (small SD cards).
type tileCache struct {
	mu    sync.Mutex
	order *lru.List
	items map[string]*lru.Element
}

func (c *tileCache) get(key string, now time.Time) (tileEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return tileEntry{}, false
	}
	e := el.Value.(tileEntry)
	if now.After(e.expires) {
		c.order.Remove(el)
		delete(c.items, key)
		return tileEntry{}, false
	}
	c.order.MoveToFront(el)
	return e, true
}

func (c *tileCache) put(e tileEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items, c.order = map[string]*lru.Element{}, lru.New()
	}
	if el, ok := c.items[e.key]; ok {
		c.order.Remove(el)
	}
	c.items[e.key] = c.order.PushFront(e)
	for c.order.Len() > tileCacheSize {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(tileEntry).key)
	}
}

func (h *handler) mapRoutes() {
	h.mux.HandleFunc("GET /api/map/tiles/{z}/{x}/{y}", h.tile)
}

func (h *handler) tile(w http.ResponseWriter, r *http.Request) {
	z, errZ := strconv.Atoi(r.PathValue("z"))
	x, errX := strconv.Atoi(r.PathValue("x"))
	y, errY := strconv.Atoi(strings.TrimSuffix(r.PathValue("y"), ".png"))
	if errZ != nil || errX != nil || errY != nil || z < 0 || z > maxTileZoom || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		writeError(w, http.StatusBadRequest, "bad_tile", "z, x and y must be a tile of the world")
		return
	}
	src, tpl := h.mapSource()
	if src == "pmtiles" && !h.o.Demo {
		h.archiveTile(w, z, x, y)
		return
	}
	if tpl == "" || h.o.Demo {
		writeError(w, http.StatusNotFound, "no_tiles", "this instance draws its own background")
		return
	}
	url := strings.NewReplacer("{z}", strconv.Itoa(z), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y)).Replace(tpl)
	now := h.o.Now()
	e, ok := h.tiles.get(url, now)
	if !ok {
		var err error
		if e, err = h.fetchTile(r.Context(), url, now); err != nil {
			writeError(w, http.StatusBadGateway, "tile_unavailable", "the tile source did not answer")
			return
		}
		h.tiles.put(e)
	}
	w.Header().Set("Content-Type", e.ctype)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(e.body)
}

// archive returns the chosen PMTiles file, read again when the choice or the file changed.
func (h *handler) archive() (*pmtiles.Archive, error) {
	path := h.o.Config.Current().Map.File
	if p := h.o.Config.Path(); p != "" && !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(p), path)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if a := h.maps; a != nil && a.Path() == path && !a.Changed() {
		return a, nil
	}
	a, err := pmtiles.Open(path)
	h.maps = a // nil after an error: the next request tries again
	return a, err
}

func (h *handler) archiveTile(w http.ResponseWriter, z, x, y int) {
	a, err := h.archive()
	var body []byte
	if err == nil {
		body, err = a.Tile(z, x, y)
	}
	switch {
	case errors.Is(err, pmtiles.ErrNotFound):
		writeError(w, http.StatusNotFound, "no_tiles", "the archive has no such tile")
	case err != nil:
		h.o.Logf("map archive: %v", err)
		writeError(w, http.StatusBadGateway, "tile_unavailable", "the map archive cannot be read")
	default:
		w.Header().Set("Content-Type", a.ContentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(body) // not cached by the browser: reading the file again is cheap and the file may change
	}
}

func (h *handler) fetchTile(ctx context.Context, url string, now time.Time) (tileEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, tileTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return tileEntry{}, err
	}
	req.Header.Set("User-Agent", "FD-Datalink/"+h.o.Version+" (map tile proxy)")
	resp, err := h.client().Do(req)
	if err != nil {
		return tileEntry{}, err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || !(strings.HasPrefix(ct, "image/png") || strings.HasPrefix(ct, "image/jpeg") || strings.HasPrefix(ct, "image/webp")) {
		return tileEntry{}, errNotATile
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTileBytes+1))
	if err != nil || len(body) > maxTileBytes {
		return tileEntry{}, errNotATile
	}
	return tileEntry{key: url, body: body, ctype: ct, expires: now.Add(tileTTL)}, nil
}
