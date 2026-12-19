package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/freqs"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

var d0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type clk struct{ t time.Time }

func (c *clk) now() time.Time { return c.t }

// live returns a handler over a real engine and a real SQLite store, with n messages ingested.
func live(t *testing.T, n int, mut func(*Options)) (http.Handler, *engine.Engine, *clk) {
	t.Helper()
	be, err := store.OpenSQLite(filepath.Join(testtmp.Dir(t), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, _ := store.NewBuffered(be, store.BufferedConfig{})
	t.Cleanup(func() { st.Close() })
	ck := &clk{t: d0}
	e, err := engine.New(engine.Config{Store: st, Now: ck.now,
		Alerts: func() config.Alerts { return config.Alerts{Watched: []string{"PR-AAA"}} }})
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"POSN-23.4S046.5W", "SBGR 061200Z 18008KT 9999 FEW030 25/18 Q1015", "HELLO"}
	for i := 0; i < n; i++ {
		e.Ingest(message.Message{Time: d0.Add(time.Duration(i) * time.Second), Mode: message.ModeACARS, Direction: message.DirDownlink,
			Registration: []string{"PR-AAA", "PT-BBB", "N123AB"}[i%3], Flight: "G3" + string(rune('0'+i%10)), Label: "H1", BlockID: '1',
			Text: texts[i%3], FreqHz: 131.55e6, Blocks: 1, Copies: 1, MsgNo: fmt.Sprintf("M%02dA", i)})
	}
	ck.t = ck.t.Add(10 * time.Second)
	e.Tick()
	o := Options{Store: st, Engine: e, Now: ck.now}
	if mut != nil {
		mut(&o)
	}
	return New(o), e, ck
}

func get[T any](t *testing.T, h http.Handler, path string) (T, int) {
	t.Helper()
	rec := call(t, h, "GET", path, "")
	var v T
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v: %s", path, err, rec.Body)
		}
	}
	return v, rec.Code
}

func TestMessagesArePagedWithTheEnvelope(t *testing.T) {
	h, _, _ := live(t, 30, nil)
	p, code := get[list[messageJSON]](t, h, "/api/messages?limit=10&offset=5")
	if code != 200 || p.Total != 30 || p.Count != 10 || p.Limit != 10 || p.Offset != 5 {
		t.Fatalf("%d %+v", code, p)
	}
	if !p.Items[0].Time.After(p.Items[9].Time) {
		t.Fatal("newest first by default")
	}
	asc, _ := get[list[messageJSON]](t, h, "/api/messages?sort=time&dir=asc&limit=2")
	if !asc.Items[0].Time.Before(asc.Items[1].Time) {
		t.Fatalf("%+v", asc.Items[0])
	}
	big, _ := get[list[messageJSON]](t, h, "/api/messages?limit=100000")
	if big.Limit != store.MaxLimit {
		t.Fatalf("limit not clamped: %d", big.Limit)
	}
	if _, code := get[list[messageJSON]](t, h, "/api/messages?sort=text"); code != 400 {
		t.Fatalf("bad sort = %d", code)
	}
}

