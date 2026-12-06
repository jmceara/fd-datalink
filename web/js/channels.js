/* FD Datalink UI: the Channels tab around the plots: what each dongle is doing, the channel table and the eye diagram of
 * the advanced mode. The spectrum and the waterfall themselves are the plot kit's. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var $ = DL.$, esc = DL.esc;

  function ago(s) {
    if (s < 5) return DL.t("ch.now");
    return s < 90 ? DL.t("ch.ago_s", { n: s }) : DL.t("ch.ago_min", { n: Math.round(s / 60) });
  }

  function table(data) {
    $("chTbl").innerHTML = data.channels.map(function (c) {
      var q = c.quality;
      return '<tr><td class="num"><b>' + esc(DL.num(c.freq)) + '</b> <span class="muted small">' + esc(c.network) + '</span></td><td class="num">' + c.per_hour + "</td>" +
        '<td><div class="qbar"><i class="a" style="width:' + q[0] + '%"></i><i class="b" style="width:' + q[1] + '%"></i><i class="c" style="width:' + q[2] + '%"></i></div></td>' +
        "<td>" + DL.bars(c.level) + '</td><td class="small muted">' + esc(ago(c.last_s)) + "</td>" +
        '<td><label class="toggle"><input type="checkbox" checked aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label></td></tr>';
    }).join("");
  }

  function plan() {
    var icons = {
      shared: ['', '<path d="M5 12h14"/><path d="M12 5v14"/>'],
      div: [' style="color:#a78bfa"', '<circle cx="6" cy="12" r="3"/><circle cx="18" cy="12" r="3"/><path d="M9 12h6"/>'],
      other: [' style="color:var(--text3)"', '<rect x="5" y="2" width="14" height="20" rx="2"/><circle cx="12" cy="9" r="3"/>']
    };
    $("plan").innerHTML = Object.keys(icons).map(function (k) {
      return '<div class="item"><div class="ico"' + icons[k][0] + '><svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">' +
        icons[k][1] + "</svg></div><div><b>" + esc(DL.t("plan." + k)) + "</b><span>" + esc(DL.t("plan." + k + "_text")) + "</span></div></div>";
    }).join("");
  }

  // eye draws the example eye diagram: raised-cosine transitions between the two symbol values, with a little noise.
  function eye() {
    var c = $("eye");
    if (!c || !c.clientWidth) return;
    var ratio = g.devicePixelRatio || 1;
    c.width = c.clientWidth * ratio;
    c.height = c.clientHeight * ratio;
    var x = c.getContext("2d"), W = c.width, H = c.height, state = 7;
    function random() { state = (state * 48271) % 2147483647; return state / 2147483647; }
    x.fillStyle = "#070b16";
    x.fillRect(0, 0, W, H);
    x.strokeStyle = "rgba(58,209,197,.25)";
    for (var k = 0; k < 70; k++) {
      var a = random() < 0.5 ? 1 : -1, b = random() < 0.5 ? 1 : -1, n = (random() - 0.5) * 0.18;
      x.beginPath();
      for (var i = 0; i <= 60; i++) {
        var t = i / 60, v = ((a + b) / 2 + (a - b) / 2 * Math.cos(Math.PI * t)) * 0.8 + n * Math.sin(t * 9);
        if (i) x.lineTo(t * W, H / 2 - v * H * 0.38); else x.moveTo(0, H / 2 - v * H * 0.38);
      }
      x.stroke();
    }
    x.strokeStyle = "#2a3756";
    x.beginPath();
    x.moveTo(W / 2, 0);
    x.lineTo(W / 2, H);
    x.stroke();
  }

  // ---- live: the configured channels with what the decoder counted on each ---------------------------------------------

  var live = false, timer = 0, REFRESH_MS = 5000;

  function pct(n, total) { return total ? Math.round(100 * n / total) : 0; }

  // lvl draws the signal bars of a channel from its mean level in dB (about -30 weak to -5 strong).
  function lvl(c) { return c ? DL.bars(Math.max(1, Math.min(5, Math.round((c.level_db + 35) / 6)))) : "—"; }
  function lastSeen(c) { return c ? ago(Math.max(0, Math.round((Date.now() - new Date(c.last).getTime()) / 1000))) : "—"; }

  function tableLive(chans, stats, detail) {
    var by = {};
    (stats.channels || []).forEach(function (c) { by[c.id] = c; });
    var last = {};
    (detail.channels || []).forEach(function (c) { last[c.freq_mhz] = c; });
    $("chTbl").innerHTML = chans.map(function (c) {
      var s = by[c.id] || { blocks: 0, corrected: 0, crc_fail: 0 }, all = s.blocks + s.crc_fail;
      var fixed = pct(s.corrected, all), lost = pct(s.crc_fail, all), good = Math.max(0, 100 - fixed - lost);
      if (!all) { good = fixed = lost = 0; }
      return '<tr><td class="num"><b>' + esc(DL.num((c.freq_hz / 1e6).toFixed(3))) + '</b> <span class="muted small">' + esc(c.label || "") + "</span></td>" +
        '<td class="num">' + esc(DL.count(s.blocks)) + "</td>" +
        '<td><div class="qbar"><i class="a" style="width:' + good + '%"></i><i class="b" style="width:' + fixed + '%"></i><i class="c" style="width:' + lost + '%"></i></div></td>' +
        "<td>" + lvl(last[Math.round(c.freq_hz / 1e3) / 1e3]) + '</td><td class="small muted">' + esc(lastSeen(last[Math.round(c.freq_hz / 1e3) / 1e3])) + "</td>" +
        '<td><label class="toggle"><input type="checkbox" data-ch="' + esc(c.id) + '"' + (c.enabled ? " checked" : "") + ' aria-label="' + esc(DL.t("ch.enable")) + '"><span class="tr"></span></label>' +
        ' <button class="btn sm" type="button" data-del="' + esc(c.id) + '" aria-label="' + esc(DL.t("ch.remove")) + '">×</button></td></tr>';
    }).join("") || '<tr><td colspan="6" class="muted">' + esc(DL.t("ch.none")) + "</td></tr>";
  }

  function reload() {
    g.clearTimeout(timer);
    if (!live || DL.app.locked() || DL.app.tab() !== "channels") return;
    Promise.all([DL.api.get("config"), DL.api.get("stats"), DL.api.get("stats/detail")]).then(function (r) {
      var cfg = r[0];
      tableLive(cfg.channels || [], r[1], r[2]);
    }, function () { /* the status poll shows the server is away */ }).then(function () {
      if (live && DL.app.tab() === "channels") timer = g.setTimeout(reload, REFRESH_MS);
    });
  }

  function change(fn) {
    return g.AB.config.update(fn).then(function () { reload(); }, function (e) { DL.toast(e.code ? e.code : DL.t("err.save")); });
  }

  // addChannel adds an ACARS channel at the frequency (MHz as typed or Hz) and turns it on.
  function addChannel(mhz) {
    var hz = Math.round(+String(mhz).replace(",", ".") * 1e6);
    if (!(hz > 117e6 && hz < 137e6)) { DL.toast(DL.t("ch.bad_freq")); return Promise.resolve(); }
    return change(function (c) {
      var id = "ch-" + Math.round(hz / 1000);
      if ((c.channels || []).some(function (x) { return x.freq_hz === hz; })) return false;
      c.channels = (c.channels || []).concat([{ id: id, freq_hz: hz, enabled: true }]);
    });
  }

  function setupLive(s) {
    if (live || !s.live || s.demo) return;
    live = true;
    $("chRateTh").textContent = DL.t("ch.blocks");
    if (DL.app.tab() === "channels") reload();
  }

  d.addEventListener("DOMContentLoaded", function () {
    $("chTbl").addEventListener("change", function (e) {
      var id = e.target.getAttribute && e.target.getAttribute("data-ch");
      if (!id) return;
      var on = e.target.checked;
      change(function (c) { (c.channels || []).forEach(function (x) { if (x.id === id) x.enabled = on; }); });
    });
    $("chTbl").addEventListener("click", function (e) {
      var id = e.target.getAttribute && e.target.getAttribute("data-del");
      if (!id || !g.confirm(DL.t("ch.remove_ask"))) return;
      change(function (c) { c.channels = (c.channels || []).filter(function (x) { return x.id !== id; }); });
    });
    $("chAdd").addEventListener("click", function () {
      if (!live) return;
      var v = g.prompt(DL.t("ch.add_ask"), "131.550");
      if (v) addChannel(v);
    });
  });
  DL.app.onStatus(setupLive);
  DL.app.onTab(function (t) { if (live && t === "channels") reload(); else g.clearTimeout(timer); });
  DL.channels = { add: addChannel };

  DL.app.onData(function (data) {
    table(data);
    plan();
    g.setTimeout(eye, 0);
  });
  DL.app.onTab(function (t) { if (t === "channels") g.setTimeout(eye, 0); });
  d.addEventListener("DOMContentLoaded", function () { g.addEventListener("resize", eye); });
})(window);
