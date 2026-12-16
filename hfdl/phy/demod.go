package phy

import (
	"math"
	"math/cmplx"

	"github.com/jmceara/fd-sdr/dsp"
)

// InputRate is the sample rate Demod reads: the datalink's channel rate, the channel centred on the PSK carrier
// (CarrierHz above the listed frequency).
const InputRate = 12000

// Internally the channel is filtered to the HFDL signal and resampled to four samples per symbol.
const (
	sps  = 4
	rate = SymbolRate * sps
)

// The channel filter: flat over the signal (±1179 Hz) and its frequency error, 50 dB down where the signal of a
// channel 3 kHz away starts.
const (
	passHz     = 1400
	stopHz     = 1850
	filterAtDB = 50
)

// The search.
const (
	aaLen = 2 * seqLen
	// detectGate is the normalised differential correlation over A A that starts a closer look. Measured on two
	// receivers: noise peaks at 0.15-0.25 a few times a second, the weakest decodable bursts reach 0.25-0.35.
	detectGate = 0.2
	// coherentGate is the normalised coherent correlation over A A, after the frequency search, that makes a burst.
	coherentGate = 0.3
	// modeMargin is how much stronger the best M1/M2 must match than the next one.
	modeMargin = 2
	// The frequency search: freqSpanHz either side of the differential estimate, in freqStepHz steps.
	freqSpanHz = 60
	freqStepHz = 1
	// MaxOffsetHz is the largest carrier error accepted: 70 Hz between the stations (11.3.1.7) and the receiver's
	// own error.
	MaxOffsetHz = 250
)

// eqConfig is the shape of the equaliser: feedforward taps every half symbol from past symbols before to future
// after the symbol, feedback past decisions, forgetting factor lambda.
type eqConfig struct {
	past, future, feedback int
	lambda                 float64
}

func (c eqConfig) ff() int   { return 2*(c.past+c.future) + 1 }
func (c eqConfig) taps() int { return c.ff() + c.feedback }

// The equalisers, tried in turn until one decodes with few errors; the one with the fewest wins. The first is what
// weak signals need (every tap adapted on noise costs SNR): measured on real 300 bit/s bursts near the threshold it
// decodes several that a longer one loses. The second follows fast flat fading (a memory of about 20 symbols). The
// third reaches echoes 5 ms late (the multipath of 11.3.2.4.2).
var eqs = [...]eqConfig{
	{past: 2, future: 2, feedback: 2, lambda: 0.995},
	{past: 1, future: 0, feedback: 0, lambda: 0.95},
	{past: 2, future: 9, feedback: 9, lambda: 0.98},
}

// eqDelta sets the equaliser's starting inverse correlation to I/eqDelta (its input runs at unit power).
const eqDelta = 0.1

// retryAfter is the share of coded chips in error after which the next equaliser is tried.
const retryAfter = 0.02

// maxPast, maxFuture and maxFeedback bound what any equaliser reads around a burst.
var maxPast, maxFuture, maxFeedback, maxTaps int

func init() {
	for _, c := range eqs {
		maxPast, maxFuture = max(maxPast, c.past), max(maxFuture, c.future)
		maxFeedback, maxTaps = max(maxFeedback, c.feedback), max(maxTaps, c.taps())
	}
}

// The noise floor is the mean power of the quietest 20 ms of the last 10 s.
const (
	floorBlock  = rate / 50
	groupBlocks = 25
	floorGroups = 20
)

// keep is the history after which the buffer is compacted.
const keep = 1 << 15

// symAA is A A; diffAA[k] = symAA[k]*symAA[k-1], what the phase change into symbol k of A A should be. Set by
// seq.go's init, which fills symA first.
var symAA, diffAA [aaLen]float32

