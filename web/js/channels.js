/* FD Datalink UI: the Channels tab around the plots: what each dongle is doing, the channel table and the eye diagram of
 * the advanced mode. The spectrum and the waterfall themselves are the plot kit's. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var $ = DL.$, esc = DL.esc;

  function ago(s) {
    if (s < 5) return DL.t("ch.now");
    return s < 90 ? DL.t("ch.ago_s", { n: s }) : DL.t("ch.ago_min", { n: Math.round(s / 60) });
  }

  // actions are the pencil and the bin of a channel, on every row; the bin never deletes by itself: it asks first.
  function actions(id, name, demo) {
    var da = demo ? " data-demo-action" : "";
    return '<span class="ch-act"><button class="btn sm icon" type="button" data-edit="' + esc(id) + '"' + da + ' title="' + esc(DL.t("ch.edit")) + '" aria-label="' + esc(DL.t("ch.edit_named", { name: name })) + '">' +
      '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/></svg></button>' +
      '<button class="btn sm icon" type="button" data-del="' + esc(id) + '"' + da + ' title="' + esc(DL.t("ch.remove")) + '" aria-label="' + esc(DL.t("ch.delete_named", { name: name })) + '">' +
      '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/><path d="M10 11v6M14 11v6"/></svg></button></span>';
  }

  function table(data) {
    $("chTbl").innerHTML = data.channels.map(function (c) {
      var q = c.quality;
      return '<tr><td class="num"><b>' + esc(DL.num(c.freq)) + '</b> <span class="muted small">' + esc(c.network) + '</span></td><td class="small">' + esc(c.mode || "ACARS") + '</td><td class="num">' + c.per_hour + "</td>" +
        '<td><div class="qbar"><i class="a" style="width:' + q[0] + '%"></i><i class="b" style="width:' + q[1] + '%"></i><i class="c" style="width:' + q[2] + '%"></i></div></td>' +
        "<td>" + DL.bars(c.level) + '</td><td class="small muted">' + esc(ago(c.last_s)) + "</td>" +
        '<td><label class="toggle"><input type="checkbox" checked aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label> ' + actions("demo-" + c.freq, DL.num(c.freq), true) + "</td></tr>";
    }).join("");
  }

  function plan() {
    var icons = {
      shared: ['', '<path d="M5 12h14"/><path d="M12 5v14"/>'],
      div: [' style="color:#a78bfa"', '<circle cx="6" cy="12" r="3"/><circle cx="18" cy="12" r="3"/><path d="M9 12h6"/>'],
      other: [' style="color:var(--text3)"', '<rect x="5" y="2" width="14" height="20" rx="2"/><circle cx="12" cy="9" r="3"/>']
    };
    $("plan").innerHTML = Object.keys(icons).map(function (k) {
      return '<div class="item"><div class="ico"' + icons[k][0] + '><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">' +
        icons[k][1] + "</svg></div><div><b>" + esc(DL.t("plan." + k)) + "</b><span>" + esc(DL.t("plan." + k + "_text")) + "</span></div></div>";
    }).join("");
  }

  // ---- the eye diagram: of the chosen channel when live, a drawn example in the demonstration ------------------------

  var traces = null; // the live traces, each two bit periods; null: draw the example

  function example() {
    var out = [], state = 7;
    function random() { state = (state * 48271) % 2147483647; return state / 2147483647; }
    for (var k = 0; k < 70; k++) {
      var a = random() < 0.5 ? 1 : -1, b = random() < 0.5 ? 1 : -1, n = (random() - 0.5) * 0.18, t = [];
      for (var i = 0; i <= 60; i++) t.push((a + b) / 2 + (a - b) / 2 * Math.cos(Math.PI * i / 60) + n * Math.sin(i / 60 * 9));
      out.push(t);
    }
    return out;
  }

  function eye() {
    var c = $("eye");
    if (!c || !c.clientWidth) return;
    var ratio = g.devicePixelRatio || 1;
    c.width = c.clientWidth * ratio;
    c.height = c.clientHeight * ratio;
    var x = c.getContext("2d"), W = c.width, H = c.height;
    x.fillStyle = "#070b16";
    x.fillRect(0, 0, W, H);
    x.strokeStyle = "rgba(58,209,197,.25)";
    (traces || example()).forEach(function (t) {
      x.beginPath();
      for (var i = 0; i < t.length; i++) {
        var px = i / (t.length - 1) * W, py = H / 2 - t[i] * H * 0.3;
        if (i) x.lineTo(px, py); else x.moveTo(px, py);
      }
      x.stroke();
    });
    x.strokeStyle = "#2a3756";
    x.beginPath();
    x.moveTo(W / 2, 0);
    x.lineTo(W / 2, H);
    x.stroke();
  }

  // The server records the telemetry only while it is asked for: the page asks every two seconds, and only with the
  // advanced mode on and this tab open.
  var telTimer = 0, TEL_MS = 2000, drawn = "";

  function channelId() { return encodeURIComponent($("eyeCh").value); }

  function choices(chans) {
    var sel = $("eyeCh"), was = sel.value;
    var html = chans.filter(function (c) { return c.enabled; }).map(function (c) {
      return '<option value="' + esc(c.id) + '">' + esc(DL.num((c.freq_hz / 1e6).toFixed(3))) + "</option>";
    }).join("");
    if (sel.innerHTML === html) return;
    sel.innerHTML = html;
    if (was) sel.value = was;
    if (sel.selectedIndex < 0 && sel.options.length) sel.selectedIndex = 0;
    if (sel.value !== was) telemetry();
  }

  function eyeLive(e) {
    var note = "";
    if (!e.running) note = DL.t("ch.eye_off");
    else if (!e.traces.length) note = DL.t("ch.eye_wait");
    else if (e.freq_error_hz !== undefined) note = DL.t("ch.freq_error", { hz: DL.num((e.freq_error_hz > 0 ? "+" : "") + e.freq_error_hz.toFixed(0)), ppm: DL.num((e.freq_error_ppm > 0 ? "+" : "") + e.freq_error_ppm.toFixed(1)) });
    $("eyeFreq").textContent = note;
    var key = $("eyeCh").value + "|" + (e.time || "");
    if (key === drawn) return;
    drawn = key;
    traces = e.traces;
    eye();
  }

  function lostLive(l) {
    $("lostTbl").innerHTML = l.lost.map(function (x) {
      return '<tr><td class="num">' + esc(new Date(x.time).toLocaleTimeString()) + "</td><td>" + esc(DL.t(x.kind === "parity" ? "ch.lost_parity" : "ch.lost_crc")) + "</td>" +
        '<td class="num">' + (x.freq_error_hz === undefined ? "" : esc(DL.num(x.freq_error_hz.toFixed(0))) + " Hz") + "</td>" +
        '<td><button class="btn sm" type="button" data-iq="' + esc(String(x.n)) + '">' + esc(DL.t("ch.save_iq")) + "</button></td>" +
        '<td class="num muted">' + esc(x.text.slice(0, 24)) + "</td></tr>";
    }).join("") || '<tr><td class="muted">' + esc(DL.t("ch.lost_none")) + "</td></tr>";
  }

  function telemetry() {
    g.clearTimeout(telTimer);
    if (!live || DL.app.tab() !== "channels") return;
    var next = function () { g.clearTimeout(telTimer); if (live && DL.app.tab() === "channels") telTimer = g.setTimeout(telemetry, TEL_MS); };
    var id = channelId();
    if (!id || DL.app.locked() || d.hidden || !d.body.classList.contains("advanced")) return next();
    if (modes[$("eyeCh").value] === "vdl2" || modes[$("eyeCh").value] === "hfdl") {
      DL.api.get("channels/" + id + "/frames").then(function (f) {
        if (id === channelId()) framesLive(f);
      }, function () { /* the status poll shows the server is away */ }).then(next);
      return;
    }
    Promise.all([DL.api.get("channels/" + id + "/eye"), DL.api.get("channels/" + id + "/lost")]).then(function (r) {
      if (id !== channelId()) return;
      eyeLive(r[0]);
      lostLive(r[1]);
      $("vdlFrames").innerHTML = "";
    }, function () { /* the status poll shows the server is away */ }).then(next);
  }

  function saveIQ(n) {
    var id = $("eyeCh").value;
    DL.api.blob("channels/" + encodeURIComponent(id) + "/lost/" + encodeURIComponent(n)).then(function (b) {
      var a = d.createElement("a");
      a.href = g.URL.createObjectURL(b);
      a.download = id + "-lost-" + n + "-12000sps.cf32";
      d.body.appendChild(a);
      a.click();
      a.remove();
      g.setTimeout(function () { g.URL.revokeObjectURL(a.href); }, 1000);
    }, function () { DL.toast(DL.t("ch.iq_gone")); });
  }

  // ---- live: the configured channels with what the decoder counted on each ---------------------------------------------

  var live = false, timer = 0, REFRESH_MS = 5000;

  function pct(n, total) { return total ? Math.round(100 * n / total) : 0; }

  // lvl draws the signal bars of a channel from its mean level in dB (about -30 weak to -5 strong).
  function lvl(c) { return c ? DL.bars(Math.max(1, Math.min(5, Math.round((c.level_db + 35) / 6)))) : "—"; }
  function lastSeen(c) { return c ? ago(Math.max(0, Math.round((Date.now() - new Date(c.last).getTime()) / 1000))) : "—"; }

  // dongleSelect chooses the receiver of a channel. Without one, it is only received while a single receiver is on.
  function dongleSelect(c, devs) {
    var one = devs.filter(function (x) { return x.enabled; }).length <= 1;
    var out = '<option value="">' + esc(DL.t(one ? "ch.dev_auto" : "ch.dev_none")) + "</option>";
    devs.forEach(function (x) { out += '<option value="' + esc(x.id) + '"' + (c.device === x.id ? " selected" : "") + ">" + esc(x.id) + "</option>"; });
    return '<select data-chdev="' + esc(c.id) + '" aria-label="' + esc(DL.t("ch.device")) + '">' + out + "</select>";
  }

  function tableLive(chans, stats, detail, devs) {
    var at = d.activeElement;
    if (at && $("chTbl").contains(at) && /^(text|select-one)$/.test(at.type)) return; // being edited
    devs = devs || [];
    var by = {};
    (stats.channels || []).forEach(function (c) { by[c.id] = c; });
    var last = {};
    (detail.channels || []).forEach(function (c) { last[c.freq_mhz] = c; });
    $("chTbl").innerHTML = chans.map(function (c) {
      var s = by[c.id] || { blocks: 0, corrected: 0, crc_fail: 0 }, all = s.blocks + s.crc_fail;
      var fixed = pct(s.corrected, all), lost = pct(s.crc_fail, all), good = Math.max(0, 100 - fixed - lost);
      if (!all) { good = fixed = lost = 0; }
      var m = modeOf(c), v = s.vdl2, hf = s.hfdl, count = '<td class="num">' + esc(DL.count(s.blocks)) + "</td>";
      if (v) count = '<td class="num" title="' + esc(DL.t("ch.vdl2_counts", { a: DL.count(v.acars), x: DL.count(v.xid), n: DL.count(v.atn), l: DL.count(v.link) })) + '">' + esc(DL.count(s.blocks)) + "</td>";
      if (hf) count = '<td class="num" title="' + esc(DL.t("ch.hfdl_counts", { s: DL.count(hf.squitters), m: DL.count(hf.mpdus), a: DL.count(hf.acars), r: DL.count(hf.reports), b: DL.count(hf.bad) })) + '">' + esc(DL.count(s.blocks)) + "</td>";
      return '<tr><td class="num"><b>' + esc(DL.num((c.freq_hz / 1e6).toFixed(3))) + '</b> <input type="text" class="ch-name" maxlength="40" data-label="' + esc(c.id) + '" value="' + esc(c.label || "") + '" placeholder="' + esc(DL.t("ch.name")) + '" aria-label="' + esc(DL.t("ch.name")) + '"></td>' +
        "<td>" + dongleSelect(c, devs) + "</td>" +
        "<td>" + modeSelect(c, m) + "</td>" + count +
        '<td><div class="qbar"><i class="a" style="width:' + good + '%"></i><i class="b" style="width:' + fixed + '%"></i><i class="c" style="width:' + lost + '%"></i></div></td>' +
        "<td>" + lvl(last[Math.round(c.freq_hz / 1e3) / 1e3]) + '</td><td class="small muted">' + esc(lastSeen(last[Math.round(c.freq_hz / 1e3) / 1e3])) + "</td>" +
        '<td><label class="toggle"><input type="checkbox" data-ch="' + esc(c.id) + '"' + (c.enabled ? " checked" : "") + ' aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label>' +
        " " + actions(c.id, DL.num((c.freq_hz / 1e6).toFixed(3))) + "</td></tr>";
    }).join("") || '<tr><td colspan="8" class="muted">' + esc(DL.t("ch.none")) + "</td></tr>";
    $("chNoHF").hidden = !chans.some(function (c) { return c.enabled && modeOf(c) === "hfdl"; }) || hasHF(devs);
  }

  // modeSelect offers the modes of the channel's band: HFDL in HF, ACARS and VDL2 in VHF.
  function modeSelect(c, m) {
    var opts = isHF(c.freq_hz) ? [["hfdl", "HFDL"]] : [["acars", "ACARS"], ["vdl2", "VDL2"]];
    return '<select data-mode="' + esc(c.id) + '" aria-label="' + esc(DL.t("ch.mode")) + '">' + opts.map(function (o) {
      return '<option value="' + o[0] + '"' + (m === o[0] ? " selected" : "") + ">" + o[1] + "</option>";
    }).join("") + "</select>";
  }

  // hasHF reports whether a receiver that can tune HF is switched on (the server's list of HF drivers).
  var HF_DRIVERS = ["airspyhf", "rtlsdr", "soapy", "rtltcp", "iqfile", "spyserver"];
  function hasHF(devs) {
    return devs.some(function (dv) { return dv.enabled && HF_DRIVERS.indexOf(dv.driver) >= 0; }) ||
      (remotesCfg || []).some(function (r) { return r.enabled !== false && r.mode === "hfdl"; });
  }
  var remotesCfg = [], cfgChans = [], cfgDevs = [];

  function isHF(hz) { return hz >= 2e6 && hz <= 30e6; }

  // modeOf is the link a channel is received in: its mode, else the usual one of its frequency (the odd 25 kHz
  // channels from 136.725 to 136.975 MHz are VDL2), as the server decides.
  var VDL2_USUAL = [136725000, 136775000, 136825000, 136875000, 136925000, 136975000], modes = {};
  function modeOf(c) { return isHF(c.freq_hz) ? "hfdl" : c.mode || (VDL2_USUAL.indexOf(c.freq_hz) >= 0 ? "vdl2" : "acars"); }

  function framesLive(f) {
    $("vdlFrames").innerHTML = f.frames.map(function (x) {
      return '<details><summary><span class="num">' + esc(new Date(x.time).toLocaleTimeString()) + "</span> " + esc(x.summary) +
        ' <span class="muted num">' + esc(DL.num(x.level_db.toFixed(1))) + " dB</span></summary><pre>" + esc(x.text) + "</pre></details>";
    }).join("") || '<p class="muted">' + esc(DL.t(f.running ? "ch.frames_none" : "ch.eye_off")) + "</p>";
  }

  function reload() {
    g.clearTimeout(timer);
    if (!live || DL.app.locked() || DL.app.tab() !== "channels") return;
    Promise.all([DL.api.get("config"), DL.api.get("stats"), DL.api.get("stats/detail")]).then(function (r) {
      var cfg = r[0];
      modes = {};
      remotesCfg = cfg.remotes || [];
      (cfg.channels || []).forEach(function (c) { modes[c.id] = modeOf(c); });
      cfgChans = cfg.channels || [];
      cfgDevs = cfg.devices || [];
      tableLive(cfg.channels || [], r[1], r[2], cfg.devices || []);
      choices(cfg.channels || []);
    }, function () { /* the status poll shows the server is away */ }).then(function () {
      if (live && DL.app.tab() === "channels") timer = g.setTimeout(reload, REFRESH_MS);
    });
  }

  function change(fn) {
    return g.AB.config.update(fn).then(function () { reload(); }, function (e) { DL.toast(e.code ? e.code : DL.t("err.save")); });
  }

  // addChannel adds a channel at the frequency (MHz as typed) and turns it on: ACARS in VHF, HFDL in HF (2 to 30 MHz;
  // a number above 1000 is read as kHz, the way HFDL frequencies are listed).
  // parseFreq reads a typed frequency: {hz, hf}, or null when it is outside the VHF airband and the HF range.
  function parseFreq(mhz) {
    var v = +String(mhz).replace(",", ".");
    if (v > 1000 && v < 30000) v /= 1000;
    var hz = Math.round(v * 1e6), hf = isHF(hz);
    if (!hf && !(hz > 117e6 && hz < 137e6)) return null;
    return { hz: hz, hf: hf };
  }

  function addChannel(mhz) {
    var p = parseFreq(mhz);
    if (!p) { DL.toast(DL.t("ch.bad_freq")); return Promise.resolve(); }
    var hz = p.hz, hf = p.hf;
    return change(function (c) {
      var id = "ch-" + Math.round(hz / 1000);
      if ((c.channels || []).some(function (x) { return x.freq_hz === hz; })) return false;
      var ch = { id: id, freq_hz: hz, enabled: true };
      if (hf) ch.mode = "hfdl";
      c.channels = (c.channels || []).concat([ch]);
    });
  }

  // askRemove is the bin: the dialog names the channel, and only its "Delete" answer changes the configuration.
  // Resolves true when the channel was deleted. list is the configured channels (default: the last ones loaded).
  function askRemove(id, list) {
    var c = (list || cfgChans).filter(function (x) { return x.id === id; })[0];
    if (!c) return Promise.resolve(false);
    var name = (c.label ? c.label + " " : "") + DL.num((c.freq_hz / 1e6).toFixed(3)) + " MHz";
    return DL.ask({ title: DL.t("ch.del_title", { name: name }), body: DL.t("ch.del_text", { name: name }), yes: DL.t("ch.del_yes"), danger: true }).then(function (a) {
      if (a !== "yes") return false;
      return change(function (cf) { cf.channels = (cf.channels || []).filter(function (x) { return x.id !== id; }); }).then(function () { return true; });
    });
  }

  // edit opens the dialog of a channel: frequency, mode, on/off and the receiver chosen from the list.
  function edit(id) {
    var c = cfgChans.filter(function (x) { return x.id === id; })[0], dlg = $("chEditDlg");
    if (!c || !dlg || !dlg.showModal) return;
    $("ceFreq").value = DL.num((c.freq_hz / 1e6).toFixed(3));
    $("ceErr").textContent = "";
    modeFill(c.freq_hz, modeOf(c));
    $("ceOn").checked = c.enabled !== false;
    var one = cfgDevs.filter(function (x) { return x.enabled; }).length <= 1;
    $("ceDev").innerHTML = '<option value="">' + esc(DL.t(one ? "ch.dev_auto" : "ch.dev_none")) + "</option>" + cfgDevs.map(function (x) {
      return '<option value="' + esc(x.id) + '"' + (c.device === x.id ? " selected" : "") + ">" + esc(x.id) + "</option>";
    }).join("");
    dlg.setAttribute("data-id", id);
    dlg.showModal();
    $("ceFreq").focus();
  }

  function modeFill(hz, m) {
    var opts = isHF(hz) ? [["hfdl", "HFDL"]] : [["acars", "ACARS"], ["vdl2", "VDL2"]];
    $("ceMode").innerHTML = opts.map(function (o) { return '<option value="' + o[0] + '"' + (m === o[0] ? " selected" : "") + ">" + o[1] + "</option>"; }).join("");
  }

  function editSave() {
    var dlg = $("chEditDlg"), id = dlg.getAttribute("data-id"), p = parseFreq($("ceFreq").value);
    if (!p) { $("ceErr").textContent = DL.t("ch.bad_freq"); return; }
    var mode = p.hf ? "hfdl" : $("ceMode").value, on = $("ceOn").checked, dev = $("ceDev").value;
    if ((cfgChans || []).some(function (x) { return x.id !== id && x.freq_hz === p.hz; })) { $("ceErr").textContent = DL.t("ch.dup_freq"); return; }
    dlg.close();
    change(function (cf) {
      (cf.channels || []).forEach(function (x) {
        if (x.id !== id) return;
        x.freq_hz = p.hz; x.enabled = on;
        if (p.hf || mode !== "acars") x.mode = mode; else delete x.mode;
        if (dev) x.device = dev; else delete x.device;
      });
    });
  }

  function setupLive(s) {
    if (live || !s.live || s.demo) return;
    live = true;
    $("chRateTh").textContent = DL.t("ch.blocks");
    traces = [];
    if (DL.app.tab() === "channels") { reload(); telemetry(); }
  }

  d.addEventListener("DOMContentLoaded", function () {
    $("chTbl").addEventListener("change", function (e) {
      var id = e.target.getAttribute && e.target.getAttribute("data-ch");
      if (!id) return;
      var on = e.target.checked;
      change(function (c) { (c.channels || []).forEach(function (x) { if (x.id === id) x.enabled = on; }); });
    });
    $("chTbl").addEventListener("change", function (e) {
      var id = e.target.getAttribute && e.target.getAttribute("data-mode");
      if (!id) return;
      var m = e.target.value;
      change(function (c) { (c.channels || []).forEach(function (x) { if (x.id === id) x.mode = m; }); });
    });
    $("chTbl").addEventListener("change", function (e) {
      var el = e.target, id = el.getAttribute && (el.getAttribute("data-chdev") || el.getAttribute("data-label"));
      if (!id) return;
      var key = el.hasAttribute("data-chdev") ? "device" : "label", v = el.value.trim();
      el.blur();
      change(function (c) { (c.channels || []).forEach(function (x) { if (x.id === id) { if (v) x[key] = v; else delete x[key]; } }); });
    });
    $("chTbl").addEventListener("click", function (e) {
      var b = e.target.closest && e.target.closest("button[data-del],button[data-edit]");
      if (!b || b.hasAttribute("data-demo-action")) return;
      if (b.hasAttribute("data-del")) askRemove(b.getAttribute("data-del"));
      else edit(b.getAttribute("data-edit"));
    });
    if ($("ceSave")) {
      $("ceSave").addEventListener("click", editSave);
      $("ceCancel").addEventListener("click", function () { $("chEditDlg").close(); });
      $("ceFreq").addEventListener("input", function () { var p = parseFreq($("ceFreq").value); if (p) modeFill(p.hz, $("ceMode").value); });
    }
    $("eyeCh").addEventListener("change", function () { traces = []; drawn = ""; $("lostTbl").innerHTML = ""; $("vdlFrames").innerHTML = ""; eye(); telemetry(); });
    $("lostTbl").addEventListener("click", function (e) {
      var n = e.target.getAttribute && e.target.getAttribute("data-iq");
      if (n) saveIQ(n);
    });
    $("chAdd").addEventListener("click", function () {
      if (!live) return;
      var v = g.prompt(DL.t("ch.add_ask"), "131.550");
      if (v) addChannel(v);
    });
  });
  DL.app.onStatus(setupLive);
  DL.app.onTab(function (t) {
    if (live && t === "channels") { reload(); telemetry(); } else { g.clearTimeout(timer); g.clearTimeout(telTimer); }
  });
  DL.channels = { add: addChannel, edit: edit, askRemove: askRemove };

  DL.app.onData(function (data) {
    table(data);
    plan();
    g.setTimeout(eye, 0);
  });
  DL.app.onTab(function (t) { if (t === "channels") g.setTimeout(eye, 0); });
  d.addEventListener("DOMContentLoaded", function () { g.addEventListener("resize", eye); });
})(window);
