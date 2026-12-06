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
    var top = Math.max.apply(null, items.map(function (x) { return x.count; }).concat([1]));
    $(id).innerHTML = items.map(function (x) {
      return "<li><span>" + name(x) + '</span><span class="b" style="width:' + (x.count / top * 100) + "%" + colour + '"></span><span class="mono small">' + x.count + "</span></li>";
    }).join("");
  }

  // ---- live ----------------------------------------------------------------------------------------------------------

  var live = false, timer = 0, REFRESH_MS = 60000;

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
    if (!live || DL.app.locked() || DL.app.tab() !== "stats") return;
    Promise.all([DL.api.get("stats/detail?lang=" + DL.i18n.lang()), DL.api.get("stats")]).then(function (r) {
      var d = r[0];
      heatLive(d.heat, new Date());
      bars("topLabels", d.labels, function (x) { var n = DL.t("lbl." + x.name); return '<span class="lab">' + esc(x.name) + "</span> " + esc(n === "lbl." + x.name ? "" : n); }, "");
      bars("topOps", d.countries, function (x) { return esc(x.name); }, ";background:var(--accent2)");
      $("wxTbl").innerHTML = d.weather.map(function (w) {
        return '<tr><td class="mono">' + esc(w.aerodrome) + '</td><td class="mono">' + esc(w.raw) + '</td><td class="num">' + esc(new Date(w.time).toLocaleTimeString(DL.i18n.lang(), { hour: "2-digit", minute: "2-digit" })) +
          '</td><td class="mono">' + esc(w.from) + "</td>" + wxCells(w) + "</tr>";
      }).join("") || '<tr><td colspan="10" class="muted">' + esc(DL.t("msg.none")) + "</td></tr>";
      qualityLive(r[1], d);
    }, function () { /* the status poll shows the server is away */ }).then(function () {
      if (live && DL.app.tab() === "stats") timer = g.setTimeout(reload, REFRESH_MS);
    });
  }

  DL.app.onStatus(function (s) {
    if (live || !s.live || s.demo) return;
    live = true;
    $("heatTitle").textContent = DL.t("st.per_hour_live");
    if (DL.app.tab() === "stats") reload();
  });
  DL.app.onTab(function (t) { if (live && t === "stats") reload(); else g.clearTimeout(timer); });

  DL.app.onData(function (data) {
    var s = data.stats;
    heat(s.heat);
    bars("topLabels", s.labels, function (x) { return '<span class="lab">' + esc(x.label) + "</span> " + esc(DL.t("lbl." + x.label)); }, "");
    bars("topOps", s.operators, function (x) { return esc(x.name); }, ";background:var(--accent2)");
    $("wxTbl").innerHTML = s.weather.map(function (w) {
      return '<tr><td class="mono">' + esc(w.aerodrome) + '</td><td class="mono">' + esc(w.report) + '</td><td class="num">' + esc(w.time) + '</td><td class="mono">' + esc(w.from) + "</td>" + "<td>—</td><td>—</td><td>—</td><td>—</td><td>—</td><td>—</td></tr>";
    }).join("");
  });
})(window);
