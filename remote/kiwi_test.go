package remote

import (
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
)

// fakeKiwi is a receiver that answers the session like a KiwiSDR: its settings, then sound messages in IQ with a
// tone toneHz above the centre at rate samples/s.
type fakeKiwi struct {
	rate, toneHz float64
	busy         bool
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
	msg("version_maj=1 version_min=600")
	msg("audio_rate=12000")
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
		p = append(p, kiwiFlagStereo)
		p = binary.LittleEndian.AppendUint32(p, seq)
		p = append(p, 0, 0)
		p = append(p, make([]byte, kiwiGPSHeader)...)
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
	s.meta = append(s.meta, driver.Block{Center: b.Center, Rate: b.Rate, Format: b.Format})
	if len(s.iq) >= s.want && s.got != nil {
		close(s.got)
		s.got = nil
	}
}

// TestKiwiStreamsIQAtTheChannelRate opens a session, tunes it and reads the IQ: the receiver's odd rate comes out
// at KiwiRate with the tone at its frequency, and the session asked for IQ without compression.
func TestKiwiStreamsIQAtTheChannelRate(t *testing.T) {
	fk := &fakeKiwi{rate: 12001.135, toneHz: 1000}
	srv := httptest.NewServer(fk)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	k, err := OpenKiwi(ctx, KiwiOptions{Addr: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetCenter(8_928_440); err != nil {
		t.Fatal(err)
	}
	s := &blockSink{got: make(chan struct{}), want: 9000}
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
	iq, meta := append([]complex64(nil), s.iq...), s.meta[0]
	s.mu.Unlock()
	if meta.Center != 8_928_440 || meta.Rate != KiwiRate || meta.Format != driver.FormatCF32 {
		t.Errorf("block %+v", meta)
	}
	// the tone's frequency from the mean phase step, which the rate conversion must keep
	var acc complex128
	for i := 100; i < len(iq); i++ {
		acc += complex128(iq[i] * complex(real(iq[i-1]), -imag(iq[i-1])))
	}
	hz := cmplx.Phase(acc) / (2 * math.Pi) * KiwiRate
	if math.Abs(hz-1000.0*KiwiRate/KiwiRate) > 2 {
		t.Errorf("tone at %.2f Hz, want 1000", hz)
	}
	cmds := strings.Join(fk.commands(), "\n")
	for _, want := range []string{"SET auth t=kiwi p=", "SET AR OK in=12000", "SET compression=0", "SET mod=iq low_cut=-5000 high_cut=5000 freq=8928.440"} {
		if !strings.Contains(cmds, want) {
			t.Errorf("never sent %q:\n%s", want, cmds)
		}
	}
}

// TestKiwiFullIsBusy reports a receiver with every session taken as busy.
func TestKiwiFullIsBusy(t *testing.T) {
	srv := httptest.NewServer(&fakeKiwi{rate: 12000, busy: true})
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := OpenKiwi(ctx, KiwiOptions{Addr: srv.URL}); !errors.Is(err, driver.ErrBusy) {
		t.Fatalf("%v", err)
	}
}

func TestKiwiURL(t *testing.T) {
	now := time.UnixMilli(1234)
	for in, want := range map[string]string{
		"kiwi.example:8073":          "ws://kiwi.example:8073/1234/SND",
		"kiwi.example":               "ws://kiwi.example:8073/1234/SND",
		"http://kiwi.example:8074/":  "ws://kiwi.example:8074/1234/SND",
		"https://kiwi.example/":      "wss://kiwi.example/1234/SND",
		"http://k.proxy.example":     "ws://k.proxy.example/1234/SND",
		"http://10.0.0.5:8073/#f=1k": "ws://10.0.0.5:8073/1234/SND",
	} {
		if got, err := kiwiURL(in, now); err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", in, got, err, want)
		}
	}
}

func TestCubicResamplerKeepsATone(t *testing.T) {
	const in = 12011.0
	r := newCubicResampler(in, KiwiRate)
	x := make([]complex64, 24000)
	for i := range x {
		x[i] = complex64(cmplx.Exp(complex(0, 2*math.Pi*1200*float64(i)/in)))
	}
	y := r.process(nil, x)
	if d := float64(len(y)) - float64(len(x))*KiwiRate/in; math.Abs(d) > 3 {
		t.Fatalf("%d out of %d", len(y), len(x))
	}
	var errPow, pow float64
	for i := 10; i < len(y); i++ {
		want := cmplx.Exp(complex(0, 2*math.Pi*1200*float64(i)/KiwiRate+2*math.Pi*1200*1/in))
		e := complex128(y[i]) - want
		errPow += real(e)*real(e) + imag(e)*imag(e)
		pow++
	}
	if db := 10 * math.Log10(errPow/pow); db > -35 {
		t.Errorf("interpolation error %.1f dB", db)
	}
}
