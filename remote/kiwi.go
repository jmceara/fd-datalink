package remote

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jmceara/fd-sdr/driver"
)

// A KiwiSDR is a public HF receiver on the network: anyone may open a session (a few at a time) and ask for the IQ of
// a slice of about 10 kHz around a frequency. Its sound stream is what this client reads, over the receiver's own
// WebSocket: text commands one way ("SET ..."), tagged binary messages the other ("MSG" settings, "SND" samples).
// Written from the receiver's public behaviour; no third-party source was used.

// KiwiRate is the rate the KiwiSDR device delivers: the receiver's own (near 12 kHz, slightly off) is resampled to
// this one, which is the channel rate of the datalink.
const KiwiRate = 12000

// kiwiHalfHz is the IQ passband asked of the receiver, each side of the centre: an HFDL signal is 2.4 kHz wide.
const kiwiHalfHz = 5000

// kiwiKeepalive is how often the session is told the client is still there.
const kiwiKeepalive = 5 * time.Second

// ErrKiwiPassword says the receiver wants a password this entry does not have.
var ErrKiwiPassword = errors.New("the KiwiSDR asks for a password")

// KiwiOptions configure OpenKiwi.
type KiwiOptions struct {
	// Addr is host:port or the receiver's web address (http://host:port/).
	Addr string
	// Password is the receiver's user password, empty for a public one.
	Password string
	// Ident is how the session is named in the receiver's user list.
	Ident string
	// Dialer replaces the default WebSocket dialer (tests).
	Dialer *websocket.Dialer
	// Now stamps the blocks (default time.Now).
	Now func() time.Time
}

// Kiwi is one session on a KiwiSDR, as an fd-sdr device with one narrow window. Safe for concurrent use.
type Kiwi struct {
	o    KiwiOptions
	url  string
	pool *driver.Pool

	mu      sync.Mutex
	conn    *websocket.Conn
	centre  int64
	retuned bool
	inRate  float64 // the receiver's own rate, from its "sample_rate" message
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
	err     atomic.Pointer[error]
	wmu     sync.Mutex // one writer at a time on the WebSocket
}

// kiwiURL is the WebSocket address of the sound stream of the receiver at addr.
func kiwiURL(addr string, now time.Time) (string, error) {
	scheme := "ws"
	if strings.Contains(addr, "://") {
		// a web address keeps its port, or none (the receiver behind a proxy on the scheme's port)
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("kiwisdr: bad address %q", addr)
		}
		if u.Scheme == "https" {
			scheme = "wss"
		}
		addr = u.Host
	} else if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "8073") // a bare host: the receiver's own port
	}
	return fmt.Sprintf("%s://%s/%d/SND", scheme, addr, now.UnixMilli()), nil
}

// OpenKiwi connects to the receiver and sets the session up (IQ, no compression, automatic gain); the samples flow
// once Start is called and a centre was set.
func OpenKiwi(ctx context.Context, o KiwiOptions) (*Kiwi, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Ident == "" {
		o.Ident = "datalink"
	}
	u, err := kiwiURL(o.Addr, o.Now())
	if err != nil {
		return nil, err
	}
	dialer := o.Dialer
	if dialer == nil {
		dialer = &websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: 15 * time.Second}
	}
	conn, _, err := dialer.DialContext(ctx, u, nil)
	if err != nil {
		return nil, fmt.Errorf("kiwisdr: %w: %v", driver.ErrLost, err)
	}
	k := &Kiwi{o: o, url: u, conn: conn, pool: driver.NewPool(8 * 2048)}
	if err := k.send("SET auth t=kiwi p=" + o.Password); err != nil {
		conn.Close()
		return nil, err
	}
	if err := k.handshake(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return k, nil
}

// handshake reads the receiver's settings until it named its rate, answering what it asks.
func (k *Kiwi) handshake(ctx context.Context) error {
	deadline := time.Now().Add(15 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	k.conn.SetReadDeadline(deadline)
	defer k.conn.SetReadDeadline(time.Time{})
	for {
		_, raw, err := k.conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("kiwisdr: %w: %v", driver.ErrLost, err)
		}
		if len(raw) < 3 || string(raw[:3]) != "MSG" {
			continue
		}
		ready, err := k.onMsg(string(raw[3:]))
		if err != nil {
			return err
		}
		if ready {
			return k.setup()
		}
	}
}

// onMsg reads one settings message; ready says the receiver named its sample rate.
func (k *Kiwi) onMsg(s string) (ready bool, err error) {
	for _, kv := range strings.Fields(s) {
		key, val, _ := strings.Cut(kv, "=")
		switch key {
		case "too_busy":
			return false, fmt.Errorf("kiwisdr: %w: every session is taken", driver.ErrBusy)
		case "badp":
			if val != "0" {
				return false, ErrKiwiPassword
			}
		case "down", "redirect":
			return false, fmt.Errorf("kiwisdr: %w: the receiver is %s", driver.ErrLost, key)
		case "audio_rate":
			if err := k.send("SET AR OK in=" + val + " out=48000"); err != nil {
				return false, err
			}
		case "sample_rate":
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || v < KiwiRate/2 || v > 4*KiwiRate {
				return false, fmt.Errorf("kiwisdr: sample rate %q not usable", val)
			}
			k.mu.Lock()
			k.inRate = v
			k.mu.Unlock()
			ready = true
		}
	}
	return ready, nil
}

