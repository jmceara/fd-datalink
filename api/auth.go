package api

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/jmceara/fd-datalink/config"
)

// The standalone login: one admin password, kept as a bcrypt hash in datalink.json (web.auth.password_hash, never
// sent out), chosen through POST api/auth/setup on first use. A login gives a session cookie held in memory, so a
// restart signs everyone out. A host application that authenticates before this handler leaves
// Options.Standalone false and none of it applies.

// SessionCookie is the session cookie's name.
const SessionCookie = "datalink_session"

// Password limits (bcrypt reads at most 72 bytes).
const (
	MinPassword = 8
	MaxPassword = 72
)

// DefaultSessionTTL is how long an unused session lasts.
const DefaultSessionTTL = 7 * 24 * time.Hour

// Login throttling: after loginBurst wrong passwords from one address within loginWindow, further attempts are
// refused until the window passes.
const (
	loginBurst  = 5
	loginWindow = 5 * time.Minute
)

const authPrefix = "/api/auth"

type auth struct {
	o *Options

	mu       sync.Mutex
	sessions map[string]time.Time   // token → expiry
	attempts map[string][]time.Time // address → recent attempts that did not succeed
}

func newAuth(o *Options) *auth {
	return &auth{o: o, sessions: map[string]time.Time{}, attempts: map[string][]time.Time{}}
}

func (a *auth) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth", a.getStatus)
	mux.HandleFunc("POST /api/auth/setup", a.setup)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("PUT /api/auth/password", a.changePassword)
}

// active reports whether the login is enforced.
func (a *auth) active() bool {
	return a.o.Standalone && !a.o.Demo && a.o.Config.Current().Web.Auth.Enabled
}

func (a *auth) hash() []byte { return []byte(a.o.Config.Current().Web.Auth.PasswordHash) }

// allow lets r through, or answers 401 and returns false.
func (a *auth) allow(w http.ResponseWriter, r *http.Request) bool {
	if !a.active() || r.URL.Path == authPrefix || strings.HasPrefix(r.URL.Path, authPrefix+"/") {
		return true
	}
	if len(a.hash()) == 0 {
		writeError(w, http.StatusUnauthorized, "setup_required", "set the admin password first")
		return false
	}
	if a.valid(r) {
		return true
	}
	writeError(w, http.StatusUnauthorized, "unauthorized", "login required")
	return false
}

// Access is what a request may be given of the interface itself (the HTML, scripts and styles; the API has its own
// answer, see allow).
type Access int

const (
	// AccessOpen: serve the interface (no login enforced, or r carries a valid session).
	AccessOpen Access = iota
	// AccessLogin: serve only the sign-in page.
	AccessLogin
	// AccessSetup: serve only the page that chooses the first administrator password.
	AccessSetup
)

// AccessOf decides what r may be given of the interface. h must be the handler New returned; anything else is open.
// The decision is made by the server before a byte of the interface is sent: a page that hides itself afterwards
// has already been delivered to whoever asked.
func AccessOf(h http.Handler, r *http.Request) Access {
	hd, ok := h.(*handler)
	if !ok || !hd.auth.active() {
		return AccessOpen
	}
	switch {
	case len(hd.auth.hash()) == 0:
		return AccessSetup
	case hd.auth.valid(r):
		return AccessOpen
	}
	return AccessLogin
}

// valid checks and renews the session of r.
func (a *auth) valid(r *http.Request) bool {
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return false
	}
	now := a.o.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	expiry, ok := a.sessions[c.Value]
	if !ok || !now.Before(expiry) {
		delete(a.sessions, c.Value)
		return false
	}
	a.sessions[c.Value] = now.Add(a.o.SessionTTL)
	return true
}

type authStatus struct {
	Enabled       bool `json:"enabled"`        // the login is enforced
	SetupRequired bool `json:"setup_required"` // there is no admin password yet
	LoggedIn      bool `json:"logged_in"`
}

func (a *auth) getStatus(w http.ResponseWriter, r *http.Request) {
	if !a.active() {
		writeJSON(w, http.StatusOK, authStatus{LoggedIn: true})
		return
	}
	set := len(a.hash()) > 0
	writeJSON(w, http.StatusOK, authStatus{Enabled: true, SetupRequired: !set, LoggedIn: set && a.valid(r)})
}

type passwordBody struct {
	Password string `json:"password"`
	Current  string `json:"current,omitempty"` // PUT api/auth/password
}

