package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/internal/siteaudio"
	"github.com/jmceara/fd-datalink/message"
)

// AudioRate is the rate of the audio asked from a site.
const AudioRate = 12000

// State kinds of a remote receiver.
const (
	StateConnecting  = "connecting"
	StateReceiving   = "receiving"
	StateRetrying    = "retrying"
	StateFull        = "full"         // the site refused: no room (ended)
	StateSessionEnd  = "session_end"  // the site's time limit was reached (ended)
	StateNeedConfirm = "need_confirm" // another profile is needed: the operator decides (ended)
	StateRetuned     = "retuned_away" // another listener moved the band away (ended)
	StateUnsupported = "no_decoder"   // the site has no decoder for this mode (ended)
	StateNoProfile   = "no_profile"   // no profile of the site covers the frequency (ended)
	StateGaveUp      = "gave_up"      // too many failed attempts (ended)
	StateError       = "error"        // the site reported a fault (still connected)
	StateStopped     = "stopped"
)

// Profile is one band a site offers; ID is "<receiver>|<profile>".
type Profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// State is what is known about a remote receiver.
type State struct {
	Kind string
	// Detail is the reason in the site's words, or the error.
	Detail string
	// RetryIn is the wait before the next attempt (retrying).
	RetryIn time.Duration
	// Ends is when the site's session limit runs out (zero: none known).
	Ends time.Time
	// Profiles are the bands the site offers; Wanted is the one that needs the operator's confirmation.
	Profiles []Profile
	Wanted   Profile
}

// Config configures a Client.
type Config struct {
	Link   Link
	FreqHz int64
	// Mode is "acars", "vdl2" or "hfdl".
	Mode string
	// SiteDecodes takes the messages the site decodes; otherwise the AM audio is handed to OnAudio.
	SiteDecodes bool
	// Profile is the band the operator chose ("" = the one in use if it covers the frequency, else a suggestion).
	Profile string
	// AllowProfile is the profile the operator confirmed switching to. No other switch is ever made.
	AllowProfile string
	// UserAgent identifies this program to the site.
	UserAgent string

	OnState   func(State)
	OnMessage func(message.Message)
	// OnAudio receives mono audio at AudioRate; the slice is only valid during the call.
	OnAudio func([]float32, time.Time)

	// Delays are the waits between attempts (default 3, 8, 15, 30, 60, 60 s); after len(Delays) failures in a row
	// the client gives up.
	Delays []time.Duration
	// ReadTimeout without any frame means the link is lost (default 30 s); SelectTimeout bounds the wait for the
	// site to change profile (default 12 s).
	ReadTimeout   time.Duration
	SelectTimeout time.Duration
	// Dialer, Now and Sleep are test seams.
	Dialer *websocket.Dialer
	Now    func() time.Time
	Sleep  func(context.Context, time.Duration) error
}

// DefaultDelays are the growing waits between attempts.
var DefaultDelays = []time.Duration{3 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, time.Minute}

// stableAfter is how long a session must run for the failure count to start again.
const stableAfter = time.Minute

// Client is one session with one site.
type Client struct {
	c Config
}

