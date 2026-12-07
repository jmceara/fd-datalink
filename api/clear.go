package api

import "net/http"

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
	h.o.Logf("every stored message and alert was deleted")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
