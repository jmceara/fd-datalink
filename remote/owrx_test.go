package remote

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/internal/siteaudio"
	"github.com/jmceara/fd-datalink/message"
)

func TestParseLink(t *testing.T) {
	for _, c := range []struct {
		in, ws, mode string
		freq         int64
	}{
		{"https://site.example:8073/#freq=131725000,secondary_mod=acars", "wss://site.example:8073/ws/", "acars", 131725000},
		{"https://site.example:8443/#freq=136975000,mod=nfm,secondary_mod=vdl2,sql=-62", "wss://site.example:8443/ws/", "vdl2", 136975000},
		{"site.example:8073", "wss://site.example:8073/ws/", "", 0},
		{"http://site.example/owrx/index.html", "ws://site.example/owrx/ws/", "", 0},
		{"ws://site.example:8073/ws/#mod=hfdl,freq=8942000", "ws://site.example:8073/ws/", "hfdl", 8942000},
	} {
		l, err := ParseLink(c.in)
		if err != nil || l.WS != c.ws || l.Mode != c.mode || l.FreqHz != c.freq {
			t.Errorf("%s: %+v %v", c.in, l, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "https://user:pw@x/", "https://"} {
		if _, err := ParseLink(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// site is a fake OpenWebRX: it greets, sends its description and lets the test script the rest.
type site struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	seen []string // what the client sent
	run  func(s *site, c *websocket.Conn, n int)
	n    int
}

func newSite(t *testing.T, run func(s *site, c *websocket.Conn, n int)) *site {
	s := &site{t: t, run: run}
	up := websocket.Upgrader{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/" || r.Header.Get("User-Agent") != "fd-datalink/test" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		s.mu.Lock()
		s.n++
		n := s.n
		s.mu.Unlock()
		s.read(c) // hello
		s.read(c) // connection properties
		_ = c.WriteMessage(websocket.TextMessage, []byte("CLIENT DE SERVER server=openwebrx version=v1.2"))
		s.run(s, c, n)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *site) read(c *websocket.Conn) string {
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, d, err := c.ReadMessage()
	if err != nil {
		return ""
	}
	s.mu.Lock()
	s.seen = append(s.seen, string(d))
	s.mu.Unlock()
	return string(d)
}

func (s *site) sent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.seen, "\n")
}

func send(c *websocket.Conn, v ...any) {
	for _, x := range v {
		if str, ok := x.(string); ok {
			_ = c.WriteMessage(websocket.TextMessage, []byte(str))
			continue
		}
		b, _ := json.Marshal(x)
		_ = c.WriteMessage(websocket.TextMessage, b)
	}
}

type m = map[string]any

func hello(c *websocket.Conn, center float64, compression string) {
	send(c, m{"type": "modes", "value": []m{{"modulation": "am"}, {"modulation": "acars", "underlying": []string{"am"}}}},
		m{"type": "config", "value": m{"center_freq": center, "samp_rate": 2_400_000, "sdr_id": "r", "profile_id": "air", "audio_compression": compression}},
		m{"type": "profiles", "value": []m{{"id": "r|air", "name": "Airband 130.6-132.9 MHz"}, {"id": "r|ham", "name": "2 m 144-146 MHz"}}})
}

type watch struct {
	mu     sync.Mutex
	states []State
	msgs   []message.Message
}

func (w *watch) kinds() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, s := range w.states {
		out = append(out, s.Kind)
	}
	return strings.Join(out, " ")
}

func (w *watch) last() State {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.states[len(w.states)-1]
}

func config(t *testing.T, s *site, w *watch, freq int64) Config {
	l, err := ParseLink(s.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return Config{Link: l, FreqHz: freq, Mode: "acars", SiteDecodes: true, UserAgent: "fd-datalink/test",
		Delays: []time.Duration{time.Second, 2 * time.Second},
		Sleep:  func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		OnState: func(st State) {
			w.mu.Lock()
			w.states = append(w.states, st)
			w.mu.Unlock()
		},
		OnMessage: func(msg message.Message) {
			w.mu.Lock()
			w.msgs = append(w.msgs, msg)
			w.mu.Unlock()
		}}
}

func run(t *testing.T, c Config) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	NewClient(c).Run(ctx)
	if ctx.Err() != nil {
		t.Fatal("the session did not end by itself")
	}
}

func TestSiteDecodedMessagesAndSessionLimit(t *testing.T) {
	var now time.Time = time.Unix(10_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	got := make(chan struct{})
	s := newSite(t, func(s *site, c *websocket.Conn, _ int) {
		send(c, m{"type": "receiver_details", "value": m{"session_timeout": 3600}})
		hello(c, 131_500_000, "none")
		s.read(c) // dspcontrol
		s.read(c) // start
		send(c, m{"type": "secondary_demod", "value": m{"mode": "ACARS", "aircraft": ".PR-XYZ", "flight": "G31234", "type": "Downlink label [H1]", "message": "POS", "timestamp": 1}},
			m{"type": "secondary_demod", "value": "a status line"}, m{"type": "secondary_demod", "value": m{"decoder": "idle"}})
		<-got
		mu.Lock()
		now = now.Add(time.Hour)
		mu.Unlock()
		send(c, m{"type": "smeter", "value": 1})
		s.read(c)
	})
	w := &watch{}
	c := config(t, s, w, 131_725_000)
	c.Now = clock
	onMsg := c.OnMessage
	c.OnMessage = func(msg message.Message) { onMsg(msg); close(got) }
	run(t, c)
	if len(w.msgs) != 1 || w.msgs[0].Registration != "PR-XYZ" || w.msgs[0].Label != "H1" || w.msgs[0].Origin != message.OriginRemote ||
		w.msgs[0].FreqHz != 131_725_000 || w.msgs[0].Station != c.Link.Host {
		t.Fatalf("%+v", w.msgs)
	}
	if w.kinds() != "connecting receiving session_end" {
		t.Fatalf("states %q", w.kinds())
	}
	sent := s.sent()
	for _, want := range []string{"client=fd-datalink", `"secondary_mod":"acars"`, `"offset_freq":225000`, `"action":"start"`} {
		if !strings.Contains(sent, want) {
			t.Errorf("never sent %s in\n%s", want, sent)
		}
	}
	if strings.Contains(sent, "selectprofile") {
		t.Error("the band already covered the frequency")
	}
}

func TestProfileChangeNeedsTheOperator(t *testing.T) {
	script := func(s *site, c *websocket.Conn, _ int) {
		hello(c, 145_000_000, "none")
		if got := s.read(c); strings.Contains(got, "selectprofile") {
			send(c, m{"type": "config", "value": m{"center_freq": 131_500_000, "profile_id": "air"}})
			s.read(c)
			s.read(c)
			send(c, m{"type": "config", "value": m{"center_freq": 145_000_000, "profile_id": "ham"}}) // somebody else
			s.read(c)
		}
	}
	s := newSite(t, script)
	w := &watch{}
	run(t, config(t, s, w, 131_725_000))
	if w.kinds() != "connecting need_confirm" || w.last().Wanted.ID != "r|air" || strings.Contains(s.sent(), "selectprofile") {
		t.Fatalf("states %q, wanted %+v, sent %s", w.kinds(), w.last().Wanted, s.sent())
	}
	// Confirmed: it switches, listens, and does not move the receiver back when somebody else takes it.
	s = newSite(t, script)
	w = &watch{}
	c := config(t, s, w, 131_725_000)
	c.AllowProfile = "r|air"
	run(t, c)
	if w.kinds() != "connecting receiving retuned_away" || strings.Count(s.sent(), "selectprofile") != 1 {
		t.Fatalf("states %q, sent %s", w.kinds(), s.sent())
	}
}

func TestBackoffNoDecoderAndNoProfileEndTheSession(t *testing.T) {
	for _, c := range []struct {
		name, want, mode string
		freq             int64
		script           func(*site, *websocket.Conn, int)
	}{
		{"full", StateFull, "acars", 131_725_000, func(s *site, c *websocket.Conn, _ int) {
			send(c, m{"type": "backoff", "reason": "too many users"})
			s.read(c)
		}},
		{"decoder", StateUnsupported, "vdl2", 136_975_000, func(s *site, c *websocket.Conn, _ int) { hello(c, 137_000_000, "none"); s.read(c) }},
		{"profile", StateNoProfile, "acars", 460_000_000, func(s *site, c *websocket.Conn, _ int) { hello(c, 131_500_000, "none"); s.read(c) }},
	} {
		s := newSite(t, c.script)
		w := &watch{}
		cfg := config(t, s, w, c.freq)
		cfg.Mode = c.mode
		run(t, cfg)
		if w.last().Kind != c.want || s.n != 1 {
			t.Errorf("%s: %q after %d connections", c.name, w.kinds(), s.n)
		}
	}
}

func TestDropsAreRetriedThenGivenUp(t *testing.T) {
	s := newSite(t, func(*site, *websocket.Conn, int) {})
	w := &watch{}
	run(t, config(t, s, w, 131_725_000))
	if w.kinds() != "connecting retrying connecting retrying connecting gave_up" || s.n != 3 {
		t.Fatalf("%q after %d connections", w.kinds(), s.n)
	}
	if w.states[1].RetryIn != time.Second || w.states[3].RetryIn != 2*time.Second {
		t.Fatalf("the waits must grow: %+v", w.states)
	}
}

// The site's AM audio through our decoder, plain and compressed.
func TestSiteAudioIsDecodedByOurReceiver(t *testing.T) {
	bb := siggen.Baseband(siggen.Block{Mode: '2', Addr: ".PR-MHZ", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234HELLO"},
		siggen.Params{Rate: AudioRate, SNRdB: 30, Lead: 3000, Tail: 3000})
	audio := make([]float32, len(bb)&^1)
	for i := range audio {
		audio[i] = float32(math.Hypot(float64(real(bb[i])), float64(imag(bb[i])))) - 1
		audio[i] = min(max(audio[i], -1), 1) * 0.8
	}
	for _, compression := range []string{"none", "adpcm"} {
		var data []byte
		if compression == "adpcm" {
			var e siteaudio.Encoder
			data = e.Encode(nil, audio)
		} else {
			for _, v := range audio {
				x := int16(v * 32767)
				data = append(data, byte(x), byte(x>>8))
			}
		}
		s := newSite(t, func(s *site, c *websocket.Conn, _ int) {
			hello(c, 131_500_000, compression)
			s.read(c)
			s.read(c)
			_ = c.WriteMessage(websocket.BinaryMessage, []byte{1, 9, 9}) // spectrum: not audio
			for i := 0; i < len(data); i += 1500 {
				_ = c.WriteMessage(websocket.BinaryMessage, append([]byte{2}, data[i:min(i+1500, len(data))]...))
			}
			send(c, m{"type": "backoff", "reason": "end of test"})
			s.read(c)
		})
		var frames []string
		d, err := phy.New(phy.Config{SampleRate: AudioRate, OnFrame: func(f *phy.Frame) { frames = append(frames, string(f.Text)) }})
		if err != nil {
			t.Fatal(err)
		}
		w := &watch{}
		c := config(t, s, w, 131_725_000)
		c.SiteDecodes = false
		c.OnAudio = func(a []float32, _ time.Time) { d.ProcessAudio(a) }
		run(t, c)
		if len(frames) != 1 || !strings.Contains(frames[0], "HELLO") {
			t.Fatalf("%s: decoded %q (%s)", compression, frames, w.kinds())
		}
		if strings.Contains(s.sent(), "secondary_mod") {
			t.Error("the site's decoder must not be asked for")
		}
	}
}
