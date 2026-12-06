package api

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-sdr/plotkit"
)

func call(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWithoutDemoEverythingIsEmpty(t *testing.T) {
	h := New(Options{})
	var s status
	rec := call(t, h, "GET", "/api/status", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || s.Demo || s.Live || len(s.Engine.Devices) != 0 || len(s.Engine.Channels) != 0 {
		t.Fatalf("%v %s", err, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"devices":[]`) {
		t.Errorf("the lists must be arrays: %s", rec.Body)
	}
	if got := call(t, h, "GET", "/api/demo", "").Code; got != http.StatusNotFound {
		t.Errorf("demo document = %d, want 404", got)
	}
	if got := call(t, h, "GET", "/api/channels", "").Body.String(); strings.TrimSpace(got) != `{"items":[]}` {
		t.Errorf("channels = %s", got)
	}
	if got := call(t, h, "GET", "/api/ws/spectrum?device=dongle1", "").Code; got != http.StatusNotFound {
		t.Errorf("spectrum without a dongle = %d, want 404", got)
	}
}

func TestDemoAnswers(t *testing.T) {
	h := New(Options{Demo: true})
	var s status
	rec := call(t, h, "GET", "/api/status", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || !s.Demo || len(s.Engine.Devices) != 2 || len(s.Engine.Channels) != 4 {
		t.Fatalf("%v %s", err, rec.Body)
	}
	if rec := call(t, h, "GET", "/api/demo", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"fictional": true`) {
		t.Errorf("demo = %d", rec.Code)
	}
	if rec := call(t, h, "PUT", "/api/channels/acars-131550", `{"advanced":{"bandwidth_hz":9000}}`); rec.Code != http.StatusNoContent {
		t.Fatalf("put channel = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/api/channels", ""); !strings.Contains(rec.Body.String(), `"bandwidth_hz":9000`) {
		t.Errorf("the width was not kept: %s", rec.Body)
	}
	if got := call(t, h, "PUT", "/api/channels/voice-130300", `{}`).Code; got != http.StatusNotFound {
		t.Errorf("a voice channel is not ours: %d", got)
	}
}

func TestConfigKeepsTheDisplayLevels(t *testing.T) {
	h := New(Options{})
	if rec := call(t, h, "PUT", "/api/config", `{"display":{"levels":"manual","spectrum_top_db":-20}}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "GET", "/api/config", ""); !strings.Contains(rec.Body.String(), `"spectrum_top_db":-20`) {
		t.Errorf("not kept: %s", rec.Body)
	}
	if rec := call(t, h, "PUT", "/api/config", `{"display":{"levels":"loud"}}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "display.levels") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	req := httptest.NewRequest("PUT", "/api/config", strings.NewReader(`{"display":{}}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a cross-origin simple request must be refused: %d", rec.Code)
	}
}

func TestSpectrumSocketSendsKitFrames(t *testing.T) {
	srv := httptest.NewServer(New(Options{Demo: true}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/ws/spectrum?device=dongle2&width=300&fps=10", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	kind, b, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if kind != websocket.BinaryMessage || len(b) != plotkit.HeaderLen+300 || b[0] != plotkit.FrameVersion || binary.LittleEndian.Uint16(b[2:]) != 1 {
		t.Fatalf("kind %d, %d bytes", kind, len(b))
	}
}
