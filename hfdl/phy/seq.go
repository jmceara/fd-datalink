package phy

import (
	"fmt"
	"math"
)

// SymbolRate is the HFDL symbol rate (Annex 10 Vol III 11.3.1.5).
const SymbolRate = 1800

// CarrierHz is the offset of the PSK carrier above the channel's SSB reference frequency, the frequency every
// HFDL table lists (11.3.1.10).
const CarrierHz = 1440

// The burst (appendix 2.2.2.1, Figure A.1).
const (
	prekeyLen   = 448 // symbols at 180 degrees
	preambleLen = 531 // A, A, M1, M2, T
	seqLen      = 127 // A and M1
	m2Len       = 15
	tLen        = 135 // T: the probe sequence nine times
	frameData   = 30  // information symbols of a data segment frame
	frameProbe  = 15  // known symbols after them
	frameLen    = frameData + frameProbe
)

// The known sequences of Figure A.1, left-most bit sent first, 0 = 0 and 1 = 180 degrees. The figure's text of
// M1 has lost seven bits in the published copy; this is the m-sequence (x^7 + x^6 + x^5 + x^4 + 1 read as the
// recurrence s[n] = s[n-1] ^ s[n-2] ^ s[n-3] ^ s[n-7]) that agrees with every bit that is there, and its shifts
// were read on the air.
const (
	seqA     = "0101101110111100011101000101011100000011110110011000100100111001111100100000100011010101001101101001010000101100001100101111111"
	seqM1    = "0111011011110100010110010111110001000000110011011000111001110101110000100110000010101011010010010100111100100011010100001111111"
	seqProbe = "000100110101111"
	// scramblePattern is the 120-bit scrambling pattern of 2.2.2.1.7, most significant bit first.
	scramblePattern = "131BC4250F8C15EFCD6AEC996E2368"
)

// Mode is the data rate and the interleaver of a burst.
type Mode struct {
	BitRate int  // 300, 600, 1200 or 1800 bit/s
	Long    bool // the 4.2 s interleaver: the burst takes two slots
}

// String is like "1200 bit/s, single slot".
func (m Mode) String() string {
	return fmt.Sprintf("%d bit/s, %s slot", m.BitRate, map[bool]string{false: "single", true: "double"}[m.Long])
}

// Slots is 1 for the 1.8 s interleaver and 2 for the 4.2 s one.
func (m Mode) Slots() int {
	if m.Long {
		return 2
	}
	return 1
}

// Bits is the number of bits a burst carries: user data, flush and fill (Table 2-2).
func (m Mode) Bits() int {
	if s, ok := specOf(m); ok {
		return s.bits()
	}
	return 0
}

// Symbols is the length of a burst in symbols, prekey included.
func (m Mode) Symbols() int {
	if s, ok := specOf(m); ok {
		return prekeyLen + preambleLen + s.frames*frameLen
	}
	return 0
}

// spec is everything the receiver needs to know about a mode.
type spec struct {
	Mode
	m1Shift    int // M1 is seqM1 rotated left by this many symbols (Figure A.1)
	bitsPerSym int // coded chips per PSK symbol (Table 2-1)
	repeat     int // 2 for the rate 1/4 code of 300 bit/s (each chip of the rate 1/2 code sent twice)
	frames     int // data segment frames (72 or 168)
	columns    int // interleaver columns N (Table 2-6); rows are always 40
	step       int // column decrement while unloading the interleaver (17 or 23)
}

func (s spec) dataSymbols() int { return s.frames * frameData }
func (s spec) chips() int       { return s.dataSymbols() * s.bitsPerSym }
func (s spec) bits() int        { return s.chips() / 2 / s.repeat }

// specs lists the modes in the order of Figure A.1. The shifts of the long interleaver at 1200 and 1800 bit/s
// sit on one line of the figure; their order was confirmed by the reference decoder on synthetic bursts.
var specs = [8]spec{
	{Mode{300, false}, 72, 1, 2, 72, 54, 17},
	{Mode{600, false}, 82, 1, 1, 72, 54, 17},
	{Mode{1200, false}, 113, 2, 1, 72, 108, 17},
	{Mode{1800, false}, 123, 3, 1, 72, 162, 17},
	{Mode{300, true}, 61, 1, 2, 168, 126, 23},
	{Mode{600, true}, 103, 1, 1, 168, 126, 23},
	{Mode{1200, true}, 93, 2, 1, 168, 252, 23},
	{Mode{1800, true}, 9, 3, 1, 168, 378, 23},
}

