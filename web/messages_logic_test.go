package web

import (
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// logicScript loads pager.js and messages.js against a bare stub of the page and checks what does not need a browser:
// the page numbers, the query sent to the API (limit, offset and filters go to the server), and the reading of a
// decoded bulletin.
const logicScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[2];
const win = { DL: {}, AB: {} };
win.document = { addEventListener() {}, getElementById() { return null; }, hidden: false };
const DL = win.DL;
DL.$ = () => ({ addEventListener() {} });
DL.all = () => [];
DL.esc = (s) => String(s);
DL.t = (k, p) => (p ? k + JSON.stringify(p) : k);
DL.num = (s) => String(s);
DL.count = (n) => String(n);
DL.i18n = { lang: () => "pt" };
DL.lsGet = () => null;
DL.lsSet = () => {};
DL.app = { onData() {}, onStatus() {}, onTab() {}, locked: () => false, tab: () => "msgs" };
win.document.addEventListener = () => {};
vm.createContext(win);
win.window = win;
DL.lsGet = () => null;
win.acGlyphKind = () => "airliner"; win.acGlyphRotates = () => true; win.acGlyphSVG = (k, s) => "<svg data-k='" + k + "' width='" + s + "'></svg>";
for (const f of ["pager.js", "filters.js", "messages.js", "map.js", "devices.js", "config.js"]) vm.runInContext(fs.readFileSync(path.join(dir, f), "utf8"), win, { filename: f });
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };

eq(DL.pagerPages(1, 1), [1], "one page");
eq(DL.pagerPages(65, 1), [1, 2, 0, 65], "first of 65");
eq(DL.pagerPages(65, 3), [1, 2, 3, 4, 0, 65], "third of 65");
eq(DL.pagerPages(65, 65), [1, 0, 64, 65], "last of 65");
eq(DL.pagerPages(5, 3), [1, 2, 3, 4, 5], "all shown");

const st = (q) => { const s = DL.filters.blank(); Object.assign(s.q, q); return s; };
eq(DL.messages.query(0, 20, st({ hideSq: false })), "messages?limit=20&offset=0&lang=pt", "plain query");
eq(DL.messages.query(40, 50, st({ text: "PR AB&C", dir: "up" })),
  "messages?limit=50&offset=40&lang=pt&filter_text=PR%20AB%26C&filter_not_category=link&filter_direction=uplink", "filtered query");
eq(DL.messages.query(0, 100, st({ cat: "weather", dir: "dn" })),
  "messages?limit=100&offset=0&lang=pt&filter_category=weather&filter_direction=downlink", "category wins over hide");

const m = DL.messages.fromAPI({ id: 5, time: "2026-12-06T14:00:00Z", direction: "downlink", registration: "PR-AAA", flight: "G31", label: "H1",
  freq_mhz: 131.55, level_db: -15, corrected: 2, category: "position", text: "x", station: "", country: { iso: "BR", name: "Brasil" },
  position: { lat: -23.43, lon: -46.47, alt_ft: 35000 }, weather: [] });
eq([m.dir, m.cls, m.level, m.freq, m.operator, m.remote, m.country, m.levelDb, m.ts], ["dn", "pos", 4, "131.550", "Brasil", false, "BR", -15, Date.parse("2026-12-06T14:00:00Z")], "fromAPI");
eq(m.decoded[0][0], "position", "position decoded first");
eq(m.decoded[1], ["alt", "35000 ft"], "altitude");

const wx = DL.messages.weatherFields({ Station: "SBGR", Day: 6, Hour: 14, Minute: 0, Wind: { Direction: 160, Speed: 8, Unit: "kt" },
  Visibility: { Value: 9999, Unit: "m" }, Clouds: [{ Cover: "FEW", HeightFt: 3000 }], TempC: 24, DewPointC: 18, QNH: { Value: 1017, Unit: "hpa" },
  Trends: [{ Type: "NOSIG" }], Unparsed: ["XYZ"] });
const f = Object.fromEntries(wx.fields);
eq(f["wx.station"], "SBGR", "station");
eq(f["wx.temp"], "24 °C / 18 °C", "temperature");
eq(f["wx.qnh"], "1017 hPa", "qnh");
eq(f["wx.wind"], "160° · 8 kt", "wind");
eq(wx.unparsed, ["XYZ"], "unparsed");

