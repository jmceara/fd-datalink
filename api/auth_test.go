package api

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/jmceara/fd-datalink/config"
)

const password = "correct horse"

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// client keeps the session cookie like a browser.
type client struct {
	t      *testing.T
	h      http.Handler
	addr   string
	cookie *http.Cookie
}

func (c *client) do(method, path, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.addr != "" {
		req.RemoteAddr = c.addr
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, k := range rec.Result().Cookies() {
		if k.Name == SessionCookie {
			if !k.HttpOnly || k.SameSite != http.SameSiteStrictMode {
				c.t.Errorf("weak cookie: %v", k)
			}
			c.cookie = k
			if k.MaxAge < 0 {
				c.cookie = nil
			}
		}
	}
	return rec
}

func (c *client) want(method, path, body string, code int, contains string) {
	c.t.Helper()
	rec := c.do(method, path, body)
	if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
		c.t.Fatalf("%s %s = %d %s, want %d %q", method, path, rec.Code, rec.Body, code, contains)
	}
}

func login(p string) string { return `{"password":"` + p + `"}` }

func standalone(t *testing.T) (*client, *config.Manager, *clock) {
	t.Helper()
	m, err := config.Open(filepath.Join(testtmp.Dir(t), "datalink.json"))
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	h := New(Options{Standalone: true, Config: m, BcryptCost: bcrypt.MinCost, SessionTTL: time.Hour, Now: clk.now})
	return &client{t: t, h: h}, m, clk
}

