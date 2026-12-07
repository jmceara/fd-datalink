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

// The host has more themes than the "theme" query can name: the embedded page reads the host's own colours.
func TestEmbeddedPageFollowsHostTheme_Regression2026(t *testing.T) {
	b, err := fs.ReadFile(FS(), "js/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`classList.contains("embed")) followHost()`, `getPropertyValue("--bg")`, "MutationObserver"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("app.js lacks %s", want)
		}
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
