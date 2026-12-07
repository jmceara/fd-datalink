package api

import (
	"net/http"
	"time"
)

// clearData deletes every stored message and alert. The body must say so ({"confirm": true}): the request cannot
// be undone.
func (h *handler) clearData(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Confirm bool `json:"confirm"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !b.Confirm {
		writeError(w, http.StatusBadRequest, "confirm_required", `send {"confirm": true}`)
		return
	}
	if h.o.Engine == nil {
		writeError(w, http.StatusNotFound, "no_data", "this instance keeps no messages")
		return
	}
	if err := h.o.Engine.Clear(); err != nil {
		h.o.Logf("clear data: %v", err)
		writeError(w, http.StatusInternalServerError, "clear_failed", err.Error())
		return
	}
	h.forgetStats() // the statistics are kept for a while: they must not outlive what they counted
	h.o.Logf("every stored message and alert was deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// forgetStats drops the cached statistics.
func (h *handler) forgetStats() {
	h.statsC.mu.Lock()
	h.statsC.at = time.Time{}
	h.statsC.mu.Unlock()
	h.detailC.mu.Lock()
	h.detailC.at = time.Time{}
	h.detailC.mu.Unlock()
}
