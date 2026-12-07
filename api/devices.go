package api

import "net/http"

// DetectedDevice is one local receiver the device manager found.
type DetectedDevice struct {
	Key    string `json:"key"`
	Driver string `json:"driver"`
	ID     string `json:"id"`
	Serial string `json:"serial,omitempty"`
	Name   string `json:"name,omitempty"`
	Tuner  string `json:"tuner,omitempty"`
	// State is "detected", "connecting", "running", "reconnecting", "lost" or "busy".
	State     string `json:"state"`
	Owner     string `json:"owner,omitempty"`
	External  bool   `json:"external,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

func (h *handler) deviceRoutes() {
	h.mux.HandleFunc("GET /api/devices", h.detected)
	h.mux.HandleFunc("POST /api/devices/rescan", h.rescan)
}

// detected is polled: it answers from the manager's table.
func (h *handler) detected(w http.ResponseWriter, r *http.Request) {
	if h.o.Demo || h.o.Detected == nil {
		http.NotFound(w, r)
		return
	}
	list := h.o.Detected()
	if list == nil {
		list = []DetectedDevice{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"detected": list})
}

// rescan asks for a discovery pass; the next list shows its result.
func (h *handler) rescan(w http.ResponseWriter, r *http.Request) {
	if h.o.Demo || h.o.Rescan == nil {
		http.NotFound(w, r)
		return
	}
	h.o.Rescan()
	w.WriteHeader(http.StatusAccepted)
}