// Burst is one decoded transmission.
type Burst struct {
	Mode
	// Data holds the Bits bits of the data segment (the MPDU or SPDU, its flush octet and the fill bits), the
	// first received in the least significant bit of Data[0].
	Data []byte
	Bits int
	// Start is the index, in samples at InputRate since the first Push, of the first symbol of the preamble (the
	// delay of the demodulator's own filters taken out); End is one past the last symbol, counted the same way.
	Start, End int64
	// OffsetHz is the carrier error: the PSK carrier sits CarrierHz + OffsetHz above the channel frequency.
	OffsetHz float64
	// SignalDB is the mean power over the preamble and NoiseDB the channel's noise floor before the burst, both in dB
	// of full scale; SNRdB is their difference.
	SignalDB, NoiseDB, SNRdB float64
	// MERdB is the modulation error ratio on the known symbols after the equaliser.
	MERdB float64
	// Errors counts the coded chips whose hard decision differs from the decoded bits encoded again.
	Errors int
}

// Counters say what became of the preambles the search found.
type Counters struct {
	Triggers  uint64 // windows the differential correlation looked closer at
	Preambles uint64 // A A found and a mode named
	NoMode    uint64 // A A found but M1/M2 matched no mode clearly
	Bursts    uint64 // decoded and handed over
}

// Demod finds and decodes the bursts of one channel.
type Demod struct {
	out func(Burst)
	lp  *dsp.FIR
	rs  *dsp.Rational
	lag float64 // group delay of lp and rs, in samples at InputRate
	// filtered and resampled are scratch for Push.
	filtered, resampled []complex64
	buf                 []complex64
	// dp[i] is buf[i] times the conjugate of the sample one symbol earlier; cs[i] = |dp[i]| + cs[i-sps].
	dp   []complex64
	cs   []float64
	base int64 // sample index (at rate) of buf[0]
	pos  int   // next candidate start in buf
	pend pending
	// noise floor
	blockSum float64
	blockN   int
	groupMin float64
	groupN   int
	groups   [floorGroups]float64
	ngroups  int
	floor    float64
	cnt      Counters
	// scratch of a burst
	eq    [len(eqs)]*rls
	best  []byte
	vit   viterbi
	r     []complex128 // equaliser input, half-symbol spaced, carrier removed, unit power
	v     []complex128
	dec   []complex128 // decided or known symbols
	llr   []float32    // per chip, in the order sent
	chips []float32    // per chip, de-interleaved
	comb  []float32
	bits  []byte
	reenc []byte
	mags  [2*freqSpanHz/freqStepHz + 1]float64
}

// pending is a preamble whose burst has not fully arrived.
type pending struct {
	need int // buffer length the burst needs (0: nothing pending)
	t    int // first preamble symbol
	w    float64
	mode int
	h    complex128
}

// New returns a demodulator that calls out for each decoded burst.
func New(out func(Burst)) *Demod {
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: InputRate, PassbandHz: passHz, TransitionHz: stopHz - passHz, AttenuationDB: filterAtDB})
	if err != nil {
		panic(err) // constant design
	}
	lp, err := dsp.NewFIR(taps)
	if err != nil {
		panic(err)
	}
	rs, err := dsp.NewRational(rate, InputRate, dsp.DefaultResamplerSpec)
	if err != nil {
		panic(err)
	}
	d := &Demod{out: out, lp: lp, rs: rs, v: make([]complex128, maxTaps), lag: float64(lp.Taps()-1)/2 + rs.Delay()}
	for i, c := range eqs {
		d.eq[i] = newRLS(c.taps(), c.lambda)
	}
	return d
}

// Counters returns the counts since New. Not safe to call concurrently with Push.
func (d *Demod) Counters() Counters { return d.cnt }

// NoiseDB is the channel's noise floor in dB of full scale (the mean power of its quietest 20 ms of the last 10 s);
// -inf before the first 20 ms. Not safe to call concurrently with Push.
func (d *Demod) NoiseDB() float64 { return 10 * math.Log10(d.floor) }

