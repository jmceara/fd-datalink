/* FD Datalink UI: translations (en, pt, es) and per-browser choices.
 *
 * Static text is bound with data-i18n="key" (textContent), data-i18n-aria="key" (aria-label), data-i18n-title="key" and
 * data-i18n-placeholder="key". Text built by script calls DL.t('key', {n: 3}). Placeholders are written {name}. English is
 * the authority and the fallback; the three locale files have identical keys (web_test.go).
 */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var SUPPORTED = ["en", "pt", "es"];
  var LS_LANG = "dl-lang";
  var dict = {}, fallback = {}, current = "en";

  // dir is the directory of the page (always ends with "/"): files and API routes are resolved against it, so the same
  // page works at "/" and under a sub-path.
  DL.dir = (function () {
    var p = g.location.pathname;
    if (p.charAt(p.length - 1) !== "/") p = p.replace(/[^/]*$/, "");
    return g.location.origin + p;
  })();

  DL.lsGet = function (k) {
    try { return g.localStorage.getItem(k); } catch (e) { return null; }
  };
  DL.lsSet = function (k, v) {
    try { g.localStorage.setItem(k, v); } catch (e) { /* storage may be blocked */ }
  };

  function norm(code) {
    var c = String(code || "").toLowerCase().slice(0, 2);
    return SUPPORTED.indexOf(c) >= 0 ? c : "";
  }

  // pickLang: ?lang=, then the remembered choice, then the browser languages, then English.
  function pickLang() {
    var q = "";
    try { q = new URLSearchParams(g.location.search).get("lang") || ""; } catch (e) { /* old browser */ }
    var l = norm(q);
    if (l) { DL.lsSet(LS_LANG, l); return l; }
    l = norm(DL.lsGet(LS_LANG));
    if (l) return l;
    var nav = g.navigator.languages && g.navigator.languages.length ? g.navigator.languages : [g.navigator.language];
    for (var i = 0; i < nav.length; i++) {
      l = norm(nav[i]);
      if (l) return l;
    }
    return "en";
  }

  function load(lang) {
    return g.fetch(DL.dir + "locales/" + lang + ".json", { credentials: "same-origin" }).then(function (r) {
      if (!r.ok) throw new Error("locale " + lang + ": HTTP " + r.status);
      return r.json();
    });
  }

  DL.t = function (key, params) {
    var s = dict[key];
    if (s == null) s = fallback[key];
    if (s == null) return key;
    if (!params) return s;
    return s.replace(/\{(\w+)\}/g, function (m, k) { return params[k] != null ? String(params[k]) : m; });
  };

  var BINDINGS = [
    ["data-i18n", function (el, s) { el.textContent = s; }],
    ["data-i18n-aria", function (el, s) { el.setAttribute("aria-label", s); }],
    ["data-i18n-title", function (el, s) { el.setAttribute("title", s); }],
    ["data-i18n-placeholder", function (el, s) { el.setAttribute("placeholder", s); }]
  ];

  function apply(root) {
    root = root || g.document;
    BINDINGS.forEach(function (b) {
      var nodes = root.querySelectorAll("[" + b[0] + "]");
      for (var i = 0; i < nodes.length; i++) b[1](nodes[i], DL.t(nodes[i].getAttribute(b[0])));
    });
  }

  function init() {
    current = pickLang();
    var en = load("en");
    var cur = current === "en" ? en : load(current);
    return Promise.all([en, cur]).then(function (r) {
      fallback = r[0];
      dict = r[1];
      g.document.documentElement.setAttribute("lang", current);
      g.document.title = DL.t("app.title");
      apply();
    });
  }

  DL.i18n = { init: init, apply: apply, lang: function () { return current; }, supported: SUPPORTED };

  // the same three things, under the names the plot kit reads (its host contract)
  var AB = (g.AB = g.AB || {});
  AB.t = DL.t;
  AB.i18n = DL.i18n;
  AB.lsGet = DL.lsGet;
  AB.lsSet = DL.lsSet;
})(window);
