package web

import (
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jmceara/fd-sdr/plotkit"
)

// readAll returns the interface as served (this package's files composed with the plot kit's).
func readAll(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(FS(), p)
		files[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestHandlerServesAssetsWithItsPolicy(t *testing.T) {
	h := Handler()
	for _, c := range []struct{ path, ctype string }{
		{"/", "text/html"},
		{"/css/datalink.css", "text/css"},
		{"/js/app.js", "text/javascript"},
		{"/js/spectrum.js", "text/javascript"}, // the plot kit's
		{"/locales/pt.json", "application/json"},
		{"/fonts/Inter-latin.woff2", "font/woff2"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), c.ctype) {
			t.Errorf("GET %s = %d %q", c.path, rec.Code, rec.Header().Get("Content-Type"))
		}
		policy := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'self'") || strings.Contains(policy, "http") || strings.Contains(policy, "script-src 'self' 'unsafe-inline'") {
			t.Errorf("GET %s policy = %q", c.path, policy)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s lacks nosniff", c.path)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / = %d", rec.Code)
	}
}

// The policy forbids inline scripts and anything fetched from elsewhere.
func TestPageHasNoInlineScriptNorOutsideResource(t *testing.T) {
	files := readAll(t)
	html := files["index.html"]
	if regexp.MustCompile(`<script(?:\s+defer)?\s*>|\son[a-z]+="`).MatchString(html) {
		t.Error("index.html has an inline script or handler")
	}
	if m := regexp.MustCompile(`(?:src|href)="(?:https?:)?//[^"]+"`).FindString(html); m != "" {
		t.Errorf("index.html loads %s", m)
	}
	if m := regexp.MustCompile(`url\(\s*['"]?(?:https?:)?//`).FindString(files["css/datalink.css"]); m != "" {
		t.Errorf("the style sheet loads %s", m)
	}
	if strings.Contains(html, "<!--plotkit:") || strings.Contains(files["css/datalink.css"], "/* plotkit:css */") {
		t.Error("a plot kit marker was not replaced")
	}
	for _, want := range []string{`id="specWrap"`, `id="bandPanelTpl"`, `data-lvl="top"`, `data-lvl="min"`, `x-model="wfLevel"`, `id="demoBanner"`, `id="pwForm"`, `id="logoutBtn"`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	for _, name := range plotkit.Scripts {
		if !strings.Contains(html, `src="`+name+`"`) {
			t.Errorf("index.html does not load %s", name)
		}
	}
	for _, tab := range []string{"msgs", "aircraft", "map", "channels", "stats", "devices", "outputs", "settings", "wizard"} {
		if !strings.Contains(html, `data-panel="`+tab+`"`) {
			t.Errorf("no panel %s", tab)
		}
	}
}

func TestScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir := testtmp.Dir(t)
	for name, body := range readAll(t) {
		if !strings.HasSuffix(name, ".js") {
			continue
		}
		p := filepath.Join(dir, filepath.Base(name))
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(node, "--check", p).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestLocalesAreConsistentAndComplete(t *testing.T) {
	files := readAll(t)
	locales := map[string]map[string]string{}
	for _, lang := range plotkit.Locales {
		m := map[string]string{}
		if err := json.Unmarshal([]byte(files["locales/"+lang+".json"]), &m); err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		locales[lang] = m
	}
	en := locales["en"]
	for _, lang := range plotkit.Locales {
		for k := range en {
			if locales[lang][k] == "" {
				t.Errorf("%s lacks %s", lang, k)
			}
		}
		for k := range locales[lang] {
			if _, ok := en[k]; !ok {
				t.Errorf("%s has the extra key %s", lang, k)
			}
		}
	}
	// every key named in the markup or in the scripts exists
	comments := regexp.MustCompile(`(?s)/\*.*?\*/`)
	used := regexp.MustCompile(`data-i18n(?:-aria|-title|-placeholder)?="([^"]+)"|\b(?:DL\.t|AB\.t)\("([^"]+[^."])"`)
	for name, body := range files {
		if !strings.HasSuffix(name, ".js") && name != "index.html" || strings.HasPrefix(name, "third_party/") {
			continue
		}
		for _, m := range used.FindAllStringSubmatch(comments.ReplaceAllString(body, ""), -1) {
			if k := m[1] + m[2]; en[k] == "" {
				t.Errorf("%s uses the unknown key %s", name, k)
			}
		}
	}
	// keys built from the data
	var doc struct {
		Labels   map[string]string `json:"labels"`
		Messages []struct {
			Label   string      `json:"label"`
			Decoded [][2]string `json:"decoded"`
		} `json:"messages"`
		KPIs map[string]string `json:"kpis"`
	}
	b, err := os.ReadFile(filepath.Join("demo", "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	want := []string{"plan.shared", "plan.shared_text", "plan.div", "plan.div_text", "plan.other", "plan.other_text"}
	for l := range doc.Labels {
		want = append(want, "lbl."+l)
	}
	for k := range doc.KPIs {
		want = append(want, "kpi."+k)
	}
	for _, m := range doc.Messages {
		if _, ok := doc.Labels[m.Label]; !ok {
			t.Errorf("message label %s has no category", m.Label)
		}
		for _, p := range m.Decoded {
			want = append(want, "dec."+p[0])
		}
	}
	for _, k := range want {
		if en[k] == "" {
			t.Errorf("unknown key %s", k)
		}
	}
}

// Every local RTL-SDR card offers the rename dialog of the plot kit, which opens with the library's index and serial; the
// button is off with install instructions while rtl_eeprom is missing; the page loads the dialog and keeps the whole error answer.
func TestRenameButtonOnFoundDongles(t *testing.T) {
	files := readAll(t)
	cfg := files["js/config.js"]
	for _, want := range []string{`data-rename="`, `typeof u.index === "number"`, `identity.available`, `identity.hint_windows`, `AB.identity.open({ index: u.index`, `IDENTITY_HINT`} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config.js lacks %s", want)
		}
	}
	if !strings.Contains(files["index.html"], `src="js/identity.js"`) {
		t.Error("index.html does not load identity.js")
	}
	if !strings.Contains(files["js/api.js"], "err.body = ") {
		t.Error("api.js drops the body of an error answer")
	}
}