// the map: Web Mercator as the tile servers use it
const p0 = DL.map.project(0, 0, 1);
eq([p0.x, p0.y], [256, 256], "origin at zoom 1");
const back = DL.map.unproject(DL.map.project(-23.43, -46.47, 7).x, DL.map.project(-23.43, -46.47, 7).y, 7);
if (Math.abs(back.lat + 23.43) > 1e-6 || Math.abs(back.lon + 46.47) > 1e-6) { console.error("unproject", back); process.exit(1); }
const ts = DL.map.tilesFor(100, 100, 800, 460, 2);
eq(ts.length, 4 * 3, "tiles covering 800x460 at zoom 2");
eq(ts.every((t) => t.x >= 0 && t.x < 4 && t.y >= 0 && t.y < 4), true, "tiles inside the world");
const wrap = DL.map.tilesFor(-300, 0, 800, 100, 2);
eq(wrap[0].x, 2, "x wraps around the world");
eq(DL.map.fitZoom([{ lat: -23.4, lon: -46.4 }, { lat: -22.9, lon: -43.2 }]) > 5, true, "a close pair zooms in");
eq(DL.map.fitZoom([{ lat: -60, lon: -170 }, { lat: 60, lon: 170 }]), 2, "the whole world stays at the minimum");

// the map: marker size follows the zoom as on the host's map, the course points from the older position to the newer
eq([DL.map.iconScale(2), DL.map.iconScale(4), DL.map.iconScale(8), DL.map.iconScale(12), DL.map.iconScale(16)], [20, 22, 33, 44, 44], "icon scale");
eq(Math.round(DL.map.bearing({ lat: 0, lon: 0 }, { lat: 1, lon: 0 })), 0, "north");
eq(Math.round(DL.map.bearing({ lat: 0, lon: 0 }, { lat: 0, lon: 1 })), 90, "east");
eq(DL.map.bearing({ lat: 1, lon: 1 }, { lat: 1, lon: 1 }), null, "no course without movement");
const mk = DL.map.markerHTML({ reg: "PR-XBA", flight: "LA3301", source: "adsc", track: 45 }, 10, 20, 30, false);
eq([mk.includes('class="ac-marker"'), mk.includes("rotate(45deg)"), mk.includes("data-k='airliner'"), mk.includes('class="ac-label"'), mk.includes("--ring:#a78bfa")], [true, true, true, true, true], "marker");
// the card: hover shows, leaving hides, a click pins, a second click or a click outside closes, hover never steals a pinned card
const c0 = { reg: "", pinned: false }, card = DL.map.card;
eq(card(c0, "enter", "A"), { reg: "A", pinned: false }, "hover");
eq(card({ reg: "A", pinned: false }, "leave", "A"), c0, "leave");
eq(card({ reg: "A", pinned: false }, "click", "A"), { reg: "A", pinned: true }, "click pins");
eq(card({ reg: "A", pinned: true }, "leave", "A"), { reg: "A", pinned: true }, "pinned stays");
eq(card({ reg: "A", pinned: true }, "enter", "B"), { reg: "A", pinned: true }, "hover does not steal");
eq(card({ reg: "A", pinned: true }, "click", "B"), { reg: "B", pinned: true }, "click another");
eq(card({ reg: "A", pinned: true }, "click", "A"), c0, "click again closes");
eq(card({ reg: "A", pinned: true }, "outside", ""), c0, "outside closes");
const pop = DL.map.popupHTML({ reg: "PR-XBA", flight: "LA3301", alt: 35000, level: -14.2, country: { iso: "BR", name: "Brasil" }, source: "adsc", label: "H1", clock: "14:00:00", mode: "acars", freq: "131.550", count: 3 }, true);
eq([pop.includes("<b>LA3301</b>"), pop.includes("map.p_pinned"), pop.includes(DL.count(35000) + " ft"), pop.includes("-14.2 dB"), pop.includes('class="flag">BR'), pop.includes("map.l_adsc"), pop.includes("ACARS 131.550")], [true, true, true, true, true, true, true], "card lines");

// the configuration pages: key paths and the OpenWebRX link
const doc = { a: { b: 1 } };
DL.cfgPath.set(doc, "a.c.d", 2);
DL.cfgPath.set(doc, "a.b", undefined);
eq(doc, { a: { c: { d: 2 } } }, "setp creates and deletes");
eq(DL.cfgPath.get(doc, "a.c.d"), 2, "getp");
eq(DL.cfgPath.get(doc, "x.y"), undefined, "getp on a missing path");
eq(DL.parseLink("https://rx.example:8073/#freq=131725000,secondary_mod=acars"), { url: "https://rx.example:8073/", freq: 131725000, mode: "acars" }, "link");
eq(DL.parseLink("spy.example:5555"), { url: "spy.example:5555" }, "plain address");