// newHash checks the length of a new password and hashes it; on failure the answer is already written.
func (a *auth) newHash(w http.ResponseWriter, password string) (config.Secret, bool) {
	if len(password) < MinPassword || len(password) > MaxPassword {
		writeError(w, http.StatusUnprocessableEntity, "weak_password", "the password must have 8 to 72 bytes")
		return "", false
	}
	cost := a.o.BcryptCost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), cost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "hash_failed", err.Error())
		return "", false
	}
	return config.Secret(h), true
}

func (a *auth) setPassword(w http.ResponseWriter, hash config.Secret, first bool) bool {
	_, err := a.o.Config.Update(func(c *config.Config) error {
		if first && c.Web.Auth.PasswordHash != "" {
			return errAlreadySet
		}
		c.Web.Auth.PasswordHash = hash
		return nil
	})
	if err != nil {
		writeUpdateError(w, err)
		return false
	}
	return true
}

// setup keeps the first admin password and signs the caller in.
func (a *auth) setup(w http.ResponseWriter, r *http.Request) {
	if !a.active() {
		writeError(w, http.StatusNotFound, "not_found", "the built-in login is not in use")
		return
	}
	if len(a.hash()) > 0 {
		writeUpdateError(w, errAlreadySet)
		return
	}
	var b passwordBody
	if !readJSON(w, r, &b) {
		return
	}
	hash, ok := a.newHash(w, b.Password)
	if !ok || !a.setPassword(w, hash, true) {
		return
	}
	a.o.Logf("datalink: admin password set")
	a.issue(w, r)
	writeJSON(w, http.StatusOK, authStatus{Enabled: true, LoggedIn: true})
}

// checkCurrent compares password with the stored one, counting the attempt against the caller's address; on
// failure the answer is already written.
func (a *auth) checkCurrent(w http.ResponseWriter, r *http.Request, password string) bool {
	ip := clientIP(r)
	if !a.attempt(ip) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many failed attempts; wait a few minutes")
		return false
	}
	if bcrypt.CompareHashAndPassword(a.hash(), []byte(password)) != nil {
		writeError(w, http.StatusUnauthorized, "bad_password", "wrong password")
		return false
	}
	a.mu.Lock()
	delete(a.attempts, ip)
	a.mu.Unlock()
	return true
}

func (a *auth) login(w http.ResponseWriter, r *http.Request) {
	if !a.active() {
		writeJSON(w, http.StatusOK, authStatus{LoggedIn: true})
		return
	}
	if len(a.hash()) == 0 {
		writeError(w, http.StatusUnauthorized, "setup_required", "set the admin password first")
		return
	}
	var b passwordBody
	if !readJSON(w, r, &b) || !a.checkCurrent(w, r, b.Password) {
		return
	}
	a.issue(w, r)
	writeJSON(w, http.StatusOK, authStatus{Enabled: true, LoggedIn: true})
}

func (a *auth) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, cookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}

// changePassword needs a session and the current password; every other session ends.
func (a *auth) changePassword(w http.ResponseWriter, r *http.Request) {
	if !a.active() || len(a.hash()) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "the built-in login is not in use")
		return
	}
	if !a.valid(r) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "login required")
		return
	}
	var b passwordBody
	if !readJSON(w, r, &b) {
		return
	}
	hash, ok := a.newHash(w, b.Password)
	if !ok || !a.checkCurrent(w, r, b.Current) || !a.setPassword(w, hash, false) {
		return
	}
	a.mu.Lock()
	clear(a.sessions)
	a.mu.Unlock()
	a.issue(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: SessionCookie, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil}
}

// issue starts a session and sets its cookie.
func (a *auth) issue(w http.ResponseWriter, r *http.Request) {
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails
	token := hex.EncodeToString(b[:])
	now := a.o.Now()
	a.mu.Lock()
	for k, expiry := range a.sessions { // drop the expired ones while here
		if !now.Before(expiry) {
			delete(a.sessions, k)
		}
	}
	a.sessions[token] = now.Add(a.o.SessionTTL)
	a.mu.Unlock()
	http.SetCookie(w, cookie(r, token, int(a.o.SessionTTL/time.Second)))
}

// attempt books one try for an address and reports whether it may go on. It is booked before the password is
// compared, so that requests arriving together cannot all slip through.
func (a *auth) attempt(ip string) bool {
	now := a.o.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, list := range a.attempts { // forget what has left the window
		recent := list[:0]
		for _, t := range list {
			if now.Sub(t) < loginWindow {
				recent = append(recent, t)
			}
		}
		if len(recent) == 0 {
			delete(a.attempts, k)
		} else {
			a.attempts[k] = recent
		}
	}
	if len(a.attempts[ip]) >= loginBurst {
		return false
	}
	a.attempts[ip] = append(a.attempts[ip], now)
	return true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
