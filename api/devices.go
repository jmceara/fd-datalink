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
	// Index is the library's number of a local dongle (what rtl_eeprom -d takes); with Serial it names the unit.
	Index int `json:"index"`
	// State is "detected", "connecting", "running", "reconnecting", "lost" or "busy".
	State     string `json:"state"`
	Owner     string `json:"owner,omitempty"`
	External  bool   `json:"external,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

func (h *handler) deviceRoutes() {
	h.mux.HandleFunc("GET /api/devices", h.detected)
	h.mux.HandleFunc("POST /api/devices/rescan", h.rescan)
	h.mux.HandleFunc("GET /api/devices/identity/status", h.identity)
	for _, a := range []string{"check", "apply", "verify"} { // listed one by one: a wildcard would clash with {id}/calibrate
		h.mux.HandleFunc("POST /api/devices/identity/"+a, h.identity)
	}
}

// identity serves devices/identity/{status,check,apply,verify}: renaming a dongle's identity (its EEPROM serial), the
// SDR library's eeprom service. Without a manager (demo) there is nothing to rename.
func (h *handler) identity(w http.ResponseWriter, r *http.Request) {
	if h.o.Demo || h.o.Identity == nil {
		http.NotFound(w, r)
		return
	}
	http.StripPrefix("/api/devices/identity", h.o.Identity.Handler()).ServeHTTP(w, r)
}

// detected is polled: it answers from the manager's table.
func (h *handler) detected(w http.ResponseWriter, r *http.Request) {
	if h.o.Demo || h.o.Detected == nil {
		http.NotFound(w, r)
		return
	}
	if h.o.Identity != nil {
		h.o.Identity.Reconcile() // a renamed dongle that came back with its new serial: the configuration follows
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
