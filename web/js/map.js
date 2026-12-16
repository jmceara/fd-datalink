/* FD Datalink UI: the Map tab.
 *
 * With --demo it is a drawn stand-in with the demonstration positions. Otherwise it is a slippy map: the tiles come from
 * this server (GET /api/map/tiles/z/x/y, which fetches them from the source chosen in the settings; the page never contacts
 * a map provider), drawn as SVG images under the markers. When there are no tiles (the drawn background is chosen, or the
 * source did not answer) the dark background with its grid stays, so the page works offline. Positions are the latest of
 * each registration in GET /api/messages (the ones that carry a position), ground stations GET /api/stations, and the station comes
 * from /api/status.
 *
 * Aircraft are HTML markers over the SVG: the shared glyph (js/glyphs.js, the same drawings as the host application's map),
 * rotated by the track and scaled with the zoom, with the callsign pill under it and a ring in the colour of the position
 * source. The frosted card shows while the pointer is over an aircraft and stays pinned after a click (a touch screen has no
 * hover); a click on the same aircraft, or anywhere outside the card, closes it.
 *
 * Hosted, with the host's map and no tile address, the page asks the host for the whole view: the same-origin parent may
 * define fdHostBasemap(lat, lon, zoom, width, height), answering a promise of {url, attribution} (an image of that view
 * in Web Mercator, 256-pixel tiles) or of null when it has none. */
