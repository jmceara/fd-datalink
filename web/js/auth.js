/* FD Datalink UI: the standalone login. The screen asks for the password (or, on first use, for a new one), covers
 * the page while nobody is signed in, and the Settings card changes it. A host application that authenticates by
 * itself answers api/auth with "enabled": false and none of this shows.
 *
 *   DL.auth.refresh()   ask the server who we are and show or hide the screen (after any 401)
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
    var locked = state.enabled && !state.logged_in, setup = !!state.setup_required;
    $("logoutBtn").hidden = !(state.enabled && state.logged_in);
    $("pwCard").hidden = !state.enabled;
    $("loginTitle").textContent = DL.t(setup ? "login.setup_title" : "login.title");
    $("loginText").hidden = !setup;
    $("loginConfirmField").hidden = !setup;
    $("loginSubmit").textContent = DL.t(setup ? "login.setup_submit" : "login.submit");
    $("loginPassword").setAttribute("autocomplete", setup ? "new-password" : "current-password");
    var was = !$("login").hidden;
    $("login").hidden = !locked;
    if (locked) DL.app.lock();
    else DL.app.unlock();
    if (locked && !was) $("loginPassword").focus();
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

  function submit(e) {
    e.preventDefault();
    var password = $("loginPassword").value, setup = !!state.setup_required;
    var why = setup ? check(password, $("loginConfirm").value) : "";
    say("loginError", why);
    if (why) return;
    DL.api.post(setup ? "auth/setup" : "auth/login", { password: password }).then(function () {
      $("loginForm").reset();
      return refresh();
    }, function (err) {
      if (err.code === "already_set" || err.code === "setup_required") return refresh();
      say("loginError", reason(err));
    });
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
    $("loginForm").addEventListener("submit", submit);
    $("pwForm").addEventListener("submit", change);
    $("logoutBtn").addEventListener("click", logout);
  }

  DL.auth = { start: start, refresh: refresh };
})(window);
