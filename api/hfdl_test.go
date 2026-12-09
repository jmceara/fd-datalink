package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
)

const confTable = `version = 51;
stations = (
  { id = 1; name = "San Francisco, California"; lat = 37.6; lon = -122.4; frequencies = ( 21934.0, 13276.0, 8927.0 ); },
  { id = 13; name = "Brasilia"; lat = -15.7; lon = -47.9; frequencies = ( 17985.0, 8942.0 ); }
);
`

func TestHFDLTableUploadAndList(t *testing.T) {
	var saved *systable.Table
	h, e, _ := live(t, 0, func(o *Options) {
		o.SetHFDLTable = func(tb *systable.Table) error { saved = tb; return nil }
		o.HFDLBands = func() []HFDLBand { return []HFDLBand{{FreqHz: 8_942_000, Hour: 21, PerMin: 1.5, Dwells: 3}} }
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, upload(confTable))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stations":2`) || saved == nil || saved.Version != 51 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	e.SetHFDLTable(saved) // what the application does with it
	got, code := get[hfdlJSON](t, h, "/api/hfdl")
	if code != http.StatusOK || got.Table == nil || len(got.Table.Stations) != 2 || got.Table.Station(13).Name != "Brasilia" ||
		len(got.Bands) != 1 || got.Bands[0].PerMin != 1.5 {
		t.Fatalf("%d %+v", code, got)
	}
	for _, bad := range []string{"version = ;", `{"version": 1, "stations": [{"id": 300}]}`, strings.Repeat("x", maxSystable+1)} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, upload(bad))
		if rec.Code == http.StatusOK {
			t.Errorf("%.30q accepted", bad)
		}
	}
}

// upload is the request the page sends with a table file.
func upload(content string) *http.Request {
	b, _ := json.Marshal(map[string]string{"content": content})
	r := httptest.NewRequest(http.MethodPut, "/api/hfdl/systable", bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func TestHFDLWithoutEngineIsEmptyNotAnError(t *testing.T) {
	h := New(Options{Demo: true})
	got, code := get[hfdlJSON](t, h, "/api/hfdl")
	if code != http.StatusOK || got.Table != nil || got.Bands == nil {
		t.Fatalf("%d %+v", code, got)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, upload(confTable))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("%d", rec.Code)
	}
}

func TestMessagesCarryAircraftDataAndPrettyText(t *testing.T) {
	h, e, ck := live(t, 0, func(o *Options) {
		o.Aircraft = func(icao string) (aircraft.Info, bool) {
			return aircraft.Info{TypeCode: "B77W", Operator: "ABC"}, icao == "E48C21"
		}
	})
	e.Ingest(message.Message{Time: d0, Mode: message.ModeHFDL, Direction: message.DirDownlink, ICAO: "E48C21", Label: "H1",
		BlockID: '1', Text: `/DATA {"fl":350}`, FreqHz: 8.942e6, Blocks: 1, Copies: 1})
	ck.t = ck.t.Add(time.Minute)
	e.Tick()
	e.Flush()
	got, code := get[struct {
		Items []messageJSON `json:"items"`
	}](t, h, "/api/messages")
	if code != http.StatusOK || len(got.Items) != 1 {
		t.Fatalf("%d %+v", code, got)
	}
	m := got.Items[0]
	if m.Aircraft == nil || m.Aircraft.TypeCode != "B77W" || m.Pretty != "/DATA\n{\n  \"fl\": 350\n}" {
		t.Fatalf("%+v %q", m.Aircraft, m.Pretty)
	}
}
