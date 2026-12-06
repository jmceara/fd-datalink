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
    update: function (fn) {
      var run = queue.then(function () {
        return DL.api.get("config").then(function (c) {
          var before = {};
          Object.keys(c).forEach(function (k) { before[k] = JSON.stringify(c[k]); });
          if (fn(c) === false) return c;
          // only the sections that changed are sent: a host that manages one (storage) refuses a document that carries it
          var out = {};
          Object.keys(c).forEach(function (k) { if (JSON.stringify(c[k]) !== before[k]) out[k] = c[k]; });
          return Object.keys(out).length ? DL.api.put("config", out) : c;
        });
      });
      queue = run.then(null, function () { /* the caller sees the error */ });
      return run;
    }
  };
})(window);
