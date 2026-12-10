/* FD Datalink UI: the session of the standalone login. Signing in is not done here: the server gives a visitor without
 * a session only its own sign-in page (web.Protect), so this script runs only for a signed-in user. It keeps the
 * Log out button and the password card of Settings, and when the session ends (a 401, a logout) it reloads, so the
 * server answers with the sign-in page. A host application that authenticates by itself answers api/auth with
 * "enabled": false and none of this shows.
 *
 *   DL.auth.refresh()   ask the server who we are (after any 401)
 */
(function (g) {
  "use strict";
  var DL = (g.DL = g.DL || {});
  var d = g.document;
  var MIN = 8;
  var state = { enabled: false, setup_required: false, logged_in: true };
  var pending = null;

  function $(id) { return d.getElementById(id); }

  function render() {
    if (state.enabled && !state.logged_in) {
      g.location.reload(); // the server answers with the sign-in page
      return;
    }
    $("logoutBtn").hidden = !(state.enabled && state.logged_in);
    $("pwCard").hidden = !state.enabled;
    DL.app.unlock();
  }

  function refresh() {
    if (!pending) {
      pending = DL.api.get("auth").then(function (s) {
        state = s;
        render();
      }, function () { /* the server is away: the status poll says so */ }).then(function () { pending = null; });
    }
    return pending;
  }

  function reason(err) {
    var key = { bad_password: "login.bad", weak_password: "login.short", too_many_attempts: "login.too_many" }[err.code];
    return DL.t(key || "login.failed");
  }

  function say(id, text) {
    var el = $(id);
    el.textContent = text;
    el.hidden = !text;
  }

  // check returns why a new password cannot be sent ("" when it can).
  function check(password, again) {
    if (password.length < MIN) return DL.t("login.short");
    return password === again ? "" : DL.t("login.mismatch");
  }

  function change(e) {
    e.preventDefault();
    var next = $("pwNew").value, why = check(next, $("pwConfirm").value);
    say("pwError", why);
    if (why) return;
    DL.api.put("auth/password", { current: $("pwCurrent").value, password: next }).then(function () {
      $("pwForm").reset();
      DL.toast(DL.t("pw.done"));
    }, function (err) { say("pwError", reason(err)); });
  }

  function logout() {
    DL.api.post("auth/logout", {}).then(refresh, refresh);
  }

  function start() {
    $("pwForm").addEventListener("submit", change);
    $("logoutBtn").addEventListener("click", logout);
  }

  DL.auth = { start: start, refresh: refresh };
})(window);