func TestMessageFiltersAndDecodedParts(t *testing.T) {
	h, _, _ := live(t, 30, nil)
	p, _ := get[list[messageJSON]](t, h, "/api/messages?filter_registration=pr-aaa&limit=500")
	if p.Total != 10 {
		t.Fatalf("registration filter: %d", p.Total)
	}
	if p.Items[0].Country == nil || p.Items[0].Country.ISO != "BR" || p.Items[0].Description == "" {
		t.Fatalf("%+v", p.Items[0])
	}
	w, _ := get[list[messageJSON]](t, h, "/api/messages?filter_text=SBGR&lang=pt&limit=500")
	if w.Total != 10 || len(w.Items[0].Weather) != 1 || w.Items[0].Weather[0].Raw == "" || w.Items[0].Weather[0].Decoded == nil {
		t.Fatalf("weather must carry raw and decoded: %+v", w.Items[0].Weather)
	}
	cat := p.Items[0].Category
	if c, _ := get[list[messageJSON]](t, h, "/api/messages?filter_category="+cat+"&filter_registration=PR-AAA"); c.Total != 10 {
		t.Fatalf("category filter %q: %d", cat, c.Total)
	}
	if c, _ := get[list[messageJSON]](t, h, "/api/messages?filter_not_category="+cat+"&filter_registration=PR-AAA"); c.Total != 0 {
		t.Fatalf("not-category filter %q: %d", cat, c.Total)
	}
	if n, _ := get[list[messageJSON]](t, h, "/api/messages?filter_mode=vdl2"); n.Total != 0 || n.Items == nil {
		t.Fatalf("the list must be an array even when empty: %+v", n)
	}
	if s, _ := get[list[messageJSON]](t, h, "/api/messages?since="+d0.Add(25*time.Second).Format(time.RFC3339)); s.Total != 5 {
		t.Fatalf("since: %d", s.Total)
	}
}

// The compound filter of the interface (quick filters and the filter builder) travels as JSON in one parameter and
// is applied by the store, so paging stays right; a tree the store cannot run is a 400 and never an unfiltered page.
func TestMessagesTakeTheCompoundFilter(t *testing.T) {
	h, _, _ := live(t, 30, nil)
	tree := `{"logic":"or","items":[{"field":"reg","op":"eq","value":"pr-aaa"},{"field":"text","op":"contains","value":"hello"}]}`
	p, code := get[list[messageJSON]](t, h, "/api/messages?limit=5&filter="+url.QueryEscape(tree))
	if code != 200 || p.Total != 20 || p.Count != 5 {
		t.Fatalf("%d %+v", code, p)
	}
	both := `{"items":[{"field":"freq","op":"eqn","value":"131.550"},{"field":"mode","op":"eq","value":"acars"},{"field":"dir","op":"neq","value":"up"}]}`
	if b, _ := get[list[messageJSON]](t, h, "/api/messages?filter_registration=PT-BBB&filter="+url.QueryEscape(both)); b.Total != 10 {
		t.Fatalf("with the simple filters: %d", b.Total)
	}
	for _, bad := range []string{`{`, `{"field":"secret","op":"eq","value":"x"}`, `{"field":"level","op":"gt","value":"x"}`} {
		rec := call(t, h, "GET", "/api/messages?filter="+url.QueryEscape(bad), "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad_filter") {
			t.Errorf("%s = %d %s", bad, rec.Code, rec.Body)
		}
	}
}

func TestAircraftAlertsAndStats(t *testing.T) {
	h, _, _ := live(t, 30, nil)
	a, _ := get[list[aircraftJSON]](t, h, "/api/aircraft?sort=registration&dir=asc")
	if a.Total != 3 || a.Items[0].Registration != "N123AB" || a.Items[0].Messages != 10 {
		t.Fatalf("%+v", a)
	}
	al, _ := get[list[alertJSON]](t, h, "/api/alerts?limit=3")
	if al.Total != 10 || al.Count != 3 {
		t.Fatalf("%+v", al)
	}
	if rec := call(t, h, "POST", "/api/alerts/seen", "{}"); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	if al, _ := get[list[alertJSON]](t, h, "/api/alerts?filter_seen=false"); al.Total != 0 {
		t.Fatalf("%+v", al)
	}
	st, _ := get[statsJSON](t, h, "/api/stats")
	if st.Messages != 30 || st.Aircraft != 3 || st.Received != 30 {
		t.Fatalf("%+v", st)
	}
}

