package engine

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/message"
)

// Channel telemetry: the eye diagram, the carrier offset and the lost blocks of one channel. The demodulator
// computes it only while someone asks: every read renews a lease of TelemetryLease.

// TelemetryLease is how long the demodulator keeps the telemetry on after the last read.
const TelemetryLease = 15 * time.Second

// MaxLost is how many lost blocks a channel keeps, with their samples, in memory.
const MaxLost = 16

// EyeSnapshot is the eye diagram of the latest block of a channel.
type EyeSnapshot struct {
	Time time.Time
	phy.Eye
}

// LostBlock is a block whose check did not close. N identifies it on its channel.
type LostBlock struct {
	N    uint64
	Time time.Time
	phy.Lost
}

// Telemetry is what one channel showed while watched.
type Telemetry struct {
	FreqHz     int64
	SampleRate float64
	Eye        *EyeSnapshot // nil until a block arrives
	Lost       []LostBlock  // newest first; IQ is left out, see LostIQ
	// Frames are the latest AVLC frames of a VDL mode 2 channel, newest first.
	Frames []VDL2Frame
	// Quality is how well the channel decoded over the last hour (always counted, see Engine.Quality).
	Quality Quality
}

// MaxFrames is how many recent frames a VDL mode 2 channel keeps.
const MaxFrames = 32

// VDL2Frame is one AVLC frame as an operator reads it.
type VDL2Frame struct {
	Time    time.Time
	LevelDB float64
	Summary string // what it carried, in a few words
	Text    string // every layer, one item per line
}

func (in *Input) vdl2Stats() VDL2Stats {
	v := &in.vst
	return VDL2Stats{ACARS: v.acars.Load(), XID: v.xid.Load(), ATN: v.atn.Load(), Link: v.link.Load(), Unreadable: v.unreadable.Load()}
}

type telemetry struct {
	until atomic.Int64 // lease end, Unix nanoseconds
	on    int          // tapOff, tapCarrier or tapFull; owned by the feeding goroutine

	mu   sync.Mutex
	eye  *EyeSnapshot
	lost []LostBlock // oldest first
	// frames are the latest VDL mode 2 frames, oldest first.
	frames []VDL2Frame
	n      uint64
}

// retap turns the demodulator's tap on or off as the lease and the drift tracking say. It runs on the feeding
// goroutine.
func (in *Input) retap() {
	until := in.tel.until.Load()
	watched := until != 0 && in.e.cfg.Now().UnixNano() < until
	// drift tracking needs the carrier error of every block, watched or not; lost blocks while watched or while the
	// failed-frame capture wants them
	want := tapOff
	switch {
	case watched:
		want = tapFull
	case in.e.cfg.FailCap.Wants(message.ModeACARS):
		want = tapLost
	case in.onCarrier != nil:
		want = tapCarrier
	}
	if want == in.tel.on {
		return
	}
	in.tel.on = want
	switch want {
	case tapOff:
		in.dem.SetTap(nil)
	case tapCarrier:
		in.dem.SetTap(&phy.Tap{Eye: in.onEye})
	case tapLost:
		t := &phy.Tap{Lost: in.onLost}
		if in.onCarrier != nil {
			t.Eye = in.onEye
		}
		in.dem.SetTap(t)
	default:
		in.dem.SetTap(&phy.Tap{Eye: in.onEye, Lost: in.onLost})
	}
}

// What the demodulator's tap reports.
const (
	tapOff = iota
	tapCarrier
	tapLost // lost blocks for the failed-frame capture (and the carrier when drift tracking is on)
	tapFull
)

// at is the time of a sample number.
func (in *Input) at(sample uint64) time.Time {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.t0.Add(time.Duration(float64(sample) / in.info.SampleRate * float64(time.Second)))
}

func (in *Input) onEye(e phy.Eye) {
	if e.HasFreq {
		in.noteCarrier(e.FreqErrorHz, time.Duration(float64(e.EndSample-e.StartSample)/in.info.SampleRate*float64(time.Second)))
	}
	s := &EyeSnapshot{Time: in.at(e.StartSample), Eye: e}
	in.tel.mu.Lock()
	in.tel.eye = s
	in.tel.mu.Unlock()
}

func (in *Input) onLost(l phy.Lost) {
	t := in.at(l.StartSample)
	if fc := in.e.cfg.FailCap; fc.Wants(message.ModeACARS) {
		reason := "crc"
		if l.Parity {
			reason = "parity"
		}
		// the samples are written once and only read afterwards: the capture and the list below share them
		fc.Offer(&FailedFrame{Mode: message.ModeACARS, Channel: in.info.ID, FreqHz: in.info.FreqHz, CenterHz: in.info.FreqHz,
			Rate: in.info.SampleRate, Time: t, Reason: reason, Text: l.Text, FreqErrorHz: l.FreqErrorHz, HasFreq: l.HasFreq, IQ: l.IQ})
	}
	in.tel.mu.Lock()
	defer in.tel.mu.Unlock()
	in.tel.n++
	if len(in.tel.lost) == MaxLost {
		in.tel.lost = slices.Delete(in.tel.lost, 0, 1)
	}
	in.tel.lost = append(in.tel.lost, LostBlock{N: in.tel.n, Time: t, Lost: l})
}

func (e *Engine) input(id string) *Input {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inputs[id]
}

// Telemetry returns what the channel showed and keeps its telemetry on for another TelemetryLease. It reports
// false for a channel that is not being received.
func (e *Engine) Telemetry(id string) (Telemetry, bool) {
	in := e.input(id)
	if in == nil {
		return Telemetry{}, false
	}
	in.tel.until.Store(e.cfg.Now().Add(TelemetryLease).UnixNano())
	out := Telemetry{FreqHz: in.info.FreqHz, SampleRate: in.info.SampleRate, Quality: in.q.read(e.cfg.Now())}
	in.tel.mu.Lock()
	defer in.tel.mu.Unlock()
	out.Eye = in.tel.eye // written whole, never changed: safe to share
	for i := len(in.tel.lost) - 1; i >= 0; i-- {
		l := in.tel.lost[i]
		l.IQ = nil
		out.Lost = append(out.Lost, l)
	}
	for i := len(in.tel.frames) - 1; i >= 0; i-- {
		out.Frames = append(out.Frames, in.tel.frames[i])
	}
	return out, true
}

// LostIQ returns the samples of one lost block and their rate. The slice is shared: read-only.
func (e *Engine) LostIQ(id string, n uint64) ([]complex64, float64, bool) {
	in := e.input(id)
	if in == nil {
		return nil, 0, false
	}
	in.tel.mu.Lock()
	defer in.tel.mu.Unlock()
	for _, l := range in.tel.lost {
		if l.N == n && len(l.IQ) > 0 {
			return l.IQ, in.info.SampleRate, true
		}
	}
	return nil, 0, false
}
