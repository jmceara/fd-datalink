/* FD Datalink UI: the small behaviour of the Settings and first-use panels. dlWaterfall holds the two switches the plot
 * kit puts in a settings page. */
(function (g) {
  "use strict";
  var d = g.document;

  d.addEventListener("alpine:init", function () {
    g.Alpine.data("dlWaterfall", function () {
      return {
        wfBands: false, wfLevel: false,
        init: function () {
          var self = this, AB = g.AB;
          if (AB.waterfall) {
            this.wfBands = AB.waterfall.bands();
            this.wfLevel = AB.waterfall.levelControl();
          }
          d.addEventListener("ab:wf-level", function (e) { self.wfLevel = !!(e.detail && e.detail.on); });
        },
        saveWfBands: function () { g.AB.waterfall.setBands(this.wfBands); },
        saveWfLevel: function () { g.AB.levels.setManual(this.wfLevel); }
      };
    });
  });

  d.addEventListener("click", function (e) {
    var b = e.target.closest ? e.target.closest('[data-panel="wizard"] .seg2 button') : null;
    if (!b) return;
    Array.prototype.forEach.call(b.parentNode.children, function (x) { x.setAttribute("aria-pressed", String(x === b)); });
  });
})(window);
