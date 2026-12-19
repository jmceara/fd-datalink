package web

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// devicesScript runs js/devices.js without a browser: how each receiver found is shown and what it offers, the free
// dongle recommended instead of sharing one, the units a configured entry may point at (never typed) and the dialog
// that answers "cancelled" when it cannot be shown.
const devicesScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const win = { DL: { $: () => null, t: (k) => k }, document: { addEventListener() {} } };
vm.createContext(win);
win.window = win;
vm.runInContext(fs.readFileSync(path.join(process.argv[2], "devices.js"), "utf8"), win, { filename: "devices.js" });
const D = win.DL.devices;
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };

const found = [
  { key: "rtlsdr:00000101", driver: "rtlsdr", id: "0", serial: "00000101", name: "RTL-SDR Blog V4", state: "running" },
  { key: "rtlsdr:00000102", driver: "rtlsdr", id: "1", serial: "00000102", name: "Generic", state: "busy", owner: "airband" },
  { key: "rtlsdr:00000103", driver: "rtlsdr", id: "2", serial: "00000103", state: "busy", owner: "adsb", external: true },
  { key: "airspyhf:3A2F", driver: "airspyhf", id: "hf0", serial: "3A2F", name: "HF+ Discovery", state: "detected" },
  { key: "rtlsdr:00000104", driver: "rtlsdr", id: "3", serial: "00000104", name: "RTL-SDR Blog V3", state: "detected" },
  { key: "rtlsdr:00000001", driver: "rtlsdr", id: "4", serial: "00000001", state: "detected", duplicate: true },
  { key: "rtlsdr:00000105", driver: "rtlsdr", id: "5", serial: "00000105", state: "lost" }
];
const cfg = [{ id: "dongle1", driver: "rtlsdr", serial: "00000101" }];
const kinds = (list, share) => found.map((u) => { const v = D.view(u, list, share); return v.kind + ":" + v.act; });
eq(kinds(cfg, true), ["mine:release", "voice:share", "busy:", "free:use", "free:use", "dup:", "lost:"], "views");
eq(kinds(cfg, false)[1], "voice:", "no share offered when the host cannot share");
eq(kinds(cfg.concat([{ id: "shared1", driver: "shared" }]), true)[1], "shared:unshare", "a shared entry shows on the voice dongle");
eq(D.view(found[0], cfg, true).entry, "dongle1", "the entry is named");
eq(D.view(found[3], cfg, true).text, "dev.free_hf", "HF receiver says so");

// the recommendation: a free VHF dongle first, never one in use, held, ambiguous or unplugged
eq(D.recommend(found, cfg).key, "rtlsdr:00000104", "VHF first");
eq(D.recommend(found, cfg.concat([{ id: "dongle2", driver: "rtlsdr", serial: "00000104" }])).key, "airspyhf:3A2F", "HF when nothing else");
eq(D.recommend(found.slice(0, 3), cfg), null, "nothing free");

// the units an entry may use: its own and the free ones of its driver; an absent one stays listed
eq(D.choices(cfg[0], found, cfg).map((u) => u.key + (u.current ? "*" : "")), ["rtlsdr:00000101*", "rtlsdr:00000104"], "choices");
const gone = { id: "dongle9", driver: "rtlsdr", serial: "0000ABCD" };
eq(D.choices(gone, found, [gone]).map((u) => [u.key, u.absent]), [["", true], ["rtlsdr:00000104", false]], "absent unit kept");
eq(D.pick({ id: "x", driver: "rtlsdr", serial: "old" }, found[4]), { id: "x", driver: "rtlsdr", serial: "00000104" }, "pick by serial");
eq(D.pick({ id: "s", driver: "soapy", serial: "old" }, { id: "driver=lime", serial: "L1" }), { id: "s", driver: "soapy", serial: "L1", url: "driver=lime" }, "soapy keeps its id");
eq(["rtlsdr", "airspy", "soapy", "rtltcp", "spyserver", "sdrpp", "iqfile"].map(D.isRemote), [false, false, false, true, true, true, true], "only remote types are typed");

win.DL.ask({ title: "x" }).then((a) => { eq(a, "", "no dialog, no answer"); console.log("ok"); });
`

func TestDeviceRulesWithoutABrowser(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	b, err := os.ReadFile(filepath.Join("js", "devices.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "devices.js"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(testtmp.Dir(t), "devices.js")
	if err := os.WriteFile(script, []byte(devicesScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// No serial or address is typed for a dongle: the page has no free-text serial field, the add row only offers the
// receivers reached by an address, and the address field starts hidden.
func TestDevicesAreChosenNotTyped(t *testing.T) {
	files := readAll(t)
	page, cfg := files["index.html"], files["js/config.js"]
	if strings.Contains(cfg, `"dev.serial", '<input`) || strings.Contains(cfg, `o.serial = v`) {
		t.Error("a serial can still be typed")
	}
	if !strings.Contains(page, `id="dvUrlField" hidden`) {
		t.Error("the address field must start hidden (it appears for remote types only)")
	}
	for _, local := range []string{`value="rtlsdr"`, `value="airspy"`, `value="airspyhf"`, `value="soapy"`} {
		if strings.Contains(page, `<option `+local) {
			t.Errorf("the add row still offers a local driver: %s", local)
		}
	}
	if !strings.Contains(page, `id="askDlg"`) || !strings.Contains(cfg, "dev.rec_use") {
		t.Error("the shared-dongle dialog with the recommended dongle is missing")
	}
}