// NewClient returns a client; Run connects.
func NewClient(c Config) *Client {
	if c.Delays == nil {
		c.Delays = DefaultDelays
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = 30 * time.Second
	}
	if c.SelectTimeout <= 0 {
		c.SelectTimeout = 12 * time.Second
	}
	if c.Dialer == nil {
		c.Dialer = &websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 15 * time.Second}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Sleep == nil {
		c.Sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	if c.OnState == nil {
		c.OnState = func(State) {}
	}
	return &Client{c: c}
}

// end is the reason a session stopped for good.
type end struct{ s State }

func (e *end) Error() string { return e.s.Kind + ": " + e.s.Detail }

// Run keeps a session with the site until ctx ends or the session ends for a reason that calls for the operator:
// the last state reported says which. A dropped connection is retried with growing waits.
func (cl *Client) Run(ctx context.Context) {
	failures := 0
	for ctx.Err() == nil {
		cl.c.OnState(State{Kind: StateConnecting})
		started := cl.c.Now()
		err := cl.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if e, ok := err.(*end); ok {
			cl.c.OnState(e.s)
			return
		}
		if cl.c.Now().Sub(started) >= stableAfter {
			failures = 0
		}
		if failures >= len(cl.c.Delays) {
			cl.c.OnState(State{Kind: StateGaveUp, Detail: err.Error()})
			return
		}
		wait := cl.c.Delays[failures]
		failures++
		cl.c.OnState(State{Kind: StateRetrying, Detail: err.Error(), RetryIn: wait})
		if cl.c.Sleep(ctx, wait) != nil {
			break
		}
	}
	cl.c.OnState(State{Kind: StateStopped})
}

type siteConfig struct {
	CenterFreq       *float64 `json:"center_freq"`
	SampleRate       *float64 `json:"samp_rate"`
	ProfileID        *string  `json:"profile_id"`
	SDRID            *string  `json:"sdr_id"`
	AudioCompression *string  `json:"audio_compression"`
	SessionTimeout   *float64 `json:"session_timeout"`
}

type siteMode struct {
	Modulation string `json:"modulation"`
	Bandpass   *struct {
		Low  float64 `json:"low_cut"`
		High float64 `json:"high_cut"`
	} `json:"bandpass"`
	Underlying []string `json:"underlying"`
}

// session is the state of one connection.
type session struct {
	cl   *Client
	conn *websocket.Conn

	hello      bool
	center     float64
	rate       float64
	profileID  string
	compressed bool
	profiles   []Profile
	modes      []siteMode
	asked      bool
	askedAt    time.Time
	started    bool
	ends       time.Time

	adpcm siteaudio.Decoder
	buf   []float32
}

func (cl *Client) session(ctx context.Context) error {
	h := http.Header{}
	if cl.c.UserAgent != "" {
		h.Set("User-Agent", cl.c.UserAgent)
	}
	conn, resp, err := cl.c.Dialer.DialContext(ctx, cl.c.Link.WS, h)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(1 << 20)
	s := &session{cl: cl, conn: conn}
	if err := s.send("SERVER DE CLIENT client=fd-datalink type=receiver"); err != nil {
		return err
	}
	if err := s.json(map[string]any{"type": "connectionproperties", "params": map[string]any{"output_rate": AudioRate, "hd_output_rate": 48000}}); err != nil {
		return err
	}
	for {
		_ = conn.SetReadDeadline(time.Now().Add(cl.c.ReadTimeout))
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("connection lost: %w", err)
		}
		now := cl.c.Now()
		if !s.ends.IsZero() && !now.Before(s.ends) {
			return &end{State{Kind: StateSessionEnd, Ends: s.ends}}
		}
		if s.asked && !s.started && now.Sub(s.askedAt) > cl.c.SelectTimeout {
			return &end{State{Kind: StateNoProfile, Detail: "the receiver did not move to the profile asked for", Profiles: s.profiles}}
		}
		switch kind {
		case websocket.BinaryMessage:
			s.audio(data, now)
		case websocket.TextMessage:
			if len(data) == 0 || data[0] != '{' {
				if strings.Contains(strings.ToLower(string(data)), "openwebrx") {
					s.hello = true
				}
				continue
			}
			if err := s.handle(data, now); err != nil {
				return err
			}
		}
	}
}

func (s *session) send(text string) error {
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.TextMessage, []byte(text))
}

func (s *session) json(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.send(string(b))
}

func (s *session) audio(data []byte, now time.Time) {
	if len(data) < 2 || data[0] != 2 || !s.started || s.cl.c.SiteDecodes || s.cl.c.OnAudio == nil {
		return // 1 and 3 are the site's spectrum, 4 is wide audio
	}
	if s.compressed {
		s.buf = s.adpcm.Decode(s.buf[:0], data[1:])
	} else {
		s.buf = siteaudio.PCM(s.buf[:0], data[1:])
	}
	if len(s.buf) > 0 {
		s.cl.c.OnAudio(s.buf, now)
	}
}

func (s *session) handle(data []byte, now time.Time) error {
	var m struct {
		Type   string          `json:"type"`
		Value  json.RawMessage `json:"value"`
		Reason string          `json:"reason"`
	}
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	switch m.Type {
	case "receiver_details":
		s.hello = true
		var d siteConfig
		if json.Unmarshal(m.Value, &d) == nil {
			s.limit(d.SessionTimeout, now)
		}
	case "profiles":
		var p []Profile
		if json.Unmarshal(m.Value, &p) != nil {
			return nil
		}
		s.profiles = p
		return s.plan(now)
	case "modes":
		_ = json.Unmarshal(m.Value, &s.modes)
	case "config":
		var c siteConfig
		if json.Unmarshal(m.Value, &c) != nil {
			return nil
		}
		return s.config(c, now)
	case "secondary_demod":
		if s.started && s.cl.c.SiteDecodes && s.cl.c.OnMessage != nil {
			if msg, ok := siteMessage(m.Value, s.cl.c.Mode, s.cl.c.Link.Host, s.cl.c.FreqHz, now); ok {
				s.cl.c.OnMessage(msg)
			}
		}
	case "backoff":
		return &end{State{Kind: StateFull, Detail: clip(m.Reason)}}
	case "sdr_error", "demodulator_error":
		var text string
		_ = json.Unmarshal(m.Value, &text)
		s.cl.c.OnState(State{Kind: StateError, Detail: clip(text), Profiles: s.profiles, Ends: s.ends})
	}
	return nil
}

