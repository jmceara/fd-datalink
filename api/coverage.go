package api

import (
	"net/http"
	"strconv"

	"github.com/jmceara/fd-datalink/engine"
)

// Propagation and reach, answered from the aggregators in memory (engine.Coverage), never from the store:
//
//	GET api/hfdl/propagation?days=N   ground station x band x UTC hour, summed over the last N days (1..31, default 7)
//	GET api/coverage/polar?mode=&days=N   VHF reach by 10 degree sector and altitude band (mode acars, vdl2 or all)

func (h *handler) coverageRoutes() {
	h.mux.HandleFunc("GET /api/hfdl/propagation", h.hfdlPropagation)
	h.mux.HandleFunc("GET /api/coverage/polar", h.coveragePolar)
}

// coverage is the aggregator, or nil after answering 404 when this instance keeps none.
func (h *handler) coverage(w http.ResponseWriter) *engine.Coverage {
	if h.o.Engine == nil || h.o.Engine.Coverage() == nil {
		writeError(w, http.StatusNotFound, "no_coverage", "this instance keeps no coverage statistics")
		return nil
	}
	return h.o.Engine.Coverage()
}

// daysParam reads ?days= (default def, 1..engine.CoverageDays).
func daysParam(w http.ResponseWriter, r *http.Request, def int) (int, bool) {
	v := r.URL.Query().Get("days")
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > engine.CoverageDays {
		writeError(w, http.StatusBadRequest, "bad_days", "days must be a whole number from 1 to "+strconv.Itoa(engine.CoverageDays))
		return 0, false
	}
	return n, true
}

type propagationJSON struct {
	Days  int               `json:"days"`
	Cells []engine.PropCell `json:"cells"`
}

func (h *handler) hfdlPropagation(w http.ResponseWriter, r *http.Request) {
	cv := h.coverage(w)
	if cv == nil {
		return
	}
	days, ok := daysParam(w, r, 7)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, propagationJSON{Days: days, Cells: cv.Propagation(days)})
}

type polarJSON struct {
	Mode    string               `json:"mode"`
	Days    int                  `json:"days"`
	MaxKm   int                  `json:"limit_km"`
	Station *[2]float64          `json:"station,omitempty"`
	AltFt   []int                `json:"alt_from_ft"`
	Sectors []engine.PolarSector `json:"sectors"`
}

func (h *handler) coveragePolar(w http.ResponseWriter, r *http.Request) {
	cv := h.coverage(w)
	if cv == nil {
		return
	}
	mode := r.URL.Query().Get("mode")
	switch mode {
	case "", "all":
		mode = "all"
	case "acars", "vdl2":
	default:
		writeError(w, http.StatusBadRequest, "bad_mode", "mode must be acars, vdl2 or all")
		return
	}
	days, ok := daysParam(w, r, 30)
	if !ok {
		return
	}
	filter := mode
	if mode == "all" {
		filter = ""
	}
	p := cv.Polar(filter, days)
	out := polarJSON{Mode: mode, Days: days, MaxKm: engine.MaxVHFKm, AltFt: []int{0, 10000, 20000, 30000, 40000}, Sectors: p.Sectors}
	if p.HasStation {
		out.Station = &[2]float64{p.Lat, p.Lon}
	}
	writeJSON(w, http.StatusOK, out)
}
