package phy

import (
	"math"
	"math/cmplx"
	"slices"
)

// Rate is the sample rate Demod reads: ten samples per symbol.
const Rate = SymbolRate * sps

// SymbolRate is the VDL mode 2 symbol rate (Annex 10 Vol III 6.4.2.2).
const SymbolRate = 10500

const (
	sps      = 10
	uwLen    = 16
	uwSpan   = (uwLen-1)*sps + 1
	lockGate = 0.75 // normalised correlation that starts a burst; noise sits near 0.26
	phaseK   = 0.15 // decision directed loop gains
	freqK    = 0.006
	// coherentGate rejects locks on noise (which sits near 0.25).
	coherentGate = 0.7
)

// uniqueWord is the synchronisation segment of 6.4.3.1.1.2.
const uniqueWord = "000010011110000001101110001100011111101111100010"

// gray is Table 6-1: gray[k] are the bits X, Y, Z sent as a phase change of k*45 degrees.
var gray = [8][3]byte{{0, 0, 0}, {0, 0, 1}, {0, 1, 1}, {0, 1, 0}, {1, 1, 0}, {1, 1, 1}, {1, 0, 1}, {1, 0, 0}}

var (
	uwStep  [uwLen]int // phase change of each unique word symbol, in eighths
	uwPhase [uwLen]int // phase of each symbol relative to the one before the word
)

func init() {
	at := 0
	for i := range uwStep {
		for k, g := range gray {
			if g[0] == uniqueWord[3*i]-'0' && g[1] == uniqueWord[3*i+1]-'0' && g[2] == uniqueWord[3*i+2]-'0' {
				uwStep[i] = k
			}
		}
		at = (at + uwStep[i]) % 8
		uwPhase[i] = at
		uwRef[i] = complex64(cmplx.Rect(1, -float64(uwStep[i])*math.Pi/4))
	}
}

// Burst is one decoded transmission. Data holds the Bits bits that followed
// the header, the first one received in the most significant bit of Data[0].
type Burst struct {
	Data []byte
	Bits int
	// Corrected counts header bits and Reed-Solomon octets that were fixed.
	Corrected int
	// LevelDB is the mean power of the unique word, 0 dB at full scale.
	LevelDB float64
	// OffsetHz is the carrier error measured on the unique word.
	OffsetHz float64
	// Start is the index, in samples since the first Push, of the first
	// unique word symbol; End is one past its last sample.
	Start, End int64
}

// Lost is a burst whose header checked and whose data Reed-Solomon could not correct.
type Lost struct {
	// Reason is "rs".
	Reason     string
	Start, End int64 // as in Burst
	LevelDB    float64
	OffsetHz   float64
}

// Demod finds and decodes the bursts of one channel.
type Demod struct {
	out  func(Burst)
	lost func(Lost)
	// lostEnd is the end of the last burst reported lost: the search may lock on it again a symbol later.
	lostEnd int64
	buf     []complex64
	// dif[i] is the phase change from buf[i-sps] to buf[i] as a unit phasor (0 for the first sps samples and
	// for silence): the unique word search reads it instead of dividing per candidate and symbol.
	dif  []complex64
	base int64 // sample index of buf[0]
	pos  int   // next candidate start in buf
	wait int64 // sample index the buffer must reach before the burst at pos can be read
	// symbols counts the symbols demodulated after a unique word (the cost of the bursts and false starts).
	symbols uint64
	// cum[i] is the energy of buf[:i]: the search skips windows that hold nothing above the noise floor.
	cum []float64
	// The noise floor is the mean power of the quietest millisecond of the last two seconds: groups of 20 ms keep the
	// quietest millisecond each, the floor is the least of the groups and of the group being filled.
	blockSum float64
	blockN   int
	groupMin float64
	groupN   int
	groups   [floorGroups]float64
	ngroups  int
	ringMin  float64
	floor    float64
	cnt      Counters
}

// Counters say what became of the unique words the search locked on.
type Counters struct {
	Bursts     uint64 // decoded
	BadHeaders uint64 // the header did not check
	BadBlocks  uint64 // Reed-Solomon could not correct the data
}

// Counters returns the counts since New. Not safe to call concurrently with Push.
func (d *Demod) Counters() Counters { return d.cnt }

// SetLost sets the function told of each burst whose data could not be corrected (nil: none). Call it from the
// goroutine that calls Push.
func (d *Demod) SetLost(f func(Lost)) { d.lost = f }