// Push takes the channel's samples at InputRate.
func (d *Demod) Push(x []complex64) {
	if cap(d.filtered) < len(x) {
		d.filtered = make([]complex64, len(x))
	}
	n := d.lp.Process(d.filtered[:len(x)], x)
	if need := d.rs.OutputsFor(n); cap(d.resampled) < need {
		d.resampled = make([]complex64, need+4)
	}
	m, _ := d.rs.Process(d.resampled[:cap(d.resampled)], d.filtered[:n])
	for _, v := range d.resampled[:m] {
		i := len(d.buf)
		d.buf = append(d.buf, v)
		var p complex64
		var c float64
		if i >= sps {
			u := d.buf[i-sps]
			p = v * complex(real(u), -imag(u))
			c = d.cs[i-sps]
		}
		d.dp = append(d.dp, p)
		d.cs = append(d.cs, c+cmplx.Abs(complex128(p)))
		d.blockSum += float64(real(v)*real(v) + imag(v)*imag(v))
		if d.blockN++; d.blockN == floorBlock {
			d.noteBlock(d.blockSum / floorBlock)
			d.blockSum, d.blockN = 0, 0
		}
	}
	d.run()
	if d.pend.need == 0 && d.pos > keep {
		d.compact(d.pos - 16*sps)
	}
}

// compact drops the samples before cut.
func (d *Demod) compact(cut int) {
	n := copy(d.buf, d.buf[cut:])
	copy(d.dp, d.dp[cut:])
	d.buf, d.dp, d.cs = d.buf[:n], d.dp[:n], d.cs[:n]
	for i := range d.cs {
		c := 0.0
		if i >= sps {
			c = d.cs[i-sps]
		}
		d.cs[i] = c + cmplx.Abs(complex128(d.dp[i]))
	}
	d.base += int64(cut)
	d.pos -= cut
}

// noteBlock takes the mean power of 20 ms and updates the floor.
func (d *Demod) noteBlock(p float64) {
	if d.groupN == 0 || p < d.groupMin {
		d.groupMin = p
	}
	d.groupN++
	floor := d.groupMin
	if d.groupN == groupBlocks {
		d.groups[d.ngroups%floorGroups] = d.groupMin
		d.ngroups++
		d.groupN = 0
	}
	for _, g := range d.groups[:min(d.ngroups, floorGroups)] {
		floor = min(floor, g)
	}
	d.floor = floor
}

// diffCorr is the differential correlation of A A starting at t: its magnitude normalised to 0..1 and its sum,
// whose angle is the carrier's turn per symbol.
func (d *Demod) diffCorr(t int) (float64, complex128) {
	var re, im float32
	for k := 1; k < aaLen; k++ {
		p := d.dp[t+k*sps]
		re += diffAA[k] * real(p)
		im += diffAA[k] * imag(p)
	}
	norm := d.cs[t+(aaLen-1)*sps] - d.cs[t]
	if norm <= 0 {
		return 0, 0
	}
	s := complex(float64(re), float64(im))
	return cmplx.Abs(s) / norm, s
}

func (d *Demod) run() {
	for {
		if d.pend.need > 0 {
			if len(d.buf) < d.pend.need {
				return
			}
			d.finish()
			continue
		}
		// room for a trigger at pos and for the peak one A later
		if d.pos+(aaLen+seqLen+3)*sps >= len(d.buf) {
			return
		}
		if q, _ := d.diffCorr(d.pos); q < detectGate {
			d.pos += 2
			continue
		}
		// The correlation crosses the gate before its peak: up to one A early (prekey, A against A, A matches half),
		// longer on a channel with echoes. The peak is the strongest over the next A, symbol by symbol, then refined.
		d.cnt.Triggers++
		best, bq, bs := d.pos, 0.0, complex128(0)
		for u := d.pos; u <= d.pos+(seqLen+2)*sps; u += sps {
			if q, s := d.diffCorr(u); q > bq {
				best, bq, bs = u, q, s
			}
		}
		for u := max(best-sps+1, d.pos); u < best+sps; u++ {
			if q, s := d.diffCorr(u); q > bq {
				best, bq, bs = u, q, s
			}
		}
		switch d.check(best, bs) {
		case checkWait:
			return
		case checkNo:
			d.pos = best + 2
		}
	}
}

type checkResult int

const (
	checkNo checkResult = iota
	checkWait
	checkYes
)

