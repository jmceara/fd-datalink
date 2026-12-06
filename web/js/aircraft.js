/* FD Datalink UI: the Aircraft tab (who was heard, and the conversation with the chosen one).
 *
 * With --demo the list is built from the demonstration messages. Otherwise both lists are pages asked of the server:
 * GET /api/aircraft (one row per registration) and GET /api/messages?filter_registration= (the conversation, oldest
 * message of the page at the top); limit and offset go to the API and nothing is cut here. */
(function (g) {
  "use strict";
  var DL = g.DL;
  var sel = "";
  var $ = DL.$, esc = DL.esc;
  var SORTS = { recent: ["last", "desc"], count: ["messages", "desc"], reg: ["registration", "asc"] };
  var REFRESH_MS = 1000;
  var acPager = null, thPager = null, acOff = 0, thOff = 0, sortKey = "recent", seq = 0, timer = 0, dirty = false;

  function bubble(m) {
    return '<div class="bub ' + m.dir + '"><div class="m"><span class="lab ' + m.cls + '">' + esc(m.label) + "</span>" +
      esc(m.desc || DL.t("lbl." + m.label)) + ' · <span class="mono">' + esc(m.time) + '</span></div><div class="x">' + esc(m.text || DL.t("msg.ack_only")) + "</div>" +
      (m.dir === "up" ? '<div class="ack">' + esc(DL.t("ac.acked")) + "</div>" : "") + "</div>";
  }

  function demoRender() {
    var msgs = DL.messages.all(), seen = {}, order = [];
    msgs.forEach(function (m) {
      if (!m.reg) return;
      if (!seen[m.reg]) { seen[m.reg] = []; order.push(m.reg); }
      seen[m.reg].push(m);
    });
    if (!seen[sel]) sel = order[0] || "";
    $("acList").innerHTML = order.map(function (reg) {
      var a = seen[reg][0];
      return '<div class="ac' + (reg === sel ? " sel" : "") + '" data-reg="' + esc(reg) + '" tabindex="0"><span><b>' + esc(reg) + '</b> <span class="muted small">' +
        esc(a.flight) + " · " + esc(a.type) + " · " + esc(a.operator) + '</span></span><span class="small muted">' + esc(a.time.slice(0, 5)) + "</span>" +
        '<span class="small">' + esc(DL.t("ac.count", { n: seen[reg].length })) + "</span><span>" +
        (a.icao ? '<span class="chip adsb">ADS-B</span>' : '<span class="chip">' + esc(DL.t("ac.only")) + "</span>") + "</span></div>";
    }).join("");
    var thread = (seen[sel] || []).slice().reverse();
    $("thHead").textContent = sel ? sel + " · " + seen[sel][0].flight : "";
    $("thread").innerHTML = thread.map(bubble).join("");
    acPager.set(0, 0);
    thPager.set(0, 0);
  }

  function hhmm(iso) {
    var t = new Date(iso);
    return [t.getHours(), t.getMinutes()].map(function (x) { return (x < 10 ? "0" : "") + x; }).join(":");
  }

  function rowLive(a) {
    return '<div class="ac' + (a.registration === sel ? " sel" : "") + '" data-reg="' + esc(a.registration) + '" tabindex="0"><span><b>' + esc(a.registration) +
      '</b> <span class="muted small">' + esc(a.flight || "") + (a.country ? " · " + esc(a.country) : "") + '</span></span><span class="small muted">' + esc(hhmm(a.last)) + "</span>" +
      '<span class="small">' + esc(DL.t("ac.count", { n: DL.count(a.messages) })) + "</span><span>" +
      '<span class="chip">' + esc(DL.num(a.freq_mhz.toFixed(3))) + "</span></span></div>";
  }

  function loadThread(n) {
    if (!sel) { $("thread").innerHTML = ""; $("thHead").textContent = ""; thPager.set(0, 0); return Promise.resolve(); }
    var lim = thPager.limit();
    return DL.api.get("messages?filter_registration=" + encodeURIComponent(sel) + "&limit=" + lim + "&offset=" + thOff + "&lang=" + DL.i18n.lang()).then(function (r) {
      if (n !== seq) return;
      var items = r.items.map(DL.messages.fromAPI);
      $("thHead").textContent = sel + (items[0] && items[0].flight ? " · " + items[0].flight : "");
      $("thread").innerHTML = items.slice().reverse().map(bubble).join("");
      thPager.set(r.total, r.offset);
      var t = $("thread");
      t.scrollTop = t.scrollHeight;
    }, function () { /* the status poll shows the server is away */ });
  }

  function load() {
    var n = ++seq, s = SORTS[sortKey];
    dirty = false;
    return DL.api.get("aircraft?limit=" + acPager.limit() + "&offset=" + acOff + "&sort=" + s[0] + "&dir=" + s[1]).then(function (r) {
      if (n !== seq) return;
      acOff = r.offset;
      if (!sel && r.items.length) sel = r.items[0].registration;
      $("acList").innerHTML = r.items.map(rowLive).join("") || '<div class="msg-none muted">' + esc(DL.t("msg.none")) + "</div>";
      acPager.set(r.total, r.offset);
      return loadThread(n);
    }, function () { /* the status poll shows the server is away */ });
  }

  function render() {
    var st = DL.app.status();
    if (st && st.live && !st.demo) {
      $("acTitle").textContent = DL.t("ac.title_live");
      load();
    }
    else if (DL.app.data()) demoRender();
  }

  function pick(e) {
    var el = e.target.closest ? e.target.closest(".ac") : null;
    if (!el) return;
    sel = el.getAttribute("data-reg");
    thOff = 0;
    render();
  }

  // a pushed message refreshes the open tab, at most once a second
  function pushed() {
    if (DL.app.tab() !== "aircraft" || timer) return;
    dirty = true;
    timer = g.setTimeout(function () { timer = 0; if (dirty) render(); }, REFRESH_MS);
  }

  g.document.addEventListener("DOMContentLoaded", function () {
    acPager = DL.pager($("acPager"), { key: "aircraft", onChange: function (off) { acOff = off; render(); } });
    thPager = DL.pager($("thPager"), { key: "thread", onChange: function (off) { thOff = off; render(); } });
    $("acList").addEventListener("click", pick);
    $("acList").addEventListener("keydown", function (e) { if (e.key === "Enter") pick(e); });
    $("acOnMap").addEventListener("click", function () { if (DL.map && sel) DL.map.focus(sel); });
    $("acSort").addEventListener("change", function () { sortKey = $("acSort").value; acOff = 0; render(); });
  });
  DL.app.onData(function () { g.setTimeout(render, 0); });
  DL.app.onTab(function (t) { if (t === "aircraft") render(); });
  DL.messages.onPush(pushed);
})(window);