// setup asks for IQ without compression and with the receiver's automatic gain.
func (k *Kiwi) setup() error {
	for _, c := range []string{
		"SET squelch=0 max=0",
		"SET genattn=0",
		"SET gen=0 mix=-1",
		"SET compression=0",
		"SET agc=1 hang=0 thresh=-100 slope=6 decay=1000 manGain=50",
		"SET ident_user=" + url.QueryEscape(k.o.Ident),
	} {
		if err := k.send(c); err != nil {
			return err
		}
	}
	return nil
}

func (k *Kiwi) send(s string) error {
	k.wmu.Lock()
	defer k.wmu.Unlock()
	k.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := k.conn.WriteMessage(websocket.TextMessage, []byte(s)); err != nil {
		return fmt.Errorf("kiwisdr: %w: %v", driver.ErrLost, err)
	}
	return nil
}

// tune asks for the IQ around hz.
func (k *Kiwi) tune(hz int64) error {
	return k.send(fmt.Sprintf("SET mod=iq low_cut=%d high_cut=%d freq=%.3f", -kiwiHalfHz, kiwiHalfHz, float64(hz)/1e3))
}

// Info implements driver.Device.
func (k *Kiwi) Info() driver.Info {
	return driver.Info{Driver: "kiwisdr", ID: "kiwisdr:" + k.o.Addr, Name: "KiwiSDR", Tuner: k.o.Addr}
}

// Capabilities implements driver.Device: one rate, the HF band, a window of the passband asked.
func (k *Kiwi) Capabilities() driver.Capabilities {
	return driver.Capabilities{SampleRates: []int{KiwiRate}, FreqMinHz: 0, FreqMaxHz: 32_000_000,
		Formats: []driver.Format{driver.FormatCF32}, MaxSpanHz: 2 * kiwiHalfHz}
}

// SetCenter implements driver.Device.
func (k *Kiwi) SetCenter(hz int64) error {
	if hz < 0 || hz > 32_000_000 {
		return fmt.Errorf("kiwisdr: %d Hz is outside the receiver's range", hz)
	}
	k.mu.Lock()
	k.centre, k.retuned = hz, k.started
	k.mu.Unlock()
	return k.tune(hz)
}

// SetSampleRate implements driver.Device: only KiwiRate.
func (k *Kiwi) SetSampleRate(rate int) error {
	if rate != KiwiRate {
		return fmt.Errorf("kiwisdr: only %d samples/s", KiwiRate)
	}
	return nil
}

// SetGain implements driver.Device: the receiver's automatic gain stays.
func (k *Kiwi) SetGain(driver.GainSpec) error { return nil }

// SetPPM implements driver.Device: the receiver is locked to GPS.
func (k *Kiwi) SetPPM(int) error { return nil }

// SetBiasTee implements driver.Device: not ours to switch.
func (k *Kiwi) SetBiasTee(on bool) error {
	if on {
		return errors.New("kiwisdr: no antenna feed on a remote receiver")
	}
	return nil
}

// Start implements driver.Device.
func (k *Kiwi) Start(ctx context.Context, sink driver.Sink) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.started {
		return errors.New("kiwisdr: already started")
	}
	if k.centre == 0 {
		return errors.New("kiwisdr: no frequency set")
	}
	k.started = true
	ctx, k.cancel = context.WithCancel(ctx)
	k.done = make(chan struct{})
	go k.run(ctx, sink, k.done)
	return nil
}

// Err reports why the stream ended on its own.
func (k *Kiwi) Err() error {
	if p := k.err.Load(); p != nil {
		return *p
	}
	return nil
}

// Done is closed when the stream ended.
func (k *Kiwi) Done() <-chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.done
}

// Close implements driver.Device.
func (k *Kiwi) Close() error {
	k.mu.Lock()
	cancel, done := k.cancel, k.done
	k.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	err := k.conn.Close()
	if done != nil {
		<-done
	}
	if errors.Is(err, net.ErrClosed) {
		err = nil
	}
	return err
}

func (k *Kiwi) fail(err error) {
	k.err.CompareAndSwap(nil, &err)
}

