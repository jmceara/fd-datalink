package remote

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/cmplx"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/kiwisdr"
)

// fakeKiwi is a receiver that answers the session like a KiwiSDR: its settings, then sound messages in IQ with a
// tone toneHz above the centre at rate samples/s.
type fakeKiwi struct {
	nominal      string // audio_rate, "12000" when empty
	rate, toneHz float64
	busy, locked bool
	mu           sync.Mutex
	got          []string
}

func (f *fakeKiwi) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

func (f *fakeKiwi) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/SND") {
		http.NotFound(w, r)
		return
	}
	up := websocket.Upgrader{}
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	msg := func(s string) { c.WriteMessage(websocket.BinaryMessage, append([]byte("MSG "), s...)) }
	_, auth, err := c.ReadMessage() // a KiwiSDR answers once the session said who it is
	if err != nil {
		return
	}
	f.mu.Lock()
	f.got = append(f.got, string(auth))
	f.mu.Unlock()
	if f.busy {
		msg("too_busy=4")
		for err == nil {
			_, _, err = c.ReadMessage() // until the client closes
		}
		return
	}
	if f.locked {
		msg("badp=1")
		for err == nil {
			_, _, err = c.ReadMessage()
		}
		return
	}
	msg("badp=0")
	msg("version_maj=1 version_min=600")
	msg("audio_rate=" + cmp.Or(f.nominal, "12000"))
	msg("sample_rate=" + strconv.FormatFloat(f.rate, 'f', 3, 64))
	tuned, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		once := sync.Once{}
		for {
			_, b, err := c.ReadMessage()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.got = append(f.got, string(b))
			f.mu.Unlock()
			if strings.HasPrefix(string(b), "SET mod=iq") {
				once.Do(func() { close(tuned) })
			}
		}
	}()
	select {
	case <-tuned:
	case <-time.After(5 * time.Second):
		return
	}
	var ph float64
	for seq := uint32(0); seq < 20; seq++ {
		p := make([]byte, 0, 20+4*512)
		p = append(p, "SND"...)
		p = append(p, 0x08) // I and Q
		p = binary.LittleEndian.AppendUint32(p, seq)
		p = append(p, 0, 0)
		p = append(p, make([]byte, 10)...)
		for i := 0; i < 512; i++ {
			v := cmplx.Exp(complex(0, ph))
			ph += 2 * math.Pi * f.toneHz / f.rate
			p = binary.BigEndian.AppendUint16(p, uint16(int16(real(v)*16000)))
			p = binary.BigEndian.AppendUint16(p, uint16(int16(imag(v)*16000)))
		}
		if c.WriteMessage(websocket.BinaryMessage, p) != nil {
			return
		}
	}
	<-closed // the client reads the last ones and closes
}

type blockSink struct {
	mu   sync.Mutex
	iq   []complex64
	meta []driver.Block
	got  chan struct{}
	want int
}

func (s *blockSink) Push(b *driver.Block) {
	defer b.Release()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < b.Len(); i++ {
		re := math.Float32frombits(binary.LittleEndian.Uint32(b.Samples[8*i:]))
		im := math.Float32frombits(binary.LittleEndian.Uint32(b.Samples[8*i+4:]))
		s.iq = append(s.iq, complex(re, im))
	}
	s.meta = append(s.meta, driver.Block{Center: b.Center, Rate: b.Rate, Format: b.Format, Seq: b.Seq, Retuned: b.Retuned})
	if len(s.iq) >= s.want && s.got != nil {
		close(s.got)
		s.got = nil
	}
}

