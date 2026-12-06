/* FD Datalink UI: what this page gives the plot kit (spectrum and waterfall, github.com/jmceara/fd-sdr/plotkit).
 *
 *   AB.plotHost.active()            the Channels tab is on screen and there is a receiver
 *   AB.plotHost.loadMarkers()       the ACARS channels, drawn as bands over the plots
 *   AB.plotHost.saveWidth(ch, hz)   the filter width dragged on a band
 *   AB.plotHost.menu(info)          the right-click menu: add an ACARS channel at the clicked frequency
 */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var AB = (g.AB = g.AB || {});
  var RASTER_HZ = 25000;

  AB.plotHost = {
    active: function () {
      var s = DL.app.status();
      return DL.app.tab() === "channels" && !!(s && (s.demo || (s.live && s.engine && s.engine.devices && s.engine.devices.length)));
    },
    loadMarkers: function () { return DL.api.get("channels").then(function (r) { return (r && r.items) || []; }); },
    saveWidth: function (channel, widthHz) {
      var body = JSON.parse(JSON.stringify(channel));
      delete body.live;
      body.advanced = body.advanced || {};
      body.advanced.bandwidth_hz = widthHz;
      return DL.api.put("channels/" + encodeURIComponent(channel.id), body);
    },
    menu: function (info) {
      var hz = Math.round(info.hz / RASTER_HZ) * RASTER_HZ;
      return [{ text: DL.t("plot.add", { mhz: AB.spectrum.fmtMHz(hz) }), run: function () { var s = DL.app.status(); if (s && s.demo) DL.toast(DL.t("demo.action")); else DL.channels.add(hz / 1e6); } }];
    }
  };
})(window);
