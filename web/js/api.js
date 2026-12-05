/* FD Datalink UI: the calls to the server, relative to the page's directory. AB.api and AB.config are the plot kit's
 * host contract (the spectrum socket and the document that keeps the display levels). */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var AB = (g.AB = g.AB || {});

  function call(method, path, body) {
    var o = { method: method, credentials: "same-origin", headers: {} };
    if (body !== undefined) {
      o.headers["Content-Type"] = "application/json";
      o.body = JSON.stringify(body);
    }
    return g.fetch(DL.dir + "api/" + path, o).then(function (r) {
      if (!r.ok) throw new Error(path + ": HTTP " + r.status);
      return r.status === 204 ? null : r.json();
    });
  }

  DL.api = {
    get: function (path) { return call("GET", path); },
    put: function (path, body) { return call("PUT", path, body); },
    wsUrl: function (path) { return DL.dir.replace(/^http/, "ws") + "api/" + path; }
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
          return fn(c) === false ? c : DL.api.put("config", c);
        });
      });
      queue = run.then(null, function () { /* the caller sees the error */ });
      return run;
    }
  };
})(window);
