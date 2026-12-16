package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/engine"
)

// The failed-frame captures on disk (diagnostics.failed_iq): the list, one file, a zip of a selection, and a
// deletion. Not polled: the operator asks for them.

func (h *handler) failCapRoutes() {
	h.mux.HandleFunc("GET /api/failed-iq", h.failedList)
	h.mux.HandleFunc("GET /api/failed-iq/file", h.failedFile)
	h.mux.HandleFunc("GET /api/failed-iq.zip", h.failedZip)
	h.mux.HandleFunc("DELETE /api/failed-iq", h.failedDelete)
}

// failCap is the capture, or nil after answering 404 when this instance has none.
func (h *handler) failCap(w http.ResponseWriter) *engine.FailCap {
	if h.o.Engine == nil || h.o.Engine.FailCap() == nil {
		writeError(w, http.StatusNotFound, "no_failed_iq", "this instance keeps no failed-frame captures")
		return nil
	}
	return h.o.Engine.FailCap()
}

// failFilter reads mode, channel, from and to (RFC 3339) from the query.
func failFilter(w http.ResponseWriter, r *http.Request) (engine.FailFilter, bool) {
	q := r.URL.Query()
	f := engine.FailFilter{Mode: q.Get("mode"), Channel: q.Get("channel")}
	for _, p := range []struct {
		key string
		to  *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(p.key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				writeError(w, http.StatusBadRequest, "bad_"+p.key, p.key+" must be an RFC 3339 time")
				return f, false
			}
			*p.to = t
		}
	}
	return f, true
}

// Page sizes of the list.
const (
	failedPage    = 100
	failedPageMax = 1000
)

func (h *handler) failedList(w http.ResponseWriter, r *http.Request) {
	fc := h.failCap(w)
	if fc == nil {
		return
	}
	flt, ok := failFilter(w, r)
	if !ok {
		return
	}
	offset, limit := 0, failedPage
	if v := r.URL.Query().Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad_offset", "offset must be 0 or more")
			return
		}
		offset = n
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > failedPageMax {
			writeError(w, http.StatusBadRequest, "bad_limit", "limit must be within 1..1000")
			return
		}
		limit = n
	}
	all := fc.List(flt)
	items := all[min(offset, len(all)):min(offset+limit, len(all))]
	if items == nil {
		items = []engine.FailedFile{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(all), "offset": offset, "limit": limit,
		"stats": fc.Stats()})
}

// failedFile downloads one capture (?path= from the list) or its sidecar (the same path with .json).
func (h *handler) failedFile(w http.ResponseWriter, r *http.Request) {
	fc := h.failCap(w)
	if fc == nil {
		return
	}
	path, err := fc.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_path", "path must be a capture listed by GET /api/failed-iq")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeError(w, http.StatusNotFound, "not_found", "no such capture")
			return
		}
		writeError(w, http.StatusInternalServerError, "open_failed", err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "not_found", "no such capture")
		return
	}
	ct := "application/octet-stream"
	if strings.EqualFold(filepath.Ext(path), ".json") {
		ct = "application/json"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
}

// failedZip sends the captures the filter selects as one zip, written while it is sent.
func (h *handler) failedZip(w http.ResponseWriter, r *http.Request) {
	fc := h.failCap(w)
	if fc == nil {
		return
	}
	flt, ok := failFilter(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="failed-iq.zip"`)
	if _, err := fc.WriteZip(r.Context(), w, flt); err != nil && r.Context().Err() == nil {
		h.o.Logf("failed-frame captures: zip: %v", err) // the headers are gone: the archive arrives cut
	}
}

// failedDelete removes every capture. The body must say so ({"confirm": true}): it cannot be undone.
func (h *handler) failedDelete(w http.ResponseWriter, r *http.Request) {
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
	fc := h.failCap(w)
	if fc == nil {
		return
	}
	n, err := fc.DeleteAll()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "delete_failed", err.Error())
		return
	}
	h.o.Logf("%d failed-frame captures were deleted", n)
	writeJSON(w, http.StatusOK, map[string]int{"removed": n})
}
