/* FD Datalink UI: the Statistics tab. The counters card (kept forever, by period, one reset per family) reads
 * GET api/counters; below it the last 24 h (messages per hour, decoding quality) and the weather taken from the messages.
 *
 *   DL.counters.path(range)        the API address of a period (pure)
 *   DL.counters.canReset(typed)    true only for the typed word RESET
 *   DL.counters.reset(fam, typed)  POST api/counters/reset, refused in the page unless typed is RESET
 */
(function (g) {
  "use strict";
  var DL = g.DL;
  var $ = DL.$, esc = DL.esc;

  function heat(rows) {
    var h = "<span></span>", i;
    for (i = 0; i < 24; i++) h += '<span class="lbl">' + (i % 6 ? "" : i) + "</span>";
    rows.forEach(function (r) {
      h += '<span class="lbl mono">' + esc(DL.num(r.freq)) + "</span>";
      r.hours.forEach(function (v) { h += '<span class="c" style="opacity:' + (0.08 + v / 100 * 0.92).toFixed(2) + '"></span>'; });
    });
    $("heat").innerHTML = h;
  }

  // ---- counters ------------------------------------------------------------------------------------------------------

  var FAMS = ["totals", "mode", "quality", "labels", "operators"];
  var KEYS = {
    totals: [["messages", "acc"], ["downlink"], ["uplink"], ["aircraft"], ["flights"], ["positions"], ["ground_stations"], ["alerts", "bad"]],
    mode: [["acars", "sub"], ["vdl2", "sub"], ["hfdl", "sub"]],
    quality: [["crc_ok", "sub"], ["corrected", "sub"], ["lost", "sub"], ["duplicates", "sub"]]
  };
  var CONFIRM = "RESET";

  function iso(d) { return d.toISOString().replace(/\.\d{3}Z$/, "Z"); }

  DL.counters = {
    path: function (r, series) {
      return "counters?from=" + encodeURIComponent(iso(r.from)) + "&to=" + encodeURIComponent(iso(r.to)) + (series ? "&series=" + series : "");
    },
    canReset: function (typed) { return String(typed == null ? "" : typed).trim() === CONFIRM; },
    reset: function (fam, typed) {
      if (!DL.counters.canReset(typed)) return Promise.reject(new Error("type " + CONFIRM));
      return DL.api.post("counters/reset", { family: fam, confirm: CONFIRM });
    }
  };

  var period = null, cnt = null, demoCounts = null;

  function when(s) { return s ? new Date(s).toLocaleString(DL.i18n.lang(), { dateStyle: "medium", timeStyle: "short" }) : ""; }
  function live() { var s = DL.app.status(); return !!(s && s.live && !s.demo); }

  function box(v, label, cls) { return '<div class="counter ' + (cls || "") + '"><b>' + esc(DL.count(v || 0)) + "</b><span>" + esc(label) + "</span></div>"; }

  function famHead(fam, since) {
    return '<div class="fam-h"><span class="flabel">' + esc(DL.t("cnt.fam." + fam)) + '</span><span class="small muted">' + (since ? esc(DL.t("cnt.since", { t: when(since) })) : "") +
      '</span><span class="sp"></span>' + (live() ? '<button type="button" class="btn sm danger" data-reset="' + fam + '">' + esc(DL.t("cnt.reset")) + "</button>" : "") + "</div>";
  }

  function barList(items, name) {
    if (!items || !items.length) return '<p class="small muted">' + esc(DL.t("cnt.empty")) + "</p>";
    var top = Math.max.apply(null, items.map(function (x) { return x.count; }).concat([1]));
    return '<div class="bars"><ul>' + items.map(function (x) {
      return "<li><span>" + name(x) + '</span><span class="b" style="width:' + (x.count / top * 100) + '%"></span><span class="mono small">' + esc(DL.count(x.count)) + "</span></li>";
    }).join("") + "</ul></div>";
  }

  function labelName(x) { var n = DL.t("lbl." + x.name); return '<span class="lab">' + esc(x.name) + "</span> " + esc(n === "lbl." + x.name ? "" : n); }

  // note says why a period shows nothing, or that its hours are only known as whole days.
  function note(c, r) {
    var now = new Date(), since = c.since && c.since.totals;
    if (r.from > now) return DL.t("cnt.note_future");
    if (!c.start || r.to <= new Date(c.start)) return DL.t("cnt.note_before");
    if (since && r.to <= new Date(since)) return DL.t("cnt.note_reset");
    var mid = function (d) { return d.getHours() === 0 && d.getMinutes() === 0; };
    if (c.hourly_since && r.from < new Date(c.hourly_since) && (!mid(r.from) || !mid(r.to))) return DL.t("cnt.note_hourly", { t: when(c.hourly_since) });
    return "";
  }

  function sinceLine(c) {
    var s = c.since || {}, first = s[FAMS[0]], same = FAMS.every(function (f) { return s[f] === first; });
    var text = !c.start ? DL.t("cnt.never") : same && first && first !== c.start ? DL.t("cnt.all_reset", { t: when(first) }) : DL.t("cnt.counting_since", { t: when(c.start) });
    $("cntSince").textContent = text;
  }

  function drawCounters(c) {
    cnt = c;
    var r = period ? period.range() : null, n = r && live() ? note(c, r) : "";
    $("cntShowing").innerHTML = r ? esc(DL.t("cnt.showing")) + ' <b>' + esc(r.label) + "</b>" + (n ? ' · <span class="warn-text">' + esc(n) + "</span>" : "") : "";
    sinceLine(c);
    $("cntReset").hidden = !live();
    var h = "", s = c.since || {};
    ["totals", "mode", "quality"].forEach(function (f) {
      h += famHead(f, s[f]) + '<div class="counters">' + KEYS[f].map(function (k) {
        var v = (c[f] || {})[k[0]] || 0;
        return box(v, DL.t("cnt.k." + k[0]), k[1] === "bad" ? (v ? "bad" : "") : k[1]);
      }).join("") + "</div>";
    });
    h += '<div class="two"><div>' + famHead("labels", s.labels) + barList(c.labels, labelName) + "</div><div>" + famHead("operators", s.operators) +
      barList(c.operators, function (x) { return '<span class="mono">' + esc(x.name) + "</span>"; }) + "</div></div>";
    $("cntBody").innerHTML = h;
  }

  function loadCounters() {
    if (!period) return;
    if (!live()) { if (demoCounts) drawCounters(demoCounts); return; }
    DL.api.get(DL.counters.path(period.range())).then(drawCounters, function () { /* the status poll shows the server is away */ });
  }

  function setupPeriod() {
    if (period) return;
    // the period filter is the plot kit's (AB.period); its heat calendar wants [{time, n}]
    period = g.AB.period.mount($("cntPeriod"), {
      key: "dl-stats-period",
      start: function () { return cnt && cnt.start ? new Date(cnt.start) : null; },
      series: function (from, to, step) {
        if (!live()) return Promise.resolve([]);
        return DL.api.get(DL.counters.path({ from: from, to: to }, step)).then(function (c) {
          return (c.series || []).map(function (x) { return { time: x.time, n: x.messages }; });
        });
      },
      onChange: loadCounters
    });
  }

  // the reset dialog: the button stays off until RESET is typed
  var dlgFam = "";
  function askReset(fam) {
    var all = fam === "all", name = all ? "" : DL.t("cnt.fam." + fam);
    dlgFam = fam;
    $("cntDlgTitle").textContent = all ? DL.t("cnt.dlg_title_all") : DL.t("cnt.dlg_title", { f: name });
    $("cntDlgBody").textContent = DL.t("cnt.dlg_body", { what: all ? DL.t("cnt.dlg_what_all") : DL.t("cnt.dlg_what", { f: name }) });
    $("cntDlgYes").textContent = all ? DL.t("cnt.dlg_yes_all") : DL.t("cnt.dlg_yes", { f: name });
    $("cntDlgType").value = "";
    $("cntDlgYes").disabled = true;
    $("cntDlg").showModal();
    $("cntDlgType").focus();
  }

  function wireDialog() {
    $("cntDlgType").addEventListener("input", function () { $("cntDlgYes").disabled = !DL.counters.canReset(this.value); });
    $("cntDlgNo").addEventListener("click", function () { $("cntDlg").close(); });
    $("cntDlgYes").addEventListener("click", function () {
      var b = this;
      b.disabled = true;
      DL.counters.reset(dlgFam, $("cntDlgType").value).then(function () {
        $("cntDlg").close();
        DL.toast(DL.t("cnt.done"));
        if (period) period.redraw();
        loadCounters();
      }, function () { b.disabled = false; DL.toast(DL.t("cnt.failed")); });
    });
    $("cntCard").addEventListener("click", function (ev) {
      var b = ev.target.closest("[data-reset]");
      if (b && live()) askReset(b.getAttribute("data-reset"));
    });
    // the same dialog from Settings > Data and danger zone
    g.document.querySelector('[data-panel="settings"]').addEventListener("click", function (ev) {
      var b = ev.target.closest("[data-reset-fam]");
      if (b && live()) askReset(b.getAttribute("data-reset-fam"));
    });
  }

  // ---- live ----------------------------------------------------------------------------------------------------------

  var started = false, liveSeen = false, timer = 0, REFRESH_MS = 60000;

  function heatLive(rows, now) {
    var h = "<span></span>", i, hour0 = now.getHours();
    for (i = 0; i < 24; i++) h += '<span class="lbl">' + ((hour0 - 23 + i + 48) % 24 % 6 ? "" : (hour0 - 23 + i + 48) % 24) + "</span>";
    rows.forEach(function (r) {
      h += '<span class="lbl mono">' + esc(DL.num(r.freq_mhz.toFixed(3))) + "</span>";
      r.hours.forEach(function (v, k) { h += '<span class="c" title="' + esc(DL.t("st.cell", { n: r.counts[k] })) + '" style="opacity:' + (0.08 + v / 100 * 0.92).toFixed(2) + '"></span>'; });
    });
    $("heat").innerHTML = h || '<span class="muted">' + esc(DL.t("msg.none")) + "</span>";
  }

  function wxCells(w) {
    var f = DL.messages.weatherFields(w.decoded || {}).fields, by = {};
    f.forEach(function (x) { by[x[0]] = x[1]; });
    return ["wx.wind", "wx.vis", "wx.present", "wx.clouds", "wx.temp", "wx.qnh"].map(function (k) { return "<td>" + esc(by[k] || "—") + "</td>"; }).join("");
  }

  function qualityLive(s, d) {
    var good = 0, fixed = 0, lost = 0;
    (s.channels || []).forEach(function (c) { good += c.blocks - c.corrected; fixed += c.corrected; lost += c.crc_fail; });
    var all = good + fixed + lost, p = function (n) { return all ? " (" + DL.num((100 * n / all).toFixed(1)) + " %)" : ""; };
    $("qGood").textContent = DL.count(good) + p(good);
    $("qFixed").textContent = DL.count(fixed) + p(fixed);
    $("qLost").textContent = DL.count(lost) + p(lost);
    $("qDup").textContent = DL.count(d.duplicates);
    $("qMulti").textContent = DL.count(d.multi_block);
  }

  function reload() {
    g.clearTimeout(timer);
    if (!live() || DL.app.locked() || DL.app.tab() !== "stats") return;
    loadCounters();
    propLoad();
    polarLoad();
    Promise.all([DL.api.get("stats/detail?lang=" + DL.i18n.lang()), DL.api.get("stats")]).then(function (r) {
      var d = r[0];
      heatLive(d.heat, new Date());
      $("wxTbl").innerHTML = d.weather.map(function (w) {
        return '<tr><td class="mono">' + esc(w.aerodrome) + '</td><td class="mono">' + esc(w.raw) + '</td><td class="num">' + esc(new Date(w.time).toLocaleTimeString(DL.i18n.lang(), { hour: "2-digit", minute: "2-digit" })) +
          '</td><td class="mono">' + esc(w.from) + "</td>" + wxCells(w) + "</tr>";
      }).join("") || '<tr><td colspan="10" class="muted">' + esc(DL.t("msg.none")) + "</td></tr>";
      qualityLive(r[1], d);
    }, function () { /* the status poll shows the server is away */ }).then(function () {
      if (live() && DL.app.tab() === "stats") timer = g.setTimeout(reload, REFRESH_MS);
    });
  }

  // ---- HFDL propagation: ground station x UTC hour for one band (GET /api/hfdl/propagation) ----------------------------
  // One hue, light to dark = how much was heard (square root, so a few strong cells do not flatten the rest); a cell
  // with nothing is an empty outline, not the faintest shade. Every cell has its numbers in its tooltip.

  var propCells = [];

  function propLoad() {
    if (!live()) { $("propCard").hidden = true; return; }
    var days = parseInt($("propDays").value, 10) || 7;
    DL.api.get("hfdl/propagation?days=" + days).then(function (r) {
      propCells = r.cells || [];
      propDraw();
    }, function () { $("propCard").hidden = true; });
  }

  function propDraw() {
    var bands = [], sel = parseInt($("propBand").value, 10), box = $("propBand");
    propCells.forEach(function (c) { if (bands.indexOf(c.band_mhz) < 0) bands.push(c.band_mhz); });
    bands.sort(function (a, b) { return a - b; });
    $("propCard").hidden = !bands.length;
    if (!bands.length) return;
    if (bands.indexOf(sel) < 0) { // the busiest band until the operator picks one
      sel = bands.reduce(function (best, b) { return propBandTotal(b) > propBandTotal(best) ? b : best; }, bands[0]);
    }
    box.innerHTML = bands.map(function (b) { return '<option value="' + b + '"' + (b === sel ? " selected" : "") + ">" + esc(b + " MHz") + "</option>"; }).join("");
    var rows = {}, order = [], max = 1;
    propCells.forEach(function (c) {
      if (c.band_mhz !== sel) return;
      if (!rows[c.station]) { rows[c.station] = { name: c.name || ("GS " + c.station), hours: {} }; order.push(c.station); }
      rows[c.station].hours[c.hour] = c;
      max = Math.max(max, c.messages + c.squitters);
    });
    order.sort(function (a, b) { return a - b; });
    var h = "<span></span>", i;
    for (i = 0; i < 24; i++) h += '<span class="lbl">' + (i % 6 ? "" : i) + "</span>";
    order.forEach(function (id) {
      h += '<span class="lbl" title="' + esc(rows[id].name) + '">' + esc(rows[id].name) + "</span>";
      for (i = 0; i < 24; i++) {
        var c = rows[id].hours[i], n = c ? c.messages + c.squitters : 0;
        h += n ? '<span class="c" tabindex="0" title="' + esc(DL.t("st.prop_cell", { gs: rows[id].name, h: i, m: c.messages, s: c.squitters, snr: DL.num(c.best_snr_db.toFixed(1)) })) +
          '" style="opacity:' + (0.15 + 0.85 * Math.sqrt(n / max)).toFixed(2) + '"></span>' : '<span class="c empty"></span>';
      }
    });
    $("propHeat").innerHTML = h;
  }

  function propBandTotal(b) {
    return propCells.reduce(function (t, c) { return t + (c.band_mhz === b ? c.messages + c.squitters : 0); }, 0);
  }

  // ---- VHF reach: the farthest aircraft per 10 degree sector (GET /api/coverage/polar) --------------------------------
  // A wedge per sector, its radius the farthest distance heard (fixed scale 0..limit_km so two views compare); the
  // altitude filter picks one band of by_alt. One hue; the rings are the recessive grid.

  var polarData = null;

  function polarLoad() {
    if (!live()) { $("polarCard").hidden = true; return; }
    var q = "coverage/polar?mode=" + $("polarMode").value + "&days=" + ($("polarDays").value || 30);
    DL.api.get(q).then(function (r) {
      polarData = r;
      polarDraw();
    }, function () { $("polarCard").hidden = true; });
  }

  function polarPoint(cx, cy, r, deg) {
    var a = (deg - 90) * Math.PI / 180; // 0 degrees is north, clockwise
    return (cx + r * Math.cos(a)).toFixed(1) + "," + (cy + r * Math.sin(a)).toFixed(1);
  }

  function polarDraw() {
    var d = polarData, alt = $("polarAlt").value, S = 300, cx = S / 2, cy = S / 2, R = S / 2 - 22, lim = d.limit_km || 450, out = [], i, total = 0;
    var vals = d.sectors.map(function (s) {
      var c = alt === "" ? s : (s.by_alt[parseInt(alt, 10)] || { max_km: 0, n: 0 });
      total += c.n;
      return { from: s.from_deg, km: c.max_km, n: c.n };
    });
    $("polarCard").hidden = false;
    [0.25, 0.5, 0.75, 1].forEach(function (f) {
      out.push('<circle cx="' + cx + '" cy="' + cy + '" r="' + (R * f).toFixed(1) + '" fill="none" stroke="var(--border)" stroke-width="1"/>' +
        '<text x="' + (cx + 3) + '" y="' + (cy - R * f - 2).toFixed(1) + '" font-size="9" fill="var(--text2)">' + Math.round(lim * f) + " km</text>");
    });
    for (i = 0; i < 4; i++) out.push('<line x1="' + cx + '" y1="' + cy + '" x2="' + polarPoint(cx, cy, R, i * 90).replace(",", '" y2="') + '" stroke="var(--border)"/>');
    ["N", "E", "S", "W"].forEach(function (l, k) {
      var p = polarPoint(cx, cy, R + 12, k * 90).split(",");
      out.push('<text x="' + p[0] + '" y="' + (parseFloat(p[1]) + 3) + '" text-anchor="middle" font-size="10" fill="var(--text2)">' + l + "</text>");
    });
    vals.forEach(function (v) {
      if (!v.n) return;
      var r = R * Math.min(1, v.km / lim);
      out.push('<path d="M' + cx + "," + cy + " L" + polarPoint(cx, cy, r, v.from) + " L" + polarPoint(cx, cy, r, v.from + 10) + ' Z" fill="var(--accent)" fill-opacity=".55" stroke="var(--accent)" stroke-width="1">' +
        "<title>" + esc(DL.t("st.polar_cell", { a: v.from, b: v.from + 10, km: DL.num(v.km.toFixed(0)), n: DL.count(v.n) })) + "</title></path>");
    });
    out.push('<circle cx="' + cx + '" cy="' + cy + '" r="3" fill="var(--text)"/>');
    $("polarSvg").innerHTML = out.join("");
    $("polarNote").textContent = total ? DL.t("st.polar_total", { n: DL.count(total), km: DL.num(d.limit_km) }) : DL.t("st.polar_none");
  }

  function start() {
    if (started) return;
    started = true;
    wireDialog();
    setupPeriod();
    $("propDays").addEventListener("change", propLoad);
    $("propBand").addEventListener("change", propDraw);
    ["polarMode", "polarDays"].forEach(function (id) { $(id).addEventListener("change", polarLoad); });
    $("polarAlt").addEventListener("change", function () { if (polarData) polarDraw(); });
  }

  DL.app.onStatus(function (s) {
    if (!s) return;
    start();
    if (!liveSeen && s.live && !s.demo) {
      liveSeen = true;
      $("heatTitle").textContent = DL.t("st.per_hour_live");
      if (DL.app.tab() === "stats") reload();
    }
  });
  DL.app.onTab(function (t) { if (t !== "stats") { g.clearTimeout(timer); return; } if (live()) reload(); else loadCounters(); });

  DL.app.onData(function (data) {
    var s = data.stats, k = data.kpis || {}, today = parseInt(k.today, 10) || 0;
    heat(s.heat);
    $("wxTbl").innerHTML = s.weather.map(function (w) {
      return '<tr><td class="mono">' + esc(w.aerodrome) + '</td><td class="mono">' + esc(w.report) + '</td><td class="num">' + esc(w.time) + '</td><td class="mono">' + esc(w.from) + "</td>" + "<td>—</td><td>—</td><td>—</td><td>—</td><td>—</td><td>—</td></tr>";
    }).join("");
    // the demonstration has no counters of its own: a fictitious set made from its figures
    demoCounts = {
      start: null, since: {},
      totals: { messages: today, downlink: Math.round(today * 0.76), uplink: Math.round(today * 0.24), aircraft: parseInt(k.aircraft, 10) || 0, flights: Math.round((parseInt(k.aircraft, 10) || 0) * 1.2),
        positions: Math.round(today * 0.22), ground_stations: parseInt(k.ground, 10) || 0, alerts: 0 },
      mode: { acars: Math.round(today * 0.58), vdl2: Math.round(today * 0.33), hfdl: Math.round(today * 0.09) },
      quality: { crc_ok: 1161, corrected: 101, lost: 22, duplicates: 212 },
      labels: s.labels.map(function (x) { return { name: x.label, count: x.count }; }),
      operators: s.operators.map(function (x) { return { name: x.name, count: x.count }; })
    };
    start();
    loadCounters();
  });
})(window);
