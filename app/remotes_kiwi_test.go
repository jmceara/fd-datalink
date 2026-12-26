package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/internal/hfdlvec"
)

// fakeKiwi is a KiwiSDR that streams iq once a session is tuned to kHz; its sample clock is a little fast.
func fakeKiwi(t *testing.T, kHz string, iq []complex64) *httptest.Server {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		var cmds string
		wait := func(what string) bool {
			for !strings.Contains(cmds, what) {
				_, b, err := c.ReadMessage()
				if err != nil {
					return false
				}
				cmds += string(b) + "\n"
			}
			return true
		}
		if !wait("SET auth t=kiwi") {
			return
		}
		_ = c.WriteMessage(websocket.BinaryMessage, []byte("MSG badp=0"))
		_ = c.WriteMessage(websocket.BinaryMessage, []byte("MSG audio_init=0 audio_rate=12000 sample_rate=12001.135"))
		if !wait("SET AR OK") {
			return
		}
		if !strings.Contains(cmds, "SET mod=iq ") || !strings.Contains(cmds, "freq="+kHz+"\n") || !strings.Contains(cmds, "SET compression=0") {
			t.Errorf("commands before the stream:\n%s", cmds)
		}
		for seq := uint32(0); len(iq) >= 512; seq++ {
			p := append([]byte("SND"), 0x08)
			p = binary.LittleEndian.AppendUint32(p, seq)
			p = append(p, make([]byte, 2+10)...)
			for _, v := range iq[:512] {
				p = binary.BigEndian.AppendUint16(p, uint16(int16(real(v)*8000)))
				p = binary.BigEndian.AppendUint16(p, uint16(int16(imag(v)*8000)))
			}
			iq = iq[512:]
			if c.WriteMessage(websocket.BinaryMessage, p) != nil {
				return
			}
		}
		wait("the end") // until the client closes
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestKiwiRemoteDecodesHFDL takes HFDL bursts from a KiwiSDR to messages: the session is tuned to the carrier,
// 1440 Hz above the channel, and its clock is corrected on the way.
func TestKiwiRemoteDecodesHFDL(t *testing.T) {
	var vs []hfdlvec.Vector
	for _, v := range hfdlvec.Catalogue() {
		if v.Name == "logon-confirm" || v.Name == "acars-down" || v.Name == "performance" {
			vs = append(vs, v)
		}
	}
	iq, err := hfdlvec.Render(vs, 12001.135, 0, 25, 6000)
	if err != nil {
		t.Fatal(err)
	}
	// the first block of a stream is not decoded; the last samples only fill the last frame
	iq = append(append(make([]complex64, 1024), iq...), make([]complex64, 12000)...)
	kiwi := fakeKiwi(t, "8928.440", iq)
	c := config.Default()
	c.Web.Auth.Enabled = false
	c.Remotes = []config.Remote{{ID: "k", Type: "kiwisdr", URL: kiwi.URL, Mode: "hfdl", FreqHz: 8_927_000, Decode: "ours", Enabled: true}}
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(x *config.Config) error { *x = *c; return nil }); err != nil {
		t.Fatal(err)
	}
	r, err := New(Options{Config: m, Logf: t.Logf, RemoteDelays: []time.Duration{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	defer r.Close()
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	until(t, "the messages", func() (string, bool) {
		b := get(t, srv.URL+"/api/messages")
		return b, strings.Contains(b, `"label":"`+hfdlvec.ACARSDown.Label+`"`) && strings.Contains(b, "Performance") &&
			strings.Contains(b, `"station":"`+kiwi.URL+`"`)
	})
	var list struct {
		Items []struct {
			State string `json:"state"`
		} `json:"items"`
	}
	b := get(t, srv.URL+"/api/remotes")
	if err := json.Unmarshal([]byte(b), &list); err != nil || len(list.Items) != 1 || list.Items[0].State != "receiving" {
		t.Errorf("state: %s", b)
	}
}
