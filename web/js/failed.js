/* FD Datalink UI: the failed-frame captures and the quality of each channel (Statistics tab, live mode).
 *
 * GET /api/failed-iq (paged list), /api/failed-iq/file?path= (one capture), /api/failed-iq.zip (a selection),
 * DELETE /api/failed-iq ({"confirm": true}); GET /api/channels/{id}/quality for the last hour of each channel.
 * Downloads go through DL.api.blob so they carry the same credentials as every other call (a hosted page sends a
 * bearer token, which a plain link would not). */
(function (g) {
  "use strict";
  var DL = g.DL, $ = DL.$, esc = DL.esc;
  var pager = null, offset = 0, seq = 0;

  function live() { var s = DL.app.status(); return !!(s && s.live && !s.demo); }

  function size(b) {
    return b >= 1048576 ? DL.num((b / 1048576).toFixed(1)) + " MiB" : DL.num((b / 1024).toFixed(0)) + " KiB";
  }

  function query() { var m = $("failMode").value; return m ? "mode=" + encodeURIComponent(m) : ""; }

  // save hands a blob to the browser as a file.
  function save(blob, name) {
    var a = g.document.createElement("a"), url = g.URL.createObjectURL(blob);
    a.href = url;
    a.download = name;
    g.document.body.appendChild(a);
    a.click();
    a.remove();
    g.setTimeout(function () { g.URL.revokeObjectURL(url); }, 10000);
  }

  function rowHTML(f) {
    return "<tr><td>" + esc(new Date(f.time).toLocaleString(DL.i18n.lang())) + "</td><td>" + esc(String(f.mode).toUpperCase()) + "</td><td>" + esc(f.reason) +
      '</td><td class="mono">' + esc(f.channel) + '</td><td class="num">' + esc(size(f.bytes)) + '</td><td><button class="btn sm" type="button" data-file="' + esc(f.path) + '">' +
      esc(DL.t("fail.download")) + "</button></td></tr>";
  }

  function loadList() {
    var n = ++seq, q = "failed-iq?limit=" + pager.limit() + "&offset=" + offset + (query() ? "&" + query() : "");
    return DL.api.get(q).then(function (r) {
      if (n !== seq) return;
      var s = r.stats || {};
      $("failCard").hidden = false;
      $("failBody").innerHTML = r.items.map(rowHTML).join("") || '<tr><td colspan="6" class="muted">' + esc(DL.t(s.enabled ? "fail.none" : "fail.off")) + "</td></tr>";
      $("failStats").textContent = DL.t("fail.stats", { files: DL.count(s.files || 0), size: size(s.bytes || 0) }) +
        (s.disk_low ? " · " + DL.t("fail.disk_low") : "") + (s.dropped ? " · " + DL.t("fail.dropped", { n: DL.count(s.dropped) }) : "");
      pager.set(r.total, r.offset);
      $("failZip").disabled = $("failDelete").disabled = !r.total;
    }, function (e) {
      if (e && e.status === 404) $("failCard").hidden = true; // an instance that keeps no captures
    });
  }

  function loadQuality() {
    return DL.api.get("channels").then(function (r) {
      return Promise.all((r.items || []).map(function (c) {
        return DL.api.get("channels/" + encodeURIComponent(c.id) + "/quality").then(function (q) { return { c: c, q: q }; }, function () { return null; });
      }));
    }).then(function (rows) {
      var h = rows.filter(function (x) { return x && x.q.running; }).map(function (x) {
        var q = x.q, pct = (q.decoded + q.failed) ? DL.num((q.fail_ratio * 100).toFixed(1)) + " %" : "—";
        return "<tr><td>" + esc(x.c.label || x.c.id) + '</td><td class="num">' + DL.count(q.decoded) + '</td><td class="num">' + DL.count(q.failed) + '</td><td class="num">' +
          DL.count(q.corrected) + '</td><td class="num">' + esc(pct) + "</td></tr>";
      }).join("");
      $("qualBody").innerHTML = h || '<tr><td colspan="5" class="muted">' + esc(DL.t("msg.none")) + "</td></tr>";
    }, function () { /* the status poll shows the server is away */ });
  }

  function reload() {
    if (!live() || DL.app.tab() !== "stats") return;
    loadList();
    loadQuality();
  }

  g.document.addEventListener("DOMContentLoaded", function () {
    pager = DL.pager($("failPager"), { key: "failed", onChange: function (off) { offset = off; loadList(); } });
    $("failMode").addEventListener("change", function () { offset = 0; loadList(); });
    $("failBody").addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("[data-file]") : null;
      if (!b) return;
      var p = b.getAttribute("data-file");
      DL.api.blob("failed-iq/file?path=" + encodeURIComponent(p)).then(function (blob) { save(blob, p.split("/").pop()); },
        function () { DL.toast(DL.t("fail.err")); });
    });
    $("failZip").addEventListener("click", function () {
      DL.api.blob("failed-iq.zip" + (query() ? "?" + query() : "")).then(function (blob) { save(blob, "failed-iq.zip"); },
        function () { DL.toast(DL.t("fail.err")); });
    });
    $("failDelete").addEventListener("click", function () {
      if (!g.confirm(DL.t("fail.delete_confirm"))) return;
      DL.api.call("DELETE", "failed-iq", { confirm: true }).then(function () { offset = 0; DL.toast(DL.t("fail.deleted")); loadList(); },
        function () { DL.toast(DL.t("fail.err")); });
    });
  });
  DL.app.onStatus(function () { reload(); });
  DL.app.onTab(function (t) { if (t === "stats") reload(); });
})(window);
