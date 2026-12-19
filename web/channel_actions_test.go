package web

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// channelActionsScript runs js/channels.js without a browser: the bin asks first and only the "Delete" answer
// changes the configuration; Cancel (or no dialog) never reaches it.
const channelActionsScript = `
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
let answer = "", updates = [], asked = null;
const none = () => {};
const win = {
  DL: { $: () => null, esc: (s) => String(s), t: (k, p) => (p ? k + JSON.stringify(p) : k), num: (s) => String(s), toast: none,
    app: { onStatus: none, onTab: none, onData: none },
    ask: (o) => { asked = o; return Promise.resolve(answer); } },
  AB: { config: { update: (fn) => { const c = { channels: [{ id: "a", freq_hz: 131550000 }, { id: "b", freq_hz: 131725000, label: "Voice" }] }; fn(c); updates.push(c.channels.map((x) => x.id)); return Promise.resolve(); } } },
  document: { addEventListener: none }
};
win.window = win;
win.setTimeout = () => 0;
win.clearTimeout = none;
vm.createContext(win);
vm.runInContext(fs.readFileSync(path.join(process.argv[2], "channels.js"), "utf8"), win, { filename: "channels.js" });
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) { console.error(what + ": " + JSON.stringify(a) + " != " + JSON.stringify(b)); process.exit(1); } };
const list = [{ id: "a", freq_hz: 131550000 }, { id: "b", freq_hz: 131725000, label: "Voice" }];
(async () => {
  const C = win.DL.channels;
  eq(await C.askRemove("b", list), false, "cancelled");
  eq(updates.length, 0, "cancel never changes the configuration");
  eq([asked.title, asked.danger, asked.yes], ['ch.del_title{"name":"Voice 131.725 MHz"}', true, "ch.del_yes"], "the dialog names the channel");
  answer = "alt";
  eq(await C.askRemove("b", list), false, "another answer");
  eq(await C.askRemove("zzz", list), false, "unknown channel");
  eq(updates.length, 0, "nothing changed");
  answer = "yes";
  eq(await C.askRemove("b", list), true, "confirmed");
  eq(updates, [["a"]], "only the confirmed channel is gone");
  console.log("ok");
})();
`

func TestChannelDeleteAsksAndCancelChangesNothing(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	b, err := os.ReadFile(filepath.Join("js", "channels.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "channels.js"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(testtmp.Dir(t), "run.js")
	if err := os.WriteFile(script, []byte(channelActionsScript), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script, dir).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The channel rows carry the pencil and the bin, the old browser confirm is gone and the edit dialog exists.
func TestChannelRowsHaveEditAndDelete(t *testing.T) {
	files := readAll(t)
	js, page := files["js/channels.js"], files["index.html"]
	if strings.Contains(js, "g.confirm(") {
		t.Error("channels.js still uses the browser confirm for deleting")
	}
	for _, want := range []string{`data-edit="`, `data-del="`, `askRemove(`} {
		if !strings.Contains(js, want) {
			t.Errorf("channels.js lacks %s", want)
		}
	}
	for _, want := range []string{`id="chEditDlg"`, `id="ceSave"`, `id="ceDev"`} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
}