// IQ returns a copy of the samples [from, to) (indices as in Burst) still held. Inside the functions given to New
// and SetLost the whole burst is held, with what came before it back to the last search position. Not safe to call
// concurrently with Push.
func (d *Demod) IQ(from, to int64) []complex64 {
	from, to = max(from, d.base), min(to, d.base+int64(len(d.buf)))
	if to <= from {
		return nil
	}
	return slices.Clone(d.buf[from-d.base : to-d.base])
}

// NoiseDB is the channel's noise floor in dB of full scale (the mean power of its quietest millisecond of the last
// two seconds); -inf before the first millisecond. Not safe to call concurrently with Push.
func (d *Demod) NoiseDB() float64 { return 10 * math.Log10(d.floor) }

// The search gate: a window whose mean power is under gateFactor times the floor holds no burst that could be read.
const (
	floorBlock  = Rate / 1000
	groupBlocks = 20
	floorGroups = 100
	gateFactor  = 2
)

// New returns a demodulator that calls out for each decoded burst.
func New(out func(Burst)) *Demod { return &Demod{out: out, cum: []float64{0}} }

// keep is the history left in buf when it is compacted.
const keep = 1 << 14

// Push takes the channel's samples at Rate.
func (d *Demod) Push(x []complex64) {
	for _, v := range x {
		i := len(d.buf)
		d.buf = append(d.buf, v)
		var p complex64
		if i >= sps {
			u := d.buf[i-sps]
			re := real(v)*real(u) + imag(v)*imag(u)
			im := imag(v)*real(u) - real(v)*imag(u)
			if m := re*re + im*im; m > 0 {
				inv := float32(1 / math.Sqrt(float64(m)))
				p = complex(re*inv, im*inv)
			}
		}
		d.dif = append(d.dif, p)
		e := float64(real(v)*real(v) + imag(v)*imag(v))
		d.cum = append(d.cum, d.cum[len(d.cum)-1]+e)
		d.blockSum += e
		if d.blockN++; d.blockN == floorBlock {
			d.noteBlock(d.blockSum / floorBlock)
			d.blockSum, d.blockN = 0, 0
		}
	}
	d.run()
	if d.pos > keep {
		cut := d.pos - sps
		n := copy(d.buf, d.buf[cut:])
		copy(d.dif, d.dif[cut:])
		d.buf, d.dif = d.buf[:n], d.dif[:n]
		zero := d.cum[cut]
		for i, v := range d.cum[cut:] {
			d.cum[i] = v - zero
		}
		d.cum = d.cum[:n+1]
		d.base += int64(cut)
		d.pos = sps
	}
}

// noteBlock takes the mean power of a millisecond and updates the floor.
func (d *Demod) noteBlock(p float64) {
	if d.groupN == 0 || p < d.groupMin {
		d.groupMin = p
	}
	if d.groupN++; d.groupN == groupBlocks {
		d.groups[d.ngroups%floorGroups] = d.groupMin
		d.ngroups++
		d.ringMin = d.groups[0]
		for _, v := range d.groups[1:min(d.ngroups, floorGroups)] {
			d.ringMin = min(d.ringMin, v)
		}
		d.groupN = 0
		d.floor = d.ringMin
		return
	}
	d.floor = d.groupMin
	if d.ngroups > 0 {
		d.floor = min(d.floor, d.ringMin)
	}
}

// uwRef[k] turns the phase change into symbol k of the unique word back to zero (set by init, after uwStep).
var uwRef [uwLen]complex64

// match is the squared sum of the phase changes between symbols starting at t, turned back by the unique word:
// (uwLen-1)^2 for a perfect match.
func (d *Demod) match(t int) (float32, complex64) {
	var re, im float32
	for k := 1; k < uwLen; k++ {
		p, r := d.dif[t+k*sps], uwRef[k]
		re += real(p)*real(r) - imag(p)*imag(r)
		im += real(p)*imag(r) + imag(p)*real(r)
	}
	return re*re + im*im, complex(re, im)
}

// correlate compares the phase changes between symbols starting at t with the
// unique word. The magnitude (0..1) is the match, the angle the carrier error
// per symbol.
func (d *Demod) correlate(t int) (float64, float64) {
	_, s := d.match(t)
	c := complex128(s)
	return cmplx.Abs(c) / (uwLen - 1), cmplx.Phase(c)
}

// lockGate2 is lockGate on the squared sum of match.
const lockGate2 = lockGate * lockGate * (uwLen - 1) * (uwLen - 1)

