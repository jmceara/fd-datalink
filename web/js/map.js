/* FD Datalink UI: the Map tab. A drawn stand-in with the demonstration positions; the real background is a map the
 * operator chooses (no map provider is built in). */
(function (g) {
  "use strict";
  var DL = g.DL;
  var esc = DL.esc;
  var PLANE = "M0 -9 L3 2 L9 5 L9 7 L3 5 L2 10 L4 12 L-4 12 L-2 10 L-3 5 L-9 7 L-9 5 L-3 2 Z";

  function text(x, y, fill, size, s, family) {
    return '<text x="' + x + '" y="' + y + '" fill="' + fill + '" font-size="' + size + '" font-family="' + (family || "monospace") + '">' + esc(s) + "</text>";
  }

  function render(data) {
    var m = data.map, out = ['<rect width="800" height="460" fill="#070b16"/>'], x, y;
    for (x = 0; x < 800; x += 80) out.push('<line x1="' + x + '" y1="0" x2="' + x + '" y2="460" stroke="#111a2c"/>');
    for (y = 0; y < 460; y += 80) out.push('<line x1="0" y1="' + y + '" x2="800" y2="' + y + '" stroke="#111a2c"/>');
    out.push('<path d="M0 330 C 120 300, 220 350, 330 290 S 520 230, 600 250 S 740 200, 800 170" stroke="#2a3756" stroke-width="2.5" fill="none"/>');
    out.push(text(660, 420, "#3a4a70", 13, DL.t("map.ocean"), "sans-serif"));
    m.ground.forEach(function (s) {
      out.push('<circle cx="' + s.x + '" cy="' + s.y + '" r="120" fill="none" stroke="#f59e0b" stroke-opacity=".18" stroke-dasharray="3 5"/>' +
        '<rect x="' + (s.x - 5) + '" y="' + (s.y - 5) + '" width="10" height="10" fill="#f59e0b"/>' + text(s.x + 9, s.y + 4, "#f5c26b", 12, s.name));
    });
    out.push('<circle cx="410" cy="262" r="6" fill="#fff"/>' + text(330, 282, "#c8d4ee", 11, DL.t("map.here"), "sans-serif"));
    out.push('<path d="M690 330 L 745 290 L 790 270" stroke="#a78bfa" stroke-dasharray="5 5" fill="none"/>');
    out.push('<g><rect x="478" y="178" width="200" height="38" rx="6" fill="#0b1222" stroke="#3a4a70"/>' + text(486, 194, "#7fe3ee", 11, m.balloon[0]) +
      text(486, 209, "#c8d4ee", 11, m.balloon[1]) + "</g>");
    var colours = { acars: "#3ad1c5", adsc: "#a78bfa", adsb: "#8ea0c4" };
    m.aircraft.forEach(function (a) {
      out.push('<g transform="translate(' + a.x + " " + a.y + ') rotate(40)"><path d="' + PLANE + '" fill="' + colours[a.source] + '"/></g>' +
        text(a.x + 12, a.y - 8, colours[a.source], 12, a.flight));
    });
    DL.$("mapSvg").innerHTML = out.join("");
  }

  DL.app.onData(render);
})(window);