// check looks closer at a preamble whose differential correlation peaks at t: it measures the frequency, the
// sampling instant and the mode. checkYes leaves the burst pending.
func (d *Demod) check(t int, s complex128) checkResult {
	if t < 2*sps+maxPast*sps {
		return checkNo
	}
	if len(d.buf) < t+2+sps*preambleLen+2 {
		return checkWait
	}
	// frequency: the strongest of the coherent sums of A A over a span around the differential estimate
	f0 := cmplx.Phase(s) * SymbolRate / (2 * math.Pi)
	var u [aaLen]complex128
	for k := range u {
		u[k] = complex128(d.buf[t+k*sps]) * complex(float64(symAA[k]), 0)
	}
	const steps = freqSpanHz / freqStepHz
	mags := d.mags[:]
	bi := 0
	for i := range mags {
		mags[i] = cmplx.Abs(horner(u[:], f0+float64(i-steps)*freqStepHz))
		if mags[i] > mags[bi] {
			bi = i
		}
	}
	f := f0 + float64(bi-steps)*freqStepHz
	if bi > 0 && bi < len(mags)-1 {
		a, b, c := mags[bi-1], mags[bi], mags[bi+1]
		if den := a - 2*b + c; den < 0 {
			f += 0.5 * (a - c) / den * freqStepHz
		}
	}
	if math.Abs(f) > MaxOffsetHz {
		return checkNo
	}
	w := 2 * math.Pi * f / SymbolRate
	// sampling instant
	bt, bc := t, complex128(0)
	for tau := -2; tau <= 2; tau++ {
		if c := d.coherent(t+tau, w, 0, symAA[:]); cmplx.Abs(c) > cmplx.Abs(bc) {
			bt, bc = t+tau, c
		}
	}
	t = bt
	if a := d.bound(t, 0, aaLen); a == 0 || cmplx.Abs(bc)/a < coherentGate {
		return checkNo
	}
	// mode: M1 and M2 against every shift
	first, second, mi := 0.0, 0.0, 0
	for i := range specs {
		m := cmplx.Abs(d.coherent(t, w, aaLen, symM12[i][:]))
		if m > first {
			first, second, mi = m, first, i
		} else if m > second {
			second = m
		}
	}
	if first < modeMargin*second || first/d.bound(t, aaLen, seqLen+m2Len) < coherentGate/2 {
		d.cnt.NoMode++
		return checkNo
	}
	// the end of the preamble (T) must be there too: noise bursts that pass the rest fail here
	from := aaLen + seqLen + m2Len
	if cmplx.Abs(d.coherent(t, w, from, symPre[mi][from:]))/d.bound(t, from, tLen) < coherentGate/2 {
		d.cnt.NoMode++
		return checkNo
	}
	d.cnt.Preambles++
	sp := specs[mi]
	d.pend = pending{
		need: t + sps*(preambleLen+sp.frames*frameLen+maxFuture+2) + 1,
		t:    t, w: w, mode: mi, h: bc / aaLen,
	}
	return checkYes
}

// bound is the largest |coherent sum| n symbols from symbol `from` of the burst at t can reach, sqrt(n sum |x|^2)
// (Cauchy-Schwarz): the coherent sum over it is 1 for a clean burst of steady amplitude and 1/sqrt(n) for a lone
// impulse (lightning, the edge of a gap), which a sum of |x| would let through.
func (d *Demod) bound(t, from, n int) float64 {
	var e float64
	for k := 0; k < n; k++ {
		x := d.buf[t+(from+k)*sps]
		e += float64(real(x)*real(x) + imag(x)*imag(x))
	}
	return math.Sqrt(float64(n) * e)
}

// coherent sums the symbols from symbol `from` of the burst at t, carrier turned back by w per symbol, against the
// known symbols ref.
func (d *Demod) coherent(t int, w float64, from int, ref []float32) complex128 {
	var c complex128
	rot := cmplx.Rect(1, -w*float64(from))
	step := cmplx.Rect(1, -w)
	for k, r := range ref {
		c += complex128(d.buf[t+(from+k)*sps]) * rot * complex(float64(r), 0)
		rot *= step
	}
	return c
}

// horner is the sum of u[k] turned back by f Hz at symbol k.
func horner(u []complex128, f float64) complex128 {
	wk := cmplx.Rect(1, -2*math.Pi*f/SymbolRate)
	var acc complex128
	for k := len(u) - 1; k >= 0; k-- {
		acc = acc*wk + u[k]
	}
	return acc
}