// Modes lists the eight modes.
func Modes() []Mode {
	m := make([]Mode, len(specs))
	for i, s := range specs {
		m[i] = s.Mode
	}
	return m
}

func specOf(m Mode) (spec, bool) {
	for _, s := range specs {
		if s.Mode == m {
			return s, true
		}
	}
	return spec{}, false
}

// Known symbols as +1 / -1.
var (
	symA     [seqLen]float32
	symProbe [frameProbe]float32
	// symM12[i] is M1 and M2 of specs[i] (142 symbols).
	symM12 [len(specs)][seqLen + m2Len]float32
	// symPre[i] is the whole preamble of specs[i].
	symPre [len(specs)][preambleLen]float32
	// scramble[j] is 1 when information symbol j (counted from the first of the burst, modulo 120) is turned by
	// 180 degrees.
	scramble [120]byte
)

func pm(c byte) float32 { return 1 - 2*float32(c-'0') }

func init() {
	for i := range symA {
		symA[i] = pm(seqA[i])
	}
	for i := range symProbe {
		symProbe[i] = pm(seqProbe[i])
	}
	for k := range symAA {
		symAA[k] = symA[k%seqLen]
	}
	for k := 1; k < aaLen; k++ {
		diffAA[k] = symAA[k] * symAA[k-1]
	}
	for k, s := range specs {
		for i := 0; i < seqLen+m2Len; i++ {
			symM12[k][i] = pm(seqM1[(i%seqLen+s.m1Shift)%seqLen])
		}
		n := copy(symPre[k][:], symA[:])
		n += copy(symPre[k][n:], symA[:])
		n += copy(symPre[k][n:], symM12[k][:])
		for n < preambleLen {
			n += copy(symPre[k][n:], symProbe[:])
		}
	}
	for i, c := range scramblePattern {
		v := byte(c - '0')
		if c >= 'A' {
			v = byte(c-'A') + 10
		}
		for b := 0; b < 4; b++ {
			scramble[4*i+b] = v >> (3 - b) & 1
		}
	}
}

// Constellations: point k of M-PSK is at k*360/M degrees (counter-clockwise); label[M][k] holds its chips, the
// first chip out of the interleaver in bit 0. Table 2-7 gives the labels 00 01 11 10 and 000 001 011 010 110 111 101
// 100 and says the right-most chip is the first; the reference decoder, which reads the stations' 1200 and 1800
// bit/s bursts, takes the left-most chip as the first (measured: only that reading decodes there). The tables below
// are Table 2-7 with the chips in that order, the left-most label chip in bit 0.
var (
	label2 = [2]byte{0, 1}
	label4 = [4]byte{0b00, 0b10, 0b11, 0b01}
	label8 = [8]byte{0b000, 0b100, 0b110, 0b010, 0b011, 0b111, 0b101, 0b001}
	// point8[k] is e^(j*k*pi/4); the 2- and 4-point constellations use every 4th and 2nd.
	point8 [8]complex64
	// symbolOf[bits][chips] is the point index k of the chips.
	symbolOf [4][8]byte
)

func init() {
	for k := range point8 {
		point8[k] = complex(float32(math.Cos(float64(k)*math.Pi/4)), float32(math.Sin(float64(k)*math.Pi/4)))
	}
	for k, c := range label2 {
		symbolOf[1][c] = byte(k)
	}
	for k, c := range label4 {
		symbolOf[2][c] = byte(k)
	}
	for k, c := range label8 {
		symbolOf[3][c] = byte(k)
	}
}

// labels returns the label table of a constellation of 2^b points.
func labels(b int) []byte {
	switch b {
	case 1:
		return label2[:]
	case 2:
		return label4[:]
	}
	return label8[:]
}

// point returns point k of a 2^b-point constellation.
func point(b, k int) complex64 { return point8[(k<<(3-b))&7] }
