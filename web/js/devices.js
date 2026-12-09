/* FD Datalink UI: the rules of the Devices tab that need no page (tested without a browser), and the confirmation
 * dialog every page of this interface uses.
 *
 *   DL.devices.view(unit, devices, sharedAvailable)   how a receiver found on this computer is shown and what it offers
 *   DL.devices.recommend(found, devices)             the free dongle to suggest instead of sharing one (null: none)
 *   DL.devices.choices(device, found, devices)       the units a configured local entry may use (never typed)
 *   DL.devices.pick(device, unit)                    point the entry at that unit
 *   DL.devices.isRemote(driver)                      a receiver that is reached by address (the only ones typed)
 *   DL.ask({title, body, yes, danger, alt})           Promise of "yes", "alt" or "" (cancelled); body is plain text,
 *                                                     or {html} built by the caller with DL.esc
 */
(function (g) {
  "use strict";
  var DL = g.DL;

  // REMOTE: receivers reached by an address (a file path for a recording): the only devices whose place is typed.
  var REMOTE = { rtltcp: 1, spyserver: 1, sdrpp: 1, iqfile: 1 };
  // HF_FIRST: receivers that do not tune the VHF band of ACARS and VDL2 (an HF+ Discovery does, but HF is its point).
  var HF_FIRST = { airspyhf: 1 };
  // VOICE: the owner name the device manager gives a dongle held by the voice receiver of the host application.
  var VOICE = "airband";

  function isRemote(driver) { return !!REMOTE[driver]; }

  // sameUnit: the entry names this unit (the receiver's own rule: serial, then id, key or url).
  function sameUnit(x, u) {
    if (x.driver && u.driver && x.driver !== u.driver) return false;
    return !!(x.serial && u.serial === x.serial) || u.id === x.id || u.key === x.id || !!(x.url && u.id === x.url);
  }

  function usedBy(u, list) {
    return (list || []).filter(function (x) { return x.driver !== "shared" && sameUnit(x, u); })[0] || null;
  }

  // free: plugged in and idle, not held by anyone, not an ambiguous serial, and not in this receiver's configuration.
  function free(u, list) {
    return u.state === "detected" && !u.external && !u.duplicate && !usedBy(u, list);
  }

  function name(u) { return u.name || u.tuner || u.driver + " " + (u.serial || u.id); }

  // view: kind is mine | shared | voice | busy | lost | dup | free; act is the button the card offers (use, release,
  // share, unshare or "").
  function view(u, list, sharedAvailable) {
    var mine = usedBy(u, list), v = { name: name(u), kind: "free", cls: "", pill: "dev.found_free", text: "dev.free_text", act: "use", entry: "" };
    if (u.state === "lost") return Object.assign(v, { kind: "lost", cls: "bad", pill: "dev.found_lost", text: "dev.lost_text", act: mine ? "release" : "", entry: mine ? mine.id : "" });
    if (mine) return Object.assign(v, { kind: "mine", cls: "acc", pill: "dev.found_in", text: "dev.mine_text", act: "release", entry: mine.id });
    var held = u.external || u.state !== "detected"; // open by someone else (busy, or leased in a shared manager)
    if (held && u.owner === VOICE) {
      var shared = (list || []).filter(function (x) { return x.driver === "shared"; })[0];
      if (shared) return Object.assign(v, { kind: "shared", cls: "warn", pill: "dev.found_shared", text: "dev.shared_text", act: "unshare", entry: shared.id });
      return Object.assign(v, { kind: "voice", cls: "vio", pill: "dev.found_voice", text: sharedAvailable ? "dev.voice_text" : "dev.voice_alone", act: sharedAvailable ? "share" : "" });
    }
    if (held) return Object.assign(v, { kind: "busy", cls: "bad", pill: "dev.found_busy", text: "dev.busy_text", act: "" });
    if (u.duplicate) return Object.assign(v, { kind: "dup", cls: "warn", pill: "dev.found_dup", text: "dev.dup_text", act: "" });
    if (HF_FIRST[u.driver]) v.text = "dev.free_hf";
    return v;
  }

  // recommend: the free dongle to use instead of sharing one, a VHF one first (ACARS and VDL2 are VHF).
  function recommend(found, list) {
    var f = (found || []).filter(function (u) { return free(u, list); });
    return f.filter(function (u) { return !HF_FIRST[u.driver]; })[0] || f[0] || null;
  }

  // choices: the units of the entry's driver it may point at: its own and the free ones. The current one stays listed
  // (as "not plugged in") when it is absent, so a dongle unplugged for a moment is not forgotten.
  function choices(dv, found, list) {
    var out = [], own = false;
    (found || []).forEach(function (u) {
      if (u.driver !== dv.driver) return;
      var it = sameUnit(dv, u);
      if (!it && !free(u, list)) return;
      own = own || it;
      out.push({ key: u.key, name: name(u), serial: u.serial || "", current: it, absent: false });
    });
    if (!own && (dv.serial || dv.url)) out.unshift({ key: "", name: dv.serial || dv.url, serial: dv.serial || "", current: true, absent: true });
    return out;
  }

  // pick points the entry at the unit: by serial when it has one, else by the driver's id (as a found unit is added).
  function pick(dv, u) {
    delete dv.serial;
    delete dv.url;
    if (u.serial) dv.serial = u.serial;
    if (dv.driver === "soapy" || !u.serial) dv.url = u.id;
    return dv;
  }

  DL.devices = { view: view, recommend: recommend, choices: choices, pick: pick, isRemote: isRemote, sameUnit: sameUnit, free: free, name: name };

  // ---- the confirmation dialog ------------------------------------------------------------------------------------------

  var pending = null;

  function finish(v) {
    var dlg = DL.$("askDlg"), p = pending;
    pending = null;
    if (dlg && dlg.open) dlg.close();
    if (p) p(v);
  }

  DL.ask = function (o) {
    var dlg = DL.$("askDlg");
    if (!dlg || !dlg.showModal) return Promise.resolve(""); // no dialog, no action: never act without the answer
    if (pending) finish("");
    DL.$("askTitle").textContent = o.title || "";
    var body = DL.$("askBody");
    if (o.body && o.body.html !== undefined) body.innerHTML = o.body.html; else body.textContent = o.body || "";
    var yes = DL.$("askYes"), alt = DL.$("askAlt");
    yes.textContent = o.yes || DL.t("app.ok");
    yes.className = "btn sm " + (o.danger ? "danger" : "primary");
    alt.hidden = !o.alt;
    alt.textContent = o.alt || "";
    DL.$("askNo").textContent = o.no || DL.t("app.cancel");
    return new Promise(function (resolve) {
      pending = resolve;
      dlg.showModal();
      (o.danger ? DL.$("askNo") : yes).focus(); // a destructive answer is never the one Enter gives
    });
  };

  g.document.addEventListener("DOMContentLoaded", function () {
    var dlg = DL.$("askDlg");
    if (!dlg) return;
    DL.$("askNo").addEventListener("click", function () { finish(""); });
    DL.$("askYes").addEventListener("click", function () { finish("yes"); });
    DL.$("askAlt").addEventListener("click", function () { finish("alt"); });
    dlg.addEventListener("cancel", function (e) { e.preventDefault(); finish(""); });
    dlg.addEventListener("close", function () { if (pending) finish(""); });
  });
})(window);