func TestStatsAreServedFromMemoryForASecond(t *testing.T) {
	h, e, ck := live(t, 3, nil)
	first, _ := get[statsJSON](t, h, "/api/stats")
	e.Ingest(message.Message{Time: d0, Registration: "PR-ZZZ", Label: "H1", BlockID: '1', Text: "X", Blocks: 1, Copies: 1})
	ck.t = ck.t.Add(10 * time.Millisecond)
	e.Tick()
	if again, _ := get[statsJSON](t, h, "/api/stats"); again.Messages != first.Messages {
		t.Fatal("the cache must hold within a second")
	}
	ck.t = ck.t.Add(2 * time.Second)
	e.Tick()
	if later, _ := get[statsJSON](t, h, "/api/stats"); later.Messages != first.Messages+1 {
		t.Fatalf("%d then %d", first.Messages, later.Messages)
	}
}

func TestStationsAndReceiversArePaged(t *testing.T) {
	h, _, _ := live(t, 0, nil)
	if s, code := get[list[stationJSON]](t, h, "/api/stations"); code != 200 || s.Total != 0 || s.Items == nil {
		t.Fatalf("%d %+v", code, s)
	}
	if _, code := get[list[stationJSON]](t, h, "/api/stations?sort=nope"); code != 400 {
		t.Fatal(code)
	}
	if r, code := get[list[receiverJSON]](t, h, "/api/receivers?limit=5"); code != 200 || r.Limit != 5 || r.Items == nil {
		t.Fatalf("%d %+v", code, r)
	}
}

func TestDataRoutesWithoutAStoreAre404(t *testing.T) {
	h := New(Options{})
	for _, p := range []string{"/api/messages", "/api/aircraft", "/api/alerts", "/api/stats"} {
		if code := call(t, h, "GET", p, "").Code; code != http.StatusNotFound {
			t.Errorf("%s = %d", p, code)
		}
	}
	if code := call(t, h, "GET", "/api/ws/messages", "").Code; code != http.StatusNotFound {
		t.Errorf("ws = %d", code)
	}
}

