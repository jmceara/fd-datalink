package web

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// filtersScript runs js/filters.js without a browser: the tree sent to the server, the evaluation of pushed messages
// (the same rules as the store), the time window, the chips and the filters saved in the browser's storage.
const filtersScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const store = {};
const win = { DL: {} };
const DL = win.DL;
DL.t = (k, p) => (p ? k + JSON.stringify(p) : k);
DL.lsGet = (k) => (k in store ? store[k] : null);
DL.lsSet = (k, v) => { store[k] = String(v); };
vm.createContext(win);
win.window = win;
vm.runInContext(fs.readFileSync(path.join(process.argv[2], "filters.js"), "utf8"), win, { filename: "filters.js" });
const F = DL.filters;
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };

// the tree: quick filters without a parameter of their own, then the builder when it is on; empty rows are left out
const s = F.blank();
eq(F.tree(s), null, "nothing to send");
s.q.modes = ["acars", "vdl2"]; s.q.ch = "131.550"; s.q.crc = "fixed"; s.q.pos = true;
eq(F.tree(s), { logic: "and", items: [{ logic: "or", items: [{ field: "mode", op: "eq", value: "acars" }, { field: "mode", op: "eq", value: "vdl2" }] },
  { field: "freq", op: "eqn", value: "131.550" }, { field: "crc", op: "eq", value: "fixed" }, { field: "pos", op: "is_true" }] }, "quick tree");
const b = F.blank();
b.builder = { logic: "or", groups: [{ logic: "and", conds: [{ field: "reg", op: "starts", value: "PR-", min: "", max: "" }, { field: "text", op: "contains", value: "", min: "", max: "" }] },
  { logic: "or", conds: [{ field: "level", op: "between", value: "", min: "-20", max: "", }, { field: "icao", op: "is_set", value: "", min: "", max: "" }] }] };
eq(F.tree(b), null, "builder off sends nothing");
b.adv = true;
eq(F.tree(b), { logic: "or", items: [{ logic: "and", items: [{ field: "reg", op: "starts", value: "PR-" }] },
  { logic: "or", items: [{ field: "level", op: "between", min: "-20" }, { field: "icao", op: "is_set" }] }] }, "builder tree");
const url = F.query(0, 20, b, "en");
eq(url.indexOf("filter=" + encodeURIComponent(JSON.stringify(F.tree(b)))) > 0, true, "tree in the address");
const lab = F.blank(); lab.q.label = "_d"; lab.q.hideSq = false;
eq(F.query(20, 20, lab, "pt"), "messages?limit=20&offset=20&lang=pt&filter_label=_d", "label parameter");

// evaluation: the same answers the store gives
const m = { reg: "PR-XBA", flight: "LA3301", label: "H1", text: "POS REPORT", cat: "position", mode: "vdl2", dir: "dn", fixed: 0, position: true,
  freq: "136.975", levelDb: -12.5, blocks: 2, addr: "E48C01", country: "BR", site: "", ts: Date.parse("2026-12-09T12:00:00Z") };
const ev = (n) => F.evalNode(m, n);
eq([ev({ field: "reg", op: "contains", value: "xb" }), ev({ field: "reg", op: "eq", value: "pr-xba" }), ev({ field: "reg", op: "neq", value: "PR-XBA" }),
  ev({ field: "text", op: "not_contains", value: "pos" }), ev({ field: "station", op: "is_not_set" }), ev({ field: "station", op: "is_set" })],
  [true, true, false, false, true, false], "text operators");
eq([ev({ field: "mode", op: "eq", value: "vdl2" }), ev({ field: "dir", op: "neq", value: "dn" }), ev({ field: "crc", op: "eq", value: "ok" }), ev({ field: "pos", op: "is_false" })],
  [true, false, true, false], "enumerations and switches");
eq([ev({ field: "freq", op: "eqn", value: "136.9752" }), ev({ field: "freq", op: "eqn", value: "136.98" }), ev({ field: "level", op: "between", min: "-13", max: "-12" }),
  ev({ field: "level", op: "between", max: "-13" }), ev({ field: "blocks", op: "gt", value: "1" }), ev({ field: "blocks", op: "lt", value: "2" })],
  [true, false, true, false, true, false], "numbers");
eq(ev({ logic: "or", items: [{ field: "reg", op: "eq", value: "" }, { field: "label", op: "eq", value: "SQ" }] }), false, "empty condition skipped");
eq(ev({ logic: "or", items: [{ logic: "and", items: [{ field: "reg", op: "eq", value: "" }] }] }), true, "nothing active passes");
eq(ev({ logic: "and", items: [{ field: "label", op: "eq", value: "h1" }, { logic: "or", items: [{ field: "dir", op: "eq", value: "up" }, { field: "pos", op: "is_true" }] }] }), true, "nested");

