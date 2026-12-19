package web

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// settingsBarScript runs js/api.js without a browser: Apply sends PUT api/config?persist=0, Save a plain PUT (and,
// with force, one even when nothing changed, so that an earlier Apply gets written), Cancel POST api/config/revert;
// only the saving calls tell the AB.config.saved hooks.
const settingsBarScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const calls = [];
let doc = { station: { id: "XX" }, alerts: { words: ["MAYDAY"] }, storage: { backend: "sqlite" } };
const win = {
  DL: { dir: "/" },
  location: { search: "" },
  fetch: (url, o) => {
    calls.push(o.method + " " + url + (o.body ? " " + o.body : ""));
    const body = url.endsWith("config/state") ? { unsaved: true } : doc;
    return Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(JSON.parse(JSON.stringify(body))) });
  }
};
win.window = win;
vm.createContext(win);
vm.runInContext(fs.readFileSync(path.join(process.argv[2], "api.js"), "utf8"), win, { filename: "api.js" });
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };
(async () => {
  const C = win.AB.config;
  let saved = 0;
  C.saved.push(() => saved++);
  await C.update((c) => { c.alerts.words.push("DIVERT"); }, { persist: false });
  eq(calls.slice(-1), ['PUT /api/config?persist=0 {"alerts":{"words":["MAYDAY","DIVERT"]}}'], "apply sends only the changed section, without writing");
  eq(saved, 0, "an Apply is not a save");
  calls.length = 0;
  await C.update(() => {}, { persist: true });
  eq(calls, ["GET /api/config"], "nothing changed, nothing forced: no PUT");
  calls.length = 0;
  await C.update(() => {}, { persist: true, force: true });
  eq(calls.slice(-1), ['PUT /api/config {"station":{"id":"XX"}}'], "a forced Save writes what is in force");
  eq(saved, 1, "a Save tells the hooks");
  await C.update((c) => { c.station.id = "YY"; });
  eq(saved, 2, "any other saving call tells them too");
  calls.length = 0;
  await C.revert();
  eq(calls, ["POST /api/config/revert {}"], "cancel after apply");
  eq(await C.unsaved(), true, "state");
  console.log("ok");
})();
`

func TestSettingsApplySaveCancelCalls(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	b, err := os.ReadFile(filepath.Join("js", "api.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api.js"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(testtmp.Dir(t), "run.js")
	if err := os.WriteFile(script, []byte(settingsBarScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Settings is one panel per area inside the kit's settings shell, with the bar, and the danger zone resets every
// counter family through the same dialog as Statistics (which therefore lives outside the Statistics tab).
func TestSettingsPanelsAndDangerZone(t *testing.T) {
	files := readAll(t)
	page, cfg, stats := files["index.html"], files["js/config.js"], files["js/stats.js"]
	if !strings.Contains(page, `<script src="js/setshell.js" defer></script>`) {
		t.Error("the page does not load the settings shell")
	}
	a := strings.Index(page, `<section data-panel="settings"`)
	z := strings.Index(page[a:], "</section>")
	if a < 0 || z < 0 {
		t.Fatal("no settings panel")
	}
	set := page[a : a+z]
	for _, want := range []string{`id="setShell"`, `class="set-content"`, `class="unsaved idle"`, `data-sec="station"`, `data-sec="alerts"`,
		`data-sec="waterfall"`, `data-sec="storage"`, `data-sec="data"`, `id="eraseAll"`, `x-data="dlWaterfall"`} {
		if !strings.Contains(set, want) {
			t.Errorf("settings lack %s", want)
		}
	}
	for _, fam := range []string{"totals", "mode", "quality", "labels", "operators", "all"} {
		if !strings.Contains(set, `data-reset-fam="`+fam+`"`) {
			t.Errorf("the danger zone has no reset for %s", fam)
		}
	}
	if strings.Contains(set, `class="two`) {
		t.Error("settings still use the old two-column quadrants")
	}
	sa := strings.Index(page, `<section data-panel="stats"`)
	sz := strings.Index(page[sa:], "</section>")
	if strings.Contains(page[sa:sa+sz], `id="cntDlg"`) || !strings.Contains(page, `id="cntDlg"`) {
		t.Error("the counter dialog must sit outside the Statistics tab, so Settings can open it")
	}
	if !strings.Contains(stats, "[data-reset-fam]") {
		t.Error("stats.js does not answer the danger-zone buttons")
	}
	for _, want := range []string{"setshell.mount(", "persist: persist", "config.revert()", "draft[path] = fromField(el)"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config.js lacks %s", want)
		}
	}
}
