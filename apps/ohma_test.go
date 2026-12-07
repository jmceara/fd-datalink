package apps

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/message"
)

func ohmaText(t *testing.T, prefix, js string) string {
	t.Helper()
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	if _, err := w.Write([]byte(js)); err != nil {
		t.Fatal(err)
	}
	w.Close()
	return prefix + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestOHMAForms(t *testing.T) {
	js := `{"version":"2.1","convo_id":"A1B2","msg_seq":1,"msg_total":3,"message":"{\"fault\":\"HYD\"}","iv":"AAEC"}`
	for _, prefix := range []string{"OHMA", "RYKO", "/RTNBOCR.OHMA", "/O2.OHMA"} {
		o, ok := ParseOHMA(ohmaText(t, prefix, js) + "\r\n")
		if !ok || o.Err != "" || o.Version != "2.1" || o.MsgID != "A1B2" || o.Seq != 1 || o.Total != 3 || o.Message != `{"fault":"HYD"}` || o.IV != "000102" {
			t.Errorf("%s: %v %+v", prefix, ok, o)
		}
	}
}

func TestOHMARepeatedFirstBlock(t *testing.T) {
	whole := ohmaText(t, "/O2.OHMA", `{"version":"1","message":"OK"}`)
	// The first block repeated by the sender: "/O2.OHMAabcd/O2.OHMAabcd...".
	o, ok := ParseOHMA(whole[:12] + whole)
	if !ok || o.Err != "" || o.Message != "OK" {
		t.Fatalf("%v %+v", ok, o)
	}
}

func TestOHMAErrorsAndNotOHMA(t *testing.T) {
	for _, s := range []string{"", "HELLO", "OHMA", "OHMA!!!!", "/RTNBOCR.XXXX"} {
		if o, ok := ParseOHMA(s); ok {
			t.Errorf("%q read as OHMA: %+v", s, o)
		}
	}
	if o, ok := ParseOHMA("OHMAAAA="); !ok || o.Err != "Message too short" {
		t.Errorf("%+v", o)
	}
	if o, ok := ParseOHMA("OHMA" + base64.StdEncoding.EncodeToString([]byte{0x77, 0, 1, 2})); !ok || o.Err != "Unknown compression algorithm" {
		t.Errorf("%+v", o)
	}
	if o, ok := ParseOHMA(ohmaText(t, "OHMA", "not json")); !ok || o.Err != "Failed to decode message as JSON" || o.Message != "not json" {
		t.Errorf("%+v", o)
	}
	if o, ok := ParseOHMA(ohmaText(t, "OHMA", `{"message":"x"}`)); !ok || o.Err != "Unexpected JSON structure" {
		t.Errorf("%+v", o)
	}
}

func TestAnalyzeFindsOHMAOnH1Only(t *testing.T) {
	txt := ohmaText(t, "OHMA", `{"version":"1","message":"OK"}`)
	a := Analyze(message.Message{Label: "H1", Text: txt}, "en")
	if a.OHMA == nil || a.OHMA.Message != "OK" {
		t.Fatalf("%+v", a.OHMA)
	}
	if a := Analyze(message.Message{Label: "80", Text: txt}, "en"); a.OHMA != nil {
		t.Fatal("OHMA read on label 80")
	}
	if !strings.HasPrefix(txt, "OHMA") {
		t.Fatal(txt)
	}
}
