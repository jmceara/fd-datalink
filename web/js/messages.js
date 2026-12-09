/* FD Datalink UI: the Messages tab (counters, filters, one page of the list, the detail).
 *
 * Two sources feed the same list. With --demo the fictitious document of GET /api/demo is filtered and cut here (and a
 * new example message arrives every few seconds). Otherwise every page is asked of the server: GET /api/messages with
 * limit, offset and the filters (nothing is cut in the browser), and GET /api/ws/messages pushes the finished
 * messages: on page 1 they join the list, on any other page they are only counted ("N new") so the list never moves
 * under the reader's hand. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var NEW_EVERY_MS = 4000, TYPING_MS = 300, STATS_MS = 10000;

  // what the demonstration data calls a category -> the API's
  var DEMO_CAT = { pos: "position", wx: "weather", text: "company", sys: "engine" };
  var CLS = { position: "pos", atc: "atc", link: "sq" };

  var src = null;        // "demo" or "live"
  var demoAll = [], labels = {};
  var rows = [], total = 0, offset = 0, pg = null;
  var dir = "all", sel = null, paused = false, fresh = 0, loadSeq = 0, typing = 0;
  var pushHooks = [];
  var clock = 0, seq = 0, nextId = 1, socket = null, retry = 0, retryTimer = 0, statsTimer = 0;

  var $ = DL.$, esc = DL.esc;
  function name(label) {
    var k = "lbl." + label, s = DL.t(k);
    return s === k ? "" : s;
  }
  function tag(m) { return '<span class="lab ' + m.cls + '">' + esc(m.label) + "</span>"; }

  // ---- what a message looks like to the page (demonstration entries and API items both become this) ------------

  function bars(db) { return db >= -12 ? 5 : db >= -18 ? 4 : db >= -24 ? 3 : db >= -30 ? 2 : 1; }

  function clockOf(iso) {
    var t = new Date(iso);
    return [t.getHours(), t.getMinutes(), t.getSeconds()].map(function (x) { return (x < 10 ? "0" : "") + x; }).join(":");
  }

  function dms(v, pos, neg) {
    var a = Math.abs(v), deg = Math.floor(a), min = (a - deg) * 60;
    return (v < 0 ? neg : pos) + deg + "°" + DL.num(min.toFixed(1)) + "′";
  }

  // decodedOf lists the readings of the position and of ARINC 622 as [key, value] pairs (keys are dec.* in the locales).
  function decodedOf(a) {
    var out = [];
    if (a.position) {
      var p = a.position;
      out.push(["position", dms(p.lat, "N", "S") + " " + dms(p.lon, "E", "W")]);
      if (p.alt_ft != null) out.push(["alt", p.alt_ft + " ft"]);
      if (p.waypoint) out.push(["waypoint", p.waypoint]);
      if (p.next) out.push(["next", p.next]);
      if (p.time) out.push(["time", p.time]);
    }
    [a.arinc622, a.miam, a.media, a.ohma].forEach(function (o) {
      if (!o || typeof o !== "object") return;
      Object.keys(o).forEach(function (k) {
        var v = o[k];
        if (v == null || v === "" || typeof v === "object") return;
        out.push([k, String(v)]);
      });
    });
    return out;
  }

  function fromAPI(a) {
    var cat = a.category || "other";
    // an ATN application or XID message of VDL2 has no ACARS label and no registration: it shows the application, the
    // aircraft address and the first line of its reading (the layers it went through)
    var desc = a.description || (a.app ? (a.text || "").split("\n")[0] : "");
    // the aircraft data (a host's, or a BaseStation file) names the type, the operator and the owner
    var ac = a.aircraft || {};
    return {
      id: a.id, time: clockOf(a.time), dir: a.direction === "uplink" ? "up" : "dn", reg: a.registration || ac.registration || a.icao || "", flight: a.flight,
      operator: ac.operator || (a.country ? a.country.name : ""), type: ac.type_code || ac.type || "", owner: ac.owner || "",
      label: a.label || a.app || "", sublabel: a.sublabel, freq: a.freq_mhz.toFixed(3), pretty: a.pretty || "",
      level: bars(a.level_db), fixed: a.corrected, icao: "", cat: cat, cls: CLS[cat] || "", text: a.text,
      remote: !!a.station, site: a.station || "", decoded: decodedOf(a), position: !!a.position, adsc: !!(a.arinc622 && a.position),
      weather: a.weather || [], desc: desc, api: a
    };
  }

  function fromDemo(m) {
    var cat = DEMO_CAT[m.cat] || m.cat || "other";
    return Object.assign({}, m, { cat: cat, cls: labels[m.label] || "", weather: [], api: null });
  }

  // ---- list ------------------------------------------------------------------------------------------------------

  function row(m) {
    var who = m.flight || (m.cat === "link" ? DL.t("msg.ground") : "");
    return '<div class="msg' + (m === sel ? " sel" : "") + (m.fresh ? " new" : "") + '" data-id="' + m.id + '" tabindex="0">' +
      '<span class="t">' + esc(m.time) + '</span><span class="dir ' + m.dir + '">' + (m.dir === "dn" ? "↓" : "↑") + "</span>" +
      '<span class="who"><b>' + esc(m.reg || "—") + "</b><span>" + esc(who) + (m.operator ? " · " + esc(m.operator) : "") + "</span></span>" +
      '<span class="body"><span class="lbl">' + tag(m) + " " + esc(m.desc || name(m.label)) + ' <span class="mono">· ' + esc(DL.num(m.freq)) + "</span></span>" +
      '<span class="txt">' + (m.text ? esc(m.text) : '<span class="muted">' + esc(DL.t("msg.no_text")) + "</span>") + "</span></span>" +
      '<span class="q">' + DL.bars(m.level) + (m.fixed ? '<span class="chip fix">' + esc(DL.t("msg.fixed", { n: m.fixed })) + "</span>" : "") +
      (m.icao ? '<span class="chip adsb">ADS-B</span>' : "") + (m.remote ? '<span class="chip" title="' + esc(m.site || "") + '">' + esc(DL.t("msg.remote")) + (m.site ? " · " + esc(m.site) : "") + "</span>" : "") + "</span></div>";
  }

  function renderList() {
    $("msgList").innerHTML = rows.map(row).join("") || '<div class="msg-none muted">' + esc(DL.t("msg.none")) + "</div>";
    rows.forEach(function (m) { m.fresh = false; });
    var bar = $("newBar");
    bar.hidden = !fresh;
    if (fresh) bar.textContent = DL.t("msg.newbar", { n: DL.count(fresh) });
    pg.set(total, offset);
  }

  // ---- the detail --------------------------------------------------------------------------------------------------

  function kv(k, v, adv) {
    var c = adv ? ' class="adv"' : "";
    return "<dt" + c + ">" + esc(DL.t(k)) + "</dt><dd" + c + ">" + v + "</dd>";
  }

  function dec(key) {
    var k = "dec." + key, s = DL.t(k);
    return s === k ? key : s;
  }

  var INTENSITY = { "+": "wx.ip", "-": "wx.im", VC: "wx.ivc" };
  var COVER = { FEW: "wx.few", SCT: "wx.sct", BKN: "wx.bkn", OVC: "wx.ovc" };

  function visText(v) {
    if (!v) return "";
    var s = v.Unit === "m" ? (v.Value >= 9999 ? "10 km" : DL.num(v.Value) + " m") : DL.num(v.Value) + " sm";
    if (v.Qualifier === "P" || (v.Unit === "m" && v.Value >= 9999)) return DL.t("wx.or_more", { v: s });
    return v.Qualifier === "M" ? DL.t("wx.less_than", { v: s }) : s;
  }

  function phenomenon(p) {
    var parts = [];
    if (p.Intensity) parts.push(DL.t(INTENSITY[p.Intensity] || "wx.im"));
    if (p.Descriptor) parts.push(DL.t("wx.p." + p.Descriptor));
    (p.Phenomena || []).forEach(function (x) { parts.push(DL.t("wx.p." + x)); });
    return parts.join(" ") || p.Code;
  }

  // weatherFields turns the decoded bulletin (field names as the decoder writes them) into [label, text] pairs; groups it
  // did not understand come last, unchanged.
  function weatherFields(r) {
    var o = [], pad = function (n) { return (n < 10 ? "0" : "") + n; };
    if (r.Station) o.push(["wx.station", r.Station]);
    if (r.Info) o.push(["wx.info", r.Info]);
    if (r.Day) o.push(["wx.time", DL.t("wx.daytime", { d: r.Day, t: pad(r.Hour) + ":" + pad(r.Minute) })]);
    if (r.ValidFrom) o.push(["wx.valid", r.ValidFrom + " → " + r.ValidTo]);
    if (r.Nil) o.push(["wx.status", DL.t("wx.nil")]);
    var w = r.Wind;
    if (w) {
      var wt = w.Direction < 0 ? DL.t("wx.variable") : w.Direction + "°";
      wt += " · " + w.Speed + " " + w.Unit + (w.Gust ? " · " + DL.t("wx.gust", { g: w.Gust }) : "");
      o.push(["wx.wind", wt]);
    }
    if (r.CAVOK) o.push(["wx.vis", "CAVOK"]);
    else if (r.Visibility) o.push(["wx.vis", visText(r.Visibility)]);
    if (r.Weather && r.Weather.length) o.push(["wx.present", r.Weather.map(phenomenon).join(", ")]);
    if (r.Clouds && r.Clouds.length) {
      o.push(["wx.clouds", r.Clouds.map(function (c) {
        return DL.t(COVER[c.Cover] || "wx.cloud", { c: c.Cover }) + (c.HeightFt >= 0 ? " " + DL.t("wx.at", { h: DL.count(c.HeightFt) }) : "") + (c.Type ? " " + c.Type : "");
      }).join(", ")]);
    } else if (r.NoCloud) o.push(["wx.clouds", r.NoCloud]);
    if (r.TempC != null) o.push(["wx.temp", r.TempC + " °C" + (r.DewPointC != null ? " / " + r.DewPointC + " °C" : "")]);
    if (r.QNH) o.push(["wx.qnh", r.QNH.Unit === "inhg" ? DL.num((r.QNH.Value / 100).toFixed(2)) + " inHg" : r.QNH.Value + " hPa"]);
    if (r.Trends && r.Trends.length) {
      o.push(["wx.trend", r.Trends.map(function (t) { return t.Type === "NOSIG" ? DL.t("wx.nosig") : t.Type; }).join(", ")]);
    }
    return { fields: o, unparsed: (r.Unparsed || []).slice() };
  }

  function weatherCard(w) {
    var r = weatherFields(w.decoded || {});
    var html = '<div class="sec"><h4>' + esc(DL.t("wx.title", { k: String(w.kind || "").toUpperCase() })) + "</h4>" +
      '<div class="small muted">' + esc(DL.t("wx.raw")) + '</div><div class="mono small wx-raw">' + esc(w.raw) + "</div>";
    if (r.fields.length) {
      html += '<div class="small muted">' + esc(DL.t("wx.decoded")) + '</div><dl class="wxd">' + r.fields.map(function (f) {
        return "<div><dt>" + esc(DL.t(f[0])) + "</dt><dd>" + esc(f[1]) + "</dd></div>";
      }).join("") + "</dl>";
    }
    if (r.unparsed.length) html += '<div class="small muted">' + esc(DL.t("wx.unparsed")) + ' <span class="mono wx-un">' + esc(r.unparsed.join(" ")) + "</span></div>";
    return html + "</div>";
  }

  function technical(m) {
    if (!m.api) return DL.t("det.technical_text");
    var a = m.api;
    return DL.t("det.tech", { mode: String(a.mode).toUpperCase(), n: a.blocks, db: DL.num(a.level_db.toFixed(1)), c: a.copies });
  }

  function renderDetail() {
    var m = sel;
    if (!m) { $("detail").innerHTML = ""; return; }
    var head = '<div class="card-h"><h3 class="mono">' + esc(m.reg || DL.t("msg.ground_title")) + (m.flight ? " · " + esc(m.flight) : "") + "</h3>" +
      (m.icao ? '<span class="chip adsb">ADS-B ' + esc(m.icao) + "</span>" : "") + '<span class="sp"></span>' +
      '<button class="btn sm" type="button" id="copyBtn">' + esc(DL.t("det.copy")) + "</button></div>";
    var who = m.reg && (m.type || m.operator) ? '<div class="small muted">' + esc([m.type, m.operator, m.owner].filter(Boolean).join(" · ")) +
      (src === "demo" ? " · " + esc(DL.t(m.icao ? "det.seen" : "det.unseen")) : "") + "</div>" : "";
    var reception = DL.bars(m.level) + " " + (m.fixed ? '<span class="chip fix">' + esc(DL.t("msg.fixed_bits", { n: m.fixed })) + "</span>"
      : '<span class="chip ok">' + esc(DL.t("msg.crc_ok")) + "</span>") + (m.api && m.api.incomplete ? ' <span class="chip fix">' + esc(DL.t("msg.incomplete")) + "</span>" : "");
    var facts = '<div class="sec"><h4>' + esc(DL.t("det.message")) + '</h4><dl class="kv">' +
      kv("det.direction", esc(DL.t(m.dir === "dn" ? "det.down" : "det.up"))) +
      kv("det.label", tag(m) + " " + esc(m.desc || name(m.label)) + (m.sublabel ? " · " + esc(DL.t("det.sublabel", { s: m.sublabel })) : "")) +
      kv("det.channel", '<span class="mono">' + esc(DL.num(m.freq)) + " MHz · " + esc(m.time) + "</span>") +
      kv("det.reception", reception) +
      kv("det.technical", '<span class="mono small">' + esc(technical(m)) + "</span>", true) + "</dl></div>";
    var decoded = "";
    if (m.decoded && m.decoded.length) {
      decoded = '<div class="sec"><h4>' + esc(DL.t("det.decoded")) + '</h4><ul class="tree">' + m.decoded.map(function (p) {
        return "<li><b>" + esc(dec(p[0])) + "</b>" + (p[1] ? ': <span class="v">' + esc(p[1]) + "</span>" : "") + "</li>";
      }).join("") + "</ul></div>";
    }
    var weather = m.weather.map(weatherCard).join("");
    var place = "";
    if (m.position && src === "demo") {
      var colour = m.adsc ? "#a78bfa" : "#3ad1c5";
      place = '<div class="sec"><h4>' + esc(DL.t("det.position")) + '</h4><svg class="minimap" viewBox="0 0 300 150">' +
        '<path d="M0 120 C 60 100, 90 140, 150 110 S 260 60, 300 80" stroke="#2a3756" fill="none" stroke-width="2"/>' +
        '<circle cx="150" cy="75" r="5" fill="' + colour + '"/>' +
        (m.adsc ? '<path d="M150 75 L 220 45 L 280 35" stroke="#a78bfa" stroke-dasharray="4 4" fill="none"/>' : "") +
        '<text x="160" y="70" fill="#8ea0c4" font-size="11" font-family="monospace">' + esc(m.flight) + "</text></svg></div>";
    }
    // an embedded XML document or JSON value is shown laid out for reading; the copy button keeps the text as received
    var raw = '<div class="sec"><h4>' + esc(DL.t("det.raw")) + '</h4><pre class="raw">' + esc(m.pretty || m.text || DL.t("msg.empty_body")) + "</pre></div>";
    $("detail").innerHTML = head + '<div class="card-b">' + who + facts + decoded + weather + place + raw + "</div>";
    $("copyBtn").addEventListener("click", function () {
      if (g.navigator.clipboard) g.navigator.clipboard.writeText(JSON.stringify(m.api || m)).then(function () { DL.toast(DL.t("det.copied")); }, function () {});
    });
  }

  function pick(e) {
    var el = e.target.closest ? e.target.closest(".msg") : null;
    if (!el) return;
    var id = el.getAttribute("data-id");
    sel = rows.filter(function (m) { return String(m.id) === id; })[0] || sel;
    renderList();
    renderDetail();
  }

  // ---- filters ----------------------------------------------------------------------------------------------------

  function filters() {
    return { q: $("q").value.trim(), cat: $("cat").value, hide: $("hideSq").checked, dir: dir };
  }

  // matches says whether a message passes the filters (the demonstration list and the pushed messages use it; the server
  // applies the same filters to the pages it sends).
  function matches(m, f) {
    if (f.hide && m.cat === "link") return false;
    if (f.dir !== "all" && m.dir !== f.dir) return false;
    if (f.cat && m.cat !== f.cat) return false;
    return !f.q || (m.reg + " " + m.flight + " " + m.text).toUpperCase().indexOf(f.q.toUpperCase()) >= 0;
  }

  function query(off, lim, f) {
    var p = ["limit=" + lim, "offset=" + off, "lang=" + DL.i18n.lang()];
    if (f.q) p.push("filter_text=" + encodeURIComponent(f.q));
    if (f.cat) p.push("filter_category=" + f.cat);
    else if (f.hide) p.push("filter_not_category=link");
    if (f.dir !== "all") p.push("filter_direction=" + (f.dir === "up" ? "uplink" : "downlink"));
    return "messages?" + p.join("&");
  }

  // load shows the page at off; an answer that arrives after a newer request is dropped.
  function load(off) {
    var n = ++loadSeq, lim = pg.limit();
    if (src === "demo") {
      var all = demoAll.filter(function (m) { return matches(m, filters()); });
      total = all.length;
      offset = Math.min(off, Math.max(0, Math.floor((total - 1) / lim) * lim));
      rows = all.slice(offset, offset + lim);
      finish();
      return Promise.resolve();
    }
    return DL.api.get(query(off, lim, filters())).then(function (r) {
      if (n !== loadSeq) return;
      total = r.total;
      offset = r.offset;
      rows = r.items.map(fromAPI);
      finish();
    }, function () { /* the status poll shows the server is away; the list stays as it was */ });
  }

  function finish() {
    if (offset === 0) fresh = 0;
    if (!sel || !rows.some(function (m) { return m.id === sel.id; })) sel = rows[0] || null;
    renderList();
    renderDetail();
  }

  function reload() { fresh = 0; return load(0); }

  // ---- live: counters and the socket ----------------------------------------------------------------------------

  function kpis(k) {
    $("kpis").innerHTML = k.map(function (x) {
      return '<div class="kpi"><b>' + esc(x[1]) + "</b><span>" + esc(DL.t(x[0])) + "</span></div>";
    }).join("");
  }

  function pollStats() {
    g.clearTimeout(statsTimer);
    if (src !== "live" || DL.app.locked()) return;
    Promise.all([DL.api.get("stats/detail?lang=" + DL.i18n.lang()), DL.api.get("stations?limit=1")]).then(function (r) {
      var k = r[0];
      kpis([["kpi.today", DL.count(k.today)], ["kpi.hour", DL.count(k.hour)], ["kpi.aircraft_live", DL.count(k.aircraft_today)],
        ["kpi.fixed", DL.num(k.fixed_pct) + " %"], ["kpi.ground", DL.count(r[1].total)], ["kpi.remote_live", DL.count(k.remote)]]);
    }, function () { /* try again at the next tick */ }).then(function () {
      if (src === "live" && !DL.app.locked()) statsTimer = g.setTimeout(pollStats, STATS_MS);
    });
  }

  function onPush(a) {
    var m = fromAPI(a);
    pushHooks.forEach(function (fn) { fn(m); });
    if (!matches(m, filters())) return;
    total++;
    if (offset === 0 && !paused) {
      rows.unshift(m);
      m.fresh = true;
      if (rows.length > pg.limit()) rows.pop();
    } else {
      fresh++;
    }
    renderList();
  }

  function open() {
    if (socket || DL.app.locked() || src !== "live") return;
    var ws = new g.WebSocket(DL.api.wsUrl("ws/messages?lang=" + DL.i18n.lang()));
    socket = ws;
    ws.onopen = function () { retry = 0; };
    ws.onmessage = function (e) {
      try { onPush(JSON.parse(e.data).message); } catch (x) { /* a frame the page cannot read is skipped */ }
    };
    ws.onclose = function () {
      if (socket === ws) socket = null;
      if (src === "live" && !DL.app.locked()) {
        retry = Math.min(retry + 1, 4);
        retryTimer = g.setTimeout(open, Math.min(10000, 1000 * Math.pow(2, retry)));
      }
    };
  }

  function shut() {
    g.clearTimeout(retryTimer);
    g.clearTimeout(statsTimer);
    var ws = socket;
    socket = null;
    if (ws) { ws.onclose = null; ws.close(); }
  }

  // ---- demonstration ----------------------------------------------------------------------------------------------

  function seconds(t) { return t.split(":").reduce(function (a, x) { return a * 60 + +x; }, 0); }
  function hhmmss(s) {
    return [Math.floor(s / 3600) % 24, Math.floor(s / 60) % 60, s % 60].map(function (x) { return (x < 10 ? "0" : "") + x; }).join(":");
  }

  // arrive repeats one of the example messages as if it had just been received.
  function arrive(samples) {
    if (paused || DL.app.tab() !== "msgs" || d.hidden) return;
    clock += 7 + (seq % 9);
    var m = Object.assign({}, samples[seq++ % samples.length], { id: nextId++, time: hhmmss(clock), fresh: true });
    demoAll.unshift(m);
    if (demoAll.length > 200) demoAll.pop();
    if (offset === 0) load(0); else { if (matches(m, filters())) fresh++; renderList(); }
  }

  function startDemo(data) {
    if (src) return;
    src = "demo";
    labels = data.labels;
    demoAll = data.messages.map(function (m) { return fromDemo(Object.assign({}, m, { id: nextId++ })); });
    clock = seconds(demoAll[0].time);
    var k = data.kpis;
    kpis([["kpi.today", DL.count(k.today)], ["kpi.hour", DL.count(k.hour)], ["kpi.aircraft", DL.count(k.aircraft)],
      ["kpi.fixed", DL.num(k.fixed)], ["kpi.ground", DL.count(k.ground)], ["kpi.remote", DL.count(k.remote)]]);
    load(0);
    g.setInterval(function () { arrive(data.messages.map(fromDemo)); }, NEW_EVERY_MS);
  }

  function startLive() {
    if (src) return;
    src = "live";
    load(0);
    pollStats();
    open();
  }

  d.addEventListener("DOMContentLoaded", function () {
    pg = DL.pager($("msgPager"), { key: "msgs", onChange: function (off) { fresh = 0; load(off); } });
    $("q").addEventListener("input", function () { g.clearTimeout(typing); typing = g.setTimeout(reload, TYPING_MS); });
    ["cat", "hideSq"].forEach(function (id) { $(id).addEventListener("input", reload); });
    DL.all("[data-dir]").forEach(function (b) {
      b.addEventListener("click", function () {
        dir = b.getAttribute("data-dir");
        DL.all("[data-dir]").forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
        reload();
      });
    });
    $("soundBtn").addEventListener("click", function () {
      $("soundBtn").setAttribute("aria-pressed", String($("soundBtn").getAttribute("aria-pressed") !== "true"));
    });
    $("pauseBtn").addEventListener("click", function () {
      paused = !paused;
      $("pauseBtn").setAttribute("aria-pressed", String(paused));
      $("pauseBtn").textContent = DL.t(paused ? "msg.resume" : "msg.pause");
      if (!paused && fresh) reload();
    });
    $("newBar").addEventListener("click", reload);
    $("msgList").addEventListener("click", pick);
    $("msgList").addEventListener("keydown", function (e) { if (e.key === "Enter") pick(e); });
  });
  DL.app.onData(startDemo);
  DL.app.onStatus(function (s) { if (s.live && !s.demo) startLive(); });
  // the socket and the counters run while somebody is signed in, and stop at the login screen
  DL.app.onTab(function () {
    if (src !== "live") return;
    if (DL.app.locked()) shut(); else { open(); if (DL.app.tab() === "msgs") pollStats(); }
  });

  DL.messages = { all: function () { return demoAll; }, matches: matches, push: onPush, onPush: function (fn) { pushHooks.push(fn); }, query: query, fromAPI: fromAPI, weatherFields: weatherFields, label: function (l) { return labels[l] || ""; } };
})(window);