func clip(s string) string {
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func (s *session) limit(seconds *float64, now time.Time) {
	if seconds != nil && *seconds > 0 && *seconds < 1e7 && s.ends.IsZero() {
		s.ends = now.Add(time.Duration(*seconds * float64(time.Second)))
	}
}

func (s *session) config(c siteConfig, now time.Time) error {
	before := s.center
	if c.CenterFreq != nil {
		s.center = *c.CenterFreq
	}
	if c.SampleRate != nil {
		s.rate = *c.SampleRate
	}
	if c.ProfileID != nil {
		s.profileID = *c.ProfileID
		if c.SDRID != nil && !strings.Contains(s.profileID, "|") {
			s.profileID = *c.SDRID + "|" + s.profileID
		}
	}
	if c.AudioCompression != nil {
		s.compressed = *c.AudioCompression == "adpcm"
	}
	s.limit(c.SessionTimeout, now)
	if !s.started {
		return s.plan(now)
	}
	if s.center != before {
		// Another listener moved the receiver. Follow only if the frequency is still inside; never move it back.
		if !s.covers() {
			return &end{State{Kind: StateRetuned, Profiles: s.profiles}}
		}
		return s.tune()
	}
	return nil
}

func (s *session) covers() bool {
	if s.center == 0 || s.rate == 0 {
		return false
	}
	d := float64(s.cl.c.FreqHz) - s.center
	if d < 0 {
		d = -d
	}
	return d < s.rate/2-6000
}

// onProfile says whether the profile in use is id.
func (s *session) onProfile(id string) bool {
	return id != "" && (id == s.profileID || strings.HasSuffix(id, "|"+s.profileID))
}

// plan decides, as soon as the site said enough, to listen on the band in use or to ask for another one.
func (s *session) plan(now time.Time) error {
	if s.started || len(s.profiles) == 0 || s.center == 0 || s.rate == 0 {
		return nil
	}
	c := &s.cl.c
	if c.SiteDecodes && len(s.modes) > 0 {
		found := false
		for _, m := range s.modes {
			found = found || m.Modulation == c.Mode
		}
		if !found {
			return &end{State{Kind: StateUnsupported, Profiles: s.profiles}}
		}
	}
	var chosen *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == c.Profile {
			chosen = &s.profiles[i]
		}
	}
	if chosen != nil && !s.onProfile(chosen.ID) {
		return s.selectProfile(*chosen, now)
	}
	if s.covers() {
		return s.tune()
	}
	if s.asked {
		return nil // waiting for the site to move
	}
	if chosen == nil {
		if p, ok := suggest(s.profiles, c.Mode, c.FreqHz); ok {
			return s.selectProfile(p, now)
		}
	}
	return &end{State{Kind: StateNoProfile, Profiles: s.profiles}}
}

// selectProfile asks for another band, only the one the operator confirmed: a profile change moves the receiver
// for everybody listening to it.
func (s *session) selectProfile(p Profile, now time.Time) error {
	if s.asked {
		return nil
	}
	if s.cl.c.AllowProfile != p.ID {
		return &end{State{Kind: StateNeedConfirm, Wanted: p, Profiles: s.profiles}}
	}
	s.asked, s.askedAt = true, now
	return s.json(map[string]any{"type": "selectprofile", "params": map[string]any{"profile": p.ID}})
}

func (s *session) tune() error {
	c := &s.cl.c
	mod, low, high := "am", -6000.0, 6000.0
	params := map[string]any{"offset_freq": float64(c.FreqHz) - s.center, "squelch_level": -150}
	if c.SiteDecodes {
		switch c.Mode {
		case "vdl2":
			mod, low, high = "nfm", -12500, 12500
		case "hfdl":
			mod, low, high = "usb", 0, 3000
		}
		for _, m := range s.modes {
			if m.Modulation != c.Mode {
				continue
			}
			if m.Bandpass != nil {
				low, high = m.Bandpass.Low, m.Bandpass.High
			}
			if len(m.Underlying) > 0 {
				mod = m.Underlying[0]
			}
		}
		params["secondary_mod"] = c.Mode
	}
	params["mod"], params["low_cut"], params["high_cut"] = mod, low, high
	if err := s.json(map[string]any{"type": "dspcontrol", "params": params}); err != nil {
		return err
	}
	if !s.started {
		if err := s.json(map[string]any{"type": "dspcontrol", "action": "start"}); err != nil {
			return err
		}
		s.started = true
	}
	c.OnState(State{Kind: StateReceiving, Profiles: s.profiles, Ends: s.ends})
	return nil
}

var nameRange = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*-\s*(\d+(?:\.\d+)?)\s*([mgk])hz`)

// suggest picks, by its name, the profile most likely to cover the frequency.
func suggest(profiles []Profile, mode string, freqHz int64) (Profile, bool) {
	var best Profile
	score := 0
	mhz := float64(freqHz) / 1e6
	for _, p := range profiles {
		n := 0
		if m := nameRange.FindStringSubmatch(strings.ReplaceAll(p.Name, ",", ".")); m != nil {
			lo, _ := strconv.ParseFloat(m[1], 64)
			hi, _ := strconv.ParseFloat(m[2], 64)
			k := map[string]float64{"m": 1, "g": 1000, "k": 0.001}[strings.ToLower(m[3])]
			if mhz >= lo*k && mhz <= hi*k {
				n = 10
			}
		}
		low := strings.ToLower(p.Name)
		if strings.Contains(low, mode) {
			n += 6
		} else if n > 0 && (strings.Contains(low, "air") || strings.Contains(low, "aero") || strings.Contains(low, "avia")) {
			n += 2
		}
		if n > score {
			best, score = p, n
		}
	}
	return best, score > 0
}
