package web

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// periodScript loads the plot kit's period.js and stats.js against a bare stub of the page and checks the periods
// the filter computes (the kit's own tests cover it too), the address it asks, and that a reset is never sent without
// the typed word.
const periodScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const dir = process.argv[2];
const win = { DL: {}, AB: {}, Promise, Date, JSON, Math, encodeURIComponent };
const DL = win.DL;
DL.$ = () => ({ addEventListener() {} });
DL.esc = (s) => String(s);
DL.t = (k, p) => (p ? k + JSON.stringify(p) : k);
DL.num = (s) => String(s);
DL.count = (n) => String(n);
DL.i18n = { lang: () => "en" };
DL.lsGet = () => null;
DL.lsSet = () => {};
Object.assign(win.AB, { t: DL.t, i18n: DL.i18n, lsGet: DL.lsGet, lsSet: DL.lsSet });
DL.app = { onData() {}, onStatus() {}, onTab() {}, locked: () => false, tab: () => "msgs", status: () => null };
const posts = [];
DL.api = { get: () => Promise.resolve({}), post: (p, b) => { posts.push([p, b]); return Promise.resolve({}); } };
vm.createContext(win);
win.window = win;
for (const f of ["period.js", "stats.js"]) vm.runInContext(fs.readFileSync(path.join(dir, f), "utf8"), win, { filename: f });
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };
const now = new Date(2026, 11, 9, 14, 32);
const AP = win.AB.period;
const P = (o) => Object.assign(AP.defaults(now), o);
const span = (r) => [r.from.getTime(), r.to.getTime(), r.step];

eq(span(AP.range(P({ mode: "today" }), now)), [new Date(2026, 11, 9).getTime(), new Date(2026, 11, 10).getTime(), "hour"], "today");
eq(span(AP.range(P({ mode: "day", day: "2026-02-28" }), now)), [new Date(2026, 1, 28).getTime(), new Date(2026, 2, 1).getTime(), "hour"], "a day");
eq(span(AP.range(P({ mode: "month", month: "2026-12" }), now)), [new Date(2026, 11, 1).getTime(), new Date(2027, 0, 1).getTime(), "day"], "a month");
eq(span(AP.range(P({ mode: "year", year: "2025" }), now)), [new Date(2025, 0, 1).getTime(), new Date(2026, 0, 1).getTime(), "month"], "a year");
eq(span(AP.range(P({ mode: "hours", hday: "2026-12-08", hFrom: 18, hTo: 6 }), now)), [new Date(2026, 11, 8, 6).getTime(), new Date(2026, 11, 8, 19).getTime(), "hour"], "hours in any order, the last one included");
eq(span(AP.range(P({ mode: "custom", from: "2026-12-01T10:00", to: "2026-12-02T09:00" }), now)), [new Date(2026, 11, 1, 10).getTime(), new Date(2026, 11, 2, 9).getTime(), "hour"], "short custom period by hour");
eq(AP.range(P({ mode: "custom", from: "2026-11-01T00:00", to: "2026-12-01T00:00" }), now).step, "day", "long custom period by day");
eq(span(AP.range(P({ mode: "custom", from: "2026-12-05T00:00", to: "2026-12-01T00:00" }), now)), [now.getTime() - 7 * 864e5, now.getTime(), "day"],"a reversed custom period falls back to the last 7 days");

const s = P({ mode: "month", month: "2026-12" });
AP.step(s, 1);
eq(s.month, "2027-01", "next month over the year");
const d = P({ mode: "day", day: "2026-03-01" });
AP.step(d, -1);
eq(d.day, "2026-02-28", "previous day over the month");
const y = P({ mode: "year", year: "2026" });
AP.step(y, -1);
eq(y.year, "2025", "previous year");

const r = { from: new Date(Date.UTC(2026, 11, 9, 3)), to: new Date(Date.UTC(2026, 11, 10, 3)) };
eq(DL.counters.path(r), "counters?from=2026-12-09T03%3A00%3A00Z&to=2026-12-10T03%3A00%3A00Z", "address of a period");
eq(DL.counters.path(r, "day").endsWith("&series=day"), true, "address with a series");

eq([DL.counters.canReset("RESET"), DL.counters.canReset(" RESET "), DL.counters.canReset("reset"), DL.counters.canReset(""), DL.counters.canReset(null)], [true, true, false, false, false], "typed word");
DL.counters.reset("labels", "reset").then(() => { console.error("a reset without the word was sent"); process.exit(1); }, () => {
  eq(posts.length, 0, "nothing posted without the word");
  return DL.counters.reset("labels", "RESET");
}).then(() => {
  eq(posts, [["counters/reset", { family: "labels", confirm: "RESET" }]], "the reset posted");
  console.log("ok");
});
`

func TestPeriodAndResetLogicWithoutABrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir, files := testtmp.Dir(t), readAll(t) // period.js is the plot kit's: take the files as served
	for _, name := range []string{"period.js", "stats.js"} {
		b, ok := files["js/"+name]
		if !ok {
			t.Fatalf("js/%s is not served", name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(testtmp.Dir(t), "period.js")
	if err := os.WriteFile(script, []byte(periodScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}
