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
