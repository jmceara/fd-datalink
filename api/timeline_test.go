package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// A flight's OOOI reports come back as a timeline in order, and a CPDLC request and its answer as one thread.
func TestFlightTimelineAndThreadRoutes(t *testing.T) {
	h, e, ck := live(t, 0, nil)
	dl := func(d time.Duration, label, block, text string) message.Message {
		return message.Message{Time: d0.Add(d), Mode: message.ModeACARS, Direction: message.DirDownlink, Registration: "PR-XXX",
			Flight: "AD4393", Label: label, BlockID: block[0], Text: text, FreqHz: 131.55e6, Blocks: 1, Copies: 1, MsgNo: "M" + block + "0A"}
	}
	e.Ingest(dl(0, "80", "1", "1002 OUTRP  4393/06 SBUL/SBKP .PR-XXX\r\nPOS S185319W0481331/OT 1150/F 2700"))
	e.Ingest(dl(time.Second, "80", "2", "1102 OFFRP  4393/06 SBUL/SBKP .PR-XXX\r\nOT 1150/OF 1157/F 2661/ETA 1309"))
	atn := func(d time.Duration, dir message.Direction, text string) message.Message {
		return message.Message{Time: d0.Add(d), Mode: message.ModeVDL2, Direction: dir, ICAO: "E4A7AE", App: "CPDLC", Text: text, Blocks: 1, Copies: 1}
	}
	e.Ingest(atn(2*time.Second, message.DirDownlink, "CPDLC send: DM6\n header:\n  messageIdNumber: 12\n"))
	ck.t = ck.t.Add(10 * time.Second)
	e.Tick()
	e.Ingest(atn(40*time.Second, message.DirUplink, "CPDLC send: UM20\n header:\n  messageIdNumber: 2\n  messageRefNumber: 12\n"))
	ck.t = ck.t.Add(60 * time.Second)
	e.Tick()

	msgs, _ := get[list[messageJSON]](t, h, "/api/messages?filter_registration=PR-XXX")
	if msgs.Total != 2 || msgs.Items[0].FlightKey != "PR-XXX_AD4393" {
		t.Fatalf("messages %+v", msgs)
	}
	tl, code := get[list[eventJSON]](t, h, "/api/flights/PR-XXX_AD4393/timeline")
	if code != http.StatusOK || tl.Total != 5 {
		t.Fatalf("%d %+v", code, tl)
	}
	var kinds []string
	for _, ev := range tl.Items {
		kinds = append(kinds, ev.Kind)
	}
	if got := strings.Join(kinds, ","); got != "out,off,fuel,fuel,eta" {
		t.Errorf("timeline %s", got)
	}
	if ev := tl.Items[1]; ev.Clock != "11:57" || ev.Origin != "SBUL" || ev.Dest != "SBKP" || ev.MessageID == 0 {
		t.Errorf("off event %+v", ev)
	}
	if p, _ := get[list[eventJSON]](t, h, "/api/flights/PR-XXX_AD4393/timeline?limit=2&offset=2"); p.Total != 5 || p.Count != 2 || p.Items[0].Kind != "fuel" {
		t.Errorf("page %+v", p)
	}
	if p, _ := get[list[eventJSON]](t, h, "/api/flights/PR-XXX_AD4393/timeline?since=2026-12-06T12:00:00Z"); p.Total != 3 {
		t.Errorf("since: %+v", p)
	}

	all, _ := get[list[messageJSON]](t, h, "/api/messages?filter_mode=vdl2")
	if all.Total != 2 || all.Items[0].Thread == "" || all.Items[0].Thread != all.Items[1].Thread {
		t.Fatalf("CPDLC dialogue not grouped: %+v", all)
	}
	th, code := get[list[messageJSON]](t, h, "/api/threads/"+all.Items[0].Thread)
	if code != http.StatusOK || th.Total != 2 || th.Items[0].Direction != "downlink" || th.Items[1].Direction != "uplink" {
		t.Fatalf("thread %d %+v", code, th)
	}
	rec := call(t, h, "GET", "/api/threads/"+all.Items[0].Thread, "")
	if ct := rec.Header().Get("Content-Type"); ct == "" || ct[:16] != "application/json" {
		t.Errorf("content type %q", ct)
	}
	if empty, code := get[list[messageJSON]](t, h, "/api/threads/cpdlc-NONE-0"); code != http.StatusOK || empty.Total != 0 {
		t.Errorf("unknown thread %d %+v", code, empty)
	}
	for _, bad := range []string{"/api/flights/PR-XXX/timeline", "/api/flights/a_b_c/timeline", "/api/flights/x%20y_z/timeline", "/api/threads/a%27b", "/api/threads/a_b"} {
		if code := call(t, h, "GET", bad, "").Code; code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
}

// Without a store (the demonstration) the routes say there is nothing.
func TestTimelineWithoutStore(t *testing.T) {
	h := New(Options{Demo: true})
	for _, p := range []string{"/api/flights/PR-XXX_AD4393/timeline", "/api/threads/m1"} {
		if code := call(t, h, "GET", p, "").Code; code != http.StatusNotFound {
			t.Errorf("%s: %d", p, code)
		}
	}
}
