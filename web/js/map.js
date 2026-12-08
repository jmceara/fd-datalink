/* FD Datalink UI: the Map tab.
 *
 * With --demo it is a drawn stand-in with the demonstration positions. Otherwise it is a slippy map: the tiles come from
 * this server (GET /api/map/tiles/z/x/y, which fetches them from the source chosen in the settings; the page never contacts
 * a map provider), drawn as SVG images under the markers. When there are no tiles (the drawn background is chosen, or the
 * source did not answer) the dark background with its grid stays, so the page works offline. Positions are the latest of
 * each registration in GET /api/messages (the ones that carry a position), ground stations GET /api/stations, and the station comes
 * from /api/status.
 *
 * Hosted, with the host's map and no tile address, the page asks the host for the whole view: the same-origin parent may
 * define fdHostBasemap(lat, lon, zoom, width, height), answering a promise of {url, attribution} (an image of that view
 * in Web Mercator, 256-pixel tiles) or of null when it has none. */
(function (g) {
  "use strict";
  var DL = g.DL;
  var esc = DL.esc;
  var W = 800, H = 460, TILE = 256, MINZ = 2, MAXZ = 13, REFRESH_MS = 30000, WINDOW_MS = 2 * 3600 * 1000;
  var GLYPH = 32; // marker size in view pixels
  var COLOURS = { acars: "#3ad1c5", adsc: "#a78bfa", atn: "#f2a65a" };

  // ---- Web Mercator (the slippy-map scheme): world pixels at zoom z, and the tiles a view needs ------------------------

  function project(lat, lon, z) {
    var s = TILE * Math.pow(2, z), la = Math.max(-85.0511, Math.min(85.0511, lat)) * Math.PI / 180;
    return { x: (lon + 180) / 360 * s, y: (1 - Math.log(Math.tan(la) + 1 / Math.cos(la)) / Math.PI) / 2 * s };
  }

  function unproject(x, y, z) {
    var s = TILE * Math.pow(2, z), n = Math.PI - 2 * Math.PI * y / s;
    return { lat: 180 / Math.PI * Math.atan(0.5 * (Math.exp(n) - Math.exp(-n))), lon: x / s * 360 - 180 };
  }

  // tilesFor lists the tiles that cover a w×h view whose top-left corner is the world pixel (ox, oy) at zoom z; x wraps
  // around the world and y is clipped to it.
  function tilesFor(ox, oy, w, h, z) {
    var n = Math.pow(2, z), out = [], x0 = Math.floor(ox / TILE), x1 = Math.floor((ox + w) / TILE), y0 = Math.max(0, Math.floor(oy / TILE)), y1 = Math.min(n - 1, Math.floor((oy + h) / TILE));
    for (var ty = y0; ty <= y1; ty++) {
      for (var tx = x0; tx <= x1; tx++) out.push({ z: z, x: ((tx % n) + n) % n, y: ty, px: tx * TILE - ox, py: ty * TILE - oy });
    }
    return out;
  }

  // fitZoom is the largest zoom at which every point fits in the view with a margin.
  function fitZoom(points) {
    for (var z = 8; z > MINZ; z--) { // a lone point is shown at a regional zoom, not street level
      var lo = { x: Infinity, y: Infinity }, hi = { x: -Infinity, y: -Infinity };
      points.forEach(function (p) {
        var q = project(p.lat, p.lon, z);
        lo.x = Math.min(lo.x, q.x); lo.y = Math.min(lo.y, q.y); hi.x = Math.max(hi.x, q.x); hi.y = Math.max(hi.y, q.y);
      });
      if (hi.x - lo.x < W - 120 && hi.y - lo.y < H - 120) return z;
    }
    return MINZ;
  }

  // ---- the aircraft glyph --------------------------------------------------------------------------------------------

  // glyph is a top-down airliner in a 48x48 box centred on (0, 0), nose north: a white top-lit body with engine pods and a
  // stripe in the colour of the data source. The messages carry no emitter category, so one type serves every aircraft.
  var glyphSeq = 0;
  function glyph(colour) {
    var id = "ac" + (++glyphSeq), edge = "#2a2f36";
    function grad(name, stops) {
      return '<linearGradient id="' + id + name + '" x1="0" y1="0" x2="1" y2="0">' + stops.map(function (s) {
        return '<stop offset="' + s[0] + '" stop-color="' + s[1] + '"' + (s[2] ? ' stop-opacity="' + s[2] + '"' : "") + "/>";
      }).join("") + "</linearGradient>";
    }
    function fill(name) { return 'fill="url(#' + id + name + ')"'; }
    return '<svg x="' + -GLYPH / 2 + '" y="' + -GLYPH / 2 + '" width="' + GLYPH + '" height="' + GLYPH + '" viewBox="0 0 48 48" style="filter:drop-shadow(0 1px 1.5px rgba(0,0,0,.4))"><defs>' +
      grad("body", [[0, "#c4ccd4"], [0.18, "#f4f7fa"], [0.5, "#ffffff"], [0.82, "#eef2f6"], [1, "#bcc4cd"]]) +
      grad("wing", [[0, "#b3bcc6"], [0.5, "#fbfdff"], [1, "#aab4be"]]) +
      grad("liv", [[0, colour, 0.75], [0.5, colour], [1, colour, 0.75]]) +
      grad("eng", [[0, "#6b7682"], [0.4, "#cfd6dd"], [1, "#5c6671"]]) +
      '<radialGradient id="' + id + 'spec" cx=".35" cy=".22" r=".7"><stop offset="0" stop-color="#ffffff" stop-opacity=".85"/><stop offset=".5" stop-color="#ffffff" stop-opacity=".15"/><stop offset="1" stop-color="#ffffff" stop-opacity="0"/></radialGradient></defs>' +
      '<g stroke="' + edge + '" stroke-width=".9" stroke-linejoin="round">' +
      '<path d="M24 19 L46 30 L46 33.5 L24 26.5 L2 33.5 L2 30 Z" ' + fill("wing") + "/>" +
      '<path d="M24 38 L33 43 L33 45 L24 43 L15 45 L15 43 Z" ' + fill("wing") + "/>" +
      '<path d="M24 3 C26 3 27.6 6 27.6 11 L27.6 40 C27.6 44 26 46.5 24 46.5 C22 46.5 20.4 44 20.4 40 L20.4 11 C20.4 6 22 3 24 3 Z" ' + fill("body") + "/></g>" +
      '<rect x="21.4" y="14" width="5.2" height="22" ' + fill("liv") + ' opacity=".9"/>' +
      '<rect x="13.4" y="26" width="3.9" height="6.6" rx="1.7" ' + fill("eng") + ' stroke="' + edge + '" stroke-width=".5"/>' +
      '<rect x="30.7" y="26" width="3.9" height="6.6" rx="1.7" ' + fill("eng") + ' stroke="' + edge + '" stroke-width=".5"/>' +
      '<ellipse cx="24" cy="8.2" rx="2.2" ry="3" fill="#22303c"/>' +
      '<ellipse cx="22.5" cy="16" rx="3.4" ry="12" ' + fill("spec") + "/></svg>";
  }

  // ---- the drawn demonstration ---------------------------------------------------------------------------------------

  function text(x, y, fill, size, s, family) {
    return '<text x="' + x + '" y="' + y + '" fill="' + fill + '" font-size="' + size + '" font-family="' + (family || "monospace") + '">' + esc(s) + "</text>";
  }

  function background() {
    var out = ['<rect width="800" height="460" fill="#070b16"/>'], i;
    for (i = 0; i < 800; i += 80) out.push('<line x1="' + i + '" y1="0" x2="' + i + '" y2="460" stroke="#111a2c"/>');
    for (i = 0; i < 460; i += 80) out.push('<line x1="0" y1="' + i + '" x2="800" y2="' + i + '" stroke="#111a2c"/>');
    return out;
  }

  function renderDemo(data) {
    var m = data.map, out = background();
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
    var colours = { acars: "#3ad1c5", adsc: "#a78bfa", atn: "#f2a65a", adsb: "#8ea0c4" };
    m.aircraft.forEach(function (a) {
      out.push('<g transform="translate(' + a.x + " " + a.y + ') rotate(40)">' + glyph(colours[a.source]) + "</g>" +
        text(a.x + 12, a.y - 8, colours[a.source], 12, a.flight));
    });
    DL.$("mapSvg").innerHTML = out.join("");
  }

  // ---- the live map --------------------------------------------------------------------------------------------------

  var live = false, view = { lat: 0, lon: 0, z: MINZ }, planes = [], ground = [], here = null, selected = "", tiles = {}, tileOrder = [];
  var mapInfo = { tiles: false }, fitted = false, timer = 0, drawQueued = false;

  // the source is part of the address, so the browser never shows a tile it kept from another one
  function tileUrl(t) { return "map/tiles/" + t.z + "/" + t.x + "/" + t.y + "?s=" + mapInfo.source; }

  // tile returns the object URL of a tile, asking the server the first time; undefined while it is on its way, null when
  // the source did not give one.
  function tile(t) {
    var k = t.z + "/" + t.x + "/" + t.y;
    if (k in tiles) return tiles[k];
    tiles[k] = undefined;
    tileOrder.push(k);
    if (tileOrder.length > 240) {
      var old = tileOrder.shift();
      if (tiles[old]) g.URL.revokeObjectURL(tiles[old]);
      delete tiles[old];
    }
    DL.api.blob(tileUrl(t)).then(function (b) { tiles[k] = g.URL.createObjectURL(b); }, function () { tiles[k] = null; }).then(queueDraw);
    return undefined;
  }

  function queueDraw() {
    if (drawQueued) return;
    drawQueued = true;
    g.requestAnimationFrame(function () { drawQueued = false; draw(); });
  }

  var hosted = { url: "", key: "", asked: "", busy: false };

  function hostDrawer() {
    try { return g.parent !== g && typeof g.parent.fdHostBasemap === "function" ? g.parent : null; } catch (e) { return null; }
  }

  // hostImage asks the host for the current view, one request at a time; the last image stays (moved and scaled) meanwhile.
  function hostImage() {
    var host = hostDrawer();
    if (!host || hosted.busy) return;
    var at = { lat: view.lat, lon: view.lon, z: view.z };
    var key = [at.lat, at.lon, at.z, g.document.documentElement.getAttribute("data-theme")].join(" ");
    if (key === hosted.asked) return;
    hosted.asked = key;
    hosted.busy = true;
    g.Promise.resolve(host.fdHostBasemap(at.lat, at.lon, at.z, W, H)).then(function (r) {
      if (!r || !r.url) return;
      hosted.url = r.url;
      hosted.at = at;
      var attr = DL.$("mapAttr");
      attr.hidden = !r.attribution;
      attr.textContent = r.attribution || "";
    }).catch(function () { /* the drawn background stays */ }).then(function () { hosted.busy = false; queueDraw(); });
  }

  function draw() {
    if (!live) return;
    var c = project(view.lat, view.lon, view.z), ox = c.x - W / 2, oy = c.y - H / 2, out = background();
    function at(p) { var q = project(p.lat, p.lon, view.z); return { x: q.x - ox, y: q.y - oy }; }
    if (mapInfo.source === "host" && !mapInfo.tiles) {
      hostImage();
      if (hosted.url) {
        var hk = Math.pow(2, view.z - hosted.at.z), hp = at(hosted.at);
        out.push('<image href="' + esc(hosted.url) + '" x="' + (hp.x - W * hk / 2) + '" y="' + (hp.y - H * hk / 2) + '" width="' + W * hk + '" height="' + H * hk + '"/>');
      }
    }
    if (mapInfo.tiles) {
      // beyond the deepest zoom of an archive its last tiles are enlarged
      var tz = mapInfo.max_zoom ? Math.min(view.z, mapInfo.max_zoom) : view.z, k = Math.pow(2, view.z - tz);
      tilesFor(ox / k, oy / k, W / k, H / k, tz).forEach(function (t) {
        var u = tile(t);
        if (u) out.push('<image href="' + u + '" x="' + t.px * k + '" y="' + t.py * k + '" width="' + TILE * k + '" height="' + TILE * k + '"/>');
      });
    }
    if ($on("m2")) {
      ground.forEach(function (s) {
        var p = at(s);
        out.push('<rect x="' + (p.x - 5) + '" y="' + (p.y - 5) + '" width="10" height="10" fill="#f59e0b" stroke="#000" stroke-opacity=".5"/>' +
          text(p.x + 9, p.y + 4, "#f5c26b", 12, s.icao || s.address));
      });
    }
    if (here) {
      var h = at(here);
      out.push('<circle cx="' + h.x + '" cy="' + h.y + '" r="6" fill="#fff" stroke="#555"/>' + text(h.x + 10, h.y + 4, "#c8d4ee", 11, DL.t("map.here"), "sans-serif"));
    }
    if ($on("m1")) {
      planes.forEach(function (a) {
        if (!a.route || !a.route.length) return;
        var pts = [at(a)].concat(a.route.map(at));
        out.push('<polyline points="' + pts.map(function (p) { return p.x + "," + p.y; }).join(" ") + '" fill="none" stroke="' + COLOURS.adsc + '" stroke-width="1.5" stroke-dasharray="5 4" opacity=".8"/>');
      });
    }
    planes.forEach(function (a) {
      var p = at(a), col = COLOURS[a.source];
      out.push('<g class="plane" data-reg="' + esc(a.reg) + '" transform="translate(' + p.x + " " + p.y + ')" style="cursor:pointer"><circle r="' + GLYPH / 2 + '" fill="transparent"' +
        (a.reg === selected ? ' stroke="#fff" stroke-width="1.5"' : "") + "/>" + glyph(col) + "</g>" + text(p.x + 18, p.y - 8, col, 12, a.flight || a.reg));
    });
    var b = $on("m4") ? balloon() : null;
    if (b) {
      var q = at(b), bx = Math.min(W - 212, Math.max(4, q.x + 14)), by = Math.min(H - 48, Math.max(4, q.y - 44));
      out.push('<g><rect x="' + bx + '" y="' + by + '" width="208" height="40" rx="6" fill="#0b1222" stroke="#3a4a70"/>' + text(bx + 8, by + 16, "#7fe3ee", 11, b.line1) +
        text(bx + 8, by + 31, "#c8d4ee", 11, b.line2) + "</g>");
    }
    DL.$("mapSvg").innerHTML = out.join("");
  }

  function $on(id) { var el = DL.$(id); return !el || el.checked; }

  function balloon() {
    var a = null;
    planes.forEach(function (p) { if (p.reg === selected || (!selected && (!a || p.time > a.time))) a = p; });
    if (!a) return null;
    return { lat: a.lat, lon: a.lon, line1: (a.flight || a.reg) + " · " + a.label + " · " + a.clock, line2: (a.text || "").replace(/\s+/g, " ").slice(0, 30) };
  }

  function fit() {
    var pts = planes.concat($on("m2") ? ground : []).concat(here ? [here] : []);
    if (!pts.length) { view = { lat: 0, lon: 0, z: MINZ }; return; }
    var la = 0, lo = 0;
    pts.forEach(function (p) { la += p.lat; lo += p.lon; });
    view = { lat: la / pts.length, lon: lo / pts.length, z: fitZoom(pts) };
    // centre on the middle of the box rather than the mean when the points are spread
    var mn = { lat: 90, lon: 180 }, mx = { lat: -90, lon: -180 };
    pts.forEach(function (p) { mn.lat = Math.min(mn.lat, p.lat); mn.lon = Math.min(mn.lon, p.lon); mx.lat = Math.max(mx.lat, p.lat); mx.lon = Math.max(mx.lon, p.lon); });
    view.lat = (mn.lat + mx.lat) / 2;
    view.lon = (mn.lon + mx.lon) / 2;
  }

  function clock(iso) {
    var t = new Date(iso);
    return [t.getHours(), t.getMinutes(), t.getSeconds()].map(function (x) { return (x < 10 ? "0" : "") + x; }).join(":");
  }

  // predicted reads the next two waypoints of an ADS-C predicted-route group, [] when the message has none.
  function predicted(m) {
    var tags = (m.arinc622 && m.arinc622.ADSC && m.arinc622.ADSC.Tags) || [], out = [];
    tags.forEach(function (t) {
      var x = t.Data;
      if (!x || x.LatNext == null) return;
      out = [{ lat: x.LatNext, lon: x.LonNext }];
      if (x.LatNextNext || x.LonNextNext) out.push({ lat: x.LatNextNext, lon: x.LonNextNext });
    });
    return out;
  }

  function reload() {
    g.clearTimeout(timer);
    if (!live || DL.app.locked()) return;
    var since = new Date(Date.now() - WINDOW_MS).toISOString();
    Promise.all([DL.api.get("messages?limit=500&since=" + encodeURIComponent(since) + "&lang=" + DL.i18n.lang()), DL.api.get("stations?limit=200")]).then(function (r) {
      var seen = {};
      planes = [];
      r[0].items.forEach(function (m) { // newest first: the first of each aircraft is its latest position
        // an ATN or XID message names the aircraft by its address, an ACARS one by its registration
        var reg = m.registration || m.icao;
        if (!m.position || !reg || seen[reg]) return;
        seen[reg] = true;
        planes.push({ reg: reg, flight: m.flight, lat: m.position.lat, lon: m.position.lon, label: m.label || m.app, text: m.text, time: m.time, clock: clock(m.time),
          source: m.app ? "atn" : m.arinc622 ? "adsc" : "acars", route: predicted(m) });
      });
      ground = r[1].items.filter(function (s) { return s.lat != null && s.lon != null; });
      if (!fitted) { fit(); fitted = true; }
      draw();
    }, function () { /* the status poll shows the server is away */ }).then(function () {
      if (live && DL.app.tab() === "map") timer = g.setTimeout(reload, REFRESH_MS);
    });
  }

  function zoom(d) {
    view.z = Math.max(MINZ, Math.min(MAXZ, view.z + d));
    draw();
  }

  function focus(reg) {
    selected = reg;
    var a = planes.filter(function (p) { return p.reg === reg; })[0];
    if (a) { view.lat = a.lat; view.lon = a.lon; view.z = Math.max(view.z, 5); }
    if (live) draw();
  }

  // source follows the choice of the settings: another source means other tiles.
  function source(info) {
    var was = JSON.stringify(mapInfo);
    if (JSON.stringify(info) === was) return false;
    if (info.source !== mapInfo.source) {
      tileOrder.forEach(function (k) { if (tiles[k]) g.URL.revokeObjectURL(tiles[k]); });
      tiles = {};
      tileOrder = [];
    }
    mapInfo = info;
    var attr = DL.$("mapAttr");
    attr.hidden = !(info.tiles && info.attribution);
    attr.textContent = info.attribution || "";
    return true;
  }

  function setup(status) {
    if (!status.live || status.demo) return;
    if (live) {
      if (source(status.map || { tiles: false })) draw();
      return;
    }
    live = true;
    source(status.map || { tiles: false });
    here = status.station || null;
    $("mapSvg").setAttribute("class", "live");
    DL.$("mapCtl").hidden = false;
    draw();
    if (DL.app.tab() === "map") reload();
  }
  function $(id) { return DL.$(id); }

  g.document.addEventListener("DOMContentLoaded", function () {
    var svg = $("mapSvg"), drag = null;
    $("mapIn").addEventListener("click", function () { zoom(1); });
    $("mapOut").addEventListener("click", function () { zoom(-1); });
    $("mapFit").addEventListener("click", function () { fit(); draw(); });
    ["m2", "m4"].forEach(function (id) { $(id).addEventListener("change", function () { if (live) draw(); }); });
    svg.addEventListener("wheel", function (e) { if (!live) return; e.preventDefault(); zoom(e.deltaY < 0 ? 1 : -1); }, { passive: false });
    svg.addEventListener("pointerdown", function (e) {
      if (!live) return;
      var plane = e.target.closest ? e.target.closest(".plane") : null;
      if (plane) { selected = plane.getAttribute("data-reg"); draw(); return; }
      drag = { x: e.clientX, y: e.clientY, lat: view.lat, lon: view.lon };
      svg.setPointerCapture(e.pointerId);
      svg.classList.add("drag");
    });
    svg.addEventListener("pointermove", function (e) {
      if (!drag) return;
      var k = W / svg.getBoundingClientRect().width, c = project(drag.lat, drag.lon, view.z);
      var n = unproject(c.x - (e.clientX - drag.x) * k, c.y - (e.clientY - drag.y) * k, view.z);
      view.lat = n.lat;
      view.lon = n.lon;
      queueDraw();
    });
    ["pointerup", "pointercancel"].forEach(function (ev) { svg.addEventListener(ev, function () { drag = null; svg.classList.remove("drag"); }); });
  });

  // the host paints its map in the colours of its theme: another theme asks for another image
  if (g.MutationObserver) new g.MutationObserver(function () { if (live) queueDraw(); }).observe(g.document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  DL.app.onData(renderDemo);
  DL.app.onStatus(setup);
  DL.app.onTab(function (t) { if (live && t === "map") reload(); else g.clearTimeout(timer); });

  DL.map = { focus: focus, project: project, unproject: unproject, tilesFor: tilesFor, fitZoom: fitZoom };
})(window);
