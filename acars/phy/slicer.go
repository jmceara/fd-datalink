package phy

import (
	"math"
	"math/bits"
)

type slState uint8

const (
	slHunt slState = iota
	slBody
	slDone // finished a good block, waiting for arbitration
)

// rot[k%4] = j^(-k): the MSK baseband turns by 90 degrees every bit.
var rot = [4]complex128{1, -1i, -1, 1i}

const (
	pllGain = 0.06 // carrier phase loop: share of the phase error taken per bit
	clkGain = 0.25 // bit clock loop: share of the timing error added per bit
)

// slicer reads the matched-filter output at every bit boundary of one sample
// phase and runs the block state machine on it.
//
// Coherent detection. After the mixer the signal is MSK baseband whose phase
// at bit boundary k is theta0 + k*90deg + 180deg*d_k (d_k the data bit, the
// modulation being the precoded kind), so d_k is the sign of the real part of
// z(kT)*conj(ref)*j^-k. The matched filter is a half-sine of two bit periods
// centred on the boundary: neighbouring bits then land on the imaginary axis,
// so there is no intersymbol term and the imaginary part is a free phase error
// for the loop that tracks ref. A wrong bit is a single wrong bit, as the
// error correction assumes.
type slicer struct {
	id    int
	next  uint64 // sample index of the next bit boundary
	state slState
	ref   complex128 // carrier phase reference (unit)
	k     int        // bit counter (the j^-k derotation)
	h     uint64     // history of the polarity bit, newest in bit 0
	nbits int
	trAcc float64 // accumulated timing error

	// locked block
	inv     bool                             // the polarity bit is the inverse of the data bit
	logC    [8*(MaxBlockChars+8) + 2]float32 // confidence of each data bit
	data    [8*(MaxBlockChars+8) + 2]bool
	nlog    int
	endChar int // index of the last character of the block, -1 until ETX/ETB seen
	badPar  int
	start   uint64
	cum0    float64

	fr Frame
}

func (s *slicer) reset(id int, next uint64) {
	*s = slicer{id: id, next: next, ref: 1, endChar: -1}
}

// release returns the slicer to hunting after a block was delivered.
func (s *slicer) release() {
	s.state, s.h, s.nbits, s.nlog, s.endChar, s.badPar = slHunt, 0, 0, 0, -1, 0
}

func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }

// charAt assembles character k (0 = the one right after the sync word).
func (s *slicer) charAt(k int) (c byte) {
	for j := 0; j < 8; j++ {
		if s.data[k*8+j] {
			c |= 1 << j
		}
	}
	return
}

// matched returns the matched-filter output centred on sample c.
func (d *Demod) matched(c uint64) complex128 {
	m := uint64(d.sps - 1)
	z := d.zh[c&d.zmask]
	w := d.pw[m]
	re, im := w*real(z), w*imag(z)
	for i := uint64(0); i < m; i++ { // the half-sine is symmetric
		a, b := d.zh[(c-m+i)&d.zmask], d.zh[(c+m-i)&d.zmask]
		w := d.pw[i]
		re += w * (real(a) + real(b))
		im += w * (imag(a) + imag(b))
	}
	return complex(re, im)
}

