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

  function onField(e) {
    var el = e.target;
    if (!live || !el.getAttribute || !el.getAttribute("data-cfg")) return;
    if (el.closest("[data-draft]")) { if (el.id === "dbBackend") backend(); return; }
    var path = el.getAttribute("data-cfg"), v = fromField(el);
    mark(el, "");
    save(function (c) { setp(c, path, v); }).then(null, function () { load(); });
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

  // ---- Devices ----------------------------------------------------------------------------------------------------------

  var STATE = { running: "dev.s_running", starting: "dev.s_starting", retrying: "dev.s_retrying", stopped: "dev.s_stopped" };

  function devices() {
    var chans = (cfg.channels || []), list = cfg.devices || [];
    $("devList").innerHTML = list.map(function (dv) {
      var st = devState[dv.id], key = !dv.enabled ? "dev.s_off" : STATE[st && st.state] || "dev.s_off";
      var n = chans.filter(function (c) { return c.device === dv.id || (!c.device && list[0] && list[0].id === dv.id); }).length;
      var kv = '<dt data-i18n="dev.model">' + esc(DL.t("dev.model")) + "</dt><dd>" + esc(dv.driver) + (dv.serial ? " · " + esc(dv.serial) : "") + (dv.url ? " · " + esc(dv.url) : "") + "</dd>";
      if (st && st.centre_hz) kv += "<dt>" + esc(DL.t("dev.centre")) + '</dt><dd class="mono">' + esc(DL.num((st.centre_hz / 1e6).toFixed(3))) + " MHz · " + esc(DL.num((st.sample_rate / 1e6).toFixed(3))) + " MS/s</dd>";
      kv += "<dt>" + esc(DL.t("dev.gain")) + "</dt><dd>" + esc(dv.gain === "auto" ? DL.t("dev.gain_auto") : dv.gain + " dB") + "</dd>";
      kv += '<dt class="adv">PPM</dt><dd class="adv mono">' + esc(dv.ppm) + "</dd>";
      if (n > 1) kv += "<dt>" + esc(DL.t("dev.use")) + "</dt><dd>" + esc(DL.t("dev.shared_n", { n: n })) + "</dd>";
      if (st && st.error) kv += '<dt>' + esc(DL.t("dev.error")) + '</dt><dd class="lost">' + esc(st.error) + "</dd>";
      var ok = key === "dev.s_running";
      return '<div class="card"><div class="card-h"><h3>' + esc(dv.id) + '</h3><span class="pill' + (ok ? " ok" : "") + '"><span class="dot"></span><span>' + esc(DL.t(key)) + "</span></span>" +
        '<span class="sp"></span><label class="toggle"><input type="checkbox" data-dv="' + esc(dv.id) + '"' + (dv.enabled ? " checked" : "") + ' aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label>' +
        ' <button class="btn sm" type="button" data-dvdel="' + esc(dv.id) + '" aria-label="' + esc(DL.t("app.remove")) + '">×</button></div><div class="card-b"><dl class="kv">' + kv + "</dl></div></div>";
    }).join("") || '<p class="muted">' + esc(DL.t("dev.none")) + "</p>";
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
      var how = r.decode === "site" ? DL.t("rem.by_site") : r.type === "openwebrx" ? DL.t("rem.audio") : "IQ (" + (r.type === "spyserver" ? "SpyServer" : "rtl_tcp") + ")";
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

  // An IQ server decodes nothing, and only ACARS has a decoder of ours: the lists follow.
  function remChoices() {
    var iq = $("rType").value !== "openwebrx";
    if (iq) { $("rDec").value = "ours"; $("rMode").value = "acars"; }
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
    var hz = link.freq || Math.round(+$("rFreq").value.replace(",", ".") * 1e6);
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
    Promise.all([DL.api.get("config"), DL.api.get("remotes")]).then(function (r) { cfg = r[0]; devices(); remotes(r[1]); }, function () { /* the status poll shows it */ });
  }

  // ---- Outputs ----------------------------------------------------------------------------------------------------------

  var OUT_FIELDS = {
    airframes: [["address", "out.addr", "text"]],
    udp: [["address", "out.udp", "text"]],
    mqtt: [["address", "out.server", "text"], ["topic", "out.topic", "text"], ["username", "out.user", "text"], ["password", "out.pass", "password"]],
    file: [["dir", "out.dir", "text"], ["keep_days", "out.keep", "int"]],
    program: [["command", "out.cmd", "text"]]
  };
  var OUT_NAME = { airframes: "airframes.io", udp: "UDP JSON", mqtt: "MQTT", file: "out.file", program: "out.program" };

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
        '<button class="btn sm" type="button" data-odel="' + esc(o.id) + '" aria-label="' + esc(DL.t("app.remove")) + '">×</button></div><div class="card-b">' + fields +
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

  var DEFAULTS = { airframes: { address: "feed.airframes.io:5550" }, udp: { address: "127.0.0.1:5550" }, mqtt: { address: "tcp://127.0.0.1:1883", topic: "datalink/messages" }, file: { dir: "data/messages", keep_days: 30 }, program: { command: "" } };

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

  function load() { return DL.api.get("config").then(fill, function () { /* the status poll shows it */ }); }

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
    dbButtons();
    $("dvDriver").addEventListener("change", function () { $("dvTimeShareField").hidden = $("dvDriver").value !== "shared"; });
    $("dvAdd").addEventListener("click", function () {
      var driver = $("dvDriver").value, v = $("dvUrl").value.trim();
      var turns = driver === "shared" && $("dvTimeShare").checked;
      if (turns && !g.confirm(DL.t("dev.timeshare_confirm"))) return; // taking turns costs messages: never by accident
      save(function (c) {
        var o = { id: newId(driver === "rtlsdr" ? "dongle" : driver, c.devices || []), driver: driver, enabled: true, sample_rate: 0, gain: "auto", ppm: 0, bias_tee: false };
        if (/^(rtltcp|spyserver|iqfile)$/.test(driver)) o.url = v; else if (v && driver !== "shared") o.serial = v;
        if (turns) o.allow_time_share = true;
        c.devices = (c.devices || []).concat([o]);
      }).then(function () { $("dvUrl").value = ""; devicesPage(); }, null);
    });
    $("devList").addEventListener("change", function (e) {
      var id = e.target.getAttribute("data-dv"), on = e.target.checked;
      if (id) save(function (c) { edit(c.devices, id, function (x) { x.enabled = on; }); }, true).then(devicesPage, devicesPage);
    });
    $("devList").addEventListener("click", function (e) {
      var id = e.target.getAttribute("data-dvdel");
      if (id && g.confirm(DL.t("app.remove_ask", { name: id }))) save(function (c) { c.devices = remove(c.devices, id); }).then(devicesPage, devicesPage);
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
      save(function (c) { edit(c.outputs, id, function (x) { if (v === undefined || v === "") delete x[key]; else x[key] = v; }); }).then(outputsPage, outputsPage);
    });
    $("outList").addEventListener("click", function (e) {
      var id = e.target.getAttribute("data-odel");
      if (id && g.confirm(DL.t("app.remove_ask", { name: id }))) save(function (c) { c.outputs = remove(c.outputs, id); }).then(outputsPage, outputsPage);
    });
  });
  DL.app.onStatus(setup);
  DL.app.onStatus(function (s) { $("mapErr").textContent = (s.map && s.map.error) || ""; });
  DL.app.onTab(function (t) { if (live && t === "settings") load(); refresh(); });
})(window);
