// HFDL card of Settings: the ground station table in force (and its upload) and what the band planner learnt of
// each frequency by UTC hour. Read when Settings opens; nothing is polled.
(function (g) {
  "use strict";
  var d = g.document, DL = g.DL, esc = DL.esc;
  function $(id) { return d.getElementById(id); }

  function stations(t) {
    if (!t || !t.stations || !t.stations.length) return '<p class="muted">' + esc(DL.t("hf.no_table")) + "</p>";
    return '<p class="small">' + esc(DL.t("hf.table", { v: t.version, n: t.stations.length })) + '</p><div class="tbl-wrap"><table><thead><tr><th>' +
      esc(DL.t("hf.gs")) + "</th><th>" + esc(DL.t("hf.place")) + "</th><th>" + esc(DL.t("hf.freqs")) + "</th></tr></thead><tbody>" +
      t.stations.map(function (s) {
        return '<tr><td class="num">' + esc(String(s.id)) + "</td><td>" + esc(s.name || "GS " + s.id) + ' <span class="muted small num">' +
          esc(DL.num(s.lat.toFixed(1)) + ", " + DL.num(s.lon.toFixed(1))) + '</span></td><td class="num small">' +
          esc((s.freqs_khz || []).map(function (f) { return DL.num(f.toFixed(0)); }).join(" ")) + "</td></tr>";
      }).join("") + "</tbody></table></div>";
  }

  // bands is a frequency × UTC hour table of transmissions per minute; an empty cell is an hour never tried.
  function bands(list) {
    if (!list.length) return '<p class="muted">' + esc(DL.t("hf.no_bands")) + "</p>";
    var by = {}, top = 0;
    list.forEach(function (b) { (by[b.freq_hz] = by[b.freq_hz] || {})[b.hour] = b; top = Math.max(top, b.per_min); });
    var hours = [];
    for (var h = 0; h < 24; h++) hours.push(h);
    return '<div class="tbl-wrap"><table class="hf-bands"><thead><tr><th>kHz</th>' + hours.map(function (x) { return '<th class="num">' + x + "</th>"; }).join("") +
      "</tr></thead><tbody>" + Object.keys(by).sort(function (a, b) { return a - b; }).map(function (f) {
        return '<tr><td class="num">' + esc(DL.num((f / 1e3).toFixed(0))) + "</td>" + hours.map(function (x) {
          var b = by[f][x];
          if (!b) return "<td></td>";
          var a = top > 0 ? Math.min(1, b.per_min / top) : 0;
          return '<td class="num" style="background:color-mix(in srgb,var(--accent) ' + Math.round(a * 70) + '%,transparent)" title="' +
            esc(DL.t("hf.cell", { r: DL.num(b.per_min.toFixed(2)), n: b.dwells })) + '">' + esc(b.per_min >= 1 ? b.per_min.toFixed(0) : b.per_min > 0 ? "·" : "0") + "</td>";
        }).join("") + "</tr>";
      }).join("") + "</tbody></table></div>";
  }

  function load() {
    DL.api.get("hfdl").then(function (r) {
      $("hfTable").innerHTML = stations(r.table);
      $("hfBands").innerHTML = bands(r.bands || []);
      $("hfCache").textContent = DL.t("hf.cache", { n: DL.count(r.aircraft || 0) });
    }, function () { /* the status poll shows the server is away */ });
  }

  function upload() {
    var f = $("hfFile").files && $("hfFile").files[0];
    if (!f) return;
    var rd = new g.FileReader();
    rd.onload = function () {
      DL.api.put("hfdl/systable", { content: String(rd.result) }).then(function (r) {
        DL.toast(DL.t("hf.loaded", { v: r.version, n: r.stations }));
        $("hfFile").value = "";
        load();
      }, function (e) { DL.toast(DL.t(e && e.code === "bad_systable" ? "hf.bad_file" : "err.save")); });
    };
    rd.readAsText(f);
  }

  d.addEventListener("DOMContentLoaded", function () {
    $("hfFile").addEventListener("change", upload);
  });
  DL.app.onTab(function (t) {
    var s = DL.app.status();
    if (t === "settings" && s && s.live && !s.demo && !DL.app.locked()) load();
  });
  DL.hfdl = { load: load };
})(window);
