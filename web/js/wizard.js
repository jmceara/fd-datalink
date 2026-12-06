/* FD Datalink UI: the first-use guide and the "Suggest by region" button. Both take the channels the server suggests for
 * the region (GET /api/frequencies) and add the chosen ones to the configuration. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var $ = DL.$, esc = DL.esc;
  var live = false, region = "", list = [], chosen = {};

  function mhz(hz) { return DL.num((hz / 1e6).toFixed(3)); }

  function chips() {
    $("wzChips").innerHTML = list.map(function (f) {
      return '<button type="button" class="chip' + (chosen[f.freq_hz] ? " live" : "") + '" data-hz="' + f.freq_hz + '" aria-pressed="' + !!chosen[f.freq_hz] + '" title="' + esc((f.network || "") + " " + f.note) + '">' + esc(mhz(f.freq_hz)) + "</button>";
    }).join("");
  }

  function devices(c) {
    var sel = $("wzDev"), keep = sel.value;
    sel.innerHTML = (c.devices || []).filter(function (x) { return x.enabled; }).map(function (x) { return '<option value="' + esc(x.id) + '">' + esc(x.id + " · " + x.driver) + "</option>"; }).join("");
    if (keep) sel.value = keep;
  }

  function load() {
    return Promise.all([DL.api.get("frequencies"), DL.api.get("config")]).then(function (r) {
      region = r[0].region;
      list = r[0].items || [];
      chosen = {};
      list.forEach(function (f) { if (f.selected) chosen[f.freq_hz] = true; });
      $("wzS1Text").textContent = DL.t("wz.s1_live");
      $("wzS2Text").textContent = DL.t("wz.s2_live", { region: DL.t("region." + region) });
      chips();
      devices(r[1]);
    }, function () { /* the status poll shows it */ });
  }

  // add puts the channels on the device (the first one when none is named) unless a channel already listens there.
  function add(freqs, device) {
    var added = 0;
    return g.AB.config.update(function (c) {
      var dev = device || (c.devices && c.devices[0] && c.devices[0].id) || "";
      if (!dev) throw Object.assign(new Error("no device"), { code: "no_device" });
      c.channels = c.channels || [];
      freqs.forEach(function (hz) {
        if (c.channels.some(function (x) { return x.freq_hz === hz; })) return;
        c.channels.push({ id: "ch-" + Math.round(hz / 1000), freq_hz: hz, enabled: true, device: dev });
        added++;
      });
      if (!added) return false;
    }).then(function () { return added; });
  }

  function fail(e) {
    DL.toast(e.code === "no_device" ? DL.t("wz.need_device") : e.fields ? Object.keys(e.fields).map(function (k) { return e.fields[k]; })[0] : DL.t("err.save"));
  }

  function suggest() {
    if (!live) return;
    DL.api.get("frequencies").then(function (r) {
      var hz = (r.items || []).filter(function (f) { return f.selected; }).map(function (f) { return f.freq_hz; });
      return add(hz, "");
    }).then(function (n) { DL.toast(n ? DL.t("wz.done_n", { n: n }) : DL.t("wz.nothing")); }, fail);
  }

  function start() {
    if (!live) return;
    var hz = list.filter(function (f) { return chosen[f.freq_hz]; }).map(function (f) { return f.freq_hz; });
    add(hz, $("wzDev").value).then(function (n) {
      if (!$("w1").checked) return n;
      return g.AB.config.update(function (c) {
        if (!c.station || !c.station.id) throw Object.assign(new Error("no id"), { code: "no_id" });
        c.outputs = c.outputs || [];
        if (c.outputs.some(function (o) { return o.type === "airframes"; })) return false;
        c.outputs.push({ id: "airframes", type: "airframes", enabled: true, address: "feed.airframes.io:5550" });
      }).then(function () { return n; });
    }).then(function (n) { DL.toast(n ? DL.t("wz.done_n", { n: n }) : DL.t("wz.nothing")); }, function (e) {
      if (e.code === "no_id") DL.toast(DL.t("wz.need_id")); else fail(e);
    });
  }

  // ---- Channels page: the region's channels, each a switch ---------------------------------------------------------------

  var rlist = [], rcfg = null;

  function regionDraw() {
    var have = {};
    (rcfg.channels || []).forEach(function (c) { have[c.freq_hz] = c; });
    $("chRegionChips").innerHTML = rlist.map(function (f) {
      var on = !!have[f.freq_hz];
      return '<button type="button" class="chip' + (on ? " live" : "") + '" data-rhz="' + f.freq_hz + '" aria-pressed="' + on + '" title="' + esc((f.network || "") + " " + f.note) + '">' + esc(mhz(f.freq_hz)) + (f.network ? " " + esc(f.network) : "") + "</button>";
    }).join("");
  }

  function regionLoad() {
    if (!live) return Promise.resolve();
    return DL.api.get("config").then(function (c) {
      rcfg = c;
      var sel = $("chRegionSel");
      if (c.station && c.station.region) sel.value = c.station.region;
      return DL.api.get("frequencies?region=" + encodeURIComponent(sel.value));
    }).then(function (r) { rlist = r.items || []; $("chRegionSel").value = r.region; regionDraw(); }, function () { /* the status poll shows it */ });
  }

  function regionToggle(hz) {
    var f = rlist.filter(function (x) { return x.freq_hz === hz; })[0];
    g.AB.config.update(function (c) {
      c.channels = c.channels || [];
      var i = c.channels.findIndex(function (x) { return x.freq_hz === hz; });
      if (i >= 0) { c.channels.splice(i, 1); return; }
      var dev = c.devices && (c.devices.filter(function (x) { return x.enabled; })[0] || c.devices[0]);
      if (!dev) throw Object.assign(new Error("no device"), { code: "no_device" });
      c.channels.push({ id: "ch-" + Math.round(hz / 1000), label: f && f.network || undefined, freq_hz: hz, enabled: true, device: dev.id });
    }).then(regionLoad, fail);
  }

  d.addEventListener("DOMContentLoaded", function () {
    $("chRegionChips").addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("[data-rhz]") : null;
      if (b && live) regionToggle(+b.getAttribute("data-rhz"));
    });
    $("chRegionSel").addEventListener("change", function () {
      if (!live) return;
      var v = $("chRegionSel").value;
      g.AB.config.update(function (c) { c.station = c.station || {}; c.station.region = v; }).then(regionLoad, fail);
    });
    $("chRegionUse").addEventListener("click", function () { suggest(); g.setTimeout(regionLoad, 600); });
    $("chSuggest").addEventListener("click", suggest);
    $("wzStart").addEventListener("click", start);
    $("wzChips").addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("[data-hz]") : null;
      if (!b || !live) return;
      var hz = +b.getAttribute("data-hz");
      chosen[hz] = !chosen[hz];
      chips();
    });
  });
  DL.app.onStatus(function (s) {
    if (live || !s.live || s.demo) return;
    live = true;
    load();
    regionLoad();
  });
  DL.app.onTab(function (t) { if (live && t === "wizard") load(); if (live && t === "channels") regionLoad(); });
  DL.wizard = { suggest: suggest };
})(window);