// run reads the stream until ctx ends or the session does.
func (k *Kiwi) run(ctx context.Context, sink driver.Sink, done chan struct{}) {
	defer close(done)
	go func() {
		<-ctx.Done()
		k.conn.Close()
	}()
	go func() {
		t := time.NewTicker(kiwiKeepalive)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if k.send("SET keepalive") != nil {
					return
				}
			}
		}
	}()
	k.mu.Lock()
	rs := newCubicResampler(k.inRate, KiwiRate)
	k.mu.Unlock()
	var seq uint64
	var iq, out []complex64
	for {
		_, raw, err := k.conn.ReadMessage()
		if err != nil {
			if ctx.Err() == nil {
				k.fail(fmt.Errorf("kiwisdr: %w: %v", driver.ErrLost, err))
			}
			return
		}
		if len(raw) < 3 {
			continue
		}
		switch string(raw[:3]) {
		case "MSG":
			if _, err := k.onMsg(string(raw[3:])); err != nil {
				k.fail(err)
				return
			}
			k.mu.Lock()
			rs.setRate(k.inRate)
			k.mu.Unlock()
			continue
		case "SND":
		default:
			continue
		}
		iq, err = kiwiSamples(raw, iq[:0])
		if err != nil {
			k.fail(err)
			return
		}
		out = rs.process(out[:0], iq)
		if len(out) == 0 {
			continue
		}
		k.mu.Lock()
		centre, retuned := k.centre, k.retuned
		k.retuned = false
		k.mu.Unlock()
		for len(out) > 0 {
			b := k.pool.Get()
			n := min(len(out), len(b.Samples)/8)
			b.Format, b.Center, b.Rate, b.Seq, b.Retuned = driver.FormatCF32, centre, KiwiRate, seq, retuned
			b.CaptureNs = k.o.Now().UnixNano()
			b.Samples = b.Samples[:8*n]
			for i, v := range out[:n] {
				binary.LittleEndian.PutUint32(b.Samples[8*i:], math.Float32bits(real(v)))
				binary.LittleEndian.PutUint32(b.Samples[8*i+4:], math.Float32bits(imag(v)))
			}
			seq++
			retuned = false
			sink.Push(b)
			out = out[n:]
		}
	}
}

// The header of a sound message: "SND", flags, sequence (4 octets), S-meter (2); in IQ mode the GPS time (10)
// follows. The samples are 16-bit big-endian I, Q pairs.
const (
	kiwiSndHeader  = 3 + 1 + 4 + 2
	kiwiGPSHeader  = 10
	kiwiFlagStereo = 0x08
	kiwiFlagCompr  = 0x10
)

// kiwiSamples appends the IQ samples of a sound message (full scale = 1).
func kiwiSamples(raw []byte, dst []complex64) ([]complex64, error) {
	if len(raw) < kiwiSndHeader {
		return dst, nil
	}
	flags := raw[3]
	if flags&kiwiFlagCompr != 0 {
		return dst, errors.New("kiwisdr: the receiver sent compressed sound, not IQ")
	}
	if flags&kiwiFlagStereo == 0 {
		return dst, errors.New("kiwisdr: the receiver sent sound, not IQ")
	}
	p := raw[kiwiSndHeader:]
	if len(p) < kiwiGPSHeader {
		return dst, nil
	}
	p = p[kiwiGPSHeader:]
	for i := 0; i+4 <= len(p); i += 4 {
		re := int16(binary.BigEndian.Uint16(p[i:]))
		im := int16(binary.BigEndian.Uint16(p[i+2:]))
		dst = append(dst, complex(float32(re)/32768, float32(im)/32768))
	}
	return dst, nil
}

// cubicResampler brings the receiver's rate to KiwiRate by cubic (Catmull-Rom) interpolation. The HFDL signal sits
// within ±1.3 kHz of the centre of a 12 kHz stream: the interpolation error there is far below the noise.
type cubicResampler struct {
	step float64 // input samples per output sample
	pos  float64 // position of the next output, in input samples from hist[1]
	hist [3]complex64
	n    int // history filled
}

func newCubicResampler(in, out float64) *cubicResampler {
	r := &cubicResampler{}
	r.step = in / out
	return r
}

func (r *cubicResampler) setRate(in float64) {
	if in > 0 {
		r.step = in / KiwiRate
	}
}

// process appends the output samples for the input x.
func (r *cubicResampler) process(dst, x []complex64) []complex64 {
	for _, v := range x {
		if r.n < 3 {
			r.hist[r.n] = v
			r.n++
			continue
		}
		// the four points are hist[0..2] and v; outputs fall between hist[1] and hist[2]
		for r.pos < 1 {
			dst = append(dst, catmull(r.hist[0], r.hist[1], r.hist[2], v, float32(r.pos)))
			r.pos += r.step
		}
		r.pos--
		r.hist[0], r.hist[1], r.hist[2] = r.hist[1], r.hist[2], v
	}
	return dst
}

func catmull(p0, p1, p2, p3 complex64, t float32) complex64 {
	t2, t3 := t*t, t*t*t
	c0 := -0.5*t3 + t2 - 0.5*t
	c1 := 1.5*t3 - 2.5*t2 + 1
	c2 := -1.5*t3 + 2*t2 + 0.5*t
	c3 := 0.5*t3 - 0.5*t2
	return complex(c0, 0)*p0 + complex(c1, 0)*p1 + complex(c2, 0)*p2 + complex(c3, 0)*p3
}
