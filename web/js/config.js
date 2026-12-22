/* FD Datalink UI: the pages that edit the configuration: Devices (with the remote receivers), Outputs and Settings.
 * Every field that carries data-cfg="section.key" is read from GET /api/config and written back to its own section
 * when it changes; a field inside a data-draft card is written only by that card's Save button. A refused document
 * (422) names the fields, which are marked with the server's words. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var $ = DL.$, esc = DL.esc;
  var live = false, cfg = null, devState = {}, outState = {}, timer = 0, REFRESH_MS = 5000;

  function getp(o, path) {
    return path.split(".").reduce(function (x, k) { return x == null ? x : x[k]; }, o);
  }
  function setp(o, path, v) {
    var ks = path.split("."), last = ks.pop();
    ks.forEach(function (k) { if (o[k] == null || typeof o[k] !== "object") o[k] = {}; o = o[k]; });
    if (v === undefined) delete o[last]; else o[last] = v;
  }
  DL.cfgPath = { get: getp, set: setp };

  // fromField turns what a field holds into the JSON value of its key.
  function fromField(el) {
    var kind = el.getAttribute("data-kind");
    if (kind === "bool") return el.checked;
    var v = el.value.trim();
    if (kind === "int") return v === "" ? undefined : Math.round(+v);
    if (kind === "float") return v === "" ? undefined : +v.replace(",", ".");
    if (kind === "list") return v ? v.split(",").map(function (x) { return x.trim(); }).filter(Boolean) : [];
    return v;
  }
  function toField(el, v) {
    var kind = el.getAttribute("data-kind");
    if (v === undefined && el.hasAttribute("data-default")) v = el.getAttribute("data-default");
    if (kind === "bool") { el.checked = !!v; return; }
    if (kind === "list") v = (v || []).join(", ");
    v = v == null ? "" : String(v);
    if (el.tagName === "SELECT" && v !== "" && !Array.prototype.some.call(el.options, function (o) { return o.value === v; })) {
      var o = d.createElement("option");
      o.value = v;
      o.textContent = v;
      el.appendChild(o);
    }
    el.value = v;
  }

  function mark(el, msg) {
    var f = el.closest ? el.closest(".field") : null;
    if (!f) return;
    var e = f.querySelector(".err");
    if (!msg) { if (e) e.remove(); return; }
    if (!e) {
      e = d.createElement("span");
      e.className = "err lost small";
      e.setAttribute("role", "alert");
      f.appendChild(e);
    }
    e.textContent = msg;
  }

  // save runs fn on the document and writes the sections it changed; a refusal marks the fields it names.
  function save(fn, quiet) {
    return g.AB.config.update(fn).then(function (c) {
      cfg = c;
      if (!quiet) DL.toast(DL.t("app.saved"));
      return c;
    }, function (e) {
      if (e.fields) {
        DL.all("[data-cfg]").forEach(function (el) { mark(el, e.fields[el.getAttribute("data-cfg")]); });
        DL.toast(Object.keys(e.fields).map(function (k) { return e.fields[k]; })[0] || DL.t("err.save"));
      } else {
        DL.toast(e.code === "managed_by_host" ? DL.t("set.managed") : DL.t("err.save"));
      }
      throw e;
    });
  }

  // ---- Settings ---------------------------------------------------------------------------------------------------------

  function fill(c) {
    cfg = c;
    DL.all("[data-cfg]").forEach(function (el) {
      var path = el.getAttribute("data-cfg"), v = getp(c, path);
      if (Object.prototype.hasOwnProperty.call(draft, path)) return; // an edit not applied yet stays on screen
      if (path === "map.source" && !v) v = (DL.app.status() || {}).map && DL.app.status().map.source;
      if (el.type === "password") { el.value = ""; return; } // a secret never comes back
      toField(el, v);
      mark(el, "");
    });
    backend();
  }

  function backend() {
    var net = $("dbBackend").value !== "sqlite";
    DL.all("[data-db]").forEach(function (el) { el.hidden = el.getAttribute("data-db") === "net" ? !net : net; });
  }

  // ---- Cancel / Apply / Save ---------------------------------------------------------------------------------------------
  // A field with data-cfg (outside a card with its own Save button) only changes the draft; the bar of the settings
  // shell then applies it (in force, the file untouched), saves it (applied and written) or cancels every change since
  // the last save. applied: the receiver runs settings applied and not saved.
  var draft = {}, applied = false, shell = null;

  function pending() { return Object.keys(draft).length > 0; }
  function bar() { if (shell) shell.set(pending(), applied); }

  function onField(e) {
    var el = e.target;
    if (!live || !el.getAttribute || !el.getAttribute("data-cfg")) return;
    if (el.closest("[data-draft]")) { if (el.id === "dbBackend") backend(); return; }
    var path = el.getAttribute("data-cfg");
    mark(el, "");
    draft[path] = fromField(el);
    bar();
  }

  // commit writes the draft: persist false = Apply, true = Save (which also writes what an earlier Apply put in force).
  function commit(persist) {
    if (!live) return Promise.resolve();
    var edits = draft;
    return g.AB.config.update(function (c) {
      Object.keys(edits).forEach(function (p) { setp(c, p, edits[p]); });
    }, { persist: persist, force: persist && applied }).then(function (c) {
      cfg = c;
      draft = {};
      applied = !persist && (applied || Object.keys(edits).length > 0);
      fill(c);
      bar();
      DL.toast(DL.t(persist ? "app.saved" : "set.applied"));
    }, function (e) {
      if (e && e.fields) {
        DL.all("[data-cfg]").forEach(function (el) { mark(el, e.fields[el.getAttribute("data-cfg")]); });
        DL.toast(Object.keys(e.fields).map(function (k) { return e.fields[k]; })[0] || DL.t("err.save"));
      } else {
        DL.toast(e && e.code === "managed_by_host" ? DL.t("set.managed") : DL.t("err.save"));
      }
      throw e;
    });
  }

  // cancel forgets the draft and, after an Apply, goes back to the saved settings.
  function cancel() {
    draft = {};
    var back = applied ? g.AB.config.revert() : DL.api.get("config");
    return back.then(function (c) {
      applied = false;
      DL.all("[data-cfg]").forEach(function (el) { mark(el, ""); });
      fill(c);
      bar();
      DL.toast(DL.t("set.reverted"));
    }, function () { bar(); DL.toast(DL.t("err.save")); });
  }

  function mountShell() {
    if (shell || !g.AB.setshell) return;
    shell = g.AB.setshell.mount($("setShell"), {
      key: "dl-set-sec",
      apply: function () { return commit(false); },
      save: function () { return commit(true); },
      cancel: cancel
    });
    bar();
  }

  // state asks the receiver whether settings applied and not saved are in force (another tab may have applied them).
  function state() {
    g.AB.config.unsaved().then(function (u) { applied = u; bar(); }, function () { /* the status poll shows it */ });
  }

  // draftStorage lays the card's fields over the stored storage section.
  function draftStorage(c) {
    DL.all('[data-draft="storage"] [data-cfg]').forEach(function (el) {
      var v = fromField(el);
      if (el.type === "password" && v === "") return; // empty = keep
      setp(c, el.getAttribute("data-cfg"), v);
    });
    var db = c.storage.database || {};
    ["host", "name", "user"].forEach(function (k) { if (db[k] === "") delete db[k]; });
    if (c.storage.backend === "sqlite" && c.storage.path === "") delete c.storage.path;
    return c.storage;
  }

  function dbResult(ok, text) {
    var r = $("dbResult");
    r.hidden = false;
    r.className = "pill " + (ok ? "ok" : "bad");
    r.innerHTML = '<span class="dot"></span>' + esc(text);
  }

  function dbButtons() {
    $("dbTest").addEventListener("click", function () {
      if (!live) return;
      var body = draftStorage(JSON.parse(JSON.stringify(cfg)));
      DL.api.post("storage/test", body).then(function (r) {
        dbResult(r.ok, r.ok ? DL.t("set.db_ok") : DL.t("set.db_fail", { e: r.error || "" }));
      }, function () { dbResult(false, DL.t("set.db_fail", { e: "" })); });
    });
    $("dbSave").addEventListener("click", function () {
      if (!live) return;
      save(function (c) { draftStorage(c); }).then(function () { $("dbPass").value = ""; $("dbError").hidden = true; }, function (e) {
        var f = (e && e.fields) || {};
        $("dbError").hidden = !Object.keys(f).length;
        $("dbError").textContent = Object.keys(f).map(function (k) { return f[k]; }).join(" · ");
      });
    });
  }

  // eraseButton deletes the records after the operator confirms; the page is loaded again so no list shows old rows.
  function eraseButton() {
    $("eraseAll").addEventListener("click", function () {
      if (!live || !g.confirm(DL.t("set.erase_ask"))) return;
      var out = $("eraseResult"), btn = $("eraseAll");
      btn.disabled = true;
      DL.api.post("data/clear", { confirm: true }).then(function () {
        out.hidden = false; out.className = "pill ok"; out.textContent = DL.t("set.erase_done");
        g.setTimeout(function () { g.location.reload(); }, 1500);
      }, function () {
        btn.disabled = false;
        out.hidden = false; out.className = "pill bad"; out.textContent = DL.t("set.erase_failed");
      });
    });
  }

  // ---- Devices ----------------------------------------------------------------------------------------------------------

  var STATE = { running: "dev.s_running", starting: "dev.s_starting", retrying: "dev.s_retrying", stopped: "dev.s_stopped" };

  var calib = {}; // the calibration box of a device: { freq, text, ppm, busy }
  var PLAN_RATES = [240000, 1200000, 1920000, 2400000], RATE_STEP = 12000, NO_SETTINGS = { shared: 1 };
  // the Airspy HF+ rates offered while the receiver has not told its own; its attenuator goes in 6 dB steps
  var HF_RATES = [192000, 384000, 456000, 768000, 912000], HF_ATT_MAX = 48, HF_ATT_STEP = 6;

  // ratesOf lists the sample rates a receiver may be fixed at: multiples of the channel rate.
  function ratesOf(dv, caps) {
    var hf = dv.driver === "airspyhf", own = (hf || dv.driver === "airspy") && caps && caps.sample_rates;
    var list = own ? caps.sample_rates : hf ? HF_RATES : PLAN_RATES;
    list = list.filter(function (r) { return r % RATE_STEP === 0; });
    if (dv.sample_rate && list.indexOf(dv.sample_rate) < 0) list = list.concat([dv.sample_rate]);
    return list.slice().sort(function (a, b) { return a - b; });
  }
  function hint(key) { return '<span class="hint">' + esc(DL.t(key)) + "</span>"; }
  function option(value, current, text) {
    return '<option value="' + esc(value) + '"' + (String(value) === String(current) ? " selected" : "") + ">" + esc(text) + "</option>";
  }
  function field(dv, key, label, control, help, cls) {
    return '<div class="field' + (cls ? " " + cls : "") + '"><label for="dv-' + esc(dv.id) + "-" + key + '">' + esc(DL.t(label)) + "</label>" + control + (help ? hint(help) : "") + "</div>";
  }
  function attrs(dv, key) { return ' id="dv-' + esc(dv.id) + "-" + key + '" data-dvk="' + key + '" data-id="' + esc(dv.id) + '"'; }
  function toggle(dv, key, label, help, on, disabled, cls) {
    return '<div class="opt' + (cls ? " " + cls : "") + '"><label class="toggle"><input type="checkbox"' + attrs(dv, key) + (on ? " checked" : "") + (disabled ? " disabled" : "") +
      '><span class="tr"></span><span>' + esc(DL.t(label)) + "</span></label>" + hint(help) + "</div>";
  }

  function gainFields(dv) {
    var manual = dv.gain && dv.gain !== "auto", mode = manual ? "manual" : "auto";
    return field(dv, "gain_mode", "dev.gain", "<select" + attrs(dv, "gain_mode") + ">" + option("auto", mode, DL.t("dev.gain_auto")) + option("manual", mode, DL.t("dev.gain_manual")) + "</select>", "dev.gain_help") +
      field(dv, "gain", "dev.gain_db", '<input type="number" step="0.1" min="0" max="100"' + attrs(dv, "gain") + ' value="' + esc(manual ? dv.gain : "") + '">', "dev.gain_db_help");
  }

  // The HF+ has no overall gain: its AGC, the AGC threshold and the attenuator (only with the AGC off).
  function hfPlusFields(dv) {
    var h = dv.hfplus || {}, thr = h.agc_threshold_high ? "high" : "low", att = "";
    for (var db = 0; db <= HF_ATT_MAX; db += HF_ATT_STEP) att += option(db, h.attenuation_db || 0, db + " dB");
    return field(dv, "hf_threshold", "dev.hf_threshold", "<select" + attrs(dv, "hf_threshold") + (h.agc_off ? " disabled" : "") + ">" + option("low", thr, DL.t("dev.hf_thr_low")) + option("high", thr, DL.t("dev.hf_thr_high")) + "</select>", "dev.hf_threshold_help") +
      field(dv, "hf_att", "dev.hf_att", "<select" + attrs(dv, "hf_att") + (h.agc_off ? "" : " disabled") + ">" + att + "</select>", "dev.hf_att_help");
  }

  // A SoapySDR module names its own antennas, gain stages and settings: they are typed as the module lists them.
  function pairsText(m) { return Object.keys(m || {}).sort().map(function (k) { return k + "=" + m[k]; }).join(", "); }
  function soapyFields(dv) {
    var s = dv.soapy || {}, text = function (key, label, value, help) {
      return field(dv, key, label, '<input type="text" class="mono"' + attrs(dv, key) + ' value="' + esc(value) + '">', help);
    };
    return text("sp_antenna", "dev.sp_antenna", s.antenna || "", "dev.sp_antenna_help") +
      text("sp_gains", "dev.sp_gains", pairsText(s.gains), "dev.sp_gains_help") +
      text("sp_settings", "dev.sp_settings", pairsText(s.settings), "dev.sp_settings_help");
  }

  // directField chooses between the tuner and the converter inputs of an RTL-SDR; empty = automatic.
  function directField(dv) {
    var v = dv.direct_sampling || "";
    return field(dv, "direct_sampling", "dev.direct", "<select" + attrs(dv, "direct_sampling") + ">" + option("", v, DL.t("dev.direct_auto")) + option("off", v, DL.t("dev.direct_off")) +
      option("i", v, DL.t("dev.direct_i")) + option("q", v, DL.t("dev.direct_q")) + "</select>", "dev.direct_help");
  }

  // settingsOf is the form of one receiver: only what its driver can do.
  function settingsOf(dv, caps) {
    if (NO_SETTINGS[dv.driver]) {
      return hint("dev.shared_settings") + toggle(dv, "allow_time_share", "dev.timeshare", "dev.timeshare_help", dv.allow_time_share, false);
    }
    var file = dv.driver === "iqfile";
    // only a receiver reached by an address has its place typed; a dongle is chosen among the ones found
    var out = DL.devices.isRemote(dv.driver) ? field(dv, "url", "dev.url", '<input type="text" class="mono"' + attrs(dv, "url") + ' value="' + esc(dv.url || "") + '">', "") : unitField(dv);
    if (file) return out;
    var hfplus = dv.driver === "airspyhf", rtl = /^(rtlsdr|rtltcp)$/.test(dv.driver), gains = caps && caps.gains_db || [];
    var grid = hfplus ? hfPlusFields(dv) : gainFields(dv);
    if (rtl && (!caps || caps.direct_sample)) grid += directField(dv);
    if (dv.driver === "soapy") grid += soapyFields(dv);
    grid += field(dv, "ppm", "dev.ppm", '<input type="number" step="1" min="-1000" max="1000"' + attrs(dv, "ppm") + ' value="' + esc(dv.ppm || 0) + '">', "dev.ppm_help");
    grid += field(dv, "sample_rate", "dev.rate", "<select" + attrs(dv, "sample_rate") + ">" + option(0, dv.sample_rate || 0, DL.t("dev.rate_auto")) +
      ratesOf(dv, caps).map(function (r) { return option(r, dv.sample_rate, DL.num(String(r / 1e6)) + " MS/s"); }).join("") + "</select>", "dev.rate_help");
    out += '<div class="form-grid-2">' + grid + "</div>";
    if (gains.length) out += '<span class="hint">' + esc(DL.t("dev.gain_range", { lo: gains[0], hi: gains[gains.length - 1], n: gains.length })) + "</span>";
    if (hfplus) {
      var h = dv.hfplus || {};
      out += toggle(dv, "hf_agc", "dev.hf_agc", "dev.hf_agc_help", !h.agc_off, false) + toggle(dv, "hf_lna", "dev.hf_lna", "dev.hf_lna_help", h.lna, false);
    }
    var locked = !!(caps && caps.bias_tee_locked);
    if (dv.driver !== "spyserver" && (!caps || caps.bias_tee || locked)) out += toggle(dv, "bias_tee", "dev.bias", locked ? "dev.bias_locked" : "dev.bias_help", locked || dv.bias_tee, locked);
    if (rtl) out += toggle(dv, "smart_gain", "dev.smart_gain", "dev.smart_gain_help", dv.smart_gain !== false, false);
    if (!caps || caps.ppm) out += toggle(dv, "ppm_tracking", "dev.ppm_track", "dev.ppm_track_help", dv.ppm_tracking !== false, false);
    if (!/^airspy(hf)?$/.test(dv.driver)) out += toggle(dv, "iq_correction", "dev.iq", "dev.iq_help", dv.iq_correction !== false, false);
    if (/^(rtlsdr|airspy|airspyhf|soapy|rtltcp)$/.test(dv.driver)) out += toggle(dv, "allow_time_share", "dev.turns", "dev.turns_help", dv.allow_time_share, false);
    return out + calibrationOf(dv);
  }

  // unitField: which dongle the entry uses, among the ones found of its driver that are free (never typed).
  function unitField(dv) {
    var list = DL.devices.choices(dv, found, cfg ? cfg.devices : []);
    var opts = list.map(function (u) {
      var text = u.name + (u.serial && u.serial !== u.name ? " · " + u.serial : "") + (u.absent ? " (" + DL.t("dev.unit_absent") + ")" : "");
      return '<option value="' + esc(u.key) + '"' + (u.current ? " selected" : "") + ">" + esc(text) + "</option>";
    }).join("");
    if (!list.length) opts = '<option value="">' + esc(DL.t("dev.unit_none")) + "</option>";
    return field(dv, "unit", "dev.unit", "<select" + attrs(dv, "unit") + (list.length > 1 ? "" : " disabled") + ">" + opts + "</select>", "dev.unit_help");
  }

  function calibrationOf(dv) {
    var c = calib[dv.id];
    var open = '<div class="field"><div class="row"><button class="btn sm" type="button" data-cal="' + esc(dv.id) + '">' + esc(DL.t("dev.calibrate")) + "</button></div>" + hint("dev.calibrate_help") + "</div>";
    if (!c) return open;
    return open + '<div class="row">' + field(dv, "calfreq", "dev.cal_freq", '<input type="text" inputmode="decimal" class="mono" id="dv-' + esc(dv.id) + '-calfreq" data-calfreq="' + esc(dv.id) + '" value="' + esc(c.freq) + '">', "") +
      '<button class="btn sm primary end" type="button" data-calrun="' + esc(dv.id) + '"' + (c.busy ? " disabled" : "") + ">" + esc(DL.t(c.busy ? "dev.cal_measuring" : "dev.cal_measure")) + "</button></div>" +
      (c.text ? '<div class="small" role="status">' + esc(c.text) + "</div>" : "") +
      (c.ppm !== undefined ? '<div class="row"><button class="btn sm" type="button" data-caluse="' + esc(dv.id) + '">' + esc(DL.t("dev.cal_apply", { ppm: c.ppm })) + "</button></div>" : "");
  }

  function devices() {
    var box = $("devList"), at = d.activeElement;
    // never redraw under the operator's fingers: what is being typed would be lost
    if (at && box.contains(at) && /^(text|number|select-one)$/.test(at.type)) return;
    var chans = (cfg.channels || []).filter(function (c) { return c.enabled; }), list = cfg.devices || [];
    var on = list.filter(function (x) { return x.enabled; }).length;
    box.innerHTML = list.map(function (dv) {
      var st = devState[dv.id], key = !dv.enabled ? "dev.s_off" : STATE[st && st.state] || "dev.s_off";
      var n = chans.filter(function (c) { return c.device === dv.id || (!c.device && dv.enabled && on === 1); }).length;
      var kv = '<dt data-i18n="dev.model">' + esc(DL.t("dev.model")) + "</dt><dd>" + esc(dv.driver) + (dv.serial ? " · " + esc(dv.serial) : "") + (dv.url ? " · " + esc(dv.url) : "") + "</dd>";
      if (st && st.centre_hz) kv += "<dt>" + esc(DL.t("dev.centre")) + '</dt><dd class="mono">' + esc(DL.num((st.centre_hz / 1e6).toFixed(3))) + " MHz · " + esc(DL.num((st.sample_rate / 1e6).toFixed(3))) + " MS/s</dd>";
      kv += "<dt>" + esc(DL.t("dev.use")) + "</dt><dd>" + esc(n ? DL.t("dev.carries", { n: n }) : DL.t("dev.no_channels")) + "</dd>";
      if (st && st.smart_gain_db !== undefined) kv += "<dt>" + esc(DL.t("dev.gain_now")) + '</dt><dd class="mono">' + esc(DL.num(String(st.smart_gain_db))) + " dB</dd>";
      if (st && st.ppm_applied !== undefined && st.ppm_applied !== dv.ppm) kv += "<dt>" + esc(DL.t("dev.ppm_now")) + '</dt><dd class="mono">' + esc(st.ppm_applied) + "</dd>";
      if (st && st.skipped) kv += "<dt>" + esc(DL.t("dev.error")) + '</dt><dd class="lost">' + esc(DL.t("dev.skipped", { n: st.skipped })) + "</dd>";
      if (st && st.turns > 1) kv += "<dt>" + esc(DL.t("dev.turns_now")) + '</dt><dd class="lost">' + esc(DL.t("dev.turns_value", { n: st.turns, each: Math.round(100 * (st.shared ? st.shared_fraction || 0 : 1) / st.turns) })) + "</dd>";
      if (st && st.error) kv += '<dt>' + esc(DL.t("dev.error")) + '</dt><dd class="lost">' + esc(st.error) + "</dd>";
      var ok = key === "dev.s_running";
      return '<div class="card"><div class="card-h"><h3>' + esc(dv.id) + '</h3><span class="pill' + (ok ? " ok" : "") + '"><span class="dot"></span><span>' + esc(DL.t(key)) + "</span></span>" +
        '<span class="sp"></span><label class="toggle"><input type="checkbox" data-dv="' + esc(dv.id) + '"' + (dv.enabled ? " checked" : "") + ' aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label>' +
        ' <button class="btn sm" type="button" data-dvdel="' + esc(dv.id) + '" aria-label="' + esc(DL.t("app.remove")) + '">×</button></div><div class="card-b stack"><dl class="kv">' + kv + "</dl>" + settingsOf(dv, st && st.caps) + "</div></div>";
    }).join("") || '<p class="muted">' + esc(DL.t("dev.none")) + "</p>";
  }

  // ---- Receivers found on this computer --------------------------------------------------------------------------------

  var found = [];
  // identity: what the server says about renaming a dongle (rtl_eeprom present or not, and the system); the hint keys are
  // written whole so they are found by the dead-translation check.
  var identity = { available: true, os: "" };
  var IDENTITY_HINT = { windows: "identity.hint_windows", linux: "identity.hint_linux", darwin: "identity.hint_darwin" };
  var PLACE = { rtltcp: "192.0.2.20:1234", spyserver: "spy.example:5555", sdrpp: "192.0.2.40:5259", iqfile: "recordings/capture.cu8?realtime&loop" };

  // entryFor is the configuration of a found unit (antenna power off). One without a serial, and any SoapySDR
  // one, keeps its driver id in url: that id is not a valid entry name.
  function entryFor(u, list) {
    var o = { id: newId(u.driver === "rtlsdr" ? "dongle" : u.driver, list), driver: u.driver, enabled: true, sample_rate: 0, gain: "auto", ppm: 0, bias_tee: false };
    if (u.serial) o.serial = u.serial;
    if (u.driver === "soapy" || !u.serial) o.url = u.id;
    return o;
  }
  DL.foundEntry = entryFor;

  // foundList draws a card per receiver found, with its state and the one thing it offers (use, release, share).
  var ACT = {
    use: ["data-use", "key", "btn sm primary", "dev.use_for"], release: ["data-release", "entry", "btn sm danger", "dev.release"],
    share: ["data-share", "key", "btn sm", "dev.share"], unshare: ["data-unshare", "entry", "btn sm", "dev.unshare"]
  };
  function foundList() {
    var list = cfg.devices || [], shareable = !!(DL.app.status() || {}).shared_available;
    $("dvCount").textContent = DL.t("dev.count", { n: found.length });
    $("dvFound").innerHTML = found.map(function (u) {
      var v = DL.devices.view(u, list, shareable), p = { id: v.entry, owner: u.owner || "?", name: v.name }, a = ACT[v.act];
      var kv = "<dt>" + esc(DL.t("dev.serial")) + '</dt><dd class="mono">' + esc(u.serial || "—") + "</dd><dt>" + esc(DL.t("dev.driver")) + "</dt><dd>" + esc(u.driver) + "</dd>";
      var foot = a ? '<button class="' + a[2] + '" type="button" ' + a[0] + '="' + esc(a[1] === "key" ? u.key : v.entry) + '">' + esc(DL.t(a[3])) + "</button>" : '<span class="small muted">' + esc(DL.t("dev.not_available")) + "</span>";
      // any local RTL-SDR can be renamed (the server refuses one that is busy and says who holds it); the button is off,
      // with what to install, while rtl_eeprom is missing
      if (u.driver === "rtlsdr" && typeof u.index === "number") {
        foot += ' <button class="btn sm" type="button" data-rename="' + esc(u.key) + '"' + (identity.available ? "" : ' disabled title="' + esc(DL.t("identity.no_tool")) + '"') + ">" + esc(DL.t("dev.rename")) + "</button>";
        if (!identity.available) foot += '<p class="small muted">' + esc(DL.t(IDENTITY_HINT[identity.os] || IDENTITY_HINT.linux)) + "</p>";
      }
      return '<div class="card dev-card ' + v.kind + '"><div class="dev-top"><div style="min-width:0;flex:1"><div class="dev-name">' + esc(v.name) + '</div><div class="dev-sub">' + esc(u.driver) + "</div></div>" +
        '<span class="pill ' + v.cls + '"><span class="dot"></span><span>' + esc(DL.t(v.pill, p)) + '</span></span></div><div class="dev-body"><dl class="kv">' + kv + '</dl><p class="small muted">' + esc(DL.t(v.text, p)) + "</p></div>" +
        '<div class="dev-foot">' + foot + "</div></div>";
    }).join("") || '<p class="muted">' + esc(DL.t("dev.found_none")) + "</p>";
  }

  // renameFound opens the plot kit's identity dialog (free check, risks, typed confirmation, backup, read-back) for a unit.
  function renameFound(key) {
    var u = found.filter(function (x) { return x.key === key; })[0];
    if (!u || !g.AB.identity) return;
    g.AB.identity.open({ index: u.index, serial: u.serial || "", name: DL.devices.name(u) }).then(devicesPage, devicesPage);
  }

  // shareAsk: sharing the voice receiver's dongle costs messages, so the dialog first names a free dongle to use
  // instead (with its own button), and only then offers to share.
  function shareAsk() {
    var rec = DL.devices.recommend(found, cfg.devices || []), name = rec ? DL.devices.name(rec) : "";
    var html = rec ? '<div class="rec-box"><b>' + esc(DL.t("dev.rec_title", { name: name, serial: rec.serial || "—" })) + '</b><br><span class="small muted">' + esc(DL.t("dev.rec_text")) + "</span></div>" :
      '<p class="small muted">' + esc(DL.t("dev.rec_none")) + "</p>";
    html += "<p>" + esc(DL.t("dev.share_text")) + '</p><label class="small"><input type="checkbox" id="askTurns"> ' + esc(DL.t("dev.timeshare")) + "</label>";
    return DL.ask({ title: DL.t("dev.share_title"), body: { html: html }, yes: DL.t("dev.share_yes"), alt: rec ? DL.t("dev.rec_use", { name: name }) : "" }).then(function (a) {
      var turns = !!($("askTurns") && $("askTurns").checked);
      if (a === "alt" && rec) return useFound(rec.key);
      if (a !== "yes") return null;
      return save(function (c) {
        var o = { id: newId("shared", c.devices || []), driver: "shared", enabled: true, sample_rate: 0, gain: "auto", ppm: 0, bias_tee: false };
        if (turns) o.allow_time_share = true;
        c.devices = (c.devices || []).concat([o]);
      }).then(devicesPage, devicesPage);
    });
  }

  // releaseAsk takes an entry out of this receiver after the operator confirms it by name.
  function releaseAsk(id, unshare) {
    return DL.ask({ title: DL.t(unshare ? "dev.unshare_title" : "dev.release_title"), body: DL.t(unshare ? "dev.unshare_text" : "dev.release_text", { id: id }),
      yes: DL.t(unshare ? "dev.unshare" : "dev.release"), danger: true }).then(function (a) {
      if (a === "yes") return save(function (c) { removeDevice(c, id); }).then(devicesPage, devicesPage);
    });
  }

  function useFound(key) {
    var u = found.filter(function (x) { return x.key === key; })[0];
    if (u) return save(function (c) { c.devices = (c.devices || []).concat([entryFor(u, c.devices || [])]); }).then(devicesPage, devicesPage);
  }

  // setDevice writes one field of the form into the device; a switch that is on by default is stored only when off.
  function setDevice(x, key, el) {
    var v = el.type === "checkbox" ? el.checked : el.value.trim();
    if (key === "gain_mode") x.gain = v === "manual" ? (x.gain && x.gain !== "auto" ? x.gain : "28") : "auto";
    else if (key === "gain") x.gain = v === "" || !isFinite(+v) ? "auto" : String(+v);
    else if (key === "ppm") x.ppm = Math.round(+v) || 0;
    else if (key === "sample_rate") x.sample_rate = +v || 0;
    else if (key === "smart_gain" || key === "ppm_tracking" || key === "iq_correction") { if (v) delete x[key]; else x[key] = false; }
    else if (key.indexOf("hf_") === 0) setHFPlus(x, key, v);
    else if (key.indexOf("sp_") === 0) setSoapy(x, key, v);
    else if (key === "unit") { var u = found.filter(function (f) { return f.key === v; })[0]; if (u) DL.devices.pick(x, u); }
    else if (key === "url" || key === "direct_sampling") { if (v) x[key] = v; else delete x[key]; }
    else x[key] = v; // bias_tee, allow_time_share
  }

  // setHFPlus keeps only what differs from the HF+ default (AGC on, low threshold, no attenuator, no LNA).
  function setHFPlus(x, key, v) {
    var h = x.hfplus || {};
    if (key === "hf_agc") h.agc_off = !v;
    else if (key === "hf_threshold") h.agc_threshold_high = v === "high";
    else if (key === "hf_att") h.attenuation_db = +v || 0;
    else h.lna = v;
    Object.keys(h).forEach(function (k) { if (!h[k]) delete h[k]; });
    if (Object.keys(h).length) x.hfplus = h; else delete x.hfplus;
  }
  // setSoapy reads "name=value, name=value" lists; a gain list keeps only numbers. Empty fields leave nothing behind.
  function setSoapy(x, key, v) {
    var s = x.soapy || {};
    if (key === "sp_antenna") { if (v) s.antenna = v; else delete s.antenna; }
    else {
      var m = {};
      v.split(",").forEach(function (kv) {
        var i = kv.indexOf("="), k = kv.slice(0, i).trim(), val = kv.slice(i + 1).trim();
        if (i <= 0 || !k) return;
        if (key === "sp_gains") { if (val !== "" && isFinite(+val.replace(",", "."))) m[k] = +val.replace(",", "."); }
        else m[k] = val;
      });
      var name = key === "sp_gains" ? "gains" : "settings";
      if (Object.keys(m).length) s[name] = m; else delete s[name];
    }
    if (Object.keys(s).length) x.soapy = s; else delete x.soapy;
  }
  DL.deviceForm = { html: settingsOf, set: setDevice };

  function changeDevice(el) {
    var id = el.getAttribute("data-id"), key = el.getAttribute("data-dvk");
    if (key === "allow_time_share" && el.checked && !g.confirm(DL.t((cfg.devices || []).some(function (x) { return x.id === id && x.driver === "shared"; }) ? "dev.timeshare_confirm" : "dev.turns_confirm"))) { el.checked = false; return; }
    el.blur(); // so the redraw after the save is not held back
    save(function (c) { edit(c.devices, id, function (x) { setDevice(x, key, el); }); }).then(devicesPage, devicesPage);
  }

  function measure(id) {
    var c = calib[id], hz = Math.round(+String(c.freq).replace(",", ".") * 1e6);
    c.ppm = undefined;
    if (!(hz > 0)) { c.text = DL.t("ch.bad_freq"); devices(); return; }
    c.busy = true; c.text = "";
    devices();
    DL.api.post("devices/" + encodeURIComponent(id) + "/calibrate", { nominal_hz: hz }).then(function (r) {
      c.busy = false; c.ppm = r.ppm;
      c.text = DL.t("dev.cal_result", { err: DL.num(String(r.error_ppm)), snr: DL.num(String(r.snr_db)) });
      devices();
    }, function () { c.busy = false; c.text = DL.t("dev.cal_failed"); devices(); });
  }

  function deviceClicks(e) {
    var get = function (a) { return e.target.getAttribute(a); };
    var id = get("data-cal");
    if (id) { if (calib[id]) delete calib[id]; else calib[id] = { freq: "" }; devices(); return; }
    if ((id = get("data-calrun"))) { measure(id); return; }
    if ((id = get("data-caluse"))) {
      var ppm = calib[id].ppm;
      delete calib[id];
      save(function (c) { edit(c.devices, id, function (x) { x.ppm = ppm; }); }).then(devicesPage, devicesPage);
      return;
    }
    id = get("data-dvdel");
    if (id) releaseAsk(id, false);
  }

  function newId(prefix, list) {
    var n = 1;
    while (list.some(function (x) { return x.id === prefix + n; })) n++;
    return prefix + n;
  }

  // parseLink reads an OpenWebRX address of the form https://host/#freq=131725000,secondary_mod=acars.
  function parseLink(v) {
    var out = { url: v }, m = /#(.*)$/.exec(v);
    if (!m) return out;
    var p = {};
    m[1].split(",").forEach(function (kv) { var a = kv.split("="); p[a[0]] = a[1]; });
    out.url = v.slice(0, v.indexOf("#"));
    if (p.freq) out.freq = +p.freq;
    if (/acars/.test(p.secondary_mod || "")) out.mode = "acars";
    if (/vdl/.test(p.secondary_mod || "")) out.mode = "vdl2";
    if (/hfdl/.test(p.secondary_mod || "")) out.mode = "hfdl";
    return out;
  }
  DL.parseLink = parseLink;

  // The states of a remote receiver, and those that wait for the operator to try again.
  var REM_STATE = {
    connecting: "rem.s_connecting", receiving: "rem.s_rx", retrying: "rem.s_retrying", full: "rem.s_full", session_end: "rem.s_session_end",
    need_confirm: "rem.s_confirm", retuned_away: "rem.s_retuned", no_decoder: "rem.s_no_decoder", no_profile: "rem.s_no_profile",
    gave_up: "rem.s_gave_up", error: "rem.s_error", other_session: "rem.s_other"
  };
  var ENDED = { full: 1, session_end: 1, retuned_away: 1, no_decoder: 1, no_profile: 1, gave_up: 1 };
  var remList = [];

  function seconds(iso) { return iso ? Math.max(0, Math.round((new Date(iso) - Date.now()) / 1000)) : 0; }

  function remState(r) {
    if (!r.enabled) return '<span class="chip">' + esc(DL.t("rem.s_off")) + "</span>";
    var text = DL.t(REM_STATE[r.state] || "rem.s_connecting");
    if (r.retry_at) text += " · " + DL.t("rem.retry_in", { s: seconds(r.retry_at) });
    if (r.state === "receiving" && r.session_ends) text += " · " + DL.t("rem.session_left", { min: Math.ceil(seconds(r.session_ends) / 60) });
    var cls = r.state === "receiving" ? " live" : " scan";
    var html = '<span class="chip' + cls + '" title="' + esc(r.detail || "") + '">' + esc(text) + "</span>";
    if (r.state === "need_confirm" && r.wanted_profile) html += ' <button class="btn sm" type="button" data-rmok="' + esc(r.id) + '">' + esc(DL.t("rem.switch", { name: r.wanted_profile.name })) + "</button>";
    else if (r.state === "other_session") html += ' <button class="btn sm" type="button" data-rmextra="' + esc(r.id) + '">' + esc(DL.t("rem.second")) + "</button>";
    else if (ENDED[r.state] && !r.retry_at) html += ' <button class="btn sm" type="button" data-rmagain="' + esc(r.id) + '">' + esc(DL.t("rem.again")) + "</button>";
    if ((r.state === "no_profile" || r.state === "need_confirm") && r.profiles && r.profiles.length) {
      html += ' <select class="mono" data-rmprofile="' + esc(r.id) + '" aria-label="' + esc(DL.t("rem.profile")) + '"><option value="">' + esc(DL.t("rem.profile")) + "</option>" +
        r.profiles.map(function (p) { return '<option value="' + esc(p.id) + '">' + esc(p.name) + "</option>"; }).join("") + "</select>";
    }
    return html;
  }

  function remotes(doc) {
    remList = doc.items || [];
    $("rPublic").checked = !!doc.public_list;
    $("rSuggest").hidden = !doc.public_list;
    if (!doc.public_list) $("rFound").hidden = true;
    if (d.activeElement && d.activeElement.hasAttribute && d.activeElement.hasAttribute("data-rmprofile")) return; // a list open under the cursor is left alone
    $("remBody").innerHTML = remList.map(function (r) {
      var how = r.decode === "site" ? DL.t("rem.by_site") : r.type === "openwebrx" ? DL.t("rem.audio") : "IQ (" + ({ spyserver: "SpyServer", kiwisdr: "KiwiSDR" }[r.type] || "rtl_tcp") + ")";
      return '<tr><td class="mono" title="' + esc(r.url) + '">' + esc(r.host) + "</td><td>" + esc(r.mode.toUpperCase()) + " · " + esc(how) + '</td><td class="num">' + esc(DL.num((r.freq_hz / 1e6).toFixed(3))) + "</td>" +
        "<td>" + remState(r) + '</td><td class="num">' + DL.count(r.messages_today) + "</td>" +
        '<td><label class="toggle"><input type="checkbox" data-rm="' + esc(r.id) + '"' + (r.enabled ? " checked" : "") + ' aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label> ' +
        '<button class="btn sm" type="button" data-rmdel="' + esc(r.id) + '" aria-label="' + esc(DL.t("app.remove")) + '">×</button></td></tr>';
    }).join("") || '<tr><td colspan="6" class="muted">' + esc(DL.t("rem.none")) + "</td></tr>";
  }

  // The addresses used before are offered again; they stay in this browser.
  var HISTORY = "dl.remotes";
  function history(add) {
    var list = [];
    try { list = JSON.parse(g.localStorage.getItem(HISTORY) || "[]"); } catch (e) { list = []; }
    if (add) {
      list = [add].concat(list.filter(function (x) { return x !== add; })).slice(0, 12);
      try { g.localStorage.setItem(HISTORY, JSON.stringify(list)); } catch (e) { /* private window */ }
    }
    $("rList").innerHTML = list.map(function (x) { return '<option value="' + esc(x) + '">'; }).join("");
  }

  // An IQ server decodes nothing, and only ACARS has a decoder of ours: the lists follow. A KiwiSDR is for HFDL.
  function remChoices() {
    var iq = $("rType").value !== "openwebrx";
    if (iq) { $("rDec").value = "ours"; $("rMode").value = $("rType").value === "kiwisdr" ? "hfdl" : "acars"; }
    else if ($("rMode").value !== "acars") $("rDec").value = "site";
    $("rDec").disabled = iq;
    $("rMode").disabled = iq;
  }

  // Ready made receivers (examples.json): choosing one only fills the form, the operator still presses Add.
  var examples = [];
  function loadExamples() {
    g.fetch("examples.json").then(function (r) { return r.json(); }).then(function (list) {
      examples = list;
      var html = '<option value="">' + esc(DL.t("rem.example_pick")) + "</option>";
      ["acars", "vdl2", "hfdl"].forEach(function (mode) {
        html += '<optgroup label="' + mode.toUpperCase() + '">' + list.map(function (x, i) {
          return x.mode === mode && x.url ? '<option value="' + i + '">' + esc(x.place + " · " + (x.freq_hz / 1e6).toFixed(3) + " MHz") + "</option>" : "";
        }).join("") + "</optgroup>";
      });
      html += '<optgroup label="SpyServer"><option value="live">' + esc(DL.t("rem.example_spy")) + "</option></optgroup>";
      $("rExample").innerHTML = html;
    }, function () { /* the form works without them */ });
  }

  function useExample() {
    var v = $("rExample").value;
    if (v === "") return;
    var x = v === "live" ? { type: "spyserver", url: "", mode: "acars", freq_hz: 131550000, decode: "ours" } : examples[+v];
    $("rType").value = x.type;
    $("rUrl").value = x.url;
    $("rMode").value = x.mode;
    $("rFreq").value = (x.freq_hz / 1e6).toFixed(3);
    $("rDec").value = x.decode;
    remChoices();
    if (v !== "live") return;
    // the SpyServer addresses change all the time: they come from the live list, which the operator is turning on here
    if ($("rPublic").checked) suggest();
    else { $("rPublic").checked = true; save(function (c) { c.public_list = true; }).then(function () { devicesPage(); suggest(); }, devicesPage); }
  }

  function addRemote() {
    var typed = $("rUrl").value.trim(), link = parseLink(typed), type = $("rType").value;
    var mode = link.mode || $("rMode").value;
    var mhz = +$("rFreq").value.replace(",", ".");
    if (mhz > 1000 && mhz < 30000) mhz /= 1000; // HFDL frequencies are listed in kHz
    var hz = link.freq || Math.round(mhz * 1e6);
    var url = link.url;
    if (type === "openwebrx") { if (!/^[a-z]+:\/\//i.test(url)) url = "https://" + url; }
    else url = url.replace(/^[a-z_]+:\/\//i, "").replace(/\/$/, "");
    save(function (c) {
      c.remotes = (c.remotes || []).concat([{ id: newId("remote", c.remotes || []), type: type, url: url, mode: mode, freq_hz: hz, decode: $("rDec").value, enabled: true }]);
    }).then(function () { history(typed); $("rUrl").value = ""; $("rFreq").value = ""; $("rExample").value = ""; devicesPage(); }, null);
  }

  function suggest() {
    var hz = Math.round(+($("rFreq").value || "131.550").replace(",", ".") * 1e6);
    $("rFound").hidden = false;
    $("rFoundBody").innerHTML = '<tr><td colspan="5" class="muted">…</td></tr>';
    DL.api.get("remotes/directory?freq_hz=" + hz).then(function (r) {
      $("rFoundBody").innerHTML = (r.items || []).map(function (x) {
        return '<tr><td class="mono" title="' + esc(x.about) + '">' + esc(x.address) + "</td><td>" + esc(x.device) + '</td><td class="num">' + (x.distance_km < 0 ? "—" : DL.count(x.distance_km) + " km") +
          '</td><td class="num">' + x.clients + "/" + x.slots + '</td><td><button class="btn sm" type="button" data-use="' + esc(x.address) + '">' + esc(DL.t("rem.use")) + "</button></td></tr>";
      }).join("") || '<tr><td colspan="5" class="muted">' + esc(DL.t("rem.none_found")) + "</td></tr>";
    }, function () { $("rFoundBody").innerHTML = '<tr><td colspan="5" class="lost">' + esc(DL.t("rem.list_failed")) + "</td></tr>"; });
  }

  function devicesPage() {
    if (g.AB.identity) g.AB.identity.status().then(function (st) { if (st.available !== identity.available) { identity = st; foundList(); } else identity = st; }, function () { /* no service: the dialog says why */ });
    var units = DL.api.get("devices").then(function (r) { return r.detected || []; }, function () { return []; });
    Promise.all([DL.api.get("config"), DL.api.get("remotes"), units]).then(function (r) { cfg = r[0]; found = r[2]; foundList(); devices(); remotes(r[1]); }, function () { /* the status poll shows it */ });
  }

  // ---- Outputs ----------------------------------------------------------------------------------------------------------

  var OUT_FIELDS = {
    airframes: [["address", "out.addr", "text"]],
    udp: [["address", "out.udp", "text"]],
    tcp: [["address", "out.tcp", "text"]],
    mqtt: [["address", "out.server", "text"], ["topic", "out.topic", "text"], ["username", "out.user", "text"], ["password", "out.pass", "password"]],
    file: [["dir", "out.dir", "text"], ["keep_days", "out.keep", "int"]],
    program: [["command", "out.cmd", "text"]]
  };
  var OUT_NAME = { airframes: "airframes.io", udp: "UDP", tcp: "TCP", mqtt: "MQTT", file: "out.file", program: "out.program" };

  var OUT_FMT = {
    acarsdec: ["out.fmt_acarsdec", "out.fmt_help_acarsdec"], json: ["out.fmt_json", "out.fmt_help_json"],
    text: ["out.fmt_text", "out.fmt_help_text"], basestation: ["out.fmt_basestation", "out.fmt_help_basestation"]
  };

  // outFormat is the format choice and the options that go with it (airframes.io takes only acarsdec).
  function outFormat(o) {
    if (o.type === "airframes") return "";
    var f = o.format || "acarsdec", id = esc(o.id);
    var out = '<div class="field gap-top"><label>' + esc(DL.t("out.format")) + '</label><select data-ot="' + id + '" data-key="format" data-kind="text">' +
      Object.keys(OUT_FMT).map(function (x) {
        return '<option value="' + x + '"' + (f === x ? " selected" : "") + ">" + esc(DL.t(OUT_FMT[x][0])) + "</option>";
      }).join("") + '</select><span class="hint">' + esc(DL.t((OUT_FMT[f] || OUT_FMT.acarsdec)[1])) + "</span></div>";
    if (o.type === "file") {
      out += '<div class="field gap-top"><label>' + esc(DL.t("out.rotate")) + '</label><select data-ot="' + id + '" data-key="rotate" data-kind="text">' +
        '<option value="daily"' + (o.rotate !== "hourly" ? " selected" : "") + ">" + esc(DL.t("out.daily")) + '</option><option value="hourly"' +
        (o.rotate === "hourly" ? " selected" : "") + ">" + esc(DL.t("out.hourly")) + "</option></select></div>";
    }
    var opts = [];
    if (f === "text" || f === "basestation") opts.push(["utc", "out.utc"]);
    if (f === "text") opts.push(["milliseconds", "out.ms"]);
    if (f === "json" || f === "text") opts.push(["include_frames", "out.frames"]);
    if ((f === "json" || f === "text") && o.include_frames) opts.push(["include_corrupted", "out.corrupted"]);
    if (f === "basestation") opts.push(["freq_as_squawk", "out.squawk"]);
    return out + opts.map(function (x) {
      return '<div class="gap-top small"><label><input type="checkbox" data-ot="' + id + '" data-key="' + x[0] + '" data-kind="bool"' + (o[x[0]] ? " checked" : "") + "> " + esc(DL.t(x[1])) + "</label></div>";
    }).join("");
  }

  function outputs() {
    $("outList").innerHTML = (cfg.outputs || []).map(function (o) {
      var st = outState[o.id] || {}, key = !o.enabled ? "out.off" : st.last_error ? "out.error" : "out.active";
      var fields = (OUT_FIELDS[o.type] || []).map(function (f) {
        var v = o[f[0]] == null ? "" : o[f[0]];
        return '<div class="field gap-top"><label>' + esc(DL.t(f[1])) + '</label><input type="' + (f[2] === "password" ? "password" : "text") + '" class="mono" data-ot="' + esc(o.id) + '" data-key="' + f[0] + '" data-kind="' + f[2] + '" value="' + esc(f[2] === "password" ? "" : v) + '"></div>';
      }).join("");
      var name = o.type === "file" || o.type === "program" ? DL.t(OUT_NAME[o.type]) : OUT_NAME[o.type];
      return '<div class="card"><div class="card-h"><h3>' + esc(name) + ' <span class="muted small">' + esc(o.id) + "</span></h3>" +
        '<span class="pill' + (key === "out.active" ? " ok" : key === "out.error" ? " bad" : "") + '"><span class="dot"></span><span>' + esc(DL.t(key)) + "</span></span><span class=\"sp\"></span>" +
        '<label class="toggle"><input type="checkbox" data-oen="' + esc(o.id) + '"' + (o.enabled ? " checked" : "") + ' aria-label="' + esc(o.id) + '"><span class="tr"></span></label> ' +
        '<button class="btn sm" type="button" data-odel="' + esc(o.id) + '" aria-label="' + esc(DL.t("app.remove")) + '">×</button></div><div class="card-b">' + fields + outFormat(o) +
        '<div class="field gap-top adv"><label>' + esc(DL.t("out.filter")) + '</label><input type="text" class="mono" data-ot="' + esc(o.id) + '" data-key="filter" data-kind="text" value="' + esc(o.filter || "") + '"></div>' +
        '<div class="small muted gap-top">' + esc(DL.t("out.counts", { sent: DL.count(st.sent || 0), dropped: DL.count(st.dropped || 0), errors: DL.count(st.errors || 0) })) + "</div>" +
        (st.last_error ? '<div class="small lost">' + esc(st.last_error) + "</div>" : "") + "</div></div>";
    }).join("") || '<p class="muted">' + esc(DL.t("out.none")) + "</p>";
  }

  function outputsPage() {
    Promise.all([DL.api.get("config"), DL.api.get("outputs")]).then(function (r) {
      cfg = r[0];
      outState = {};
      (r[1].items || []).forEach(function (o) { outState[o.id] = o; });
      outputs();
    }, function () { /* the status poll shows it */ });
  }

  var DEFAULTS = { airframes: { address: "feed.airframes.io:5550" }, udp: { address: "127.0.0.1:5550" }, tcp: { address: "127.0.0.1:30003", format: "basestation" }, mqtt: { address: "tcp://127.0.0.1:1883", topic: "datalink/messages" }, file: { dir: "data/messages", keep_days: 30 }, program: { command: "" } };

  function addOutput() {
    var type = $("newOut").value;
    save(function (c) {
      var o = { id: newId(type, c.outputs || []), type: type, enabled: false };
      Object.keys(DEFAULTS[type]).forEach(function (k) { o[k] = DEFAULTS[type][k]; });
      c.outputs = (c.outputs || []).concat([o]);
    }).then(outputsPage, null);
  }

  // ---- wiring -----------------------------------------------------------------------------------------------------------

  function remove(list, id) { return (list || []).filter(function (x) { return x.id !== id; }); }
  // removeDevice takes a receiver out and frees the channels pinned to it (the planner chooses for them again): a
  // channel that names a receiver the file no longer has is refused.
  function removeDevice(c, id) {
    c.devices = remove(c.devices, id);
    (c.channels || []).forEach(function (ch) { if (ch.device === id) delete ch.device; });
  }
  DL.removeDevice = removeDevice;
  function edit(list, id, fn) { (list || []).forEach(function (x) { if (x.id === id) fn(x); }); }

  function refresh() {
    g.clearTimeout(timer);
    if (!live || DL.app.locked()) return;
    var t = DL.app.tab();
    if (t === "devices") devicesPage();
    else if (t === "outputs") outputsPage();
    else return;
    timer = g.setTimeout(refresh, REFRESH_MS);
  }

  function load() { state(); return DL.api.get("config").then(fill, function () { /* the status poll shows it */ }); }

  function setup(s) {
    (s.engine && s.engine.devices || []).forEach(function (x) { devState[x.id] = x; });
    if (live || !s.live || s.demo) return;
    live = true;
    $("rUrl").value = ""; // the example of the demonstration
    loadExamples();
    load();
    refresh();
  }

  d.addEventListener("DOMContentLoaded", function () {
    var settings = d.querySelector('[data-panel="settings"]');
    settings.addEventListener("change", onField);
    // any other saving call (a card with its own Save button, the devices, the outputs) writes what is in force too
    g.AB.config.saved.push(function () { applied = false; bar(); });
    dbButtons();
    eraseButton();
    // the type comes first; only a receiver reached by an address then asks for it (a dongle is picked above)
    function addRow() {
      var driver = $("dvDriver").value, remote = DL.devices.isRemote(driver);
      $("dvUrlField").hidden = !remote;
      $("dvUrl").placeholder = PLACE[driver] || "";
      $("dvTypeHint").hidden = !!driver;
      $("dvAdd").disabled = !driver || (remote && !$("dvUrl").value.trim());
    }
    $("dvDriver").addEventListener("change", addRow);
    $("dvUrl").addEventListener("input", addRow);
    $("dvAdd").addEventListener("click", function () {
      var driver = $("dvDriver").value, v = $("dvUrl").value.trim();
      if (driver === "shared") { shareAsk().then(function () { $("dvDriver").value = ""; addRow(); }); return; }
      if (!DL.devices.isRemote(driver) || !v) return;
      save(function (c) {
        c.devices = (c.devices || []).concat([{ id: newId(driver, c.devices || []), driver: driver, url: v, enabled: true, sample_rate: 0, gain: "auto", ppm: 0, bias_tee: false }]);
      }).then(function () { $("dvUrl").value = ""; $("dvDriver").value = ""; addRow(); devicesPage(); }, null);
    });
    $("devList").addEventListener("change", function (e) {
      var id = e.target.getAttribute("data-dv"), on = e.target.checked;
      if (id) save(function (c) { edit(c.devices, id, function (x) { x.enabled = on; }); }, true).then(devicesPage, devicesPage);
      else if (e.target.getAttribute("data-dvk")) changeDevice(e.target);
    });
    $("devList").addEventListener("input", function (e) {
      var id = e.target.getAttribute("data-calfreq");
      if (id && calib[id]) calib[id].freq = e.target.value;
    });
    $("devList").addEventListener("click", deviceClicks);
    $("dvFound").addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("button") : e.target, v;
      if (!b) return;
      if ((v = b.getAttribute("data-use"))) useFound(v);
      else if (b.getAttribute("data-share")) shareAsk();
      else if ((v = b.getAttribute("data-release"))) releaseAsk(v, false);
      else if ((v = b.getAttribute("data-unshare"))) releaseAsk(v, true);
      else if ((v = b.getAttribute("data-rename"))) renameFound(v);
    });
    $("dvScan").addEventListener("click", function () {
      var btn = $("dvScan"), done = function () {
        btn.disabled = false;
        $("dvScanText").textContent = DL.t("dev.rescan");
        $("dvLast").textContent = DL.t("dev.last_scan", { time: new Date().toLocaleTimeString() });
        devicesPage();
      };
      btn.disabled = true;
      $("dvScanText").textContent = DL.t("dev.scanning");
      // the manager answers at once and lists again in the background: the next read shows what it found
      DL.api.post("devices/rescan", {}).then(function () { g.setTimeout(done, 1500); }, done);
    });
    $("remAdd").addEventListener("click", function () { if (live) addRemote(); });
    $("rExample").addEventListener("change", function () { if (live) useExample(); });
    $("rUrl").addEventListener("input", function () {
      if (!live) return;
      var l = parseLink($("rUrl").value);
      if (l.freq) $("rFreq").value = (l.freq / 1e6).toFixed(3);
      if (l.mode) $("rMode").value = l.mode;
      remChoices();
    });
    $("rType").addEventListener("change", function () { if (live) remChoices(); });
    $("rMode").addEventListener("change", remChoices);
    $("rPublic").addEventListener("change", function () {
      var on = $("rPublic").checked;
      save(function (c) { c.public_list = on; }).then(devicesPage, devicesPage);
    });
    $("rSuggest").addEventListener("click", suggest);
    $("rFoundBody").addEventListener("click", function (e) {
      var a = e.target.getAttribute("data-use");
      if (!a) return;
      $("rType").value = "spyserver";
      $("rUrl").value = a;
      if (!$("rFreq").value) $("rFreq").value = "131.550";
      remChoices();
    });
    history();
    $("remBody").addEventListener("change", function (e) {
      var id = e.target.getAttribute("data-rm"), on = e.target.checked;
      if (id) { save(function (c) { edit(c.remotes, id, function (x) { x.enabled = on; }); }, true).then(devicesPage, devicesPage); return; }
      id = e.target.getAttribute("data-rmprofile");
      var profile = e.target.value;
      if (!id || !profile) return;
      e.target.blur();
      // choosing a profile is asking to move the receiver: the confirmation says so
      if (!g.confirm(DL.t("rem.switch_ask"))) return;
      save(function (c) { edit(c.remotes, id, function (x) { x.profile = profile; x.allow_profile = profile; }); }).then(devicesPage, devicesPage);
    });
    $("remBody").addEventListener("click", function (e) {
      var t = e.target, id = t.getAttribute("data-rmdel");
      if (id) {
        if (g.confirm(DL.t("app.remove_ask", { name: id }))) save(function (c) { c.remotes = remove(c.remotes, id); }).then(devicesPage, devicesPage);
        return;
      }
      id = t.getAttribute("data-rmagain");
      if (id) { DL.api.post("remotes/" + encodeURIComponent(id) + "/restart", {}).then(devicesPage, devicesPage); return; }
      id = t.getAttribute("data-rmextra");
      if (id) {
        if (g.confirm(DL.t("rem.second_ask"))) save(function (c) { edit(c.remotes, id, function (x) { x.extra_session = true; }); }).then(devicesPage, devicesPage);
        return;
      }
      id = t.getAttribute("data-rmok");
      if (!id || !g.confirm(DL.t("rem.switch_ask"))) return;
      var r = remList.filter(function (x) { return x.id === id; })[0];
      if (r && r.wanted_profile) save(function (c) { edit(c.remotes, id, function (x) { x.allow_profile = r.wanted_profile.id; }); }).then(devicesPage, devicesPage);
    });
    $("outAdd").addEventListener("click", function () { if (live) addOutput(); });
    $("outList").addEventListener("change", function (e) {
      var t = e.target, id = t.getAttribute("data-oen"), on = t.checked;
      if (id) { save(function (c) { edit(c.outputs, id, function (x) { x.enabled = on; }); }, true).then(outputsPage, outputsPage); return; }
      id = t.getAttribute("data-ot");
      if (!id) return;
      var key = t.getAttribute("data-key"), v = fromField(t);
      if (t.type === "password" && v === "") return;
      save(function (c) {
        edit(c.outputs, id, function (x) {
          if (v === undefined || v === "" || v === false) delete x[key]; else x[key] = v;
          // an option the new format has not would make the server refuse the whole change
          if (x.format !== "json" && x.format !== "text") delete x.include_frames;
          if (!x.include_frames) delete x.include_corrupted;
          if (x.format !== "basestation") delete x.freq_as_squawk;
          if (x.format !== "text" && x.format !== "basestation") delete x.utc;
          if (x.format !== "text") delete x.milliseconds;
          if (x.format === "acarsdec") delete x.format;
          if (x.rotate === "daily") delete x.rotate;
        });
      }).then(outputsPage, outputsPage);
    });
    $("outList").addEventListener("click", function (e) {
      var id = e.target.getAttribute("data-odel");
      if (id && g.confirm(DL.t("app.remove_ask", { name: id }))) save(function (c) { c.outputs = remove(c.outputs, id); }).then(outputsPage, outputsPage);
    });
  });
  DL.app.onStatus(setup);
  // the shell is mounted once the language is loaded; a status poll may show or hide whole sections (hosted, demo)
  var seen = "";
  DL.app.onStatus(function () {
    mountShell();
    var now = DL.all("#setShell .set-sec").map(function (x) { return x.hidden ? 0 : 1; }).join("");
    if (shell && now !== seen) { seen = now; shell.refresh(); }
  });
  DL.app.onStatus(function (s) { $("mapErr").textContent = (s.map && s.map.error) || ""; });
  DL.app.onTab(function (t) { if (live && t === "settings") load(); refresh(); });
})(window);