// the receiver form: only what the driver can do, and the ranges the receiver tells
const has = (h, k) => h.indexOf('data-dvk="' + k + '"') >= 0;
const hf = { id: "airspyhf1", driver: "airspyhf", enabled: true, gain: "auto" };
const keys = ["hf_agc", "hf_threshold", "hf_att", "hf_lna", "ppm", "bias_tee", "gain", "gain_mode", "iq_correction", "direct_sampling", "smart_gain"];
eq(keys.filter((k) => has(DL.deviceForm.html(hf, null), k)), ["hf_agc", "hf_threshold", "hf_att", "hf_lna", "ppm", "bias_tee"], "HF+ form");
const form = DL.deviceForm.html(hf, { sample_rates: [912000, 768000, 256000], bias_tee: false, ppm: true });
eq([has(form, "bias_tee"), form.includes('value="768000"'), form.includes('value="256000"'), form.includes('value="2400000"')], [false, true, false, false], "HF+ capabilities");
const box = (on) => ({ type: "checkbox", checked: on }), pick = (v) => ({ type: "select-one", value: v });
DL.deviceForm.set(hf, "hf_agc", box(false));
DL.deviceForm.set(hf, "hf_att", pick("12"));
DL.deviceForm.set(hf, "hf_lna", box(true));
eq(hf.hfplus, { agc_off: true, attenuation_db: 12, lna: true }, "HF+ settings stored");
DL.deviceForm.set(hf, "hf_agc", box(true));
DL.deviceForm.set(hf, "hf_att", pick("0"));
DL.deviceForm.set(hf, "hf_lna", box(false));
eq("hfplus" in hf, false, "HF+ defaults are not stored");
const rtl = { id: "dongle1", driver: "rtlsdr", enabled: true };
eq([has(DL.deviceForm.html(rtl, null), "direct_sampling"), has(DL.deviceForm.html(rtl, { direct_sample: false }), "direct_sampling"), has(DL.deviceForm.html(rtl, null), "hf_agc")], [true, false, false], "direct sampling offered");
DL.deviceForm.set(rtl, "direct_sampling", pick("q"));
eq(rtl.direct_sampling, "q", "direct sampling stored");
DL.deviceForm.set(rtl, "direct_sampling", pick(""));
eq("direct_sampling" in rtl, false, "automatic is not stored");

// removing a receiver frees the channels pinned to it, and only those
const two = { devices: [{ id: "a" }, { id: "b" }], channels: [{ id: "x", device: "a" }, { id: "y", device: "b" }, { id: "z" }] };
DL.removeDevice(two, "a");
eq(two, { devices: [{ id: "b" }], channels: [{ id: "x" }, { id: "y", device: "b" }, { id: "z" }] }, "receiver removed");
console.log("ok");
`

func TestMessageLogicWithoutABrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	for _, name := range []string{"pager.js", "filters.js", "messages.js", "map.js", "devices.js", "config.js"} {
		b, err := os.ReadFile(filepath.Join("js", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(testtmp.Dir(t), "logic.js")
	if err := os.WriteFile(script, []byte(logicScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The weather words are looked up by code at run time, so the locale files must carry every code the decoder can report.
func TestWeatherPhenomenaAreTranslated(t *testing.T) {
	en := map[string]string{}
	if err := json.Unmarshal([]byte(readAll(t)["locales/en.json"]), &en); err != nil {
		t.Fatal(err)
	}
	for _, c := range strings.Fields("MI PR BC DR BL SH TS FZ DZ RA SN SG IC PL GR GS UP FG VA BR HZ DU FU SA PY SQ PO DS SS FC") {
		if en["wx.p."+c] == "" {
			t.Errorf("no translation for the weather code %s", c)
		}
	}
}

// The spectrum, the waterfall and the level controls are the plot kit's, the same files the airband serves; this module
// must not carry a copy of them (a difference between the two screens would be a defect).
func TestWebDoesNotForkPlotKit(t *testing.T) {
	for _, name := range []string{"spectrum.js", "waterfall.js", "plotview.js", "levels.js"} {
		if _, err := os.Stat(filepath.Join("js", name)); err == nil {
			t.Errorf("web/js/%s is a copy of the plot kit's file", name)
		}
	}
	served := readAll(t)
	for _, name := range []string{"js/spectrum.js", "js/waterfall.js", "js/plotview.js", "js/levels.js"} {
		if served[name] == "" {
			t.Errorf("the plot kit's %s is not served", name)
		}
	}
	// and nothing here draws a spectrum or a waterfall of its own
	for _, name := range []string{"js/channels.js", "js/plothost.js", "js/stats.js"} {
		if strings.Contains(served[name], "getImageData") || strings.Contains(served[name], "putImageData") {
			t.Errorf("%s paints pixels: spectrum and waterfall belong to the plot kit", name)
		}
	}
}
