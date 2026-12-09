/* FD Datalink UI: the filter engine of the Messages tab (no DOM here, so it is tested without a browser).
 *
 * A filter is { q, builder, adv }: q holds the quick filters (search, modes, direction, type, label, channel, CRC, with
 * position, hide squitters, time), builder the compound conditions (groups of conditions joined by AND or OR, groups
 * joined by AND or OR) and adv whether the builder is applied. The server receives the simple filters as their own
 * parameters and the rest as one tree in the filter parameter (GET /api/messages?filter=...), the same tree the store
 * runs in SQL and in memory; matches() runs it here for the messages pushed by the socket and for the demonstration.
 *
 * Saved filters live in this browser only (localStorage): nothing is sent to the receiver and nothing becomes an alert. */
(function (g) {
  "use strict";
  var DL = g.DL;

  var FIELDS = [
    { key: "reg", type: "text" }, { key: "flight", type: "text" }, { key: "label", type: "text" }, { key: "text", type: "text" },
    { key: "category", type: "enum", values: ["position", "weather", "atc", "oooi", "company", "engine", "load", "link", "other"] },
    { key: "mode", type: "enum", values: ["acars", "vdl2", "hfdl"] }, { key: "dir", type: "enum", values: ["dn", "up"] },
    { key: "freq", type: "num" }, { key: "crc", type: "enum", values: ["ok", "fixed"] }, { key: "pos", type: "bool" },
    { key: "level", type: "num" }, { key: "blocks", type: "num" }, { key: "icao", type: "text" }, { key: "country", type: "text" },
    { key: "station", type: "text" }
  ];
  var OPS = {
    text: ["contains", "not_contains", "eq", "neq", "starts", "is_set", "is_not_set"],
    enum: ["eq", "neq"], num: ["gt", "lt", "eqn", "between"], bool: ["is_true", "is_false"]
  };
  var NOVALUE = ["is_set", "is_not_set", "is_true", "is_false"];
  var CAT_KEY = { position: "cat.pos", weather: "cat.wx", atc: "cat.atc", oooi: "cat.oooi", company: "cat.text", engine: "cat.sys", load: "cat.load", link: "cat.link", other: "cat.other" };
  var FREQ_TOL = 0.0005; // MHz, the same as the store
  var SAVED_KEY = "dl-saved-filters", CURRENT_KEY = "dl-msg-filter", MAX_SAVED = 50, MAX_NAME = 60;

  function fdef(k) { for (var i = 0; i < FIELDS.length; i++) if (FIELDS[i].key === k) return FIELDS[i]; return null; }
  function typeOf(k) { var f = fdef(k); return f ? f.type : "text"; }

  // ---- state -------------------------------------------------------------------------------------------------------

  function blankQuick() {
    return { text: "", modes: [], dir: "all", cat: "", label: "", ch: "", crc: "", pos: false, hideSq: true, time: "all", tFrom: "", tTo: "" };
  }
  function blankCond(field) {
    field = fdef(field) ? field : "reg";
    return { field: field, op: OPS[typeOf(field)][0], value: "", min: "", max: "" };
  }
  function blankGroup() { return { logic: "and", conds: [blankCond()] }; }
  function blankBuilder() { return { logic: "and", groups: [blankGroup()] }; }
  function blank() { return { q: blankQuick(), builder: blankBuilder(), adv: false }; }

  function str(v, max) { return typeof v === "string" ? v.slice(0, max || 200) : typeof v === "number" ? String(v) : ""; }
  function logic(v) { return v === "or" ? "or" : "and"; }

  // normalize returns a well-formed filter from anything (a saved entry from an older page, a damaged value).
  function normalize(x) {
    x = x && typeof x === "object" ? x : {};
    var q = blankQuick(), iq = x.q && typeof x.q === "object" ? x.q : {};
    ["text", "cat", "label", "ch", "crc", "tFrom", "tTo"].forEach(function (k) { q[k] = str(iq[k]); });
    q.modes = Array.isArray(iq.modes) ? iq.modes.filter(function (m) { return fdef("mode").values.indexOf(m) >= 0; }) : [];
    q.dir = iq.dir === "dn" || iq.dir === "up" ? iq.dir : "all";
    q.pos = iq.pos === true;
    q.hideSq = iq.hideSq !== false;
    q.time = ["all", "15m", "1h", "custom"].indexOf(iq.time) >= 0 ? iq.time : "all";
    if (fdef("category").values.indexOf(q.cat) < 0) q.cat = "";
    if (q.crc !== "ok" && q.crc !== "fixed") q.crc = "";
    var b = x.builder && typeof x.builder === "object" ? x.builder : {}, groups = [];
    (Array.isArray(b.groups) ? b.groups : []).slice(0, 8).forEach(function (gr) {
      if (!gr || typeof gr !== "object") return;
      var conds = [];
      (Array.isArray(gr.conds) ? gr.conds : []).slice(0, 16).forEach(function (c) {
        if (!c || !fdef(c.field) || OPS[typeOf(c.field)].indexOf(c.op) < 0) return;
        conds.push({ field: c.field, op: c.op, value: str(c.value), min: str(c.min), max: str(c.max) });
      });
      if (conds.length) groups.push({ logic: logic(gr.logic), conds: conds });
    });
    return { q: q, builder: { logic: logic(b.logic), groups: groups.length ? groups : [blankGroup()] }, adv: x.adv === true };
  }

  function clone(x) { return JSON.parse(JSON.stringify(x)); }

  // ---- the tree sent to the server -----------------------------------------------------------------------------------

  function condActive(c) {
    if (NOVALUE.indexOf(c.op) >= 0) return true;
    if (c.op === "between") return String(c.min || "") !== "" || String(c.max || "") !== "";
    return String(c.value || "") !== "";
  }

  function condNode(c) {
    var n = { field: c.field, op: c.op };
    if (c.op === "between") {
      if (String(c.min || "") !== "") n.min = String(c.min);
      if (String(c.max || "") !== "") n.max = String(c.max);
    } else if (NOVALUE.indexOf(c.op) < 0) n.value = String(c.value);
    return n;
  }

  function builderNode(b) {
    var groups = [];
    b.groups.forEach(function (gr) {
      var items = gr.conds.filter(condActive).map(condNode);
      if (items.length) groups.push({ logic: gr.logic, items: items });
    });
    return groups.length ? { logic: b.logic, items: groups } : null;
  }

  // quickNode is the part of the quick filters that has no simple parameter of its own.
  function quickNode(q) {
    var items = [];
    if (q.modes.length) items.push({ logic: "or", items: q.modes.map(function (m) { return { field: "mode", op: "eq", value: m }; }) });
    if (q.ch) items.push({ field: "freq", op: "eqn", value: q.ch });
    if (q.crc) items.push({ field: "crc", op: "eq", value: q.crc });
    if (q.pos) items.push({ field: "pos", op: "is_true" });
    return items.length ? { logic: "and", items: items } : null;
  }

  function tree(st) {
    var parts = [quickNode(st.q), st.adv ? builderNode(st.builder) : null].filter(Boolean);
    if (!parts.length) return null;
    return parts.length === 1 ? parts[0] : { logic: "and", items: parts };
  }

  function pad(n) { return (n < 10 ? "0" : "") + n; }

  // window is the time range of the quick filter, {since, until} as Dates (until may be null), or null for everything.
  // A custom range is today's clock times; one that ends before it starts began yesterday.
  function timeWindow(q, now) {
    now = now || new Date();
    if (q.time === "15m") return { since: new Date(now.getTime() - 15 * 60000), until: null };
    if (q.time === "1h") return { since: new Date(now.getTime() - 3600000), until: null };
    if (q.time !== "custom" || !/^\d\d:\d\d$/.test(q.tFrom)) return null;
    function at(hm) { var d = new Date(now.getTime()); d.setHours(+hm.slice(0, 2), +hm.slice(3, 5), 0, 0); return d; }
    var since = at(q.tFrom), until = /^\d\d:\d\d$/.test(q.tTo) ? at(q.tTo) : null;
    if (until) until = new Date(until.getTime() + 59999);
    if (until && until <= since) since = new Date(since.getTime() - 86400000);
    return { since: since, until: until };
  }

  // hides says whether the "hide squitters" filter applies: not when only HFDL is chosen, where the link frames
  // (log-on, ground-station tables) are most of what is heard.
  function hides(q) { return q.hideSq && !(q.modes && q.modes.length === 1 && q.modes[0] === "hfdl"); }

  // query is the address of one page of the list with every filter of st.
  function query(off, lim, st, lang, now) {
    var q = st.q, p = ["limit=" + lim, "offset=" + off, "lang=" + lang];
    if (q.text) p.push("filter_text=" + encodeURIComponent(q.text));
    if (q.cat) p.push("filter_category=" + q.cat);
    else if (hides(q)) p.push("filter_not_category=link");
    if (q.dir !== "all") p.push("filter_direction=" + (q.dir === "up" ? "uplink" : "downlink"));
    if (q.label) p.push("filter_label=" + encodeURIComponent(q.label));
    var w = timeWindow(q, now);
    if (w) {
      p.push("since=" + encodeURIComponent(w.since.toISOString()));
      if (w.until) p.push("until=" + encodeURIComponent(w.until.toISOString()));
    }
    var t = tree(st);
    if (t) p.push("filter=" + encodeURIComponent(JSON.stringify(t)));
    return "messages?" + p.join("&");
  }

  // ---- evaluation in the page (pushed messages, demonstration) -------------------------------------------------------

  function valueOf(m, field) {
    switch (field) {
      case "reg": return m.reg || "";
      case "flight": return m.flight || "";
      case "label": return m.label || "";
      case "text": return m.text || "";
      case "icao": return m.addr || "";
      case "country": return m.country || "";
      case "station": return m.site || "";
      case "category": return m.cat || "";
      case "mode": return m.mode || "acars";
      case "dir": return m.dir;
      case "crc": return m.fixed > 0 ? "fixed" : "ok";
      case "pos": return !!m.position;
      case "freq": return parseFloat(m.freq);
      case "level": return m.levelDb;
      case "blocks": return m.blocks;
    }
    return "";
  }

  function evalNum(v, c, tol) {
    var n = function (s) { return parseFloat(s); };
    if (typeof v !== "number" || isNaN(v)) return false;
    switch (c.op) {
      case "gt": return v > n(c.value);
      case "lt": return v < n(c.value);
      case "eqn": return Math.abs(v - n(c.value)) <= tol;
      case "between":
        if (String(c.min || "") !== "" && v < n(c.min) - tol) return false;
        return String(c.max || "") === "" || v <= n(c.max) + tol;
    }
    return true;
  }

  // evalNode follows the store: inactive conditions are skipped, a group with none active passes.
  function evalNode(m, n) {
    if (!n) return true;
    if (!n.field) {
      var items = (n.items || []).filter(active), or = n.logic === "or";
      if (!items.length) return true;
      for (var i = 0; i < items.length; i++) if (evalNode(m, items[i]) === or) return or;
      return !or;
    }
    var v = valueOf(m, n.field), t = typeOf(n.field);
    if (t === "bool") return v === (n.op === "is_true");
    if (t === "num") return evalNum(v, n, n.field === "freq" ? FREQ_TOL : 0);
    if (t === "enum") return (v === n.value) === (n.op === "eq");
    var lv = String(v).toLowerCase(), want = String(n.value || "").toLowerCase();
    switch (n.op) {
      case "contains": return lv.indexOf(want) >= 0;
      case "not_contains": return lv.indexOf(want) < 0;
      case "eq": return lv === want;
      case "neq": return lv !== want;
      case "starts": return lv.indexOf(want) === 0;
      case "is_set": return v !== "";
      case "is_not_set": return v === "";
    }
    return true;
  }

  function active(n) { return n.field ? condActive(n) : (n.items || []).some(active); }

  // matches says whether a message of the page passes every filter of st (what the server does for a page).
  function matches(m, st, now) {
    var q = st.q;
    if (q.cat ? m.cat !== q.cat : hides(q) && m.cat === "link") return false;
    if (q.dir !== "all" && m.dir !== q.dir) return false;
    if (q.label && m.label !== q.label) return false;
    if (q.text && ((m.reg || "") + " " + (m.flight || "") + " " + (m.text || "")).toUpperCase().indexOf(q.text.toUpperCase()) < 0) return false;
    var w = timeWindow(q, now);
    if (w && m.ts) {
      if (m.ts < w.since.getTime() || (w.until && m.ts > w.until.getTime())) return false;
    }
    return evalNode(m, tree(st));
  }

  // ---- words -------------------------------------------------------------------------------------------------------

  function fieldName(k) { return DL.t("flt.f." + k); }
  function opName(o) { return DL.t("flt.op." + o); }
  function valueName(field, v) {
    if (field === "category") return DL.t(CAT_KEY[v] || "cat.other");
    if (field === "mode") return String(v).toUpperCase();
    if (field === "dir") return DL.t(v === "up" ? "flt.up" : "flt.dn");
    if (field === "crc") return DL.t(v === "fixed" ? "flt.crc_fixed" : "flt.crc_ok");
    return v;
  }

  function condText(c) {
    var s = fieldName(c.field) + " " + opName(c.op);
    if (c.op === "between") return s + " " + (c.min || "…") + " – " + (c.max || "…");
    return NOVALUE.indexOf(c.op) >= 0 ? s : s + " " + valueName(c.field, c.value);
  }

  function builderText(b) {
    return b.groups.map(function (gr) {
      var a = gr.conds.filter(condActive).map(condText);
      return a.length ? "(" + a.join(" " + gr.logic.toUpperCase() + " ") + ")" : "";
    }).filter(Boolean).join(" " + b.logic.toUpperCase() + " ");
  }

  function builderActive(b) { return b.groups.some(function (gr) { return gr.conds.some(condActive); }); }

  // chips lists the active filters as [key, words]; remove(st, key) takes one away.
  function chips(st) {
    var q = st.q, c = [];
    if (q.text) c.push(["text", DL.t("flt.chip_text", { v: q.text })]);
    q.modes.forEach(function (m) { c.push(["mode:" + m, DL.t("flt.f.mode") + ": " + m.toUpperCase()]); });
    if (q.dir !== "all") c.push(["dir", valueName("dir", q.dir)]);
    if (q.cat) c.push(["cat", DL.t("flt.f.category") + ": " + valueName("category", q.cat)]);
    if (q.label) c.push(["label", DL.t("flt.f.label") + ": " + q.label]);
    if (q.ch) c.push(["ch", DL.t("flt.f.freq") + ": " + q.ch]);
    if (q.crc) c.push(["crc", "CRC: " + valueName("crc", q.crc)]);
    if (q.pos) c.push(["pos", DL.t("flt.with_pos")]);
    if (q.time === "15m" || q.time === "1h") c.push(["time", DL.t(q.time === "15m" ? "flt.t_15m" : "flt.t_1h")]);
    if (q.time === "custom" && q.tFrom) c.push(["time", DL.t("flt.chip_time", { a: q.tFrom, b: q.tTo || "…" })]);
    if (hides(q) && !q.cat) c.push(["hideSq", DL.t("flt.chip_hide")]);
    if (st.adv && builderActive(st.builder)) c.push(["builder", DL.t("flt.chip_adv") + ": " + builderText(st.builder)]);
    return c;
  }

  function remove(st, key) {
    var q = st.q, b = blankQuick();
    if (key.indexOf("mode:") === 0) { var m = key.slice(5); q.modes = q.modes.filter(function (x) { return x !== m; }); return; }
    if (key === "time") { q.time = "all"; q.tFrom = q.tTo = ""; return; }
    if (key === "builder") { st.builder = blankBuilder(); return; }
    if (key === "hideSq") { q.hideSq = false; return; }
    if (key in b) q[key] = b[key];
  }

  // ---- saved filters (this browser only) -----------------------------------------------------------------------------

  function savedList() {
    var raw = null;
    try { raw = JSON.parse(DL.lsGet(SAVED_KEY) || "[]"); } catch (e) { raw = []; }
    if (!Array.isArray(raw)) return [];
    var out = [];
    raw.forEach(function (x) {
      var name = x && typeof x.name === "string" ? x.name.trim().slice(0, MAX_NAME) : "";
      if (!name) return;
      var f = normalize(x.filter);
      out.push({ name: name, filter: f });
    });
    return out;
  }

  function storeSaved(list) { DL.lsSet(SAVED_KEY, JSON.stringify(list)); }

  // save keeps st under name (the same name, in any case, is replaced); the oldest go beyond MAX_SAVED. It returns the
  // list, or null when the name is empty.
  function save(name, st) {
    name = String(name || "").trim().slice(0, MAX_NAME);
    if (!name) return null;
    var list = savedList().filter(function (x) { return x.name.toLowerCase() !== name.toLowerCase(); });
    list.push({ name: name, filter: normalize(clone(st)) });
    while (list.length > MAX_SAVED) list.shift();
    storeSaved(list);
    return list;
  }

  function drop(i) {
    var list = savedList();
    if (i >= 0 && i < list.length) list.splice(i, 1);
    storeSaved(list);
    return list;
  }

  // the filter in use survives a reload of the page
  function loadCurrent() {
    try { return normalize(JSON.parse(DL.lsGet(CURRENT_KEY) || "null")); } catch (e) { return blank(); }
  }
  function storeCurrent(st) { DL.lsSet(CURRENT_KEY, JSON.stringify(st)); }

  DL.filters = {
    FIELDS: FIELDS, OPS: OPS, NOVALUE: NOVALUE, fdef: fdef, typeOf: typeOf,
    blank: blank, blankQuick: blankQuick, blankBuilder: blankBuilder, blankGroup: blankGroup, blankCond: blankCond, normalize: normalize, clone: clone,
    condActive: condActive, builderActive: builderActive, tree: tree, timeWindow: timeWindow, query: query, evalNode: evalNode, matches: matches,
    fieldName: fieldName, opName: opName, valueName: valueName, builderText: builderText, chips: chips, remove: remove,
    savedList: savedList, save: save, drop: drop, loadCurrent: loadCurrent, storeCurrent: storeCurrent
  };
})(window);
