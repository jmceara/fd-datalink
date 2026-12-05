/* FD Datalink UI: the Messages tab (list, filters, detail, counters). Fed by the demonstration data; while it runs a new
 * example message arrives every few seconds. */
(function (g) {
  "use strict";
  var DL = g.DL, d = g.document;
  var NEW_EVERY_MS = 4000, MAX_ROWS = 60;
  var list = [], labels = {}, dir = "all", sel = null, paused = false, clock = 0, seq = 0, next = 1;

  var $ = DL.$, esc = DL.esc;
  function cls(label) { return labels[label] || ""; }
  function name(label) { return DL.t("lbl." + label); }
  function tag(m) { return '<span class="lab ' + cls(m.label) + '">' + esc(m.label) + "</span>"; }
  function quiet(m) { return m.label === "SQ" || m.label === "_d" || m.label === "Q0"; }

  function visible(m) {
    var q = $("q").value.trim().toUpperCase(), cat = $("cat").value;
    if ($("hideSq").checked && quiet(m)) return false;
    if (dir !== "all" && m.dir !== dir) return false;
    if (cat && m.cat !== cat) return false;
    return !q || (m.reg + " " + m.flight + " " + m.label + " " + m.text).toUpperCase().indexOf(q) >= 0;
  }

  function row(m) {
    var who = m.flight || (m.label === "SQ" ? DL.t("msg.ground") : "");
    return '<div class="msg' + (m === sel ? " sel" : "") + (m.fresh ? " new" : "") + '" data-id="' + m.id + '" tabindex="0">' +
      '<span class="t">' + esc(m.time) + '</span><span class="dir ' + m.dir + '">' + (m.dir === "dn" ? "↓" : "↑") + "</span>" +
      '<span class="who"><b>' + esc(m.reg || "—") + "</b><span>" + esc(who) + (m.operator ? " · " + esc(m.operator) : "") + "</span></span>" +
      '<span class="body"><span class="lbl">' + tag(m) + " " + esc(name(m.label)) + ' <span class="mono">· ' + esc(DL.num(m.freq)) + "</span></span>" +
      '<span class="txt">' + (m.text ? esc(m.text) : '<span class="muted">' + esc(DL.t("msg.no_text")) + "</span>") + "</span></span>" +
      '<span class="q">' + DL.bars(m.level) + (m.fixed ? '<span class="chip fix">' + esc(DL.t("msg.fixed", { n: m.fixed })) + "</span>" : "") +
      (m.icao ? '<span class="chip adsb">ADS-B</span>' : "") + (m.remote ? '<span class="chip">' + esc(DL.t("msg.remote")) + "</span>" : "") + "</span></div>";
  }

  function renderList() {
    var html = list.filter(visible).map(row).join("");
    $("msgList").innerHTML = html || '<div class="msg-none muted">' + esc(DL.t("msg.none")) + "</div>";
    list.forEach(function (m) { m.fresh = false; });
  }

  function kv(k, v, adv) {
    var c = adv ? ' class="adv"' : "";
    return "<dt" + c + ">" + esc(DL.t(k)) + "</dt><dd" + c + ">" + v + "</dd>";
  }

  function renderDetail() {
    var m = sel;
    if (!m) { $("detail").innerHTML = ""; return; }
    var head = '<div class="card-h"><h3 class="mono">' + esc(m.reg || DL.t("msg.ground_title")) + (m.flight ? " · " + esc(m.flight) : "") + "</h3>" +
      (m.icao ? '<span class="chip adsb">ADS-B ' + esc(m.icao) + "</span>" : "") + '<span class="sp"></span>' +
      '<button class="btn sm" type="button" id="copyBtn">' + esc(DL.t("det.copy")) + "</button></div>";
    var who = m.reg ? '<div class="small muted">' + esc(m.type) + " · " + esc(m.operator) + " · " + esc(DL.t(m.icao ? "det.seen" : "det.unseen")) + "</div>" : "";
    var reception = DL.bars(m.level) + " " + (m.fixed ? '<span class="chip fix">' + esc(DL.t("msg.fixed_bits", { n: m.fixed })) + "</span>"
      : '<span class="chip ok">' + esc(DL.t("msg.crc_ok")) + "</span>");
    var facts = '<div class="sec"><h4>' + esc(DL.t("det.message")) + '</h4><dl class="kv">' +
      kv("det.direction", esc(DL.t(m.dir === "dn" ? "det.down" : "det.up"))) +
      kv("det.label", tag(m) + " " + esc(name(m.label)) + (m.sublabel ? " · " + esc(DL.t("det.sublabel", { s: m.sublabel })) : "")) +
      kv("det.channel", '<span class="mono">' + esc(DL.num(m.freq)) + " MHz · " + esc(m.time) + "</span>") +
      kv("det.reception", reception) +
      kv("det.technical", '<span class="mono small">' + esc(DL.t("det.technical_text")) + "</span>", true) + "</dl></div>";
    var decoded = "";
    if (m.decoded && m.decoded.length) {
      decoded = '<div class="sec"><h4>' + esc(DL.t("det.decoded")) + '</h4><ul class="tree">' + m.decoded.map(function (p) {
        return "<li><b>" + esc(DL.t("dec." + p[0])) + "</b>" + (p[1] ? ': <span class="v">' + esc(p[1]) + "</span>" : "") + "</li>";
      }).join("") + "</ul></div>";
    }
    var place = "";
    if (m.position) {
      var colour = m.adsc ? "#a78bfa" : "#3ad1c5";
      place = '<div class="sec"><h4>' + esc(DL.t("det.position")) + '</h4><svg class="minimap" viewBox="0 0 300 150">' +
        '<path d="M0 120 C 60 100, 90 140, 150 110 S 260 60, 300 80" stroke="#2a3756" fill="none" stroke-width="2"/>' +
        '<circle cx="150" cy="75" r="5" fill="' + colour + '"/>' +
        (m.adsc ? '<path d="M150 75 L 220 45 L 280 35" stroke="#a78bfa" stroke-dasharray="4 4" fill="none"/>' : "") +
        '<text x="160" y="70" fill="#8ea0c4" font-size="11" font-family="monospace">' + esc(m.flight) + "</text></svg></div>";
    }
    var raw = '<div class="sec"><h4>' + esc(DL.t("det.raw")) + '</h4><pre class="raw">' + esc(m.text || DL.t("msg.empty_body")) + "</pre></div>";
    $("detail").innerHTML = head + '<div class="card-b">' + who + facts + decoded + place + raw + "</div>";
    $("copyBtn").addEventListener("click", function () {
      if (g.navigator.clipboard) g.navigator.clipboard.writeText(JSON.stringify(m)).then(function () { DL.toast(DL.t("det.copied")); }, function () {});
    });
  }

  function pick(e) {
    var el = e.target.closest ? e.target.closest(".msg") : null;
    if (!el) return;
    var id = +el.getAttribute("data-id");
    sel = list.filter(function (m) { return m.id === id; })[0] || sel;
    renderList();
    renderDetail();
  }

  function kpis(k) {
    var order = ["today", "hour", "aircraft", "fixed", "ground", "remote"];
    $("kpis").innerHTML = order.map(function (x) {
      var v = /^\d+$/.test(k[x]) ? (+k[x]).toLocaleString(DL.i18n.lang()) : DL.num(k[x]);
      return '<div class="kpi"><b>' + esc(v) + "</b><span>" + esc(DL.t("kpi." + x)) + "</span></div>";
    }).join("");
  }

  function seconds(t) { return t.split(":").reduce(function (a, x) { return a * 60 + +x; }, 0); }
  function hhmmss(s) {
    return [Math.floor(s / 3600) % 24, Math.floor(s / 60) % 60, s % 60].map(function (x) { return (x < 10 ? "0" : "") + x; }).join(":");
  }

  // arrive repeats one of the example messages as if it had just been received.
  function arrive(samples) {
    if (paused || DL.app.tab() !== "msgs" || d.hidden) return;
    clock += 7 + (seq % 9);
    var m = JSON.parse(JSON.stringify(samples[seq++ % samples.length]));
    m.id = next++;
    m.time = hhmmss(clock);
    m.fresh = true;
    list.unshift(m);
    if (list.length > MAX_ROWS) list.pop();
    renderList();
  }

  function start(data) {
    labels = data.labels;
    list = data.messages.map(function (m) { return Object.assign({}, m, { id: next++ }); });
    sel = list[0];
    clock = seconds(list[0].time);
    kpis(data.kpis);
    renderList();
    renderDetail();
    g.setInterval(function () { arrive(data.messages); }, NEW_EVERY_MS);
  }

  d.addEventListener("DOMContentLoaded", function () {
    ["q", "cat", "hideSq"].forEach(function (id) { $(id).addEventListener("input", renderList); });
    DL.all("[data-dir]").forEach(function (b) {
      b.addEventListener("click", function () {
        dir = b.getAttribute("data-dir");
        DL.all("[data-dir]").forEach(function (x) { x.setAttribute("aria-pressed", String(x === b)); });
        renderList();
      });
    });
    $("soundBtn").addEventListener("click", function () {
      $("soundBtn").setAttribute("aria-pressed", String($("soundBtn").getAttribute("aria-pressed") !== "true"));
    });
    $("pauseBtn").addEventListener("click", function () {
      paused = !paused;
      $("pauseBtn").setAttribute("aria-pressed", String(paused));
      $("pauseBtn").textContent = DL.t(paused ? "msg.resume" : "msg.pause");
    });
    $("msgList").addEventListener("click", pick);
    $("msgList").addEventListener("keydown", function (e) { if (e.key === "Enter") pick(e); });
  });
  DL.app.onData(start);

  DL.messages = { all: function () { return list; }, label: cls };
})(window);
