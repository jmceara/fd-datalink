package phy

import "math"

// Telemetry of the demodulator, for a screen that shows how well a channel is received: the eye diagram and the
// carrier offset of each delivered block, and the blocks whose check never closed with their samples. It is off
// until SetTap is called and only reads what the demodulator computed: the decoding is the same with or without.

const (
	eyeTraces = 96      // traces kept of one block (its last bits)
	tapRing   = 1 << 15 // input samples kept (2.7 s at 12 kHz, longer than any block)
	lostLead  = 8 * 24  // bits kept before the sync word of a lost block: pre-key and sync
	lostTail  = 8       // bits kept after it
)

// Tap receives the telemetry. Its functions run on the goroutine that calls Process*; either may be nil.
type Tap struct {
	Eye  func(Eye)
	Lost func(Lost)
}

// Eye is the eye diagram of one delivered block.
type Eye struct {
	// Points is the length of one trace: two bit periods, the decision instant in the middle.
	Points int
	// Traces holds the traces one after the other, scaled so a decision is about ±1.
	Traces      []float32
	StartSample uint64
	EndSample   uint64
	// FreqErrorHz is how far the carrier sat from the center of the channel; valid when HasFreq (IQ input only).
	FreqErrorHz float64
	HasFreq     bool
}

// Lost is a block that was assembled and then refused.
type Lost struct {
	// Parity says the block check closed but a character parity did not; otherwise the check itself failed.
	Parity      bool
	StartSample uint64
	EndSample   uint64
	// Text is what was read, unverified: characters that do not print are dots.
	Text        string
	FreqErrorHz float64
	HasFreq     bool
	// IQ is the input around the block; empty for audio input.
	IQ []complex64
}

// tapState is what the tap needs between samples.
type tapState struct {
	t     Tap
	raw   []complex64 // input ring, indexed by sample number
	from  uint64      // first sample number in the ring
	to    uint64      // one past the last
	sl    []eyeRing   // one per slicer
	lost  *Lost       // candidate: another slicer may still read the same block right
	dueAt uint64
}

type eyeRing struct {
	buf    []float32
	next   int // trace to write
	n      int // traces held
	prev   uint64
	prevCr complex128
	have   bool
}

// SetTap turns the telemetry on (nil turns it off). Call it from the goroutine that calls Process*.
func (d *Demod) SetTap(t *Tap) {
	if t == nil {
		d.tap = nil
		return
	}
	s := &tapState{t: *t, raw: make([]complex64, tapRing), from: d.n, to: d.n, sl: make([]eyeRing, d.sps)}
	for i := range s.sl {
		s.sl[i].buf = make([]float32, eyeTraces*(2*d.sps+1))
	}
	d.tap = s
}

// input keeps the samples that are about to be processed; the first of them has number at.
func (s *tapState) input(at uint64, src []complex64) {
	if at != s.to { // audio in between, or a Reset
		s.from = at
	}
	for i, x := range src {
		s.raw[(at+uint64(i))&(tapRing-1)] = x
	}
	s.to = at + uint64(len(src))
	if s.to-s.from > tapRing {
		s.from = s.to - tapRing
	}
}

// lock forgets the traces of a slicer that found a new sync word.
func (s *tapState) lock(id int) {
	r := &s.sl[id]
	r.next, r.n, r.have = 0, 0, false
}

// trace records the eye of the bit boundary before c: its samples up to one bit later are complete now. cr is the
// derotation of boundary c.
func (d *Demod) trace(sl *slicer, c uint64, cr complex128) {
	r := &d.tap.sl[sl.id]
	if r.have {
		pts := 2*d.sps + 1
		out := r.buf[r.next*pts : (r.next+1)*pts]
		first := r.prev - uint64(d.sps)
		for i := range out {
			out[i] = float32(real(d.mf[(first+uint64(i))&d.zmask] * r.prevCr))
		}
		if r.next++; r.next == eyeTraces {
			r.next = 0
		}
		r.n = min(r.n+1, eyeTraces)
	}
	r.prev, r.prevCr, r.have = c, cr, true
}

// freqError is the mean turn of the carrier between samples, over the part of [start, end] still in the ring.
func (s *tapState) freqError(rate float64, start, end uint64) (float64, bool) {
	start, end = max(start, s.from+1), min(end, s.to)
	if end < start+64 {
		return 0, false
	}
	var re, im float64
	for n := start; n < end; n++ {
		a, b := s.raw[n&(tapRing-1)], s.raw[(n-1)&(tapRing-1)]
		re += float64(real(a)*real(b) + imag(a)*imag(b))
		im += float64(imag(a)*real(b) - real(a)*imag(b))
	}
	if re == 0 && im == 0 {
		return 0, false
	}
	return math.Atan2(im, re) * rate / (2 * math.Pi), true
}

// delivered reports the eye of the winning slicer and drops the candidate for a lost block.
func (d *Demod) tapDelivered(id int, fr *Frame) {
	s := d.tap
	s.lost = nil
	if s.t.Eye == nil {
		return
	}
	r := &s.sl[id]
	e := Eye{Points: 2*d.sps + 1, StartSample: fr.StartSample, EndSample: fr.EndSample, Traces: make([]float32, r.n*(2*d.sps+1))}
	var sum float64
	for i := 0; i < r.n; i++ {
		copy(e.Traces[i*e.Points:], r.buf[i*e.Points:(i+1)*e.Points])
		sum += math.Abs(float64(e.Traces[i*e.Points+d.sps]))
	}
	if sum > 0 {
		k := float32(float64(r.n) / sum)
		for i := range e.Traces {
			e.Traces[i] *= k
		}
	}
	e.FreqErrorHz, e.HasFreq = s.freqError(d.cfg.SampleRate, fr.StartSample, fr.EndSample)
	s.t.Eye(e)
}

// refused keeps the block a slicer could not repair, until it is clear no other slicer delivers it.
func (d *Demod) refused(sl *slicer, b []byte, parity bool) {
	s := d.tap
	if s.lost != nil || s.t.Lost == nil {
		return
	}
	text := make([]byte, len(b))
	for i, c := range b {
		if c &= 0x7F; c < 0x20 || c > 0x7E {
			c = '.'
		}
		text[i] = c
	}
	s.lost = &Lost{Parity: parity, StartSample: sl.start, EndSample: d.n, Text: string(text)}
	s.dueAt = d.n + uint64(4*d.sps)
}

// tapDue reports the candidate once its time has passed without a delivery.
func (d *Demod) tapDue() {
	s := d.tap
	if s.lost == nil || d.n < s.dueAt || len(d.pending) > 0 {
		return
	}
	l := *s.lost
	s.lost = nil
	l.FreqErrorHz, l.HasFreq = s.freqError(d.cfg.SampleRate, l.StartSample, l.EndSample)
	lead := uint64(lostLead * d.sps)
	from := s.from
	if l.StartSample > s.from+lead {
		from = l.StartSample - lead
	}
	if to := min(l.EndSample+uint64(lostTail*d.sps), s.to); to > from {
		l.IQ = make([]complex64, to-from)
		for i := range l.IQ {
			l.IQ[i] = s.raw[(from+uint64(i))&(tapRing-1)]
		}
	}
	s.t.Lost(l)
}
