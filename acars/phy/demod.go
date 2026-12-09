package phy

import (
	"errors"
	"math"
	"sync"

	"github.com/jmceara/fd-sdr/dsp"
)

// ErrConfig is returned by New for a parameter outside its range.
var ErrConfig = errors.New("phy: invalid configuration")

// Config configures a Demod.
type Config struct {
	// SampleRate of the samples given to ProcessIQ / ProcessAudio, in Hz: a
	// multiple of 2400 with at least four samples per bit (12000, 24000...).
	SampleRate float64
	// OnFrame receives every verified block. Required. It runs on the
	// goroutine that called Process* and must not keep the *Frame.
	OnFrame func(*Frame)
	// SyncMaxErrors is how many of the 32 sync-word bits may differ (default 3).
	SyncMaxErrors int
	// MaxFlips is the largest number of bits the soft correction may flip
	// (default 3; -1 turns the correction off).
	MaxFlips int
	// PassbandHz is the one-sided width of the baseband filter ahead of the
	// envelope detector (default 2600: the sidebands of the 2400 Hz tone). A
	// narrower filter lowers the noise the envelope sees, which matters below
	// about 10 dB of carrier to noise. Negative turns the filter off.
	PassbandHz float64
	// AlwaysOn keeps the decoder running when no carrier is present. By
	// default ProcessIQ only does the heavy work while the envelope is above
	// the noise floor (a channel is silent more than 99 % of the time).
	AlwaysOn bool
	// CorrectBudget is the largest number of flip sets tried for one block
	// (default 20000).
	CorrectBudget int
}

// Stats counts what the demodulator saw since New or Reset.
type Stats struct {
	Samples    uint64
	SyncHits   uint64 // sync words accepted by some slicer (before arbitration)
	Blocks     uint64 // blocks delivered
	Corrected  uint64 // delivered blocks that needed a correction
	CRCFail    uint64 // assembled blocks whose BCS never closed
	ParityFail uint64 // blocks refused because a parity was wrong
	Aborted    uint64 // locks dropped (no SOH, too long, too many errors)
	AbortSOH   uint64 // of Aborted: the character after the sync word was not SOH
	AbortPar   uint64 // of Aborted: too many characters with wrong parity
	AbortLong  uint64 // of Aborted: no ETX/ETB within the longest block
}

// Demod is one ACARS channel receiver. It is not safe for concurrent use.
type Demod struct {
	cfg Config
	sps int

	mix   []complex128 // e^(-j2π·1800·n/fs), one period
	mi    int
	taps  []float64 // low-pass after the mixer
	zr    []float64 // delay line of the low-pass, real part, written twice
	zq    []float64 // imaginary part
	zi    int
	dcm   float64 // DC tracker of the audio
	dca   float64
	n     uint64
	zh    []complex128 // MSK baseband history (ring)
	zmask uint64
	pw    []float64    // half-sine matched filter, 2*sps-1 taps
	mf    []complex128 // matched filter output at every sample (ring)
	blk   [MaxBlockChars + 4]byte
	conf  [8 * (MaxBlockChars + 4)]float32

	cumAbs float64 // running sum of |sample|
	env    dsp.Envelope
	buf    []float32
	pre    *dsp.FIR
	cbuf   []complex64

	// carrier gate (ProcessIQ): block means of the envelope against a noise floor
	gateN  int       // samples per block
	gSum   float64   // sum of the current block
	gCnt   int       // samples in the current block
	floor  float64   // noise floor of the block mean (EMA while closed)
	warm   int       // blocks still to learn the floor
	open   bool      // the heavy path is running
	lowRun int       // consecutive quiet blocks while open
	ring   []float32 // last samples of the envelope, replayed when the gate opens
	rpos   int
	rfull  bool

	sl      []slicer
	cor     corrector
	pending []int // slicers holding a finished block, waiting for arbitration
	pendEnd uint64
	stats   Stats
	tap     *tapState // telemetry, nil when nobody watches

	// pub is stats as of the end of the last call, for readers on other goroutines (the demodulator itself is fed
	// by one goroutine and keeps stats without a lock).
	pubMu sync.Mutex
	pub   Stats
}

