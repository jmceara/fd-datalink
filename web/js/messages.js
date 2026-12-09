/* FD Datalink UI: the Messages tab (counters, filters, one page of the list, the detail).
 *
 * Two sources feed the same list. With --demo the fictitious document of GET /api/demo is filtered and cut here (and a
 * new example message arrives every few seconds). Otherwise every page is asked of the server: GET /api/messages with
 * limit, offset and the filters (nothing is cut in the browser), and GET /api/ws/messages pushes the finished
 * messages: on page 1 they join the list, on any other page they are only counted ("N new") so the list never moves
 * under the reader's hand.
 *
 * Filters: the quick filters (one row of fields), the filter builder (groups of conditions, as the Flights tab of the host
 * application) and the filters saved in this browser; the engine is js/filters.js. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var NEW_EVERY_MS = 4000, TYPING_MS = 300, STATS_MS = 10000;

  // what the demonstration data calls a category -> the API's
  var F = DL.filters;
  var DEMO_CAT = { pos: "position", wx: "weather", text: "company", sys: "engine" };
  var CLS = { position: "pos", atc: "atc", link: "sq" };

  var src = null;        // "demo" or "live"
  var demoAll = [], labels = {};
  var rows = [], total = 0, offset = 0, pg = null;
  var st = null, sel = null, paused = false, fresh = 0, loadSeq = 0, typing = 0;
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
      id: a.id, time: clockOf(a.time), ts: Date.parse(a.time), mode: a.mode, addr: a.icao || "", country: a.country ? a.country.iso || "" : "",
      levelDb: a.level_db, blocks: a.blocks, dir: a.direction === "uplink" ? "up" : "dn", reg: a.registration || ac.registration || a.icao || "", flight: a.flight,
      operator: ac.operator || (a.country ? a.country.name : ""), type: ac.type_code || ac.type || "", owner: ac.owner || "",
      label: a.label || a.app || "", sublabel: a.sublabel, freq: a.freq_mhz.toFixed(3), pretty: a.pretty || "",
      level: bars(a.level_db), fixed: a.corrected, icao: "", cat: cat, cls: CLS[cat] || "", text: a.text,
      remote: !!a.station, site: a.station || "", decoded: decodedOf(a), position: !!a.position, adsc: !!(a.arinc622 && a.position),
      weather: a.weather || [], desc: desc, api: a
    };
  }

  function fromDemo(m) {
    var cat = DEMO_CAT[m.cat] || m.cat || "other";
    return Object.assign({}, m, { cat: cat, cls: labels[m.label] || "", weather: [], api: null, mode: m.mode || "acars", levelDb: m.level, blocks: m.blocks || 1 });
  }

  // ---- list ------------------------------------------------------------------------------------------------------

  // row is one message in four columns: time | direction | two lines of text (who, label and type; registration and the
  // text on one line) | badges. Every text cell shrinks and ends in an ellipsis, so nothing overlaps at any width.
  function row(m) {
    var who = m.flight || m.reg || (m.cat === "link" ? DL.t("msg.ground") : "—");
    var sub = [m.flight ? m.reg : "", m.type, m.operator].filter(Boolean).join(" · ");
    var mode = m.mode && m.mode !== "unknown" ? String(m.mode).toUpperCase() + " " : "";
    return '<div class="msg' + (m === sel ? " sel" : "") + (m.fresh ? " new" : "") + '" data-id="' + m.id + '" tabindex="0">' +
      '<span class="t">' + esc(m.time) + '</span><span class="dir ' + m.dir + '">' + (m.dir === "dn" ? "↓" : "↑") + "</span>" +
      '<span class="body"><span class="l1"><b>' + esc(who) + "</b>" + tag(m) + '<span class="ty">' + esc(m.desc || name(m.label)) + "</span>" +
      (m.position ? '<span class="chip pos">' + esc(DL.t("msg.pos")) + "</span>" : "") + "</span>" +
      '<span class="l2">' + (sub ? '<span class="rg">' + esc(sub) + "</span>" : "") + '<span class="x">' + (m.text ? esc(m.text) : '<i class="muted">' + esc(DL.t("msg.no_text")) + "</i>") + "</span></span></span>" +
      '<span class="q"><span class="chip">' + esc(mode + DL.num(m.freq)) + "</span>" +
      (m.fixed ? '<span class="chip fix">' + esc(DL.t("msg.fixed", { n: m.fixed })) + "</span>" : '<span class="chip ok">' + esc(DL.t("msg.crc_ok")) + "</span>") +
      '<span class="qx">' + DL.bars(m.level) + (m.icao ? '<span class="chip adsb">ADS-B</span>' : "") +
      (m.remote ? '<span class="chip" title="' + esc(m.site || "") + '">' + esc(DL.t("msg.remote")) + "</span>" : "") + "</span></span></div>";
  }

  function renderList() {
    $("msgList").innerHTML = rows.map(row).join("") || '<div class="msg-none muted">' + esc(DL.t("msg.none")) + "</div>";
    rows.forEach(function (m) { m.fresh = false; });
    var bar = $("newBar");
    bar.hidden = !fresh;
    if (fresh) bar.textContent = DL.t("msg.newbar", { n: DL.count(fresh) });
    pg.set(total, offset);
    renderRes();
  }

  // ---- the result bar: count and active filters ------------------------------------------------------------------

  function renderRes() {
    var c = F.chips(st);
    $("msgRes").innerHTML = '<span class="count">' + esc(DL.count(total)) + '</span><span class="muted">' + esc(DL.t("flt.messages")) + "</span>" +
      (c.length ? '<span class="chips">' + c.map(function (x) {
        return '<span class="chip on">' + esc(x[1]) + '<button type="button" data-unchip="' + esc(x[0]) + '" aria-label="' + esc(DL.t("flt.remove")) + '">×</button></span>';
      }).join("") + '</span><button class="btn sm" type="button" data-unchip="*">' + esc(DL.t("flt.clear_all")) + "</button>"
        : '<span class="muted small">' + esc(DL.t("flt.none")) + "</span>");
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
      (m.reg ? kv("det.registration", clickval("text", m.reg, esc(m.reg))) : "") +
      kv("det.label", clickval("label", m.label, tag(m)) + " " + esc(m.desc || name(m.label)) + (m.sublabel ? " · " + esc(DL.t("det.sublabel", { s: m.sublabel })) : "")) +
      kv("det.channel", clickval("ch", m.freq, '<span class="mono">' + esc(DL.num(m.freq)) + " MHz</span>") + ' <span class="mono">· ' + esc(m.time) + "</span>") +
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
    $("detail").innerHTML = head + '<div class="card-b">' + who + facts + decoded + weather + place + raw +
      '<p class="small muted gap-top">' + esc(DL.t("flt.click_hint")) + "</p></div>";
    $("copyBtn").addEventListener("click", function () {
      if (g.navigator.clipboard) g.navigator.clipboard.writeText(JSON.stringify(m.api || m)).then(function () { DL.toast(DL.t("det.copied")); }, function () {});
    });
  }

  // clickval is a value of the detail that adds itself to the quick filters when clicked.
  function clickval(k, v, html) {
    return v ? '<span class="clickval" role="button" tabindex="0" data-qset="' + k + '" data-v="' + esc(v) + '" title="' + esc(DL.t("flt.click_title")) + '">' + html + "</span>" : html;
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

  // matches says whether a message passes the filters (the demonstration list and the pushed messages use it; the server
  // applies the same filters to the pages it sends).
  function matches(m, f) { return F.matches(m, f || st); }

  function query(off, lim, f) { return F.query(off, lim, f || st, DL.i18n.lang()); }

  // changed keeps the filter for the next visit and asks for page 1.
  function changed() {
    F.storeCurrent(st);
    syncInputs();
    reload();
  }

  // syncInputs writes the filter into the fields (after a saved filter is loaded, a chip removed, a value clicked).
  function syncInputs() {
    var q = st.q;
    $("q").value = q.text;
    $("cat").value = q.cat;
    $("fLabel").value = q.label;
    channelOptions();
    $("fCh").value = q.ch;
    $("fCrc").value = q.crc;
    $("fTime").value = q.time;
    $("fFrom").value = q.tFrom;
    $("fTo").value = q.tTo;
    DL.all("[data-trange]").forEach(function (el) { el.hidden = q.time !== "custom"; });
    $("fPos").checked = q.pos;
    $("hideSq").checked = q.hideSq;
    DL.all("[data-dir]").forEach(function (x) { x.setAttribute("aria-pressed", String(x.getAttribute("data-dir") === q.dir)); });
    DL.all("[data-mode]").forEach(function (x) { x.setAttribute("aria-pressed", String(q.modes.indexOf(x.getAttribute("data-mode")) >= 0)); });
    $("advBtn").setAttribute("aria-pressed", String(st.adv));
    $("advOn").hidden = !(st.adv && F.builderActive(st.builder));
    renderBuilder();
  }

  // ---- channel choices: the channels of the configuration (or of the demonstration) -----------------------------

  var channels = [];
  function channelOptions() {
    var sel = $("fCh"), list = channels.slice();
    if (st.q.ch && list.indexOf(st.q.ch) < 0) list.push(st.q.ch);
    var html = '<option value="">' + esc(DL.t("flt.all_ch")) + "</option>" + list.map(function (f) { return '<option value="' + esc(f) + '">' + esc(DL.num(f)) + " MHz</option>"; }).join("");
    if (sel.innerHTML !== html) sel.innerHTML = html;
  }
  function loadChannels() {
    DL.api.get("config").then(function (c) {
      channels = (c.channels || []).map(function (x) { return (x.freq_hz / 1e6).toFixed(3); }).filter(function (f, i, a) { return a.indexOf(f) === i; }).sort();
      channelOptions();
      $("fCh").value = st.q.ch;
    }, function () { /* no list: the current value stays */ });
  }

  // ---- the filter builder ----------------------------------------------------------------------------------------

  function opts(list, cur) {
    return list.map(function (o) { return '<option value="' + esc(o[0]) + '"' + (String(o[0]) === String(cur) ? " selected" : "") + ">" + esc(o[1]) + "</option>"; }).join("");
  }
  function logicSel(path, cur) {
    return '<select class="sel sm" data-b="' + path + '" aria-label="' + esc(DL.t("flt.logic")) + '">' + opts([["and", DL.t("flt.and")], ["or", DL.t("flt.or")]], cur) + "</select>";
  }

  function condRow(c, gi, ci, gr) {
    var f = F.fdef(c.field), p = "c." + gi + "." + ci, h = '<div class="adv-cond"><span class="logic-pill">' + esc(ci === 0 ? DL.t("flt.if") : DL.t(gr.logic === "or" ? "flt.or" : "flt.and")) + "</span>" +
      '<select class="f" data-b="' + p + '.field" aria-label="' + esc(DL.t("flt.field")) + '">' + opts(F.FIELDS.map(function (x) { return [x.key, F.fieldName(x.key)]; }), c.field) + "</select>" +
      '<select class="o" data-b="' + p + '.op" aria-label="' + esc(DL.t("flt.operator")) + '">' + opts(F.OPS[f.type].map(function (o) { return [o, F.opName(o)]; }), c.op) + "</select>";
    if (F.NOVALUE.indexOf(c.op) >= 0) h += '<span class="v muted small"><i>' + esc(DL.t("flt.no_value")) + "</i></span>";
    else if (c.op === "between") {
      h += '<span class="v between"><input type="number" step="any" data-b="' + p + '.min" value="' + esc(c.min) + '" placeholder="' + esc(DL.t("flt.min")) + '" aria-label="' + esc(DL.t("flt.min")) + '">' +
        '<input type="number" step="any" data-b="' + p + '.max" value="' + esc(c.max) + '" placeholder="' + esc(DL.t("flt.max")) + '" aria-label="' + esc(DL.t("flt.max")) + '"></span>';
    } else if (f.type === "enum") {
      h += '<select class="v" data-b="' + p + '.value" aria-label="' + esc(DL.t("flt.value")) + '"><option value="">' + esc(DL.t("flt.choose")) + "</option>" +
        opts(f.values.map(function (v) { return [v, F.valueName(c.field, v)]; }), c.value) + "</select>";
    } else {
      h += '<input class="v" type="' + (f.type === "num" ? "number" : "text") + '"' + (f.type === "num" ? ' step="any"' : "") + ' data-b="' + p + '.value" value="' + esc(c.value) +
        '" placeholder="' + esc(DL.t("flt.value")) + '" aria-label="' + esc(DL.t("flt.value")) + '">';
    }
    return h + (gr.conds.length > 1 ? '<button class="btn sm danger" type="button" data-bact="delcond" data-g="' + gi + '" data-c="' + ci + '" aria-label="' + esc(DL.t("flt.remove")) + '">×</button>' : "") + "</div>";
  }

  function renderBuilder() {
    var box = $("advBar");
    box.hidden = !st.adv;
    if (!st.adv) { box.innerHTML = ""; return; }
    var b = st.builder, h = "";
    if (b.groups.length > 1) h += '<div class="row small adv-head"><span class="muted">' + esc(DL.t("flt.groups_by")) + "</span>" + logicSel("logic", b.logic) + "</div>";
    b.groups.forEach(function (gr, gi) {
      h += '<div class="adv-filter-group"><div class="row small adv-head"><span class="muted">' + esc(DL.t("flt.group", { n: gi + 1 })) + "</span>" + logicSel("g." + gi + ".logic", gr.logic) +
        '<span class="sp"></span>' + (b.groups.length > 1 ? '<button class="btn sm danger" type="button" data-bact="delgroup" data-g="' + gi + '">' + esc(DL.t("flt.del_group")) + "</button>" : "") + "</div>";
      gr.conds.forEach(function (c, ci) { h += condRow(c, gi, ci, gr); });
      h += '<button class="btn sm" type="button" data-bact="addcond" data-g="' + gi + '">' + esc(DL.t("flt.add_cond")) + "</button></div>";
    });
    h += '<div class="row"><button class="btn sm" type="button" data-bact="addgroup">' + esc(DL.t("flt.add_group")) + "</button>" +
      (F.builderActive(b) ? '<button class="btn sm" type="button" data-bact="clear">' + esc(DL.t("flt.clear")) + "</button>" : "") +
      '<span class="sp"></span><span class="small muted">' + esc(DL.t("flt.builder_note")) + "</span></div>";
    box.innerHTML = h;
  }

  // builderSet writes one value of the builder; a new field or operator redraws the row (other inputs, other choices).
  function builderSet(path, v) {
    var parts = path.split("."), b = st.builder;
    if (parts[0] === "logic") { b.logic = v; return true; }
    var gr = b.groups[+parts[1]];
    if (!gr) return false;
    if (parts[0] === "g") { gr.logic = v; return true; }
    var c = gr.conds[+parts[2]], k = parts[3];
    if (!c) return false;
    if (k === "field") { gr.conds[+parts[2]] = F.blankCond(v); return true; }
    c[k] = v;
    if (k === "op") { c.value = c.min = c.max = ""; return true; }
    return false;
  }

  function builderAction(act, gi, ci) {
    var b = st.builder;
    if (act === "addcond") b.groups[gi].conds.push(F.blankCond());
    else if (act === "delcond") b.groups[gi].conds.splice(ci, 1);
    else if (act === "addgroup") b.groups.push(F.blankGroup());
    else if (act === "delgroup") b.groups.splice(gi, 1);
    else if (act === "clear") st.builder = F.blankBuilder();
  }

  // ---- saved filters ---------------------------------------------------------------------------------------------

  function renderSaved() {
    var list = F.savedList();
    $("savedCount").textContent = String(list.length);
    $("savedList").innerHTML = list.length ? list.map(function (x, i) {
      return '<div class="row saved-it"><button class="it" type="button" data-sload="' + i + '">' + esc(x.name) + '</button><button class="btn sm danger" type="button" data-sdel="' + i + '" aria-label="' + esc(DL.t("flt.saved_del", { n: x.name })) + '">×</button></div>';
    }).join("") : '<div class="small muted saved-none">' + esc(DL.t("flt.saved_none")) + "</div>";
  }

  function savedOpen(on) {
    $("savedPop").hidden = !on;
    $("savedBtn").setAttribute("aria-expanded", String(on));
    if (on) renderSaved();
  }

  // load shows the page at off; an answer that arrives after a newer request is dropped.
  function load(off) {
    var n = ++loadSeq, lim = pg.limit();
    if (src === "demo") {
      var all = demoAll.filter(function (m) { return matches(m); });
      total = all.length;
      offset = Math.min(off, Math.max(0, Math.floor((total - 1) / lim) * lim));
      rows = all.slice(offset, offset + lim);
      finish();
      return Promise.resolve();
    }
    return DL.api.get(query(off, lim)).then(function (r) {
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
    if (!matches(m)) return;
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
    if (offset === 0) load(0); else { if (matches(m)) fresh++; renderList(); }
  }

  function startDemo(data) {
    if (src) return;
    src = "demo";
    labels = data.labels;
    demoAll = data.messages.map(function (m) { return fromDemo(Object.assign({}, m, { id: nextId++ })); });
    channels = demoAll.map(function (m) { return m.freq; }).filter(function (f, i, a) { return f && a.indexOf(f) === i; }).sort();
    channelOptions();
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
    loadChannels();
    load(0);
    pollStats();
    open();
  }

  d.addEventListener("DOMContentLoaded", function () {
    st = F.loadCurrent();
    pg = DL.pager($("msgPager"), { key: "msgs", onChange: function (off) { fresh = 0; load(off); } });
    syncInputs();
    function later(fn) { g.clearTimeout(typing); typing = g.setTimeout(fn, TYPING_MS); }
    $("q").addEventListener("input", function () { st.q.text = $("q").value.trim(); later(function () { F.storeCurrent(st); reload(); }); });
    $("fLabel").addEventListener("input", function () { st.q.label = $("fLabel").value.trim(); later(function () { F.storeCurrent(st); reload(); }); });
    [["cat", "cat"], ["fCh", "ch"], ["fCrc", "crc"], ["fTime", "time"], ["fFrom", "tFrom"], ["fTo", "tTo"]].forEach(function (x) {
      $(x[0]).addEventListener("change", function () { st.q[x[1]] = $(x[0]).value; changed(); });
    });
    [["fPos", "pos"], ["hideSq", "hideSq"]].forEach(function (x) {
      $(x[0]).addEventListener("change", function () { st.q[x[1]] = $(x[0]).checked; changed(); });
    });
    DL.all("[data-dir]").forEach(function (b) {
      b.addEventListener("click", function () { st.q.dir = b.getAttribute("data-dir"); changed(); });
    });
    DL.all("[data-mode]").forEach(function (b) {
      b.addEventListener("click", function () {
        var m = b.getAttribute("data-mode"), i = st.q.modes.indexOf(m);
        if (i >= 0) st.q.modes.splice(i, 1); else st.q.modes.push(m);
        changed();
      });
    });
    $("advBtn").addEventListener("click", function () { st.adv = !st.adv; changed(); });
    // the builder: a structural change or a new field/operator redraws it; typing a value only reloads the list
    $("advBar").addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("[data-bact]") : null;
      if (!b) return;
      builderAction(b.getAttribute("data-bact"), +b.getAttribute("data-g"), +b.getAttribute("data-c"));
      changed();
    });
    $("advBar").addEventListener("change", function (e) {
      var path = e.target.getAttribute("data-b");
      if (!path || e.target.tagName === "INPUT") return;
      builderSet(path, e.target.value);
      changed();
    });
    $("advBar").addEventListener("input", function (e) {
      var path = e.target.getAttribute("data-b");
      if (!path || e.target.tagName !== "INPUT") return;
      builderSet(path, e.target.value);
      $("advOn").hidden = !F.builderActive(st.builder);
      later(function () { F.storeCurrent(st); reload(); });
    });
    // saved filters: this browser only
    $("savedBtn").addEventListener("click", function (e) { e.stopPropagation(); savedOpen($("savedPop").hidden); });
    $("savedPop").addEventListener("click", function (e) {
      e.stopPropagation();
      var t = e.target, ld = t.getAttribute("data-sload"), dl = t.getAttribute("data-sdel");
      if (ld != null) {
        var x = F.savedList()[+ld];
        if (x) { st = F.normalize(F.clone(x.filter)); savedOpen(false); changed(); DL.toast(DL.t("flt.saved_loaded", { n: x.name })); }
      } else if (dl != null) {
        F.drop(+dl);
        renderSaved();
      }
    });
    $("savedForm").addEventListener("submit", function (e) {
      e.preventDefault();
      var name = $("savedName").value;
      if (!F.save(name, st)) { $("savedName").focus(); return; }
      $("savedName").value = "";
      renderSaved();
      DL.toast(DL.t("flt.saved_ok", { n: name.trim() }));
    });
    d.addEventListener("click", function (e) { if (!$("savedPop").hidden && !(e.target.closest && e.target.closest(".saved-menu"))) savedOpen(false); });
    // chips of the result bar and values of the detail
    $("msgRes").addEventListener("click", function (e) {
      var k = e.target.getAttribute("data-unchip");
      if (!k) return;
      if (k === "*") { var adv = st.adv; st = F.blank(); st.adv = adv; st.q.hideSq = false; } else F.remove(st, k);
      changed();
    });
    function qset(e) {
      var el = e.target.closest ? e.target.closest("[data-qset]") : null;
      if (!el) return;
      st.q[el.getAttribute("data-qset")] = el.getAttribute("data-v");
      changed();
    }
    $("detail").addEventListener("click", qset);
    $("detail").addEventListener("keydown", function (e) { if (e.key === "Enter") qset(e); });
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
