package engine

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// Frame is one decoded link frame (an HFDL segment, a VDL mode 2 AVLC frame), for the outputs that send every
// frame and not only the messages.
type Frame struct {
	Time    time.Time
	Mode    message.Mode
	FreqHz  float64
	Channel int
	// Station is the remote site the channel is heard on, "" for a receiver of this station.
	Station string
	LevelDB float64
	// SNRdB, OffsetHz and Rate describe an HFDL burst (Rate: modulation and bit rate); zero for VDL mode 2.
	SNRdB    float64
	OffsetHz float64
	Rate     string
	Uplink   bool
	// Summary says in a few words what it carried; Text has every layer, one item per line.
	Summary string
	Text    string
	// Raw is the frame as received (an HFDL segment; an AVLC frame between its flags).
	Raw []byte
	// OK is false when a check failed (the segment header, a unit, or a field that could not be read).
	OK bool
}

// frameSubs are the subscribers to the frames; n lets the decoders skip building a Frame nobody reads.
type frameSubs struct {
	n    atomic.Int32
	mu   sync.Mutex
	next int
	subs map[int]chan Frame
}

// SubscribeFrames returns a channel of every decoded frame and a function that ends the subscription. A subscriber
// that does not keep up loses frames rather than slowing the pipeline.
func (e *Engine) SubscribeFrames(buffer int) (<-chan Frame, func()) {
	if buffer <= 0 {
		buffer = 256
	}
	s := &e.fsubs
	ch := make(chan Frame, buffer)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[int]chan Frame{}
	}
	id := s.next
	s.next++
	s.subs[id] = ch
	s.n.Add(1)
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		if _, ok := s.subs[id]; ok {
			delete(s.subs, id)
			s.n.Add(-1)
			close(ch)
		}
		s.mu.Unlock()
	}
}

// wantFrames reports whether anyone reads the frames.
func (e *Engine) wantFrames() bool { return e.fsubs.n.Load() > 0 }

func (e *Engine) publishFrame(f Frame) {
	s := &e.fsubs
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.subs {
		select {
		case ch <- f:
		default:
		}
	}
}

// frameOf is the start of a Frame for the channel of in.
func (in *Input) frameOf(t time.Time, mode message.Mode, level float64) Frame {
	return Frame{Time: t, Mode: mode, FreqHz: float64(in.info.FreqHz), Channel: in.info.Number, Station: in.info.Station, LevelDB: level}
}