// New builds a Demod.
func New(cfg Config) (*Demod, error) {
	sps := int(math.Round(cfg.SampleRate / 2400))
	if cfg.OnFrame == nil || sps < 4 || math.Abs(float64(sps)*2400-cfg.SampleRate) > 0.5 {
		return nil, ErrConfig
	}
	if cfg.SyncMaxErrors <= 0 {
		cfg.SyncMaxErrors = 3
	}
	if cfg.MaxFlips == 0 {
		cfg.MaxFlips = 3
	}
	if cfg.CorrectBudget <= 0 {
		cfg.CorrectBudget = 20000
	}
	hl := 1
	for hl < 16*sps {
		hl <<= 1
	}
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: cfg.SampleRate, PassbandHz: 700, TransitionHz: 2200, AttenuationDB: 40})
	if err != nil {
		return nil, ErrConfig
	}
	if cfg.PassbandHz == 0 {
		cfg.PassbandHz = 2600
	}
	d := &Demod{
		cfg: cfg, sps: sps,
		zh: make([]complex128, hl), zmask: uint64(hl - 1),
		pw:  make([]float64, 2*sps-1),
		buf: make([]float32, 4096),
		sl:  make([]slicer, sps),
		mf:  make([]complex128, hl),
		zr:  make([]float64, 2*len(taps)),
		zq:  make([]float64, 2*len(taps)),
		dca: 1 - math.Exp(-2*math.Pi*150/cfg.SampleRate),
	}
	for _, t := range taps {
		d.taps = append(d.taps, float64(t))
	}
	period := int(cfg.SampleRate) / gcd(int(cfg.SampleRate), 1800)
	d.mix = make([]complex128, period)
	for i := range d.mix {
		a := 2 * math.Pi * 1800 * float64(i) / cfg.SampleRate
		d.mix[i] = complex(math.Cos(a), -math.Sin(a))
	}
	if cfg.PassbandHz > 0 {
		pt, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: cfg.SampleRate, PassbandHz: cfg.PassbandHz, TransitionHz: math.Min(2400, cfg.SampleRate/2-cfg.PassbandHz-1), AttenuationDB: 40})
		if err != nil {
			return nil, ErrConfig
		}
		if d.pre, err = dsp.NewFIR(pt); err != nil {
			return nil, ErrConfig
		}
		d.cbuf = make([]complex64, len(d.buf))
	}
	for m := range d.pw { // half-sine of 2 bit periods, zero at the ends
		d.pw[m] = math.Cos(math.Pi * float64(m-(sps-1)) / float64(2*sps))
	}
	d.gateN = int(cfg.SampleRate / 250) // 4 ms
	d.ring = make([]float32, 4*d.gateN)
	d.pending = make([]int, 0, sps)
	d.Reset()
	return d, nil
}

// Reset drops every state and the sample counter.
func (d *Demod) Reset() {
	if d.pre != nil {
		d.pre.Reset()
	}
	d.clearFilters()
	d.mi, d.zi, d.dcm, d.n, d.cumAbs = 0, 0, 0, 0, 0
	d.gSum, d.gCnt, d.floor, d.warm, d.open, d.lowRun, d.rpos, d.rfull = 0, 0, 0, 32, d.cfg.AlwaysOn, 0, 0, false
	d.pending = d.pending[:0]
	d.stats = Stats{}
	d.publish()
	if d.tap != nil {
		d.SetTap(&d.tap.t)
	}
	for p := range d.sl {
		d.sl[p].reset(p, uint64(p))
	}
}

// Stats returns the counters as of the end of the last Process call. It is safe to call from any goroutine.
func (d *Demod) Stats() Stats {
	d.pubMu.Lock()
	defer d.pubMu.Unlock()
	return d.pub
}

// publish copies the counters for Stats; called by the feeding goroutine at the end of every call.
func (d *Demod) publish() {
	s := d.stats
	s.Samples = d.n
	d.pubMu.Lock()
	d.pub = s
	d.pubMu.Unlock()
}

// ProcessIQ demodulates the AM envelope of complex baseband and decodes it.
func (d *Demod) ProcessIQ(src []complex64) {
	defer d.publish()
	for len(src) > 0 {
		blk := src[:min(len(src), len(d.buf))]
		src = src[len(blk):]
		if d.tap != nil {
			d.tap.input(d.n, blk)
		}
		if d.pre != nil {
			d.pre.Process(d.cbuf[:len(blk)], blk)
			blk = d.cbuf[:len(blk)]
		}
		n := d.env.Process(d.buf, blk)
		for _, e := range d.buf[:n] {
			if d.cfg.AlwaysOn {
				d.step(float64(e))
				continue
			}
			d.ring[d.rpos] = e
			if d.rpos++; d.rpos == len(d.ring) {
				d.rpos, d.rfull = 0, true
			}
			if d.open {
				d.step(float64(e))
			} else {
				d.n++
			}
			d.gSum += float64(e)
			if d.gCnt++; d.gCnt == d.gateN {
				d.gateBlock(d.gSum / float64(d.gateN))
				d.gSum, d.gCnt = 0, 0
			}
		}
	}
}

// gateBlock decides from the mean envelope of one block whether a carrier is
// present. It opens above 1.3 times the noise floor, replaying the last 16 ms
// so the start of the pre-key is not lost, and closes after 8 quiet blocks
// (32 ms) once no block is being assembled.
func (d *Demod) gateBlock(m float64) {
	if d.warm > 0 { // learn the floor first
		d.floor += (m - d.floor) / float64(33-d.warm)
		d.warm--
		return
	}
	loud := m > 1.3*d.floor
	if !d.open {
		if !loud {
			d.floor += 0.02 * (m - d.floor)
			return
		}
		d.open, d.lowRun = true, 0
		d.replay()
		return
	}
	if loud || m > 1.12*d.floor {
		d.lowRun = 0
		return
	}
	if d.lowRun++; d.lowRun >= 8 && d.idle() {
		d.open = false
		d.floor += 0.02 * (m - d.floor)
	}
}