// finish equalises and decodes the pending burst.
func (d *Demod) finish() {
	p := d.pend
	d.pend = pending{}
	sp := specs[p.mode]
	nsym := preambleLen + sp.frames*frameLen
	d.pos = p.t + sps*nsym
	d.cnt.Bursts++
	d.out(d.decode(p, sp, nsym))
}

// decode equalises the burst and decodes its information symbols, trying the equalisers in turn.
func (d *Demod) decode(p pending, sp spec, nsym int) Burst {
	// equaliser input: every second sample from maxPast symbols before the preamble, carrier removed, at unit power
	n0 := -2 * maxPast
	nr := 2*(nsym+maxFuture) - n0 + 1
	if cap(d.r) < nr {
		d.r = make([]complex128, nr)
	}
	r := d.r[:nr]
	rot := cmplx.Rect(1, -p.w*float64(n0)/2)
	step := cmplx.Rect(1, -p.w/2)
	var power float64
	for i := range r {
		x := complex128(d.buf[p.t+(n0+i)*2])
		r[i] = x * rot
		rot *= step
		if i >= -n0 && i < -n0+2*preambleLen {
			power += real(x)*real(x) + imag(x)*imag(x)
		}
	}
	power /= 2 * preambleLen
	g := 1 / math.Sqrt(max(power, 1e-30))
	for i := range r {
		r[i] *= complex(g, 0)
	}
	h := p.h * complex(g, 0)
	b := Burst{
		Mode:     sp.Mode,
		Start:    int64(math.Round(float64(d.base+int64(p.t))*InputRate/rate - d.lag)),
		End:      int64(math.Round(float64(d.base+int64(p.t+sps*nsym))*InputRate/rate - d.lag)),
		OffsetHz: p.w * SymbolRate / (2 * math.Pi),
		SignalDB: 10 * math.Log10(power+1e-30), NoiseDB: 10 * math.Log10(d.floor+1e-30),
	}
	b.SNRdB = b.SignalDB - b.NoiseDB
	errs, mer := -1, 0.0
	for i, c := range eqs {
		m := d.equalise(d.eq[i], c, r, n0, h, p.mode, sp, nsym)
		e := d.count(d.viterbi(sp))
		if errs < 0 || e < errs {
			errs, mer = e, m
			d.best = append(d.best[:0], d.bits...)
		}
		if float64(errs) <= retryAfter*float64(len(d.reenc)) {
			break
		}
	}
	d.bits = append(d.bits[:0], d.best...)
	b.Errors, b.MERdB = errs, mer
	b.Bits = len(d.bits)
	b.Data = make([]byte, (len(d.bits)+7)/8)
	for i, v := range d.bits {
		b.Data[i/8] |= v << (i % 8)
	}
	return b
}

