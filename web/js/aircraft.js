/* FD Datalink UI: the Aircraft tab (who was heard, and the conversation with the chosen one). */
(function (g) {
  "use strict";
  var DL = g.DL;
  var sel = "";
  var $ = DL.$, esc = DL.esc;

  function render() {
    if (!DL.app.data()) return;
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
    $("thread").innerHTML = thread.map(function (m) {
      return '<div class="bub ' + m.dir + '"><div class="m"><span class="lab ' + DL.messages.label(m.label) + '">' + esc(m.label) + "</span>" +
        esc(DL.t("lbl." + m.label)) + ' · <span class="mono">' + esc(m.time) + '</span></div><div class="x">' + esc(m.text || DL.t("msg.ack_only")) + "</div>" +
        (m.dir === "up" ? '<div class="ack">' + esc(DL.t("ac.acked")) + "</div>" : "") + "</div>";
    }).join("");
  }

  function pick(e) {
    var el = e.target.closest ? e.target.closest(".ac") : null;
    if (!el) return;
    sel = el.getAttribute("data-reg");
    render();
  }

  g.document.addEventListener("DOMContentLoaded", function () {
    $("acList").addEventListener("click", pick);
    $("acList").addEventListener("keydown", function (e) { if (e.key === "Enter") pick(e); });
  });
  DL.app.onData(function () { g.setTimeout(render, 0); });
  DL.app.onTab(function (t) { if (t === "aircraft") render(); });
})(window);
