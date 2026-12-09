package phy

import (
	"fmt"

	"github.com/jmceara/fd-datalink/channels"
)

// Receiver decodes the HFDL channels of one wideband IQ stream: the stream is cut by a channels.Splitter (one
// filter bank for all channels) and each channel has its own Demod. Not safe for concurrent use.
type Receiver struct {
	split  *channels.Splitter
	demods []*Demod
	conv   []complex64
}

// NewReceiver returns a receiver for an input of rate samples per second centred on centreHz that decodes the
// channels at freqsHz (the listed HFDL frequencies, the SSB reference). out is called with the index of the channel
// in freqsHz and the burst, during a Push.
func NewReceiver(rate int, centreHz float64, freqsHz []float64, out func(ch int, b Burst)) (*Receiver, error) {
	if channels.Rate != InputRate {
		return nil, fmt.Errorf("hfdl: channel rate %d, want %d", channels.Rate, InputRate)
	}
	split, err := channels.NewSplitter(rate)
	if err != nil {
		return nil, err
	}
	r := &Receiver{split: split}
	for i, f := range freqsHz {
		off := f + CarrierHz - centreHz
		if off < -float64(rate)/2 || off > float64(rate)/2 {
			return nil, fmt.Errorf("hfdl: %.1f kHz is outside the %.1f kHz around %.1f kHz", f/1e3, float64(rate)/1e3, centreHz/1e3)
		}
		dm := New(func(b Burst) { out(i, b) })
		if err := split.Add(off, dm.Push); err != nil {
			return nil, err
		}
		r.demods = append(r.demods, dm)
	}
	return r, nil
}

// PushCU8 takes unsigned 8-bit IQ (whole I, Q pairs).
func (r *Receiver) PushCU8(raw []byte) {
	if r.split.PushCU8(raw) {
		return
	}
	n := len(raw) / 2
	if cap(r.conv) < n {
		r.conv = make([]complex64, n)
	}
	x := r.conv[:n]
	for i := range x {
		x[i] = complex(float32(raw[2*i])/127.5-1, float32(raw[2*i+1])/127.5-1)
	}
	r.split.Push(x)
}

// Push takes converted samples.
func (r *Receiver) Push(x []complex64) { r.split.Push(x) }

// Flush processes what PushCU8 still holds; call it when the input ends.
func (r *Receiver) Flush() { r.split.Flush() }

// Demod returns the demodulator of channel i (its counters and noise floor).
func (r *Receiver) Demod(i int) *Demod { return r.demods[i] }
