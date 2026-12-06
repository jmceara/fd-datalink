package web

import (
	"encoding/json"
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
vm.createContext(win);
win.window = win;
for (const f of ["pager.js", "messages.js"]) vm.runInContext(fs.readFileSync(path.join(dir, f), "utf8"), win, { filename: f });
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };

eq(DL.pagerPages(1, 1), [1], "one page");
eq(DL.pagerPages(65, 1), [1, 2, 0, 65], "first of 65");
eq(DL.pagerPages(65, 3), [1, 2, 3, 4, 0, 65], "third of 65");
eq(DL.pagerPages(65, 65), [1, 0, 64, 65], "last of 65");
eq(DL.pagerPages(5, 3), [1, 2, 3, 4, 5], "all shown");

const none = { q: "", cat: "", hide: false, dir: "all" };
eq(DL.messages.query(0, 20, none), "messages?limit=20&offset=0&lang=pt", "plain query");
eq(DL.messages.query(40, 50, { q: "PR AB&C", cat: "", hide: true, dir: "up" }),
  "messages?limit=50&offset=40&lang=pt&filter_text=PR%20AB%26C&filter_not_category=link&filter_direction=uplink", "filtered query");
eq(DL.messages.query(0, 100, { q: "", cat: "weather", hide: true, dir: "dn" }),
  "messages?limit=100&offset=0&lang=pt&filter_category=weather&filter_direction=downlink", "category wins over hide");

const m = DL.messages.fromAPI({ id: 5, time: "2026-12-06T14:00:00Z", direction: "downlink", registration: "PR-AAA", flight: "G31", label: "H1",
  freq_mhz: 131.55, level_db: -15, corrected: 2, category: "position", text: "x", station: "", country: { iso: "BR", name: "Brasil" },
  position: { lat: -23.43, lon: -46.47, alt_ft: 35000 }, weather: [] });
eq([m.dir, m.cls, m.level, m.freq, m.operator, m.remote], ["dn", "pos", 4, "131.550", "Brasil", false], "fromAPI");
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
console.log("ok");
`

func TestMessageLogicWithoutABrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	for _, name := range []string{"pager.js", "messages.js"} {
		b, err := os.ReadFile(filepath.Join("js", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(t.TempDir(), "logic.js")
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
