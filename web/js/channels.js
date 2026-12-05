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

  DL.app.onData(function (data) {
    table(data);
    plan();
    g.setTimeout(eye, 0);
  });
  DL.app.onTab(function (t) { if (t === "channels") g.setTimeout(eye, 0); });
  d.addEventListener("DOMContentLoaded", function () { g.addEventListener("resize", eye); });
})(window);