// idle reports that no slicer holds a lock or a finished block.
func (d *Demod) idle() bool {
	if len(d.pending) > 0 {
		return false
	}
	for i := range d.sl {
		if d.sl[i].state != slHunt {
			return false
		}
	}
	return true
}

// replay restarts the decoder on the stored tail of the envelope: the samples
// before the open instant were counted but not processed.
func (d *Demod) replay() {
	cnt := len(d.ring)
	if !d.rfull {
		cnt = d.rpos
	}
	cnt = min(cnt, 4*d.gateN)
	start := d.rpos - cnt
	if start < 0 {
		start += len(d.ring)
	}
	var mean float64
	for i := 0; i < cnt; i++ {
		mean += float64(d.ring[(start+i)%len(d.ring)])
	}
	mean /= float64(max(cnt, 1))
	d.clearFilters()
	d.dcm, d.mi, d.zi = mean, 0, 0
	d.n -= uint64(cnt) // the ring tail was already counted
	for p := range d.sl {
		d.sl[p].reset(p, d.n+uint64(p))
	}
	d.pending = d.pending[:0]
	for i := 0; i < cnt; i++ {
		d.step(float64(d.ring[(start+i)%len(d.ring)]))
	}
}

// ProcessAudio decodes AM audio (the envelope; its DC is removed here). Audio
// has no carrier to gate on, so every sample is processed.
func (d *Demod) ProcessAudio(src []float32) {
	for _, x := range src {
		d.step(float64(x))
	}
	d.publish()
}

func (d *Demod) step(x float64) {
	// AM audio → remove DC → mix the 1800 Hz centre of the two tones to zero →
	// low-pass: what is left is MSK baseband (phase turns by ±90° per bit).
	d.dcm += d.dca * (x - d.dcm)
	y := x - d.dcm
	m := d.mix[d.mi]
	n := len(d.taps)
	d.zr[d.zi], d.zr[d.zi+n] = y*real(m), y*real(m)
	d.zq[d.zi], d.zq[d.zi+n] = y*imag(m), y*imag(m)
	if d.zi++; d.zi == n {
		d.zi = 0
	}
	zf := complex(symmetric(d.taps, d.zr[d.zi:d.zi+n]), symmetric(d.taps, d.zq[d.zi:d.zi+n]))
	if d.mi++; d.mi == len(d.mix) {
		d.mi = 0
	}
	d.zh[d.n&d.zmask] = zf
	d.cumAbs += math.Abs(x)
	// One matched-filter output per sample, shared by the slicers: each one
	// reads the boundary of its own phase and, once locked, the two beside it.
	if late := uint64(d.sps - 1); d.n >= late {
		d.mf[(d.n-late)&d.zmask] = d.matched(d.n - late)
	}

	for i := range d.sl {
		sl := &d.sl[i]
		if d.n == sl.next+uint64(d.sps) { // the matched filter of the late neighbour is complete
			d.slice(sl)
		}
	}
	if len(d.pending) > 0 && d.n >= d.pendEnd+uint64(2*d.sps+2) {
		d.arbitrate()
	}
	if d.tap != nil {
		d.tapDue()
	}
	d.n++
}

func (d *Demod) clearFilters() {
	clear(d.zr)
	clear(d.zq)
	clear(d.zh)
	clear(d.mf)
}

// symmetric is the output of a linear-phase FIR (taps[k] == taps[len-1-k]) over
// a window of the same length: one product per pair.
func symmetric(taps, w []float64) (v float64) {
	w = w[:len(taps)]
	i, j := 0, len(w)-1
	for ; i < j; i, j = i+1, j-1 {
		v += taps[i] * (w[i] + w[j])
	}
	if i == j {
		v += taps[i] * w[i]
	}
	return
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// arbitrate delivers the best of the blocks that the slicers finished for the
// same transmission and releases every slicer that was still working on it.
func (d *Demod) arbitrate() {
	if len(d.pending) == 0 {
		return
	}
	best := -1
	for _, i := range d.pending {
		sl := &d.sl[i]
		if best < 0 || sl.fr.Corrected < d.sl[best].fr.Corrected {
			best = i
		}
	}
	d.pending = d.pending[:0]
	fr := &d.sl[best].fr
	d.stats.Blocks++
	if fr.Corrected > 0 {
		d.stats.Corrected++
	}
	d.cfg.OnFrame(fr)
	if d.tap != nil {
		d.tapDelivered(best, fr)
	}
	for i := range d.sl {
		d.sl[i].release()
	}
}
