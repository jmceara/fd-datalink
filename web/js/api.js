/* FD Datalink UI: the calls to the server, relative to the page's directory. AB.api and AB.config are the plot kit's
 * host contract (the spectrum socket and the document that keeps the display levels). */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var AB = (g.AB = g.AB || {});

  // Embedded in a host (?embed=1) the page is an iframe of the host dashboard, which keeps its token in this origin's
  // per-tab session store ("jwt_token"): requests carry it as a Bearer header and WebSockets as ?token=.
  function hostToken() {
    if (!/(^|[?&])embed=1(&|$)/.test(g.location.search)) return "";
    try { return g.sessionStorage.getItem("jwt_token") || ""; } catch (e) { return ""; }
  }

  function call(method, path, body) {
    var o = { method: method, credentials: "same-origin", headers: {} };
    // the server takes a change only as JSON, which a page of another origin cannot send unasked
    if (method !== "GET") o.headers["Content-Type"] = "application/json";
    if (body !== undefined) o.body = JSON.stringify(body);
    var tok = hostToken();
    if (tok) o.headers.Authorization = "Bearer " + tok;
    return g.fetch(DL.dir + "api/" + path, o).then(function (r) {
      if (r.ok) return r.status === 204 ? null : r.json();
      return r.json().then(null, function () { return {}; }).then(function (e) {
        var err = new Error(path + ": HTTP " + r.status);
        err.status = r.status;
        err.code = e && e.error;
        err.fields = (e && e.fields) || null; // a refused configuration: path -> what is wrong
        err.body = e || {}; // the whole answer (the identity dialog reads its message and busy list)
        // the session ended: show the login screen
        if (r.status === 401 && path.indexOf("auth") !== 0 && DL.auth) DL.auth.refresh();
        throw err;
      });
    });
  }

  DL.api = {
    get: function (path) { return call("GET", path); },
    put: function (path, body) { return call("PUT", path, body); },
    post: function (path, body) { return call("POST", path, body); },
    call: call,
    // blob fetches a binary answer (a map tile) with the same credentials as every other call.
    blob: function (path) {
      var o = { credentials: "same-origin", headers: {} }, tok = hostToken();
      if (tok) o.headers.Authorization = "Bearer " + tok;
      return g.fetch(DL.dir + "api/" + path, o).then(function (r) {
        if (!r.ok) throw new Error(path + ": HTTP " + r.status);
        return r.blob();
      });
    },
    wsUrl: function (path) {
      var tok = hostToken();
      if (tok) path += (path.indexOf("?") < 0 ? "?" : "&") + "token=" + encodeURIComponent(tok);
      return DL.dir.replace(/^http/, "ws") + "api/" + path;
    }
  };
  AB.api = DL.api;

  // update reads the whole document, lets fn change it (false: nothing to write) and writes it back; calls run one after
  // the other, so two of them never overwrite each other's change.
  var queue = Promise.resolve();
  AB.config = {
    get: function () { return DL.api.get("config"); },
    // update changes the stored settings through fn. o.persist === false puts the change in force without writing
    // the file (the settings page's Apply); o.force sends a document even when fn changed nothing, so that a Save
    // writes what an earlier Apply put in force. Every saving call tells the hooks of AB.config.saved.
    update: function (fn, o) {
      o = o || {};
      var run = queue.then(function () {
        return DL.api.get("config").then(function (c) {
          var before = {};
          Object.keys(c).forEach(function (k) { before[k] = JSON.stringify(c[k]); });
          if (fn(c) === false) return c;
          // only the sections that changed are sent: a host that manages one (storage) refuses a document that carries it
          var out = {};
          Object.keys(c).forEach(function (k) { if (JSON.stringify(c[k]) !== before[k]) out[k] = c[k]; });
          if (!Object.keys(out).length && o.force && c.station) out.station = c.station;
          if (!Object.keys(out).length) return c;
          return DL.api.put(o.persist === false ? "config?persist=0" : "config", out).then(function (r) {
            if (o.persist !== false) g.AB.config.saved.forEach(function (h) { h(r); });
            return r;
          });
        });
      });
      queue = run.then(null, function () { /* the caller sees the error */ });
      return run;
    },
    // revert goes back to the saved settings (Cancel after Apply) and answers them.
    revert: function () { return DL.api.post("config/revert", {}); },
    // unsaved answers whether settings applied without saving are in force.
    unsaved: function () { return DL.api.get("config/state").then(function (s) { return !!(s && s.unsaved); }); },
    saved: []
  };
})(window);