// equalise runs one equaliser over the burst and leaves the chip log-likelihood ratios, in the order sent, in d.llr.
// It returns the modulation error ratio on the known symbols.
func (d *Demod) equalise(eq *rls, c eqConfig, r []complex128, n0 int, h complex128, mode int, sp spec, nsym int) (merDB float64) {
	ff := c.ff()
	eq.reset(eqDelta)
	// start: the prekey (-1) in the feedback line, the centre tap undoing the channel gain measured on A A
	if cmplx.Abs(h) > 0 {
		eq.w[2*c.past] = 1 / cmplx.Conj(h)
	}
	if cap(d.dec) < nsym+c.feedback {
		d.dec = make([]complex128, nsym+maxFeedback)
	}
	dec := d.dec[:nsym+c.feedback]
	for i := 0; i < c.feedback; i++ {
		dec[i] = -1
	}
	bps := sp.bitsPerSym
	nd := sp.dataSymbols()
	if cap(d.llr) < nd*bps {
		d.llr = make([]float32, nd*bps)
		d.chips = make([]float32, nd*bps)
	}
	llr := d.llr[:nd*bps]
	mpsk := 1 << bps
	lab := labels(bps)
	var ys [frameData]complex128
	var errPrev, errCur, errAll float64
	var nAll int
	// decisions train the equaliser only at four and eight points: at two, the decisions of the weak signals they
	// are used on are too often wrong
	dd := bps >= 2
	v := d.v[:c.taps()]
	for k := 0; k < nsym; k++ {
		base := 2*(k-c.past) - n0
		copy(v[:ff], r[base:base+ff])
		for i := 0; i < c.feedback; i++ {
			v[ff+i] = dec[c.feedback+k-1-i]
		}
		y := eq.output(v)
		var want complex128
		known := true
		rel := k - preambleLen
		in := -1
		switch {
		case rel < 0:
			want = complex(float64(symPre[mode][k]), 0)
		case rel%frameLen >= frameData:
			in = rel % frameLen
			want = complex(float64(symProbe[in-frameData]), 0)
		default:
			in = rel % frameLen
			known = false
			ys[in] = y
			want = nearest(y, mpsk)
		}
		if known {
			e := want - y
			e2 := real(e)*real(e) + imag(e)*imag(e)
			if rel >= -frameProbe {
				errCur += e2
				errAll += e2
				nAll++
			}
			eq.update(v, y, want)
		} else if dd {
			eq.update(v, y, want)
		}
		dec[c.feedback+k] = want
		if rel == -1 {
			errPrev, errCur = errCur, 0
		}
		// the last probe of a frame closes its information symbols
		if in == frameLen-1 {
			sigma2 := max((errPrev+errCur)/(2*frameProbe), 1e-3)
			soft(llr, ys[:], rel/frameLen*frameData, bps, lab, sigma2)
			errPrev, errCur = errCur, 0
		}
	}
	if nAll > 0 && errAll > 0 {
		merDB = 10 * math.Log10(float64(nAll)/errAll)
	}
	return merDB
}

// viterbi de-interleaves d.llr and decodes it into d.bits; it returns the code's chips as decoded (rate 1/2).
func (d *Demod) viterbi(sp spec) []float32 {
	llr := d.llr[:sp.chips()]
	chips := d.chips[:len(llr)]
	pm := permOf(indexOf(sp.Mode))
	for j, l := range llr {
		chips[pm[j]] = l
	}
	coded := chips
	if sp.repeat == 2 {
		if cap(d.comb) < len(chips)/2 {
			d.comb = make([]float32, len(chips)/2)
		}
		coded = d.comb[:len(chips)/2]
		for i := range coded {
			coded[i] = chips[2*i] + chips[2*i+1]
		}
	}
	d.bits = d.vit.decode(d.bits[:0], coded)
	return coded
}

// count is the number of coded chips whose sign disagrees with d.bits encoded again.
func (d *Demod) count(coded []float32) int {
	d.reenc = encode(d.reenc[:0], d.bits)
	errs := 0
	for i, c := range d.reenc {
		if (coded[i] < 0) != (c == 1) {
			errs++
		}
	}
	return errs
}

// soft turns the equalised information symbols of one frame into chip log-likelihood ratios (positive: chip 0),
// undoing the scrambler. first is the index of the frame's first information symbol in the burst.
func soft(llr []float32, ys []complex128, first, bps int, lab []byte, sigma2 float64) {
	mpsk := 1 << bps
	scale := 2 / sigma2
	for i, y := range ys {
		j := first + i
		if scramble[j%len(scramble)] == 1 {
			y = -y
		}
		var m [8]float64
		for k := 0; k < mpsk; k++ {
			pt := point(bps, k)
			m[k] = real(y)*float64(real(pt)) + imag(y)*float64(imag(pt))
		}
		for b := 0; b < bps; b++ {
			best0, best1 := math.Inf(-1), math.Inf(-1)
			for k := 0; k < mpsk; k++ {
				if lab[k]>>b&1 == 0 {
					best0 = max(best0, m[k])
				} else {
					best1 = max(best1, m[k])
				}
			}
			llr[j*bps+b] = float32((best0 - best1) * scale)
		}
	}
}

// nearest is the M-PSK point closest to y.
func nearest(y complex128, mpsk int) complex128 {
	k := int(math.Round(cmplx.Phase(y)/(2*math.Pi/float64(mpsk)))) & (mpsk - 1)
	return cmplx.Rect(1, 2*math.Pi*float64(k)/float64(mpsk))
}

func indexOf(m Mode) int {
	for i, s := range specs {
		if s.Mode == m {
			return i
		}
	}
	return 0
}
