package phy

import (
	"math"
	"math/cmplx"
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
	// unique word symbol.
	Start int64
}

// Demod finds and decodes the bursts of one channel.
type Demod struct {
	out  func(Burst)
	buf  []complex128
	base int64 // sample index of buf[0]
	pos  int   // next candidate start in buf
}

// New returns a demodulator that calls out for each decoded burst.
func New(out func(Burst)) *Demod { return &Demod{out: out} }

// Push takes the channel's samples at Rate.
func (d *Demod) Push(x []complex64) {
	for _, v := range x {
		d.buf = append(d.buf, complex128(v))
	}
	d.run()
	if d.pos > 1<<14 {
		n := copy(d.buf, d.buf[d.pos:])
		d.buf, d.base, d.pos = d.buf[:n], d.base+int64(d.pos), 0
	}
}

// correlate compares the phase changes between symbols starting at t with the
// unique word. The magnitude (0..1) is the match, the angle the carrier error
// per symbol.
func (d *Demod) correlate(t int) (float64, float64) {
	var sum complex128
	for k := 1; k < uwLen; k++ {
		p := d.buf[t+k*sps] * cmplx.Conj(d.buf[t+(k-1)*sps])
		m := cmplx.Abs(p)
		if m == 0 {
			return 0, 0
		}
		sum += p / complex(m, 0) * expTable[(8-uwStep[k])%8]
	}
	return cmplx.Abs(sum) / (uwLen - 1), cmplx.Phase(sum)
}

var expTable = func() (t [8]complex128) {
	for i := range t {
		t[i] = cmplx.Rect(1, float64(i)*math.Pi/4)
	}
	return t
}()

func (d *Demod) run() {
	for d.pos+uwSpan+2*sps <= len(d.buf) {
		q, _ := d.correlate(d.pos)
		if q < lockGate {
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
		used, wait := d.burst(best, bw)
		if wait {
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
		v := d.buf[t+k*sps]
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
// (0 when nothing decoded) or wait when more input is needed.
func (d *Demod) burst(t int, w float64) (used int, wait bool) {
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
			r := cmplx.Phase(d.buf[i] * cmplx.Rect(1, -phase))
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
		return 0, true
	}
	length, fixed, ok := header(bits[:headerBits])
	if !ok {
		return 0, false
	}
	l := newLayout(length)
	if !read(headerBits + 8*l.octets()) {
		return 0, true
	}
	rx := make([]byte, l.octets())
	for i := range rx {
		for _, b := range bits[headerBits+8*i : headerBits+8*i+8] {
			rx[i] = rx[i]>>1 | b<<7
		}
	}
	data, n, ok := l.decode(rx)
	if !ok {
		return 0, false
	}
	d.out(Burst{
		Data: data, Bits: length, Corrected: fixed + n,
		LevelDB:  10 * math.Log10(power/uwLen+1e-20),
		OffsetHz: w * SymbolRate / (2 * math.Pi),
		Start:    d.base + int64(t),
	})
	return sym * sps, false
}
