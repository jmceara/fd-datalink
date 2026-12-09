/* FD Datalink UI: the pager under a list. Every list is paged by the server (limit and offset go to the API); this only
 * draws the controls and reports what the reader chose.
 *
 *   var p = DL.pager(el, { onChange: function (offset, limit) {} });
 *   p.set(total, offset, limit)   redraw for a result
 *   p.limit()                     the page size now chosen (remembered per browser under `key`)
 */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var SIZES = [20, 50, 100];

  // pages lists the page numbers to show (1-based) with 0 standing for a gap: the first, the last and two around the current.
  DL.pagerPages = function (count, cur) {
    var out = [], last = 0;
    for (var n = 1; n <= count; n++) {
      if (n === 1 || n === count || Math.abs(n - cur) <= 1) {
        if (n - last > 1) out.push(0);
        out.push(n);
        last = n;
      }
    }
    return out;
  };

  DL.pager = function (el, opts) {
    var key = "dl-page-" + (opts.key || "x");
    var saved = +DL.lsGet(key);
    var limit = SIZES.indexOf(saved) >= 0 ? saved : SIZES[0];
    var total = 0, offset = 0;

    function go(off) {
      offset = Math.max(0, off);
      opts.onChange(offset, limit);
    }

    function draw() {
      var pages = Math.max(1, Math.ceil(total / limit)), cur = Math.floor(offset / limit) + 1;
      var from = total ? offset + 1 : 0, to = Math.min(total, offset + limit);
      var html = '<span class="muted">' + DL.esc(DL.t("pg.of", { a: DL.count(from), b: DL.count(to), n: DL.count(total) })) + '</span><span class="sp"></span>' +
        '<label class="muted">' + DL.esc(DL.t("pg.per")) + ' <select aria-label="' + DL.esc(DL.t("pg.per")) + '" class="pg-size">' +
        SIZES.map(function (s) { return '<option' + (s === limit ? " selected" : "") + ">" + s + "</option>"; }).join("") + "</select></label>" +
        '<button type="button" data-pg="' + (cur - 2) + '"' + (cur <= 1 ? " disabled" : "") + ' aria-label="' + DL.esc(DL.t("pg.prev")) + '">‹</button>';
      DL.pagerPages(pages, cur).forEach(function (n) {
        html += n ? '<button type="button" data-pg="' + (n - 1) + '"' + (n === cur ? ' aria-current="true"' : "") + ">" + n + "</button>" : '<span class="muted">…</span>';
      });
      html += '<button type="button" data-pg="' + cur + '"' + (cur >= pages ? " disabled" : "") + ' aria-label="' + DL.esc(DL.t("pg.next")) + '">›</button>';
      el.innerHTML = html;
      el.setAttribute("aria-label", DL.t("pg.aria"));
      el.hidden = total === 0;
    }

    el.addEventListener("click", function (e) {
      var b = e.target.closest ? e.target.closest("[data-pg]") : null;
      if (b && !b.disabled) go(+b.getAttribute("data-pg") * limit);
    });
    el.addEventListener("change", function (e) {
      if (!e.target.classList || !e.target.classList.contains("pg-size")) return;
      limit = +e.target.value;
      DL.lsSet(key, String(limit));
      go(0);
    });

    return {
      limit: function () { return limit; },
      set: function (t, o, l) {
        total = t;
        offset = o;
        if (l) limit = l;
        draw();
      }
    };
  };

  // count writes an integer with the thousands separator of the language of the page.
  DL.count = function (n) { return (+n).toLocaleString(DL.i18n.lang()); };
  (g.AB = g.AB || {}).count = DL.count; // the plot kit's period filter writes its numbers with it
})(window);
