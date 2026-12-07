package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClearDataAsksForConfirmationAndNeedsData(t *testing.T) {
	h := New(Options{})
	for body, want := range map[string]int{`{}`: http.StatusBadRequest, `{"confirm":true}`: http.StatusNotFound} {
		req := httptest.NewRequest(http.MethodPost, "/api/data/clear", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}
