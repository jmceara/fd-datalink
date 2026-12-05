/* FD Datalink UI: the Statistics tab (messages per hour, labels, operators, weather taken from the messages). */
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

  function bars(id, items, name, colour) {
    var top = Math.max.apply(null, items.map(function (x) { return x.count; }));
    $(id).innerHTML = items.map(function (x) {
      return "<li><span>" + name(x) + '</span><span class="b" style="width:' + (x.count / top * 100) + "%" + colour + '"></span><span class="mono small">' + x.count + "</span></li>";
    }).join("");
  }

  DL.app.onData(function (data) {
    var s = data.stats;
    heat(s.heat);
    bars("topLabels", s.labels, function (x) { return '<span class="lab">' + esc(x.label) + "</span> " + esc(DL.t("lbl." + x.label)); }, "");
    bars("topOps", s.operators, function (x) { return esc(x.name); }, ";background:var(--accent2)");
    $("wxTbl").innerHTML = s.weather.map(function (w) {
      return '<tr><td class="mono">' + esc(w.aerodrome) + '</td><td class="mono">' + esc(w.report) + '</td><td class="num">' + esc(w.time) + '</td><td class="mono">' + esc(w.from) + "</td></tr>";
    }).join("");
  });
})(window);
