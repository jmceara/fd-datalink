package api

import (
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/counters"
)

// The statistics counters (package counters): what was counted in a period, and the reset of one family.
//
//	GET  api/counters?from=&to=[&series=hour|day|month]   from and to in RFC 3339; answered from a cache of 30 s
//	POST api/counters/reset {"family":"totals|mode|quality|labels|operators|all","confirm":"RESET"}

const (
	countersTTL     = 30 * time.Second
	countersEntries = 16
	countersTop     = 10
	maxPeriod       = 20 * 366 * 24 * time.Hour
)

type countersCache struct {
	mu      sync.Mutex
	entries map[string]countersEntry
}

type countersEntry struct {
	at   time.Time
	data countersJSON
}

type countersJSON struct {
	From        time.Time             `json:"from"`
	To          time.Time             `json:"to"`
	Start       *time.Time            `json:"start"`
	Since       map[string]*time.Time `json:"since"`
	HourlySince *time.Time            `json:"hourly_since"`
	Totals      map[string]int64      `json:"totals"`
	Mode        map[string]int64      `json:"mode"`
	Quality     map[string]int64      `json:"quality"`
	Labels      []countItem           `json:"labels"`
	Operators   []countItem           `json:"operators"`
	Series      []seriesPoint         `json:"series,omitempty"`
}

type seriesPoint struct {
	Time     time.Time `json:"time"`
	Messages int64     `json:"messages"`
}

func (h *handler) countersRoutes() {
	h.mux.HandleFunc("GET /api/counters", h.counters)
	h.mux.HandleFunc("POST /api/counters/reset", h.resetCounters)
}

func (h *handler) needCounters(w http.ResponseWriter) bool {
	if h.o.Counters == nil {
		writeError(w, http.StatusNotFound, "no_counters", "this instance keeps no counters")
		return false
	}
	return true
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func (h *handler) counters(w http.ResponseWriter, r *http.Request) {
	if !h.needCounters(w) {
		return
	}
	q := r.URL.Query()
	from, err1 := time.Parse(time.RFC3339, q.Get("from"))
	to, err2 := time.Parse(time.RFC3339, q.Get("to"))
	if err1 != nil || err2 != nil || !to.After(from) || to.Sub(from) > maxPeriod {
		writeError(w, http.StatusBadRequest, "bad_period", "from and to must be RFC 3339 times, from before to, at most 20 years apart")
		return
	}
	step := q.Get("series")
	if step != "" && step != "hour" && step != "day" && step != "month" {
		writeError(w, http.StatusBadRequest, "bad_series", "series must be hour, day or month")
		return
	}
	key := from.UTC().Format(time.RFC3339) + "|" + to.UTC().Format(time.RFC3339) + "|" + step
	c := &h.cntC
	c.mu.Lock()
	defer c.mu.Unlock()
	now := h.o.Now()
	if e, ok := c.entries[key]; ok && now.Sub(e.at) < countersTTL && !now.Before(e.at) {
		writeJSON(w, http.StatusOK, e.data)
		return
	}
	res, err := h.o.Counters.Query(from, to, step)
	if err != nil {
		h.storeError(w, err)
		return
	}
	d := countersJSON{From: from.UTC(), To: to.UTC(), Start: timePtr(res.Start), HourlySince: timePtr(res.HourlySince), Since: map[string]*time.Time{},
		Totals: res.Counts[counters.Totals], Mode: res.Counts[counters.Mode], Quality: res.Counts[counters.Quality],
		Labels: topOf(res.Counts[counters.Labels]), Operators: topOf(res.Counts[counters.Operators])}
	for f, t := range res.Since {
		d.Since[f] = timePtr(t)
	}
	for _, k := range []string{"messages", "downlink", "uplink", "positions", "alerts"} {
		d.Totals[k] += 0 // every key is present, zero included
	}
	for _, k := range []string{"acars", "vdl2", "hfdl"} {
		d.Mode[k] += 0
	}
	for _, k := range []string{"crc_ok", "corrected", "lost", "duplicates"} {
		d.Quality[k] += 0
	}
	if res.Series != nil {
		d.Series = make([]seriesPoint, 0, len(res.Series))
		for _, p := range res.Series {
			d.Series = append(d.Series, seriesPoint{p.Time, p.N})
		}
	}
	if c.entries == nil || len(c.entries) >= countersEntries {
		c.entries = map[string]countersEntry{}
	}
	c.entries[key] = countersEntry{now, d}
	writeJSON(w, http.StatusOK, d)
}

// topOf returns the countersTop largest counts, largest first (ties by name).
func topOf(m map[string]int64) []countItem {
	out := make([]countItem, 0, len(m))
	for k, v := range m {
		out = append(out, countItem{k, int(v)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > countersTop {
		out = out[:countersTop]
	}
	return out
}

// resetConfirm is the word the operator types; the page sends it, so a request made by mistake resets nothing.
const resetConfirm = "RESET"

func (h *handler) resetCounters(w http.ResponseWriter, r *http.Request) {
	if !h.needCounters(w) {
		return
	}
	var in struct {
		Family  string `json:"family"`
		Confirm string `json:"confirm"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Confirm != resetConfirm {
		writeError(w, http.StatusBadRequest, "confirm", "type RESET to confirm")
		return
	}
	at, err := h.o.Counters.Reset(in.Family)
	if errors.Is(err, counters.ErrFamily) {
		writeError(w, http.StatusBadRequest, "bad_family", "family must be totals, mode, quality, labels, operators or all")
		return
	}
	if err != nil {
		h.storeError(w, err)
		return
	}
	h.cntC.mu.Lock()
	h.cntC.entries = nil // the cached answers counted what is gone
	h.cntC.mu.Unlock()
	h.o.Logf("counters: %s reset", in.Family)
	writeJSON(w, http.StatusOK, map[string]any{"family": in.Family, "since": at.UTC()})
}
