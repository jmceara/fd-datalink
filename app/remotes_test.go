package app

import (
	"context"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/iqfile"
)

func fakeSite(t *testing.T) *httptest.Server {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		send := func(s string) { _ = c.WriteMessage(websocket.TextMessage, []byte(s)) }
		read := func() { _, _, _ = c.ReadMessage() }
		read()
		read()
		send(`CLIENT DE SERVER server=openwebrx`)
		send(`{"type":"config","value":{"center_freq":131500000,"samp_rate":2400000,"profile_id":"r|a"}}`)
		send(`{"type":"profiles","value":[{"id":"r|a","name":"Air 130-133 MHz"}]}`)
		read()
		read()
		send(`{"type":"secondary_demod","value":{"aircraft":"PR-SITE","label":"H1","message":"FROM THE SITE"}}`)
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func until(t *testing.T, what string, f func() (string, bool)) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		got, ok := f()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened: %s", what, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Both kinds of remote receiver end to end: the messages a site decoded, and an IQ stream through our decoder,
// each with its site as the source; a second entry for the same site waits; a restart opens a new session.
func TestRemoteReceiversDeliverMessages(t *testing.T) {
	site := fakeSite(t)
	rec := writeRecording(t, testtmp.Dir(t))
	c := config.Default()
	c.Web.Auth.Enabled = false
	c.Remotes = []config.Remote{
		{ID: "web", Type: "openwebrx", URL: site.URL, Mode: "acars", FreqHz: 131_725_000, Decode: "site", Enabled: true},
		{ID: "web2", Type: "openwebrx", URL: site.URL, Mode: "acars", FreqHz: 131_550_000, Decode: "site", Enabled: true},
		{ID: "iq", Type: "spyserver", URL: "spy.example:5555", Mode: "acars", FreqHz: 131_460_000, Decode: "ours", Enabled: true},
	}
	m, err := config.Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(x *config.Config) error { *x = *c; return nil }); err != nil {
		t.Fatal(err)
	}
	opens := make(chan struct{}, 16)
	r, err := New(Options{Config: m, Logf: t.Logf, RemoteDelays: []time.Duration{},
		OpenRemote: func(context.Context, config.Remote) (driver.Device, int, error) {
			opens <- struct{}{}
			d, err := iqfile.Open(iqfile.Options{Path: rec, Realtime: true})
			return d, 48000, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	defer r.Close()
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	host := strings.TrimPrefix(site.URL, "http://")
	until(t, "the two messages", func() (string, bool) {
		b := get(t, srv.URL+"/api/messages")
		return b, strings.Contains(b, `"registration":"PR-SITE"`) && strings.Contains(b, `"registration":"PR-MHZ"`) &&
			strings.Contains(b, `"station":"`+host+`"`) && strings.Contains(b, `"station":"spy.example:5555"`)
	})
	var list struct {
		Items []struct {
			ID       string `json:"id"`
			State    string `json:"state"`
			Messages int    `json:"messages_today"`
		} `json:"items"`
	}
	until(t, "the states", func() (string, bool) {
		b := get(t, srv.URL+"/api/remotes")
		if err := json.Unmarshal([]byte(b), &list); err != nil || len(list.Items) != 3 {
			return b, false
		}
		return b, list.Items[0].State == "receiving" && list.Items[0].Messages == 1 && list.Items[1].State == "other_session" &&
			list.Items[2].State == "gave_up" && list.Items[2].Messages == 1
	})
	<-opens
	resp, err := http.Post(srv.URL+"/api/remotes/iq/restart", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("restart: %v %+v", err, resp)
	}
	select {
	case <-opens:
	case <-time.After(10 * time.Second):
		t.Fatal("the restart opened nothing")
	}
	if resp, _ := http.Post(srv.URL+"/api/remotes/nope/restart", "application/json", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown entry: %d", resp.StatusCode)
	}
}

func TestPublicListIsAskedOnlyWhenTurnedOn(t *testing.T) {
	asked := 0
	dir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		_, _ = w.Write([]byte(`{"servers":[{"online":true,"maxClients":1,"streamingHost":"a.example","streamingPort":5555,"maximumFrequency":1700000000,"fullControlAllowed":true}]}`))
	}))
	defer dir.Close()
	r, err := New(Options{DirectoryURL: dir.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	if b := get(t, srv.URL+"/api/remotes/directory?freq_hz=131550000"); !strings.Contains(b, "list_off") || asked != 0 {
		t.Fatalf("off: %s, %d requests", b, asked)
	}
	if _, err := r.Config().Update(func(c *config.Config) error { c.PublicList = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if b := get(t, srv.URL+"/api/remotes/directory?freq_hz=131550000"); !strings.Contains(b, "a.example:5555") || asked != 1 {
		t.Fatalf("on: %s", b)
	}
	if b := get(t, srv.URL+"/api/remotes/directory"); !strings.Contains(b, "bad_frequency") {
		t.Fatalf("no frequency: %s", b)
	}
}

func TestNarrowRate(t *testing.T) {
	for _, c := range []struct {
		rates []int
		want  int
	}{
		{[]int{2400000, 1200000, 600000, 300000, 150000, 75000, 37500}, 300000},
		{[]int{768000, 384000, 192000, 96000, 48000, 24000}, 48000},
		{[]int{2048000, 1024000, 512000, 256000, 128000, 64000, 32000}, 64000},
		{[]int{24000}, 0},
	} {
		if got := narrowRate(c.rates); got != c.want {
			t.Errorf("%v: %d, want %d", c.rates, got, c.want)
		}
	}
}