// slice handles the bit boundary at sl.next; the current sample is sps later,
// so the neighbours at ±1 sample are complete for the clock tracker.
func (d *Demod) slice(sl *slicer) {
	c := sl.next
	cr := complex(real(sl.ref), -imag(sl.ref)) * rot[sl.k&3]
	v := d.mf[c&d.zmask] * cr
	y, q := real(v), imag(v)
	adv := uint64(d.sps)
	if mag := math.Sqrt(y*y + q*q); mag > 0 {
		// Carrier phase: decision-directed loop on the imaginary part.
		e := pllGain * q / mag
		if y < 0 {
			e = -e
		}
		sl.ref *= complex(1, e) // small angle; the norm is restored below
		if n := real(sl.ref)*real(sl.ref) + imag(sl.ref)*imag(sl.ref); n > 0 {
			sl.ref *= complex(1/math.Sqrt(n), 0)
		}
		if sl.state == slBody {
			// Bit clock: the output peaks when the window lines up with the bit.
			ey := math.Abs(real(d.mf[(c-1)&d.zmask] * cr))
			ly := math.Abs(real(d.mf[(c+1)&d.zmask] * cr))
			if t := ey + ly + math.Abs(y); t > 0 {
				sl.trAcc += clkGain * (ly - ey) / t
			}
			if sl.trAcc >= 0.5 {
				adv++
				sl.trAcc = 0
			} else if sl.trAcc <= -0.5 {
				adv--
				sl.trAcc = 0
			}
		}
	}
	if d.tap != nil && sl.state == slBody {
		d.trace(sl, c, cr)
	}
	sl.k++
	pol := y > 0
	conf := float32(math.Abs(y))

	switch sl.state {
	case slHunt:
		sl.h = sl.h<<1 | b2u(pol)
		if sl.nbits < 64 {
			sl.nbits++
		}
		if sl.nbits >= 32 {
			if errs, inv := matchSync(sl.h); errs <= d.cfg.SyncMaxErrors {
				d.stats.SyncHits++
				sl.state, sl.inv = slBody, inv
				sl.nlog, sl.endChar, sl.badPar = 0, -1, 0
				sl.start = c + uint64(d.sps)
				sl.cum0 = d.cumAbs
				if d.tap != nil {
					d.tap.lock(sl.id)
				}
			}
		}
	case slBody:
		if sl.nlog+1 >= len(sl.data) {
			d.abort(sl)
			break
		}
		sl.data[sl.nlog] = pol != sl.inv
		sl.logC[sl.nlog] = conf
		sl.nlog++
		if sl.nlog%8 == 0 {
			d.charDone(sl, sl.nlog/8-1)
		}
	case slDone:
		// waiting for the other slicers; nothing to read
	}
	sl.next += adv
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

func (d *Demod) abort(sl *slicer) {
	d.stats.Aborted++
	sl.release()
}

// charDone runs after character k was fully received.
func (d *Demod) charDone(sl *slicer, k int) {
	c := sl.charAt(k)
	if k == 0 { // must be SOH, tolerating one wrong bit
		if bits.OnesCount8(c^chSOH) > 1 {
			d.stats.AbortSOH++
			d.abort(sl)
		}
		return
	}
	if sl.endChar < 0 {
		if !parityOK(c) {
			if sl.badPar++; sl.badPar > 12 {
				d.stats.AbortPar++
				d.abort(sl)
				return
			}
		}
		if v := c & 0x7F; v == chETX || v == chETB {
			sl.endChar = k
		} else if c == chDEL && k >= 16 && damagedEnd(sl.charAt(k-3)) && d.deliver(sl, k-3) {
			// The DEL that follows the BCS shows where a block whose
			// terminator took a bit error ended; without this the slicer
			// reads on into the noise and the block is lost.
		} else if k > MaxBlockChars {
			d.stats.AbortLong++
			d.abort(sl)
		}
		return
	}
	if k == sl.endChar+3 { // BCS low, BCS high, DEL received
		d.finish(sl)
	}
}

// damagedEnd reports that c is one bit away from ETX or ETB as sent (odd
// parity included), without reading as either.
func damagedEnd(c byte) bool {
	return bits.OnesCount8(c^withParity(chETX)) == 1 || bits.OnesCount8(c^withParity(chETB)) == 1
}

// finish delivers the block that ends at sl.endChar, or drops the lock.
func (d *Demod) finish(sl *slicer) {
	if sl.endChar < 13 { // shorter than a header: not a block
		d.abort(sl)
		return
	}
	if !d.deliver(sl, sl.endChar) {
		sl.release()
	}
}

// deliver assembles the block whose terminator is character endChar, tries the
// correction and queues the result. It reports false, leaving the lock as it
// was, when no unique correction exists or the repaired block does not end in
// ETX or ETB.
func (d *Demod) deliver(sl *slicer, endChar int) bool {
	n := endChar + 2             // chars 1..endChar+2 → bytes covered by the CRC
	buf, conf := &d.blk, &d.conf // in the Demod: no allocation per block
	for i := 0; i < n; i++ {
		buf[i] = 0
		for j := 0; j < 8; j++ {
			if sl.data[(i+1)*8+j] {
				buf[i] |= 1 << j
			}
			conf[i*8+j] = sl.logC[(i+1)*8+j]
		}
	}
	nPar := endChar // bytes 0..endChar-1 are the characters 1..endChar
	var flips [8]int
	nf, ok := d.cor.run(buf[:n], nPar, conf[:8*n], d.cfg.MaxFlips, d.cfg.CorrectBudget, flips[:])
	if !ok {
		if sl.endChar < 0 { // speculative: the lock goes on
			return false
		}
		if CRC16(0, buf[:n]) == 0 {
			d.stats.ParityFail++
		} else {
			d.stats.CRCFail++
		}
		if d.tap != nil {
			d.refused(sl, buf[:nPar], CRC16(0, buf[:n]) == 0)
		}
		return false
	}
	for _, p := range flips[:nf] {
		buf[p/8] ^= 1 << uint(p%8)
	}
	if v := buf[endChar-1] & 0x7F; v != chETX && v != chETB {
		return false
	}
	fr := &sl.fr
	*fr = Frame{Corrected: nf}
	fr.fill(buf[:n], endChar)
	fr.StartSample = sl.start
	fr.EndSample = d.n
	avg := (d.cumAbs - sl.cum0) / float64(d.n-sl.start+1)
	fr.LevelDB = 20 * math.Log10(math.Max(avg, 1e-9))
	sl.state = slDone
	if len(d.pending) == 0 {
		d.pendEnd = d.n
	}
	d.pending = append(d.pending, sl.id)
	return true
}

// fill parses the verified bytes (character 1 first, BCS last).
func (f *Frame) fill(b []byte, endChar int) {
	c := func(i int) byte { return b[i] & 0x7F }
	// chars: 1 mode, 2..8 address, 9 ack, 10..11 label, 12 block id, 13 STX?
	f.Mode = c(0)
	for i := 0; i < 7; i++ {
		f.Addr[i] = c(1 + i)
	}
	f.Ack = c(8)
	f.Label[0], f.Label[1] = c(9), c(10)
	f.BlockID = c(11)
	end := endChar - 1 // index of the terminator in b
	f.Terminator = c(end)
	textFrom := 12
	if end > 12 && c(12) == chSTX {
		f.HasSTX = true
		textFrom = 13
	}
	if textFrom <= end {
		for i := textFrom; i < end; i++ {
			f.text[i-textFrom] = c(i)
		}
		f.Text = f.text[:end-textFrom]
	}
	if f.HasSTX && f.Downlink() && len(f.Text) >= 10 {
		copy(f.MsgNo[:], f.Text[:4])
		copy(f.Flight[:], f.Text[4:10])
		f.Text = f.Text[10:]
	}
	f.BCS = uint16(b[end+1]) | uint16(b[end+2])<<8
}