// matches: the simple filters too
const q = (x) => { const f = F.blank(); Object.assign(f.q, x); return f; };
const now = new Date("2026-12-09T12:10:00Z");
eq([F.matches(m, q({}), now), F.matches(m, q({ cat: "weather" }), now), F.matches(m, q({ text: "la33" }), now), F.matches(m, q({ dir: "up" }), now),
  F.matches(m, q({ label: "h1" }), now), F.matches(m, q({ time: "15m" }), now), F.matches(m, q({ time: "1h" }), new Date("2026-12-09T14:00:00Z"))],
  [true, false, true, false, false, true, false], "matches");
eq(F.matches(Object.assign({}, m, { cat: "link" }), q({}), now), false, "squitters hidden by default");

// the custom range is today's clock; a range that ends before it starts began the day before
const late = new Date(2026, 11, 9, 1, 30);
const w = F.timeWindow({ time: "custom", tFrom: "22:00", tTo: "02:00" }, late);
eq([w.since.getDate(), w.since.getHours(), w.until.getDate(), w.until.getHours()], [8, 22, 9, 2], "range across midnight");
eq(F.timeWindow({ time: "custom", tFrom: "", tTo: "" }, late), null, "no start, no range");

// chips and their removal
const c = q({ text: "PR", modes: ["hfdl"], pos: true });
eq(F.chips(c).map((x) => x[0]), ["text", "mode:hfdl", "pos"], "chips: only HFDL chosen shows the link frames, no hide chip");
eq(F.chips(q({ modes: ["acars"] })).map((x) => x[0]), ["mode:acars", "hideSq"], "chips: hide chip with any other mode");
F.remove(c, "mode:hfdl"); F.remove(c, "pos"); F.remove(c, "hideSq");
eq([c.q.modes, c.q.pos, c.q.hideSq, c.q.text], [[], false, false, "PR"], "chips removed");

// saved filters: this browser only, replaced by name, damaged entries dropped, at most 50
eq(F.savedList(), [], "nothing saved");
eq(F.save("   ", b), null, "a name is needed");
F.save("Mine", b);
F.save("Other", q({ text: "x" }));
F.save("mine", lab);
let list = F.savedList();
eq(list.map((x) => x.name), ["Other", "mine"], "same name replaced");
eq([list[1].filter.q.label, list[1].filter.adv], ["_d", false], "kept as saved");
F.drop(0);
eq(F.savedList().map((x) => x.name), ["mine"], "deleted");
store["dl-saved-filters"] = JSON.stringify([{ name: "bad", filter: { q: { modes: ["morse"], dir: "sideways", time: "forever" }, builder: { groups: [{ conds: [{ field: "password", op: "eq" }] }] } } }, { nope: 1 }, "x"]);
list = F.savedList();
eq([list.length, list[0].filter.q.modes, list[0].filter.q.dir, list[0].filter.q.time, list[0].filter.builder.groups[0].conds[0].field], [1, [], "all", "all", "reg"], "damaged entries cleaned");
store["dl-saved-filters"] = "not json";
eq(F.savedList(), [], "unreadable storage");
for (let i = 0; i < 55; i++) F.save("f" + i, q({}));
list = F.savedList();
eq([list.length, list[0].name, list[49].name], [50, "f5", "f54"], "oldest dropped");
eq(Object.keys(store).every((k) => k.indexOf("dl-") === 0), true, "only this page's keys");
// the filter in use survives a reload
F.storeCurrent(b);
eq(F.loadCurrent(), F.normalize(b), "current filter kept");
console.log("ok");
`

func TestFilterEngineAndSavedFiltersWithoutABrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	b, err := os.ReadFile(filepath.Join("js", "filters.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "filters.js"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(testtmp.Dir(t), "filters.js")
	if err := os.WriteFile(script, []byte(filtersScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The map glyphs and the filter engine are part of the binary: served by the handler, loaded by the page (glyphs
// before the map, the engine before the messages) and nothing fetched from elsewhere.
func TestMapGlyphsAndFiltersAreEmbedded(t *testing.T) {
	h := Handler()
	for _, c := range []struct{ path, want string }{
		{"/js/glyphs.js", "function acGlyphSVG"},
		{"/js/glyphs.js", "function acGlyphKind"},
		{"/js/filters.js", "DL.filters ="},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("GET %s = %d %q, lacks %q", c.path, rec.Code, rec.Header().Get("Content-Type"), c.want)
		}
	}
	html := readAll(t)["index.html"]
	order := []string{`src="js/filters.js"`, `src="js/messages.js"`, `src="js/glyphs.js"`, `src="js/map.js"`}
	at := -1
	for _, s := range order {
		i := strings.Index(html, s)
		if i < at {
			t.Errorf("index.html loads %s out of order (or not at all)", s)
		}
		at = i
	}
	for _, want := range []string{`id="mapMarks"`, `id="acPop"`, `id="mapLegend"`, `id="advBar"`, `id="savedPop"`, `id="msgRes"`, `data-mode="hfdl"`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	if strings.Contains(readAll(t)["js/glyphs.js"], "http://www.w3.org/2000/svg\" viewBox") == false {
		t.Error("the glyph SVG lost its namespace")
	}
}