(function (g) {
  "use strict";
  var DL = g.DL;
  var esc = DL.esc;
  var W = 800, H = 460, TILE = 256, MINZ = 2, MAXZ = 13, REFRESH_MS = 30000, WINDOW_MS = 2 * 3600 * 1000;
  var DEMO_W = 800, DEMO_H = 460, DEMO_GLYPH = 30;
  var COLOURS = { acars: "#3ad1c5", adsc: "#a78bfa", atn: "#f2a65a" };
  var SOURCE = { acars: "map.l_acars", adsc: "map.l_adsc", atn: "map.l_atn" };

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

  // ---- the aircraft marker and its card ------------------------------------------------------------------------------

  // iconScale is the glyph size for a zoom level: 22 px at zoom 4 growing to 44 px at zoom 12, as on the host's map.
  function iconScale(z) {
    return Math.max(20, Math.min(44, Math.round(22 + (z - 4) * (22 / 8))));
  }

  // bearing is the initial course from a to b in degrees (0 = north), null when the two are the same place.
  function bearing(a, b) {
    if (!a || !b || (a.lat === b.lat && a.lon === b.lon)) return null;
    var r = Math.PI / 180, y = Math.sin((b.lon - a.lon) * r) * Math.cos(b.lat * r);
    var x = Math.cos(a.lat * r) * Math.sin(b.lat * r) - Math.sin(a.lat * r) * Math.cos(b.lat * r) * Math.cos((b.lon - a.lon) * r);
    return (Math.atan2(y, x) / r + 360) % 360;
  }

  // markerHTML is one aircraft: the glyph (rotated by the track), the callsign pill under it and the source ring.
  function markerHTML(a, x, y, s, on) {
    var kind = g.acGlyphKind({ icao: a.icao || "" }), rot = g.acGlyphRotates(kind) ? (a.track || 0) : 0;
    var label = String(a.flight || a.reg || "").trim(), fs = Math.max(9, Math.round(s * 0.42));
    return '<div class="ac-marker' + (on ? " sel" : "") + '" data-reg="' + esc(a.reg) + '" style="left:' + x.toFixed(1) + "px;top:" + y.toFixed(1) + "px;width:" + s + "px;height:" + s +
      "px;--ring:" + (COLOURS[a.source] || COLOURS.acars) + '"><span class="ac-ring"></span><span class="ac-glyph" style="width:' + s + "px;height:" + s + "px;transform:rotate(" + rot.toFixed(0) + 'deg)">' +
      g.acGlyphSVG(kind, s, null) + "</span>" + (label ? '<span class="ac-label" style="font-size:' + fs + "px;top:" + (s + 1) + 'px">' + esc(label) + "</span>" : "") + "</div>";
  }

  // popupHTML is the card: the lines of the host's aircraft card (name, altitude and speed, squawk and signal, country),
  // then what the datalink knows (registration and type, position source, last message, messages in the window).
  // posAge is " · N min": how old the position is, so an indication is never read as a live track.
  function posAge(a) {
    var t = Date.parse(a.time);
    return isNaN(t) ? "" : " · " + DL.count(Math.max(0, Math.round((Date.now() - t) / 60000))) + " " + esc(DL.t("map.p_min"));
  }

  function popupHTML(a, pinned) {
    var dash = "—", alt = a.alt != null ? DL.count(a.alt) + " ft" : dash, sig = a.level != null ? DL.num(a.level.toFixed(1)) + " dB" : dash;
    var h = (pinned ? '<span class="pin-tag">' + esc(DL.t("map.p_pinned")) + "</span>" : "") + "<b>" + esc(a.flight || a.reg) + "</b><br>" +
      esc(DL.t("map.p_alt")) + ": " + alt + " | " + esc(DL.t("map.p_gs")) + ": " + dash + "<br>" +
      esc(DL.t("map.p_squawk")) + ": " + dash + " | " + esc(DL.t("map.p_signal")) + ": " + sig;
    if (a.country && a.country.name) h += '<br><span class="flag">' + esc(a.country.iso || "") + "</span>" + esc(a.country.name);
    h += "<hr>" + esc([a.reg, a.type].filter(Boolean).join(" · ")) + "<br>" + esc(DL.t(SOURCE[a.source] || SOURCE.acars)) + posAge(a) +
      "<br>" + esc(DL.t("map.p_last")) + ": " + esc([a.label, a.clock].filter(Boolean).join(" · ")) +
      (a.mode ? " (" + esc(String(a.mode).toUpperCase()) + (a.freq ? " " + esc(DL.num(a.freq)) : "") + ")" : "") +
      "<br>" + esc(DL.t("map.p_msgs")) + ": " + DL.count(a.count || 1);
    if (a.text) h += '<div class="pop-txt mono">' + esc(String(a.text).replace(/\s+/g, " ").slice(0, 80)) + "</div>";
    return h;
  }

  function demoGlyph(x, y, rot) {
    var k = DEMO_GLYPH / 2;
    return '<g transform="translate(' + x + " " + y + ") rotate(" + rot + ") translate(" + -k + " " + -k + ')">' + g.acGlyphSVG("airliner", DEMO_GLYPH, null) + "</g>";
  }

  // ---- the drawn demonstration ---------------------------------------------------------------------------------------

  function text(x, y, fill, size, s, family) {
    return '<text x="' + x + '" y="' + y + '" fill="' + fill + '" font-size="' + size + '" font-family="' + (family || "monospace") + '">' + esc(s) + "</text>";
  }

  function background(w, h) {
    w = w || DEMO_W;
    h = h || DEMO_H;
    var out = ['<rect width="' + w + '" height="' + h + '" fill="#070b16"/>'], i;
    for (i = 0; i < w; i += 80) out.push('<line x1="' + i + '" y1="0" x2="' + i + '" y2="' + h + '" stroke="#111a2c"/>');
    for (i = 0; i < h; i += 80) out.push('<line x1="0" y1="' + i + '" x2="' + w + '" y2="' + i + '" stroke="#111a2c"/>');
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
      out.push('<circle cx="' + a.x + '" cy="' + a.y + '" r="' + (DEMO_GLYPH / 2 + 2) + '" fill="none" stroke="' + colours[a.source] + '" stroke-opacity=".7"/>' +
        demoGlyph(a.x, a.y, 40) + text(a.x + 18, a.y - 10, colours[a.source], 12, a.flight));
    });
    var svg = DL.$("mapSvg");
    svg.setAttribute("viewBox", "0 0 " + DEMO_W + " " + DEMO_H);
    svg.innerHTML = out.join("");
  }

  // ---- the live map --------------------------------------------------------------------------------------------------

  var live = false, view = { lat: 0, lon: 0, z: MINZ }, planes = [], ground = [], here = null, selected = "", tiles = {}, tileOrder = [];
  var pop = { reg: "", pinned: false };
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

  // measure follows the size of the map box: the map fills the width of the page and a height of its own.
  function measure() {
    var box = DL.$("mapSvg").parentNode, r = box && box.getBoundingClientRect ? box.getBoundingClientRect() : null;
    if (r && r.width > 0 && r.height > 0) { W = Math.round(r.width); H = Math.round(r.height); }
  }

  function draw() {
    if (!live) return;
    measure();
    var c = project(view.lat, view.lon, view.z), ox = c.x - W / 2, oy = c.y - H / 2, out = background(W, H);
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
    var svg = DL.$("mapSvg");
    svg.setAttribute("viewBox", "0 0 " + W + " " + H);
    svg.innerHTML = out.join("");
    var size = iconScale(view.z), marks = [], spot = null;
    planes.forEach(function (a) {
      var p = at(a);
      if (p.x < -60 || p.y < -60 || p.x > W + 60 || p.y > H + 60) return;
      marks.push(markerHTML(a, p.x, p.y, size, a.reg === selected || a.reg === pop.reg));
      if (a.reg === pop.reg) spot = { a: a, p: p };
    });
    DL.$("mapMarks").innerHTML = marks.join("");
    placeCard(spot, size);
  }

  // placeCard shows the card next to its aircraft, inside the map; it closes when the aircraft left the view or the list.
  function placeCard(spot, size) {
    var el = DL.$("acPop");
    if (!spot) { el.hidden = true; pop = { reg: "", pinned: false }; return; }
    el.innerHTML = popupHTML(spot.a, pop.pinned);
    el.classList.toggle("pinned", pop.pinned);
    el.hidden = false;
    var w = el.offsetWidth || 240, h = el.offsetHeight || 120, x = spot.p.x + size / 2 + 10, y = spot.p.y - 12;
    if (x + w > W - 6) x = spot.p.x - size / 2 - 10 - w;
    el.style.left = Math.max(6, x) + "px";
    el.style.top = Math.max(6, Math.min(H - h - 6, y)) + "px";
  }

  // card is the hover and click behaviour of the card, kept apart from the page so it can be tested without a browser:
  // hover shows it unless another aircraft's card is pinned, leaving hides an unpinned card, a click pins it and a second
  // click on the same aircraft (or a click outside) closes it.
  function card(state, ev, reg) {
    switch (ev) {
      case "enter": return state.pinned ? state : { reg: reg, pinned: false };
      case "leave": return state.pinned || state.reg !== reg ? state : { reg: "", pinned: false };
      case "click": return state.pinned && state.reg === reg ? { reg: "", pinned: false } : { reg: reg, pinned: true };
      case "outside": return { reg: "", pinned: false };
    }
    return state;
  }

  function cardEvent(ev, reg) {
    var next = card(pop, ev, reg);
    if (next.reg === pop.reg && next.pinned === pop.pinned) return;
    pop = next;
    if (live) draw();
  }

  function $on(id) { var el = DL.$(id); return !el || el.checked; }

  function fit() {
    measure();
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
      var seen = {}, count = {};
      planes = [];
      r[0].items.forEach(function (m) { // newest first: the first of each aircraft is its latest position
        // an ATN or XID message names the aircraft by its address, an ACARS one by its registration
        var reg = m.registration || m.icao;
        if (!reg) return;
        count[reg] = (count[reg] || 0) + 1;
        if (!m.position) return;
        var a = seen[reg];
        if (a) { // an older position gives the course flown since
          if (a.track == null) a.track = bearing(m.position, a);
          return;
        }
        var ac = m.aircraft || {};
        a = seen[reg] = { reg: reg, icao: m.icao || "", flight: m.flight, lat: m.position.lat, lon: m.position.lon, alt: m.position.alt_ft, label: m.label || m.app,
          text: m.text, time: m.time, clock: clock(m.time), level: m.level_db, mode: m.mode, freq: m.freq_mhz ? m.freq_mhz.toFixed(3) : "", country: m.country || null,
          type: ac.type_code || ac.type || "", source: m.app ? "atn" : m.arinc622 ? "adsc" : "acars", route: predicted(m), track: null };
        planes.push(a);
      });
      planes.forEach(function (a) {
        a.count = count[a.reg];
        if (a.track == null && a.route.length) a.track = bearing(a, a.route[0]);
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
    var svg = $("mapSvg"), box = svg.parentNode, marks = $("mapMarks"), drag = null, moved = false;
    $("mapIn").addEventListener("click", function () { zoom(1); });
    $("mapOut").addEventListener("click", function () { zoom(-1); });
    $("mapFit").addEventListener("click", function () { fit(); draw(); });
    ["m1", "m2"].forEach(function (id) { $(id).addEventListener("change", function () { if (live) draw(); }); });
    var legend = $("mapLegend");
    function legendOpen(on) {
      legend.classList.toggle("closed", !on);
      $("mapLegendBtn").textContent = DL.t(on ? "map.hide" : "map.legend");
      $("mapLegendBtn").setAttribute("aria-expanded", String(on));
    }
    legendOpen(DL.lsGet("dl-map-legend") !== "0");
    $("mapLegendBtn").addEventListener("click", function () {
      var on = legend.classList.contains("closed");
      DL.lsSet("dl-map-legend", on ? "1" : "0");
      legendOpen(on);
    });
    box.addEventListener("wheel", function (e) { if (!live || e.target.closest(".map-legend,.ac-pop")) return; e.preventDefault(); zoom(e.deltaY < 0 ? 1 : -1); }, { passive: false });
    // the card: hover over an aircraft, a click pins it, a click on the same aircraft or outside the card closes it
    function regOf(el) { var m = el && el.closest ? el.closest(".ac-marker") : null; return m ? m.getAttribute("data-reg") : ""; }
    marks.addEventListener("mouseover", function (e) { var r = regOf(e.target); if (r && r !== regOf(e.relatedTarget)) cardEvent("enter", r); });
    marks.addEventListener("mouseout", function (e) { var r = regOf(e.target); if (r && r !== regOf(e.relatedTarget)) cardEvent("leave", r); });
    marks.addEventListener("click", function (e) { var r = regOf(e.target); if (r) { selected = r; cardEvent("click", r); } });
    g.document.addEventListener("click", function (e) {
      if (!pop.pinned || moved || regOf(e.target) || (e.target.closest && e.target.closest("#acPop"))) return;
      cardEvent("outside", "");
    });
    svg.addEventListener("pointerdown", function (e) {
      if (!live) return;
      drag = { x: e.clientX, y: e.clientY, lat: view.lat, lon: view.lon };
      moved = false;
      svg.setPointerCapture(e.pointerId);
      svg.classList.add("drag");
    });
    svg.addEventListener("pointermove", function (e) {
      if (!drag) return;
      if (Math.abs(e.clientX - drag.x) + Math.abs(e.clientY - drag.y) > 4) moved = true;
      var k = W / svg.getBoundingClientRect().width, c = project(drag.lat, drag.lon, view.z);
      var n = unproject(c.x - (e.clientX - drag.x) * k, c.y - (e.clientY - drag.y) * k, view.z);
      view.lat = n.lat;
      view.lon = n.lon;
      queueDraw();
    });
    ["pointerup", "pointercancel"].forEach(function (ev) {
      svg.addEventListener(ev, function () { drag = null; svg.classList.remove("drag"); g.setTimeout(function () { moved = false; }, 0); });
    });
    g.addEventListener("resize", function () { if (live) queueDraw(); });
  });

  // the host paints its map in the colours of its theme: another theme asks for another image
  if (g.MutationObserver) new g.MutationObserver(function () { if (live) queueDraw(); }).observe(g.document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  DL.app.onData(renderDemo);
  DL.app.onStatus(setup);
  DL.app.onTab(function (t) { if (live && t === "map") reload(); else g.clearTimeout(timer); });

  DL.map = { focus: focus, project: project, unproject: unproject, tilesFor: tilesFor, fitZoom: fitZoom, iconScale: iconScale, bearing: bearing, card: card,
    popupHTML: popupHTML, markerHTML: markerHTML };
})(window);
