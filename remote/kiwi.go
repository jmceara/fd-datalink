package remote

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"net/url"
	"strings"

	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/kiwisdr"
	"github.com/jmceara/fd-sdr/dsp"
)

// A KiwiSDR is a public HF receiver on the network: anyone may open a session (a few at a time) and ask for the IQ of
// a narrow slice around a frequency. The client itself is fd-sdr's driver/kiwisdr; this file only accepts the
// receiver's web address and brings the stream, whose real rate is slightly off (12001.1 samples/s, or 20250 in one
// of the server's modes), to the channel rate of the datalink.

// KiwiRate is the rate the KiwiSDR device delivers: the channel rate of the datalink.
const KiwiRate = 12000

// kiwiRateTolerance is how far (relative) the measured rate may move before the resampler is made again: 5 ppm is a
// fiftieth of a symbol over the longest HFDL burst, and a new resampler costs a few samples.
const kiwiRateTolerance = 5e-6

// KiwiOptions configure OpenKiwi.
type KiwiOptions struct {
	// Addr is host:port or the receiver's web address (http://host:port/).
	Addr string
	// Password is the receiver's user password, empty for a public one.
	Password string
	// Ident is how the session is named in the receiver's user list.
	Ident string

	tls *tls.Config // tests
}

// Kiwi is one session on a KiwiSDR that delivers KiwiRate. It does not reconnect: the caller opens another session.
type Kiwi struct{ *kiwisdr.Device }

// kiwiAddr splits the address of a receiver into host:port and whether it is reached over TLS. A web address without
// a port is a receiver behind a proxy on the port of its scheme; a bare host gets the receiver's own port.
func kiwiAddr(s string) (addr string, secure bool, err error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		addr, err = kiwisdr.ParseAddr(s)
		return addr, false, err
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return "", false, fmt.Errorf("kiwisdr: bad address %q", s)
	}
	secure = u.Scheme == "https"
	port := u.Port()
	switch {
	case port != "":
	case secure:
		port = "443"
	default:
		port = "80"
	}
	return net.JoinHostPort(u.Hostname(), port), secure, nil
}

// OpenKiwi connects to the receiver; the samples flow once Start is called.
func OpenKiwi(ctx context.Context, o KiwiOptions) (*Kiwi, error) {
	addr, secure, err := kiwiAddr(o.Addr)
	if err != nil {
		return nil, err
	}
	ko := kiwisdr.Options{Addr: addr, Password: o.Password, ClientName: o.Ident, NoReconnect: true}
	if secure {
		d := &tls.Dialer{Config: o.tls}
		ko.Dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
	dev, err := kiwisdr.Open(ctx, ko)
	if err != nil {
		return nil, err
	}
	return &Kiwi{dev}, nil
}

// Capabilities implements driver.Device: one rate, KiwiRate, of which the resampler keeps the middle.
func (k *Kiwi) Capabilities() driver.Capabilities {
	c := k.Device.Capabilities()
	c.SampleRates, c.Formats = []int{KiwiRate}, []driver.Format{driver.FormatCF32}
	c.MaxSpanHz = int(KiwiRate * dsp.DefaultResamplerSpec.PassbandFraction)
	return c
}

// SetSampleRate implements driver.Device: only KiwiRate.
func (k *Kiwi) SetSampleRate(rate int) error {
	if rate != KiwiRate {
		return fmt.Errorf("kiwisdr: only %d samples/s", KiwiRate)
	}
	return nil
}

// Start implements driver.Device.
func (k *Kiwi) Start(ctx context.Context, sink driver.Sink) error {
	return k.Device.Start(ctx, &rateSink{next: sink, pool: driver.NewPool(8 * 2048), measured: k.MeasuredRate})
}

// rateSink resamples the blocks of a receiver to KiwiRate. Push runs on the receiver's own goroutine.
type rateSink struct {
	next     driver.Sink
	pool     *driver.Pool
	measured func() float64 // the receiver's real rate, 0 when unknown

	res     *dsp.Arbitrary
	rate    float64 // res was made for this input rate
	in, out []complex64
	inSeq   uint64 // expected of the next input block
	seq     uint64 // of the next output block
}

// Push implements driver.Sink.
func (s *rateSink) Push(b *driver.Block) {
	defer b.Release()
	n := b.Len()
	if n == 0 {
		return
	}
	rate := s.measured()
	if rate <= 0 {
		rate = float64(b.Rate)
	}
	if s.res == nil || math.Abs(rate-s.rate) > s.rate*kiwiRateTolerance {
		res, err := dsp.NewArbitrary(KiwiRate/rate, dsp.DefaultResamplerSpec)
		if err != nil {
			return // no such rate reaches here: the driver refuses it
		}
		s.res, s.rate = res, rate
	}
	if b.Seq > s.inSeq {
		s.seq++ // the gap stays visible
	}
	s.inSeq = b.Seq + 1
	if cap(s.in) < n {
		s.in = make([]complex64, n)
	}
	dsp.Convert(s.in[:n], b.Format, b.Samples)
	if need := s.res.OutputsFor(n); cap(s.out) < need {
		s.out = make([]complex64, need+16)
	}
	no, _ := s.res.Process(s.out[:cap(s.out)], s.in[:n])
	for out := s.out[:no]; len(out) > 0; {
		o := s.pool.Get()
		m := min(len(out), len(o.Samples)/8)
		o.Samples = o.Samples[:8*m]
		o.Format, o.Center, o.Rate, o.Seq = driver.FormatCF32, b.Center, KiwiRate, s.seq
		o.CaptureNs, o.Retuned = b.CaptureNs, b.Retuned
		for i, v := range out[:m] {
			binary.LittleEndian.PutUint32(o.Samples[8*i:], math.Float32bits(real(v)))
			binary.LittleEndian.PutUint32(o.Samples[8*i+4:], math.Float32bits(imag(v)))
		}
		out = out[m:]
		s.seq++
		s.next.Push(o)
	}
}