func (d *Demod) run() {
	if d.base+int64(len(d.buf)) < d.wait {
		return // a burst is still arriving
	}
	gate := gateFactor * d.floor * uwSpan
	for d.pos+uwSpan+2*sps <= len(d.buf) {
		if d.cum[d.pos+uwSpan]-d.cum[d.pos] < gate {
			d.pos++
			continue
		}
		if q2, _ := d.match(d.pos); q2 < lockGate2 {
			d.pos++
			continue
		}
		best, bq, bw := d.pos, 0.0, 0.0
		for t := d.pos; t < d.pos+sps; t++ {
			if q, w := d.correlate(t); q > bq {
				best, bq, bw = t, q, w
			}
		}
		// The differential match has a broad top: the sampling instant is
		// where the symbols add up best against the known phases.
		peak := 0.0
		first := max(best-sps/2, d.pos)
		for t := first; t <= best+sps/2 && t+uwSpan <= len(d.buf); t++ {
			if c := d.coherence(t, bw); c > peak {
				best, peak = t, c
			}
		}
		if peak < coherentGate {
			d.pos += sps
			continue
		}
		used, need := d.burst(best, bw)
		if need > 0 {
			d.wait = d.base + int64(need)
			return
		}
		if used > 0 {
			d.pos = best + used
		} else {
			d.pos += sps
		}
	}
}

// reference sums the unique word against its known phases.
func (d *Demod) reference(t int, w float64) (ref complex128, amplitude, power float64) {
	for k := 0; k < uwLen; k++ {
		v := complex128(d.buf[t+k*sps])
		ref += v * cmplx.Rect(1, -(float64(uwPhase[k])*math.Pi/4+w*float64(k)))
		amplitude += cmplx.Abs(v)
		power += real(v)*real(v) + imag(v)*imag(v)
	}
	return ref, amplitude, power
}

func (d *Demod) coherence(t int, w float64) float64 {
	ref, amplitude, _ := d.reference(t, w)
	if amplitude == 0 {
		return 0
	}
	return cmplx.Abs(ref) / amplitude
}

// burst demodulates from the unique word at t. It returns the samples consumed
// (0 when nothing decoded), or the length buf must reach before the burst can be
// read (need > 0): the caller waits for it instead of demodulating the start of
// the burst again with every block.
func (d *Demod) burst(t int, w float64) (used, need int) {
	ref, _, power := d.reference(t, w)
	phase, freq := cmplx.Phase(ref)+w*(uwLen-1), w
	last := uwPhase[uwLen-1]
	sym := uwLen
	bits := make([]byte, 0, 1024)
	pn := newScrambler()
	read := func(n int) bool {
		for len(bits) < n {
			i := t + sym*sps
			if i >= len(d.buf) {
				return false
			}
			phase += freq
			r := cmplx.Phase(complex128(d.buf[i]) * cmplx.Rect(1, -phase))
			k := int(math.Round(r / (math.Pi / 4)))
			e := r - float64(k)*math.Pi/4
			phase += phaseK * e
			freq += freqK * e
			k &= 7
			for _, b := range gray[(k-last+8)%8] {
				bits = append(bits, b^pn.next())
			}
			last = k
			sym++
		}
		return true
	}
	if !read(headerBits) {
		return 0, t + (uwLen+(headerBits+2)/3)*sps + 1
	}
	length, fixed, ok := header(bits[:headerBits])
	if !ok {
		d.cnt.BadHeaders++
		return 0, 0
	}
	l := newLayout(length)
	if !read(headerBits + 8*l.octets()) {
		return 0, t + (uwLen+(headerBits+8*l.octets()+2)/3)*sps + 1
	}
	rx := make([]byte, l.octets())
	for i := range rx {
		for _, b := range bits[headerBits+8*i : headerBits+8*i+8] {
			rx[i] = rx[i]>>1 | b<<7
		}
	}
	data, n, ok := l.decode(rx)
	level, offset := 10*math.Log10(power/uwLen+1e-20), w*SymbolRate/(2*math.Pi)
	if !ok {
		d.cnt.BadBlocks++
		if start := d.base + int64(t); d.lost != nil && start >= d.lostEnd {
			d.lostEnd = d.base + int64(t+sym*sps)
			d.lost(Lost{Reason: "rs", Start: d.base + int64(t), End: d.base + int64(t+sym*sps), LevelDB: level, OffsetHz: offset})
		}
		return 0, 0
	}
	d.cnt.Bursts++
	d.out(Burst{
		Data: data, Bits: length, Corrected: fixed + n,
		LevelDB:  level,
		OffsetHz: offset,
		Start:    d.base + int64(t),
		End:      d.base + int64(t+sym*sps),
	})
	return sym * sps, 0
}