func TestStatusNamesWhatTheHostManages(t *testing.T) {
	h, _, _ := live(t, 0, func(o *Options) { o.Managed = []string{"storage"} })
	s, _ := get[status](t, h, "/api/status")
	if len(s.Managed) != 1 || s.Managed[0] != "storage" {
		t.Fatalf("%+v", s.Managed)
	}
	if rec := call(t, h, "PUT", "/api/config", `{"storage":{"backend":"sqlite"}}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "managed_by_host") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, "PUT", "/api/config", `{"retention":{"messages_days":10,"alerts_days":20}}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestWebSocketPushesLiveMessages(t *testing.T) {
	h, e, ck := live(t, 0, nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/api/ws/messages", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// a read that times out leaves a gorilla connection failed for good, so one goroutine reads and the loop waits on it
	frames := make(chan []byte, 8)
	go func() {
		for {
			_, b, err := c.ReadMessage()
			if err != nil {
				close(frames)
				return
			}
			frames <- b
		}
	}()
	// the subscription is registered before the upgrade finishes answering; ingest until one frame arrives
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		e.Ingest(message.Message{Time: d0, Registration: "PR-AAA", Flight: "G31", Label: "H1", BlockID: '1', Text: "POSN-23.4S046.5W", Blocks: 1, Copies: 1})
		ck.t = ck.t.Add(10 * time.Second)
		e.Tick()
		select {
		case b, ok := <-frames:
			if !ok {
				t.Fatal("the WebSocket closed")
			}
			var got struct {
				Message messageJSON `json:"message"`
				Alerts  []alertJSON `json:"alerts"`
			}
			if err := json.Unmarshal(b, &got); err != nil || got.Message.Registration != "PR-AAA" || len(got.Alerts) != 1 {
				t.Fatalf("%v %s", err, b)
			}
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
	t.Fatal("no message arrived over the WebSocket")
}

func TestStorageTestRoute(t *testing.T) {
	var got config.Storage
	h, _, _ := live(t, 0, func(o *Options) {
		o.TestStorage = func(_ context.Context, s config.Storage) error {
			got = s
			if s.Database.Host == "down" {
				return errors.New("connection refused")
			}
			return nil
		}
	})
	rec := call(t, h, "POST", "/api/storage/test", `{"backend":"mariadb","database":{"host":"db","name":"n","user":"u","password":"pw"}}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) || got.Database.Password != "pw" || got.Database.TimeoutSec != 10 {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, got)
	}
	rec = call(t, h, "POST", "/api/storage/test", `{"backend":"postgres","database":{"host":"down","name":"n","user":"u"}}`)
	if !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "refused") {
		t.Fatalf("%s", rec.Body)
	}
	if rec := call(t, h, "POST", "/api/storage/test", `{"backend":"sqlite"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("sqlite has nothing to test: %d", rec.Code)
	}
	if rec := call(t, New(Options{}), "POST", "/api/storage/test", `{"backend":"mariadb"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("%d", rec.Code)
	}
}

// An instance that keeps messages says so, and the interface then reads the real API instead of the demonstration.
func TestStatusSaysWhenTheInstanceIsLive(t *testing.T) {
	h, _, _ := live(t, 1, nil)
	st, code := get[status](t, h, "/api/status")
	if code != http.StatusOK || !st.Live || st.Demo {
		t.Fatalf("%d %+v", code, st)
	}
}

func TestStatsDetailSummarisesTheLastDay(t *testing.T) {
	h, _, _ := live(t, 12, nil)
	d, code := get[statsDetailJSON](t, h, "/api/stats/detail")
	if code != http.StatusOK || d.Messages == 0 {
		t.Fatalf("%d %+v", code, d)
	}
	if len(d.Heat) == 0 || len(d.Heat[0].Hours) != 24 || len(d.Labels) == 0 || d.Labels[0].Count == 0 {
		t.Fatalf("%+v", d)
	}
	if d.Today == 0 || d.Hour == 0 || d.Aircraft == 0 || len(d.Channels) == 0 || d.Channels[0].Messages == 0 || d.Channels[0].Last.IsZero() {
		t.Errorf("the counters of the Messages page and the channel summary are missing: %+v", d)
	}
	peak := 0
	for _, r := range d.Heat {
		for _, v := range r.Hours {
			peak = max(peak, v)
		}
	}
	if peak != 100 {
		t.Errorf("the busiest cell must be 100, got %d", peak)
	}
}

func TestFrequenciesFollowTheRegion(t *testing.T) {
	h, _, _ := live(t, 1, nil)
	type out struct {
		Region string            `json:"region"`
		Items  []freqs.Frequency `json:"items"`
	}
	o, code := get[out](t, h, "/api/frequencies?region=eu")
	if code != http.StatusOK || o.Region != "eu" || len(o.Items) == 0 || o.Items[0].Hz != 131_725_000 || !o.Items[0].Selected {
		t.Fatalf("%d %+v", code, o)
	}
	if _, code := get[out](t, h, "/api/frequencies?region=zz"); code != http.StatusBadRequest {
		t.Errorf("an unknown region must be refused, got %d", code)
	}
	if o, _ := get[out](t, h, "/api/frequencies"); o.Region == "" {
		t.Errorf("a region is always chosen: %+v", o)
	}
}

// Clearing the records clears the statistics too, even the ones still cached.
func TestClearData_ForgetsTheStatistics_Regression2026(t *testing.T) {
	h, _, _ := live(t, 12, nil)
	before, _ := get[statsDetailJSON](t, h, "/api/stats/detail")
	if st, _ := get[statsJSON](t, h, "/api/stats"); st.Messages != 12 || before.Messages != 12 {
		t.Fatalf("%+v %+v", st, before)
	}
	if rec := call(t, h, "POST", "/api/data/clear", `{"confirm":true}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body)
	}
	st, _ := get[statsJSON](t, h, "/api/stats")
	after, _ := get[statsDetailJSON](t, h, "/api/stats/detail")
	if st.Messages != 0 || st.Received != 0 || st.Frames != 0 || after.Messages != 0 || after.Today != 0 || after.Aircraft != 0 {
		t.Fatalf("the statistics outlived the records: %+v %+v", st, after)
	}
}
