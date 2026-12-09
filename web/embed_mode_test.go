package web

import (
	"io/fs"
	"strings"
	"testing"
)

// A host application embeds the page in a frame: it must hide its own header there and send the host's token.
func TestEmbeddedModeIsSupported(t *testing.T) {
	for file, want := range map[string]string{
		"js/api.js":        `sessionStorage.getItem("jwt_token")`,
		"js/app.js":        `classList.add("embed")`,
		"css/datalink.css": "body.embed .hdr{display:none}",
	} {
		b, err := fs.ReadFile(FS(), file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", file, want)
		}
	}
}

// The host has more themes than the "theme" query can name: the embedded page wears the host's own look (its
// colour tokens, layout and density, followed live by the plot kit's appstyle.js, which the page loads first).
func TestEmbeddedPageFollowsHostTheme_Regression2026(t *testing.T) {
	read := func(p string) string {
		b, err := fs.ReadFile(FS(), p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if app := read("js/app.js"); !strings.Contains(app, `AB.appstyle.start("dl")`) || !strings.Contains(app, "AB.appstyle.embedded()") {
		t.Error("app.js must take the look from AB.appstyle")
	}
	kit := read("js/appstyle.js")
	for _, want := range []string{`getPropertyValue("--bg")`, "MutationObserver", `"data-layout"`} {
		if !strings.Contains(kit, want) {
			t.Errorf("appstyle.js lacks %s", want)
		}
	}
	html := read("index.html")
	if i, j := strings.Index(html, "js/appstyle.js"), strings.Index(html, "js/app.js"); i < 0 || i > j {
		t.Error("index.html must load appstyle.js before app.js")
	}
}

// Embedded, every setting the host provides is hidden (not disabled): the look and language (Appearance), the
// station, the map background, SD card and database (the sections the status reports as managed), sign-in.
func TestEmbeddedHidesTheHostsSettings(t *testing.T) {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	for _, want := range []string{`data-sec="look" data-ic="palette" id="lookSec" data-embed-hide`, `data-style="theme"`, `data-style="layout"`, `data-style="density"`, `id="lookLang"`,
		`data-sec="station" data-ic="station" data-managed="station"`, `data-sec="map" data-ic="map" data-managed="map"`,
		`data-sec="sd" data-ic="sd" data-standalone-only`, `data-sec="storage" data-ic="db" data-standalone-only`, `id="pwCard" hidden`, `data-embed-note hidden`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	if strings.Contains(html, `id="themeBtn"`) {
		t.Error("the theme lives in Settings > Appearance now")
	}
	js, err := fs.ReadFile(FS(), "js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`all("[data-managed]")`, `all("[data-embed-hide]")`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("app.js lacks %s", want)
		}
	}
}

// The tabs and the pages sit in one row the Sidebar layout turns into a menu beside the content.
func TestTabsAndPagesShareTheLayoutRow(t *testing.T) {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(b)
	row, tabs, body, first := strings.Index(html, `<div class="app-row">`), strings.Index(html, `<div class="tabs" role="tablist"`), strings.Index(html, `<div class="app-body">`), strings.Index(html, `<section data-panel="msgs"`)
	if row < 0 || !(row < tabs && tabs < body && body < first) {
		t.Errorf("app-row %d, tabs %d, app-body %d, first page %d", row, tabs, body, first)
	}
}

// VDL mode 2 is implemented: its source chip must not be announced as a future phase.
func TestVDL2ChipIsNotAFuturePhase_Regression2026(t *testing.T) {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `<span class="chip" id="srcVdl2">VDL2</span>`) {
		t.Error("the VDL2 chip must follow the channels in use")
	}
}
