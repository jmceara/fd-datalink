package api

import (
	lru "container/list"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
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
	// Source is the one in use: osm, dark, url or host.
	Source string `json:"source"`
	// Tiles is true when /api/map/tiles answers; false means the drawn background.
	Tiles       bool   `json:"tiles"`
	Attribution string `json:"attribution,omitempty"`
}

type stationPos struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// mapSource resolves the chosen source to its tile template ("" for none).
func (h *handler) mapSource() (source, template string) {
	c := h.o.Config.Current().Map
	source = c.Source
	if source == "" {
		switch {
		case h.o.Standalone:
			source = "osm"
		case h.o.HostMapURL != "":
			source = "host"
		default:
			source = "dark" // hosted without a host map: no outside service unless the operator chose one
		}
	}
	switch source {
	case "osm":
		return source, osmTemplate
	case "url":
		return source, c.URL
	case "host":
		if h.o.HostMapURL == "" {
			return "dark", ""
		}
		return source, h.o.HostMapURL
	}
	return "dark", ""
}

func (h *handler) mapStatus() mapStatus {
	src, tpl := h.mapSource()
	st := mapStatus{Source: src, Tiles: tpl != "" && !h.o.Demo}
	if src == "osm" && st.Tiles {
		st.Attribution = osmAttribution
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
	_, tpl := h.mapSource()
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
