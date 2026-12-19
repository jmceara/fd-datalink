package api

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/config"
)

// The settings page's three buttons: Apply (PUT api/config?persist=0) puts the change in force without writing the
// file, Cancel (POST api/config/revert) goes back to the file, Save (a plain PUT) writes everything in force.
func TestConfigApplyRevertSave(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	m, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := New(Options{Config: m})
	state := func() string { return strings.TrimSpace(call(t, h, "GET", "/api/config/state", "").Body.String()) }
	if s := state(); s != `{"unsaved":false}` {
		t.Fatalf("fresh state %s", s)
	}

	if rec := call(t, h, "PUT", "/api/config?persist=0", `{"alerts":{"words":["MAYDAY","DIVERT"]}}`); rec.Code != http.StatusOK {
		t.Fatalf("apply %d %s", rec.Code, rec.Body)
	}
	if s := state(); s != `{"unsaved":true}` || len(m.Current().Alerts.Words) != 2 {
		t.Fatalf("after apply: %s %+v", s, m.Current().Alerts)
	}
	if onDisk, err := config.LoadOrDefault(path); err != nil || len(onDisk.Alerts.Words) == 2 {
		t.Fatalf("Apply wrote the file: %v %+v", err, onDisk)
	}

	if rec := call(t, h, "POST", "/api/config/revert", `{}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "DIVERT") {
		t.Fatalf("revert %d %s", rec.Code, rec.Body)
	}
	if s := state(); s != `{"unsaved":false}` || len(m.Current().Alerts.Words) == 2 {
		t.Fatalf("after revert: %s %+v", s, m.Current().Alerts)
	}

	call(t, h, "PUT", "/api/config?persist=0", `{"alerts":{"words":["MAYDAY","DIVERT"]}}`)
	if rec := call(t, h, "PUT", "/api/config", `{"retention":{"messages_days":7}}`); rec.Code != http.StatusOK {
		t.Fatalf("save %d %s", rec.Code, rec.Body)
	}
	onDisk, err := config.Load(path)
	if err != nil || len(onDisk.Alerts.Words) != 2 || onDisk.Retention.MessagesDays != 7 || state() != `{"unsaved":false}` {
		t.Fatalf("a save keeps what was applied: %v %+v %+v", err, onDisk.Alerts, onDisk.Retention)
	}
	// a refused Apply changes nothing
	if rec := call(t, h, "PUT", "/api/config?persist=0", `{"display":{"levels":"loud"}}`); rec.Code != http.StatusUnprocessableEntity || state() != `{"unsaved":false}` {
		t.Fatalf("refused apply %d %s", rec.Code, rec.Body)
	}
}
