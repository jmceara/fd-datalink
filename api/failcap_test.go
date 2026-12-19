package api

import (
	"archive/zip"
	"bytes"
	"context"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

type failedList struct {
	Items  []engine.FailedFile `json:"items"`
	Total  int                 `json:"total"`
	Offset int                 `json:"offset"`
	Limit  int                 `json:"limit"`
	Stats  engine.FailCapStats `json:"stats"`
}

func failedAPI(t *testing.T) (http.Handler, *engine.FailCap) {
	t.Helper()
	be, err := store.OpenSQLite(filepath.Join(testtmp.Dir(t), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.NewBuffered(be, store.BufferedConfig{})
	t.Cleanup(func() { st.Close() })
	files := make(chan string, 8)
	fc := engine.NewFailCap(engine.FailCapOptions{Dir: testtmp.Dir(t), FreeMB: func(string) (int64, error) { return 1 << 20, nil },
		OnFile: func(p string) { files <- p }})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); fc.Close() })
	fc.Start(ctx)
	fc.Configure(true, 0, 0)
	e, err := engine.New(engine.Config{Store: st, FailCap: fc})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	for i, m := range []message.Mode{message.ModeACARS, message.ModeVDL2, message.ModeHFDL} {
		fc.Offer(&engine.FailedFrame{Mode: m, Channel: "c" + m.String(), FreqHz: 131550000, CenterHz: 131550000, Rate: 12000,
			Time: at.Add(time.Duration(i) * time.Minute), Reason: "fcs", IQ: make([]complex64, 64)})
		<-files
	}
	return New(Options{Store: st, Engine: e}), fc
}

func TestFailedIQ_ListFileZipDelete(t *testing.T) {
	h, _ := failedAPI(t)
	l, code := get[failedList](t, h, "/api/failed-iq")
	if code != http.StatusOK || l.Total != 3 || len(l.Items) != 3 || l.Items[0].Mode != "hfdl" || l.Stats.Files != 3 || !l.Stats.Enabled {
		t.Fatalf("%d %+v", code, l)
	}
	if l, _ := get[failedList](t, h, "/api/failed-iq?offset=1&limit=1"); l.Total != 3 || len(l.Items) != 1 || l.Items[0].Mode != "vdl2" {
		t.Fatalf("page %+v", l)
	}
	if l, _ := get[failedList](t, h, "/api/failed-iq?mode=acars"); l.Total != 1 || l.Items[0].Channel != "cacars" {
		t.Fatalf("mode %+v", l)
	}
	if l, _ := get[failedList](t, h, "/api/failed-iq?from=2026-12-06T12:00:30Z&to=2026-12-06T12:01:30Z"); l.Total != 1 || l.Items[0].Mode != "vdl2" {
		t.Fatalf("period %+v", l)
	}
	for _, q := range []string{"from=yesterday", "limit=0", "limit=5000", "offset=-1"} {
		if rec := call(t, h, "GET", "/api/failed-iq?"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}

	p := l.Items[2].Path
	rec := call(t, h, "GET", "/api/failed-iq/file?path="+url.QueryEscape(p), "")
	if rec.Code != http.StatusOK || rec.Body.Len() != 64*8 || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("%d %d %s", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	side := p[:len(p)-len(".cf32")] + ".json"
	if rec := call(t, h, "GET", "/api/failed-iq/file?path="+url.QueryEscape(side), ""); rec.Code != http.StatusOK ||
		rec.Header().Get("Content-Type") != "application/json" || !bytes.Contains(rec.Body.Bytes(), []byte(`"mode": "acars"`)) {
		t.Fatalf("sidecar %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"../../etc/passwd", "/abs.cf32", "x.txt"} {
		if rec := call(t, h, "GET", "/api/failed-iq/file?path="+url.QueryEscape(bad), ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if rec := call(t, h, "GET", "/api/failed-iq/file?path="+url.QueryEscape("2026-12-06/20261206T090000.000Z_acars_crc_x.cf32"), ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing capture: %d", rec.Code)
	}

	rec = call(t, h, "GET", "/api/failed-iq.zip?mode=vdl2", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip %d", rec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("%v", err)
	}

	if rec := call(t, h, "DELETE", "/api/failed-iq", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without confirm: %d", rec.Code)
	}
	if rec := call(t, h, "DELETE", "/api/failed-iq", `{"confirm":true}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"removed":3`)) {
		t.Fatalf("delete %d %s", rec.Code, rec.Body)
	}
	if l, _ := get[failedList](t, h, "/api/failed-iq"); l.Total != 0 || l.Items == nil {
		t.Fatalf("after delete %+v", l)
	}
}

func TestFailedIQ_NoCapture(t *testing.T) {
	h := New(Options{})
	for _, path := range []string{"/api/failed-iq", "/api/failed-iq.zip", "/api/failed-iq/file?path=x.cf32"} {
		if rec := call(t, h, "GET", path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
