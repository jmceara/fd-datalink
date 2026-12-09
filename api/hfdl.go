package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/jmceara/fd-datalink/hfdl/systable"
)

// HFDLBand is what the band planner learnt of one frequency at one UTC hour.
type HFDLBand struct {
	FreqHz int64     `json:"freq_hz"`
	Hour   int       `json:"hour"`
	PerMin float64   `json:"per_min"` // transmissions per minute heard, a running mean
	Dwells int       `json:"dwells"`
	Last   time.Time `json:"last,omitzero"`
}

// maxSystable bounds an uploaded system table (a real one is a few kB).
const maxSystable = 256 << 10

func (h *handler) hfdlRoutes() {
	h.mux.HandleFunc("GET /api/hfdl", h.hfdl)
	h.mux.HandleFunc("PUT /api/hfdl/systable", h.putSystable)
}

type hfdlJSON struct {
	// Table is the ground station table in force; null when none was loaded or heard.
	Table *systable.Table `json:"table"`
	// Aircraft is how many aircraft addresses the cache holds.
	Aircraft int        `json:"aircraft"`
	Bands    []HFDLBand `json:"bands"`
}

// hfdl lists the ground station table, the aircraft cache size and what the band planner learnt.
func (h *handler) hfdl(w http.ResponseWriter, r *http.Request) {
	out := hfdlJSON{Bands: []HFDLBand{}}
	if h.o.Engine != nil {
		out.Table, out.Aircraft = h.o.Engine.HFDLTable(), h.o.Engine.HFDLAircraft()
	}
	if h.o.HFDLBands != nil {
		if b := h.o.HFDLBands(); b != nil {
			out.Bands = b
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// putSystable replaces the ground station table with an uploaded file, sent as {"content": "<the file>"} (the
// JSON this program writes, or the libconfig-style text other decoders keep). It is kept in its file and used at once.
func (h *handler) putSystable(w http.ResponseWriter, r *http.Request) {
	if h.o.Demo || h.o.SetHFDLTable == nil {
		writeError(w, http.StatusNotFound, "no_engine", "this instance receives nothing")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSystable)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "send {\"content\": the file}, at most 256 kB")
		return
	}
	t, err := systable.Parse([]byte(body.Content))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_systable", err.Error())
		return
	}
	if err := h.o.SetHFDLTable(t); err != nil {
		h.o.Logf("hfdl: system table upload: %v", err)
		writeError(w, http.StatusInternalServerError, "save_failed", "the table could not be written")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"version": int(t.Version), "stations": len(t.Stations)})
}
