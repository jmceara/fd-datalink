/* FD Datalink UI: the page shell. Tabs (from the address: #msgs, #channels, ...; "-adv" also turns the advanced mode on),
 * theme, language, advanced mode, the status poll, the demonstration banner and the empty state.
 *
 *   DL.app.onTab(fn)      fn(tab) after a tab change
 *   DL.app.onStatus(fn)   fn(status) on every poll
 *   DL.app.onData(fn)     fn(data) once, when the demonstration data arrives
 *   DL.app.locked()       true while the login screen is up
 *   DL.app.lock()         nobody is signed in: hide the page and stop asking; DL.app.unlock() goes on
 *   DL.toast(text)        a short note at the bottom of the screen
 */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var AB = (g.AB = g.AB || {});
  var d = g.document;
  var TABS = ["msgs", "aircraft", "map", "channels", "stats", "devices", "outputs", "settings", "wizard"];
  var POLL_MS = 2000;
  var tab = "msgs", status = null, data = null, dataAsked = false, toastTimer = 0;
  var locked = true, started = false, pollTimer = 0, polling = false;
  var tabHooks = [], statusHooks = [], dataHooks = [];

  function $(id) { return d.getElementById(id); }
  function all(sel) { return Array.prototype.slice.call(d.querySelectorAll(sel)); }
  DL.$ = $;
  DL.all = all;
  DL.esc = function (s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) { return "&#" + c.charCodeAt(0) + ";"; });
  };
  // num writes a decimal number the way the language of the page does.
  DL.num = function (s) { return DL.i18n.lang() === "en" ? String(s) : String(s).replace(".", ","); };
  DL.bars = function (n) {
    var out = "";
    for (var i = 1; i <= 5; i++) out += '<i class="' + (i <= n ? "on" : "") + '" style="height:' + (3 + i * 2) + 'px"></i>';
    return '<span class="sig">' + out + "</span>";
  };

  DL.toast = function (text) {
    var el = $("toast");
    el.textContent = text;
    el.hidden = false;
    g.clearTimeout(toastTimer);
    toastTimer = g.setTimeout(function () { el.hidden = true; }, 3000);
  };

  // layout shows the section of the current tab; the tabs that need messages show the empty state while there are none.
  function layout() {
    var demo = !!(status && status.demo), empty = false;
    all("section[data-panel]").forEach(function (s) {
      var here = s.getAttribute("data-panel") === tab;
      var wired = !!(status && status.live) && s.hasAttribute("data-live"); // a tab already reading the real API
      var blocked = s.hasAttribute("data-needs-data") && !demo && !wired;
      s.hidden = !here || blocked;
      if (here && blocked) empty = true;
    });
    $("emptyState").hidden = !empty || !status;
    d.body.classList.toggle("locked", started && locked);
    all('.tabs [role="tab"]').forEach(function (b) { b.setAttribute("aria-selected", String(b.getAttribute("data-tab") === tab)); });
  }

  function show(t) {
    if (TABS.indexOf(t) < 0) t = "msgs";
    tab = t;
    if (g.location.hash !== "#" + t) g.history.replaceState(null, "", "#" + t);
    layout();
    tabHooks.forEach(function (fn) { fn(tab); });
  }

  function setAdvanced(on) {
    d.body.classList.toggle("advanced", on);
    $("advToggle").checked = on;
    DL.lsSet("dl-adv", on ? "1" : "0");
    tabHooks.forEach(function (fn) { fn(tab); });
  }

  function route() {
    var h = g.location.hash.slice(1);
    if (/-adv$/.test(h)) {
      h = h.replace(/-adv$/, "");
      setAdvanced(true);
    }
    show(h || tab);
  }

  function header() {
    var up = !!status || locked; // the login screen is itself an answer of the server
    $("linkPill").className = "pill hide-sm " + (up ? "ok" : "bad");
    $("linkText").textContent = DL.t(up ? "link.ok" : "link.down");
    if (!status) return;
    var chans = (status.engine && status.engine.channels) || [];
    // the sources already implemented are lit while a channel of theirs is being received
    [["srcAcars", "acars"], ["srcVdl2", "vdl2"], ["srcHfdl", "hfdl"]].forEach(function (s) {
      var n = chans.filter(function (c) { return c.mode === s[1]; }).length;
      $(s[0]).className = "chip" + (n ? " live" : "");
      $(s[0]).title = n ? DL.t("src.on", { n: n }) : DL.t("src.idle");
    });
    $("rxPill").className = "pill" + (chans.length ? " ok" : "");
    $("rxText").textContent = chans.length ? DL.t("rx.on", { n: chans.length }) : DL.t("rx.off");
    $("cpuPill").hidden = status.cpu_percent == null;
    $("cpuPill").textContent = "CPU " + status.cpu_percent + " %";
    $("demoBanner").hidden = !status.demo;
    var devs = (status.engine && status.engine.devices) || [];
    $("sharedBanner").hidden = !devs.some(function (x) { return x.shared; }); // a dongle shared with the host's voice receiver
    var ts = devs.filter(function (x) { return x.shared === "time-shared"; });
    var tb = $("timeShareBanner"), notes = [];
    if (ts.length) {
      var pct = Math.round(100 * Math.min.apply(null, ts.map(function (x) { return x.shared_fraction || 0; })));
      notes.push(DL.t("share.timeshare", { pct: pct, reason: ts[0].shared_reason || "" }));
      if (ts[0].turns > 1) notes.push(DL.t("share.bands", { n: ts[0].turns, each: Math.round(pct / ts[0].turns) }));
    }
    devs.forEach(function (x) { // a dongle of its own that takes turns between frequency bands
      if (!x.shared && x.turns > 1) notes.push(DL.t("share.own", { id: x.id, n: x.turns, each: Math.round(100 / x.turns) }));
    });
    tb.hidden = !notes.length; // red and permanent while turns are taken: the messages are heard only part of the time
    tb.textContent = notes.join(" ");
    var per = [];
    devs.forEach(function (x) { (x.shared_periods || []).forEach(function (p) { per.push(new Date(p.start).toLocaleString() + " → " + (p.end && p.end.indexOf("0001") !== 0 ? new Date(p.end).toLocaleString() : DL.t("share.now"))); }); });
    $("timeSharePeriods").hidden = !per.length;
    $("timeSharePeriods").textContent = per.length ? DL.t("share.periods", { list: per.join("; ") }) : "";
    $("dvTimeShareField").hidden = $("dvDriver").value !== "shared";
    $("dvShared").disabled = $("dvShared").hidden = !status.shared_available; // only a host that can share offers it
    all("[data-demo-only]").forEach(function (el) { el.hidden = !status.demo; }); // what has no live source
    all("[data-live-only]").forEach(function (el) { el.hidden = !!status.demo || !status.live; }); // what the demonstration has no use for
    var managed = status.managed || [];
    all("[data-standalone-only]").forEach(function (el) { el.hidden = managed.indexOf("storage") >= 0; }); // the host keeps the storage
    all("[data-hosted-note]").forEach(function (el) { el.hidden = managed.indexOf("storage") < 0; });
  }

  function loadData() {
    if (dataAsked || !status || !status.demo) return;
    dataAsked = true;
    DL.api.get("demo").then(function (x) {
      data = x;
      dataHooks.forEach(function (fn) { fn(data); });
    }, function () { dataAsked = false; });
  }

  function poll() {
    g.clearTimeout(pollTimer);
    if (locked || polling) return;
    polling = true;
    DL.api.get("status").then(function (s) {
      if (locked) return;
      status = s;
      header();
      layout();
      loadData();
      statusHooks.forEach(function (fn) { fn(s); });
    }, function () {
      status = null;
      header();
    }).then(function () {
      polling = false;
      if (!locked) pollTimer = g.setTimeout(poll, POLL_MS);
    });
  }

  function lock() {
    started = true;
    locked = true;
    g.clearTimeout(pollTimer);
    status = null;
    header();
    layout();
    tabHooks.forEach(function (fn) { fn(tab); }); // the plots close their sockets
  }

  function unlock() {
    var was = locked;
    started = true;
    locked = false;
    layout();
    if (was) poll();
  }

  // followHost: inside a host application (same origin) the page wears the host's theme, now and whenever the user
  // switches it. A host may have more themes than light and dark: the one in use is classified by the luminance of
  // its page background. Nothing is remembered here.
  function followHost() {
    var p;
    try { p = g.parent; if (!p || p === g) return; void p.document.body; } catch (e) { return; }
    // lum: relative luminance (0..1) of a colour written as #rgb, #rrggbb or rgb()/rgba(); null for anything else
    function lum(css) {
      css = String(css || "").trim();
      var r, gr, b, m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(css);
      if (m) {
        var h = m[1].length === 3 ? m[1].replace(/./g, "$&$&") : m[1];
        r = parseInt(h.slice(0, 2), 16); gr = parseInt(h.slice(2, 4), 16); b = parseInt(h.slice(4, 6), 16);
      } else {
        m = /^rgba?\(\s*(\d+)[ ,]+(\d+)[ ,]+(\d+)(?:[ ,/]+([\d.]+))?/.exec(css);
        if (!m || (m[4] !== undefined && +m[4] === 0)) return null;
        r = +m[1]; gr = +m[2]; b = +m[3];
      }
      return (0.2126 * r + 0.7152 * gr + 0.0722 * b) / 255;
    }
    function sync() {
      try {
        var cs = p.getComputedStyle(p.document.body), l = lum(cs.getPropertyValue("--bg"));
        if (l === null) l = lum(cs.backgroundColor);
        if (l !== null) d.documentElement.setAttribute("data-theme", l < 0.5 ? "dark" : "light");
      } catch (e) { /* the parent went away */ }
    }
    sync();
    try {
      var mo = new g.MutationObserver(sync), o = { attributes: true, attributeFilter: ["data-theme", "class", "style"] };
      mo.observe(p.document.documentElement, o);
      mo.observe(p.document.body, o);
    } catch (e) { /* no observer: the theme is read once */ }
  }

  function theme() {
    // inside a host application (?embed=1&theme=dark) the header is the host's and its theme wins
    var q = g.location.search;
    if (/(^|[?&])embed=1(&|$)/.test(q)) d.body.classList.add("embed");
    var saved = (/[?&]theme=(light|dark)(&|$)/.exec(q) || [])[1] || DL.lsGet("dl-theme");
    if (saved === "light" || saved === "dark") d.documentElement.setAttribute("data-theme", saved);
    if (d.body.classList.contains("embed")) followHost();
    $("themeBtn").addEventListener("click", function () {
      var now = d.documentElement.getAttribute("data-theme");
      var dark = now ? now === "dark" : g.matchMedia("(prefers-color-scheme:dark)").matches;
      var next = dark ? "light" : "dark";
      d.documentElement.setAttribute("data-theme", next);
      DL.lsSet("dl-theme", next);
    });
  }

  function start() {
    theme();
    $("langSel").value = DL.i18n.lang();
    $("langSel").addEventListener("change", function () {
      DL.lsSet("dl-lang", $("langSel").value);
      g.location.assign(g.location.pathname + g.location.hash); // without ?lang=, so the choice holds
    });
    $("advToggle").addEventListener("change", function () { setAdvanced($("advToggle").checked); });
    all('.tabs [role="tab"]').forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });
    d.addEventListener("click", function (e) {
      var go = e.target.closest ? e.target.closest("[data-goto]") : null;
      if (go) show(go.getAttribute("data-goto"));
      if (status && status.demo && e.target.closest && e.target.closest("[data-demo-action]")) DL.toast(DL.t("demo.action"));
    });
    g.addEventListener("hashchange", route);
    setAdvanced(DL.lsGet("dl-adv") === "1");
    route();
    DL.auth.start();
    // without an answer about the login the page goes on and the status poll reports the server
    DL.auth.refresh().then(function () { if (!started) unlock(); });
  }

  DL.app = {
    show: show,
    lock: lock,
    unlock: unlock,
    tab: function () { return tab; },
    locked: function () { return locked; },
    advanced: function () { return d.body.classList.contains("advanced"); },
    status: function () { return status; },
    data: function () { return data; },
    onTab: function (fn) { tabHooks.push(fn); },
    onStatus: function (fn) { statusHooks.push(fn); },
    onData: function (fn) { dataHooks.push(fn); if (data) fn(data); }
  };
  AB.app = DL.app; // the plot kit reads onTab, onStatus and advanced

  // the scripts that follow register their hooks first
  d.addEventListener("DOMContentLoaded", function () { DL.i18n.init().then(start); });
})(window);
