package engine

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-sdr/dsp"
	"github.com/jmceara/fd-sdr/dsp/spectrum"
)

// MaxSpectrumFPS is the fastest spectrum a watcher can ask for.
const MaxSpectrumFPS = 30

// binHz is the width of one spectrum bin the feeds aim for.
const binHz = 125.0

// SpectrumFrame is one spectrum of a device, the fields of the plot kit's frame: Bins are quantised dB
// (spectrum.FloorDB + v·spectrum.StepDB), lowest frequency first; bin i is at CentreHz + (i − len/2)·SpanHz/len.
type SpectrumFrame struct {
	Device   string
	Seq      uint64
	CentreHz float64
	SpanHz   float64
	Bins     []uint8 // shared by every watcher: read-only
	NoiseDB  float32
	// ShiftDB is the offset of the quantisation floor of Bins from the default (see plotkit.Frame.ShiftDB).
	ShiftDB float32
}

// SpectrumWatch is a lease on the spectrum of one device: the feed computes it only while someone holds one.
type SpectrumWatch struct {
	c        chan SpectrumFrame
	interval time.Duration
	next     time.Time
	close    func()
	once     sync.Once
}

// C delivers the frames; a slow reader gets the newest, the older ones are dropped.
func (w *SpectrumWatch) C() <-chan SpectrumFrame { return w.c }

// Close ends the lease.
func (w *SpectrumWatch) Close() { w.once.Do(w.close) }

func (w *SpectrumWatch) offer(f SpectrumFrame) {
	for range 2 {
		select {
		case w.c <- f:
			return
		default:
		}
		select {
		case <-w.c: // the reader is behind: drop the oldest
		default:
		}
	}
}

// spectrumHub holds the leases of every device.
type spectrumHub struct {
	mu      sync.Mutex
	watches map[string][]*SpectrumWatch
	n       atomic.Int32
}

// ErrBadSpectrumRate is returned for a frame rate outside 1..MaxSpectrumFPS.
var ErrBadSpectrumRate = errors.New("engine: spectrum rate out of range")

// WatchSpectrum leases the spectrum of a device at fps frames per second (the feed running it decides whether it
// has one; a device that is not running simply delivers nothing).
func (e *Engine) WatchSpectrum(device string, fps int) (*SpectrumWatch, error) {
	if fps < 1 || fps > MaxSpectrumFPS {
		return nil, ErrBadSpectrumRate
	}
	h := &e.spec
	w := &SpectrumWatch{c: make(chan SpectrumFrame, 1), interval: time.Second / time.Duration(fps)}
	w.close = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		l := h.watches[device]
		for i, x := range l {
			if x == w {
				h.watches[device] = append(l[:i:i], l[i+1:]...)
				h.n.Add(-1)
				break
			}
		}
	}
	h.mu.Lock()
	if h.watches == nil {
		h.watches = map[string][]*SpectrumWatch{}
	}
	h.watches[device] = append(h.watches[device], w)
	h.n.Add(1)
	h.mu.Unlock()
	return w, nil
}

func (h *spectrumHub) wanted(device string) bool {
	if h.n.Load() == 0 {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.watches[device]) > 0
}

// deliver hands the frame to the watchers whose next instant has come.
func (h *spectrumHub) deliver(f SpectrumFrame, now time.Time) {
	h.mu.Lock()
	var due []*SpectrumWatch
	for _, w := range h.watches[f.Device] {
		if !now.Before(w.next) {
			w.next = now.Add(w.interval)
			due = append(due, w)
		}
	}
	h.mu.Unlock()
	for _, w := range due {
		w.offer(f)
	}
}

// specTap computes the spectrum of the samples of one device (the plot kit's engine: same FFT, same dBFS scale,
// same quantisation as the airband receiver).
type specTap struct {
	eng     *spectrum.Engine
	scratch []float32
	q       []uint8
	rate    int
	centre  float64
}

// specSize returns the transform size for a rate: the power of two nearest to rate/binHz within the limits.
func specSize(rate int) int {
	n := spectrum.MinSize
	for n < spectrum.MaxSize && float64(2*n) <= float64(rate)/binHz*1.5 {
		n *= 2
	}
	return n
}

func newSpecTap(rate int, centre float64) (*specTap, error) {
	eng, err := spectrum.NewEngine(spectrum.Config{Size: specSize(rate), Window: dsp.WindowHann, Overlap: 0.5, SampleRate: rate, FPS: MaxSpectrumFPS})
	if err != nil {
		return nil, err
	}
	return &specTap{eng: eng, rate: rate, centre: centre}, nil
}

// process feeds samples and delivers the frames that fall in them.
func (t *specTap) process(device string, in []complex64, h *spectrumHub, now time.Time) {
	t.eng.Process(in, func(f *spectrum.Frame) {
		n := len(f.DBFS)
		if cap(t.q) < n {
			t.q, t.scratch = make([]uint8, n), make([]float32, n)
		}
		q := make([]uint8, n) // shared by the watchers, so a fresh slice per frame
		noise := spectrum.NoiseFloor(f.DBFS, t.scratch[:n])
		shift := quantShift(noise)
		if shift == 0 {
			spectrum.Quantize(q, f.DBFS)
		} else {
			for i, v := range f.DBFS {
				q[i] = spectrum.QuantizeDB(v - shift)
			}
		}
		h.deliver(SpectrumFrame{Device: device, Seq: f.Seq, CentreHz: t.centre, SpanHz: float64(t.rate), Bins: q,
			NoiseDB: noise, ShiftDB: shift}, now)
	})
}

// quantShift is the offset of the quantisation floor for a noise floor (dBFS): zero for the usual levels, and for a
// source whose floor is under -100 dBFS (an HF receiver) a multiple of 5 dB that brings the floor back to about
// -85 dB of the quantiser's range, so the picture is not flat at the bottom of it.
func quantShift(noise float32) float32 {
	if !(noise < -100) {
		return 0
	}
	return float32(math.Round(float64(noise+85)/5) * 5)
}