// TestKiwiStreamsIQAtTheChannelRate opens a session, tunes it and reads the IQ: the receiver's odd rate comes out
// at KiwiRate with the tone at its frequency, and the session asked for IQ without compression. Also over TLS, and
// from a receiver in its 20.25 kHz mode.
func TestKiwiStreamsIQAtTheChannelRate(t *testing.T) {
	for _, c := range []struct {
		name string
		kiwi *fakeKiwi
		tls  bool
		cmds []string
	}{
		{"12 kHz", &fakeKiwi{rate: 12001.135, toneHz: 1000}, false, []string{"SET AR OK in=12000", "freq=8928.440"}},
		{"12 kHz, clock far off", &fakeKiwi{rate: 12011, toneHz: 1000}, false, nil},
		{"TLS", &fakeKiwi{rate: 12001.135, toneHz: -1200}, true, nil},
		{"20.25 kHz", &fakeKiwi{nominal: "20250", rate: 20251.9, toneHz: 1000}, false, []string{"SET AR OK in=20250"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := KiwiOptions{Ident: "fd-datalink"}
			var srv *httptest.Server
			if c.tls {
				srv = httptest.NewTLSServer(c.kiwi)
				o.tls = srv.Client().Transport.(*http.Transport).TLSClientConfig
			} else {
				srv = httptest.NewServer(c.kiwi)
			}
			defer srv.Close()
			o.Addr = srv.URL
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			k, err := OpenKiwi(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			if err := k.SetCenter(8_928_440); err != nil {
				t.Fatal(err)
			}
			s := &blockSink{got: make(chan struct{}), want: 5500}
			done := s.got
			if err := k.Start(ctx, s); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("no samples")
			}
			s.mu.Lock()
			iq, meta := append([]complex64(nil), s.iq...), append([]driver.Block(nil), s.meta...)
			s.mu.Unlock()
			for i, m := range meta {
				if m.Center != 8_928_440 || m.Rate != KiwiRate || m.Format != driver.FormatCF32 || m.Seq != uint64(i) || m.Retuned != (i == 0) {
					t.Fatalf("block %d: %+v", i, m)
				}
			}
			// against a perfect tone at KiwiRate: the rate conversion keeps the frequency and adds little noise
			iq = iq[200:]
			var sum complex128
			var pow float64
			for i, v := range iq {
				sum += complex128(v) * cmplx.Exp(complex(0, -2*math.Pi*c.kiwi.toneHz*float64(i)/KiwiRate))
				pow += real(complex128(v) * cmplx.Conj(complex128(v)))
			}
			tone := cmplx.Abs(sum) * cmplx.Abs(sum) / float64(len(iq))
			if db := 10 * math.Log10((pow-tone)/tone); db > -40 {
				t.Errorf("what is not the tone is at %.1f dB", db)
			}
			cmds := strings.Join(c.kiwi.commands(), "\n")
			for _, want := range append(c.cmds, "SET auth t=kiwi p=", "SET ident_user=fd-datalink", "SET compression=0", "SET mod=iq ") {
				if !strings.Contains(cmds, want) {
					t.Errorf("never sent %q:\n%s", want, cmds)
				}
			}
		})
	}
}

// TestKiwiRefusals: a receiver with every session taken is busy; one that wants a password says so.
func TestKiwiRefusals(t *testing.T) {
	for _, c := range []struct {
		kiwi *fakeKiwi
		want error
	}{{&fakeKiwi{busy: true}, driver.ErrBusy}, {&fakeKiwi{locked: true}, kiwisdr.ErrPassword}} {
		srv := httptest.NewServer(c.kiwi)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if _, err := OpenKiwi(ctx, KiwiOptions{Addr: srv.URL}); !errors.Is(err, c.want) {
			t.Errorf("%v, want %v", err, c.want)
		}
		cancel()
		srv.Close()
	}
}

func TestKiwiAddr(t *testing.T) {
	for in, want := range map[string]string{
		"kiwi.example:8073":          "kiwi.example:8073",
		"kiwi.example":               "kiwi.example:8073",
		"http://kiwi.example:8074/":  "kiwi.example:8074",
		"http://k.proxy.example":     "k.proxy.example:80",
		"http://10.0.0.5:8073/#f=1k": "10.0.0.5:8073",
		"http://[2001:db8::1]:8073/": "[2001:db8::1]:8073",
		"https://kiwi.example/":      "kiwi.example:443 tls",
		"https://kiwi.example:8443/": "kiwi.example:8443 tls",
	} {
		got, secure, err := kiwiAddr(in)
		if secure {
			got += " tls"
		}
		if err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "http://", ":8073"} {
		if got, _, err := kiwiAddr(in); err == nil {
			t.Errorf("%q accepted as %s", in, got)
		}
	}
}