func TestFirstUseChoosesThePasswordAndNeverShowsItsHash(t *testing.T) {
	c, m, _ := standalone(t)
	c.want("GET", "/api/auth", "", 200, `"setup_required":true,"logged_in":false`)
	for _, p := range []string{"/api/status", "/api/config", "/api/channels", "/api/ws/spectrum?device=x"} {
		c.want("GET", p, "", 401, "setup_required")
	}
	c.want("POST", "/api/auth/login", login(password), 401, "setup_required")
	c.want("POST", "/api/auth/setup", login("short"), 422, "weak_password")
	c.want("POST", "/api/auth/setup", login(strings.Repeat("x", 73)), 422, "weak_password")
	c.want("POST", "/api/auth/setup", login(password), 200, `"logged_in":true`)
	if m.Current().Web.Auth.PasswordHash == "" {
		t.Fatal("nothing was stored")
	}
	other := &client{t: t, h: c.h}
	other.want("POST", "/api/auth/setup", login("another password"), 409, "already_set")
	rec := c.do("GET", "/api/config", "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "$2") || strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestLoginLogoutAndExpiry(t *testing.T) {
	c, _, clk := standalone(t)
	c.want("POST", "/api/auth/setup", login(password), 200, "")
	old := c.cookie
	c.want("POST", "/api/auth/logout", `{}`, 204, "")
	c.cookie = old // the server must have forgotten it
	c.want("GET", "/api/status", "", 401, "unauthorized")
	c.want("POST", "/api/auth/login", login("wrong password"), 401, "bad_password")
	c.want("POST", "/api/auth/login", login(password), 200, "")
	c.want("GET", "/api/status", "", 200, "engine")
	clk.t = clk.t.Add(59 * time.Minute)
	c.want("GET", "/api/status", "", 200, "") // using it renews it
	clk.t = clk.t.Add(59 * time.Minute)
	c.want("GET", "/api/status", "", 200, "")
	clk.t = clk.t.Add(time.Hour)
	c.want("GET", "/api/status", "", 401, "unauthorized")
}

func TestWrongPasswordsAreLimitedPerAddress(t *testing.T) {
	c, _, clk := standalone(t)
	c.addr = "192.0.2.1:1000"
	c.want("POST", "/api/auth/setup", login(password), 200, "")
	for range loginBurst {
		c.want("POST", "/api/auth/login", login("wrong password"), 401, "bad_password")
	}
	c.want("POST", "/api/auth/login", login(password), 429, "too_many_attempts")
	other := &client{t: t, h: c.h, addr: "192.0.2.2:1000"}
	other.want("POST", "/api/auth/login", login(password), 200, "")
	clk.t = clk.t.Add(loginWindow)
	c.want("POST", "/api/auth/login", login(password), 200, "")
	for range 2 * loginBurst { // good logins are not counted
		c.want("POST", "/api/auth/login", login(password), 200, "")
	}
}

func TestChangingThePasswordEndsTheOtherSessions(t *testing.T) {
	c, _, _ := standalone(t)
	c.want("POST", "/api/auth/setup", login(password), 200, "")
	other := &client{t: t, h: c.h}
	other.want("POST", "/api/auth/login", login(password), 200, "")
	stranger := &client{t: t, h: c.h}
	stranger.want("PUT", "/api/auth/password", `{"current":"`+password+`","password":"new password 1"}`, 401, "unauthorized")
	c.want("PUT", "/api/auth/password", `{"current":"wrong password","password":"new password 1"}`, 401, "bad_password")
	c.want("PUT", "/api/auth/password", `{"current":"`+password+`","password":"new password 1"}`, 204, "")
	c.want("GET", "/api/status", "", 200, "")
	other.want("GET", "/api/status", "", 401, "unauthorized")
	other.want("POST", "/api/auth/login", login(password), 401, "bad_password")
	other.want("POST", "/api/auth/login", login("new password 1"), 200, "")
}

func TestSavingTheConfigKeepsThePassword(t *testing.T) {
	c, m, _ := standalone(t)
	c.want("POST", "/api/auth/setup", login(password), 200, "")
	hash := m.Current().Web.Auth.PasswordHash
	c.want("PUT", "/api/config", `{"web":{"listen":"127.0.0.1:9000","auth":{"enabled":true,"password_hash":"forged"}}}`, 200, "127.0.0.1:9000")
	c.want("PUT", "/api/config", `{"display":{"levels":"auto"}}`, 200, "")
	got := m.Current()
	if got.Web.Auth.PasswordHash != hash || !got.Web.Auth.Enabled || got.Web.Listen != "127.0.0.1:9000" {
		t.Fatalf("hash kept=%v enabled=%v listen=%s", got.Web.Auth.PasswordHash == hash, got.Web.Auth.Enabled, got.Web.Listen)
	}
	c.want("PUT", "/api/config", `{"chanels":[]}`, 400, "bad_json")
}

func TestNoLoginForAHostOrInDemonstration(t *testing.T) {
	for _, o := range []Options{{}, {Standalone: true, Demo: true}} {
		c := &client{t: t, h: New(o)}
		c.want("GET", "/api/auth", "", 200, `"enabled":false,"setup_required":false,"logged_in":true`)
		c.want("GET", "/api/status", "", 200, "")
		c.want("POST", "/api/auth/setup", login(password), 404, "")
		c.want("POST", "/api/auth/login", login(password), 200, "")
	}
}

func TestChannelsComeFromTheConfig(t *testing.T) {
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(d *config.Config) error {
		d.Channels = []config.Channel{{ID: "a", Label: "Primary", FreqHz: 131_550_000, Enabled: true}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: New(Options{Config: m})}
	c.want("GET", "/api/channels", "", 200, `"freq_hz":131550000`)
	c.want("PUT", "/api/channels/a", `{"id":"a","advanced":{"bandwidth_hz":9000}}`, 204, "")
	if a := m.Current().Channels[0].Advanced; a == nil || a.BandwidthHz != 9000 {
		t.Fatalf("%+v", a)
	}
	c.want("PUT", "/api/channels/a", `{"advanced":{}}`, 204, "")
	if m.Current().Channels[0].Advanced != nil {
		t.Fatal("the default width was not restored")
	}
	c.want("PUT", "/api/channels/zz", `{}`, 404, "unknown_channel")
}

// TestAccessOfDecidesBeforeTheInterfaceIsSent: no password yet = the setup page; a password without a session = the
// sign-in page; a valid session (or no login enforced) = the interface.
func TestAccessOfDecidesBeforeTheInterfaceIsSent(t *testing.T) {
	c, _, _ := standalone(t)
	get := func() Access {
		req := httptest.NewRequest("GET", "/", nil)
		if c.cookie != nil {
			req.AddCookie(c.cookie)
		}
		return AccessOf(c.h, req)
	}
	if got := get(); got != AccessSetup {
		t.Fatalf("first use = %d, want setup", got)
	}
	c.want("POST", "/api/auth/setup", login(password), 200, "")
	if got := get(); got != AccessOpen {
		t.Fatalf("with a session = %d, want open", got)
	}
	c.cookie = nil
	if got := get(); got != AccessLogin {
		t.Fatalf("without a session = %d, want login", got)
	}
	open := New(Options{Standalone: false})
	if got := AccessOf(open, httptest.NewRequest("GET", "/", nil)); got != AccessOpen {
		t.Fatalf("host-authenticated = %d, want open", got)
	}
}
