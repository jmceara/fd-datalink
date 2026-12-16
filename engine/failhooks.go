package engine

import (
	"time"

	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

// Where each mode hands its failed transmissions to the failed-frame capture. ACARS: the demodulator's tap
// (telemetry.go, onLost). VDL mode 2: the demodulator still holds the burst when it reports it, lost or decoded.
// HFDL: the demodulator works on filtered, resampled samples, so the input is kept in a ring while the capture
// wants HFDL and the burst is cut from it by its sample numbers.

// Margins kept around a failed transmission.
const (
	vdl2Margin = vdl2phy.Rate / 500 // 2 ms
	hfdlMargin = 6000               // 0.5 s at 12 kS/s: the pre-key and the filters warming up
	hfdlRing   = 1 << 17            // 10.9 s at 12 kS/s: longer than the longest burst and its margins
)

// onVDL2Lost takes a VDL mode 2 burst whose data Reed-Solomon could not correct.
func (in *Input) onVDL2Lost(l vdl2phy.Lost) {
	in.q.failed(in.e.cfg.Now(), 1)
	in.mu.Lock()
	t := in.t0.Add(time.Duration(float64(l.Start) / in.info.SampleRate * float64(time.Second)))
	in.mu.Unlock()
	in.captureVDL2(l.Reason, t, l.Start, l.End, l.LevelDB, l.LevelDB-in.vdem.NoiseDB(), l.OffsetHz)
}

// captureVDL2 offers the samples of a failed VDL mode 2 burst, read from the demodulator while it holds them.
func (in *Input) captureVDL2(reason string, t time.Time, start, end int64, level, snr, offset float64) {
	fc := in.e.cfg.FailCap
	if !fc.Wants(message.ModeVDL2) {
		return
	}
	fc.Offer(&FailedFrame{Mode: message.ModeVDL2, Channel: in.info.ID, FreqHz: in.info.FreqHz, CenterHz: in.info.FreqHz,
		Rate: in.info.SampleRate, Time: t, Reason: reason, LevelDB: level, HasLevel: true, SNRdB: snr, HasSNR: true,
		FreqErrorHz: offset, HasFreq: true, IQ: in.vdem.IQ(start-vdl2Margin, end+vdl2Margin)})
}

// iqRing keeps the latest input samples of a channel by sample number.
type iqRing struct {
	buf      []complex64 // len is a power of two
	from, to uint64      // sample numbers held: [from, to)
}

func newIQRing(n int) *iqRing { return &iqRing{buf: make([]complex64, n)} }

// push keeps src, whose first sample has number at.
func (r *iqRing) push(at uint64, src []complex64) {
	if at != r.to {
		r.from = at // a gap: what came before does not join
	}
	mask := uint64(len(r.buf) - 1)
	if len(src) > len(r.buf) {
		at += uint64(len(src) - len(r.buf))
		src = src[len(src)-len(r.buf):]
		r.from = at
	}
	for i, x := range src {
		r.buf[(at+uint64(i))&mask] = x
	}
	r.to = at + uint64(len(src))
	if r.to-r.from > uint64(len(r.buf)) {
		r.from = r.to - uint64(len(r.buf))
	}
}

// copy returns the samples [from, to) still held.
func (r *iqRing) copy(from, to int64) []complex64 {
	lo, hi := max(from, int64(r.from)), min(to, int64(r.to))
	if hi <= lo {
		return nil
	}
	mask := uint64(len(r.buf) - 1)
	out := make([]complex64, hi-lo)
	for i := range out {
		out[i] = r.buf[(uint64(lo)+uint64(i))&mask]
	}
	return out
}

// keepHFDL keeps the input of an HFDL channel while the capture wants it, and lets the ring go when it stops.
// at is the number of the first sample of src.
func (in *Input) keepHFDL(at uint64, src []complex64) {
	if !in.e.cfg.FailCap.Wants(message.ModeHFDL) {
		in.ring = nil
		return
	}
	if in.ring == nil {
		in.ring = newIQRing(hfdlRing)
	}
	in.ring.push(at, src)
}

// captureHFDL offers the samples of an HFDL burst whose check failed.
func (in *Input) captureHFDL(t time.Time, start, end int64, level, snr, offset float64) {
	fc := in.e.cfg.FailCap
	if in.ring == nil || !fc.Wants(message.ModeHFDL) {
		return
	}
	fc.Offer(&FailedFrame{Mode: message.ModeHFDL, Channel: in.info.ID, FreqHz: in.info.FreqHz, CenterHz: in.info.FreqHz + HFDLOffsetHz,
		Rate: in.info.SampleRate, Time: t, Reason: "fcs", LevelDB: level, HasLevel: true, SNRdB: snr, HasSNR: true,
		FreqErrorHz: offset, HasFreq: true, IQ: in.ring.copy(start-hfdlMargin, end+hfdlMargin)})
}
