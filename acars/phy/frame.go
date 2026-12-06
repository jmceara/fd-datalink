package phy

import (
	"math/bits"
)

// Control characters (7-bit values).
const (
	chSOH = 0x01
	chSTX = 0x02
	chETX = 0x03
	chETB = 0x17
	chSYN = 0x16
	chDEL = 0x7F
)

// MaxBlockChars bounds the characters read after SOH before a block is
// abandoned: header (16) + text (220) + terminator and BCS, with margin.
const MaxBlockChars = 280

// withParity returns c (7 bits) with the odd parity bit in bit 7.
func withParity(c byte) byte {
	c &= 0x7F
	if bits.OnesCount8(c)%2 == 0 {
		c |= 0x80
	}
	return c
}

// parityOK reports whether b has an odd number of one bits.
func parityOK(b byte) bool { return bits.OnesCount8(b)&1 == 1 }

// Frame is one received ACARS block. It is valid only during the OnFrame
// call that delivers it; copy what you keep.
type Frame struct {
	// Header fields (7-bit characters, parity removed).
	Mode    byte
	Addr    [7]byte
	Ack     byte
	Label   [2]byte
	BlockID byte
	// MsgNo (4 characters) and Flight (6) lead the text of a downlink block
	// (block identifier a digit); they are empty on an uplink block.
	MsgNo  [4]byte
	Flight [6]byte
	// Text is what follows STX (and, downlink, MsgNo and Flight) up to the
	// terminator; Terminator is ETX (end of message) or ETB (more blocks follow).
	Text       []byte
	Terminator byte
	// HasSTX reports whether an STX was present.
	HasSTX bool
	// BCS is the received check sequence (low byte first).
	BCS uint16
	// Corrected is the number of bits flipped to make the BCS close (0 for a
	// clean block).
	Corrected int
	// LevelDB is the mean envelope level over the block, in dB full scale
	// (the carrier for baseband input; the mean absolute value for audio).
	LevelDB float64
	// StartSample and EndSample are sample indices since the last Reset, at the
	// first bit after the sync word and after the last bit of the BCS suffix.
	StartSample, EndSample uint64

	text [MaxBlockChars]byte
}

// Downlink reports whether the block comes from the aircraft: the block
// identifier is a digit on the downlink and a letter on the uplink.
func (f *Frame) Downlink() bool { return f.BlockID >= '0' && f.BlockID <= '9' }

// syncBytes is "+*" SYN SYN with parity, in transmission order.
var syncBytes = [4]byte{withParity('+'), withParity('*'), withParity(chSYN), withParity(chSYN)}

// syncData is the 32 data bits of the sync word, first transmitted bit in the
// most significant position (the history word of a slicer keeps the newest
// bit in the least significant one).
var syncData = func() (w uint32) {
	for _, b := range syncBytes {
		for i := 0; i < 8; i++ {
			w = w<<1 | uint32(b>>i&1)
		}
	}
	return
}()

// matchSync returns the fewest of the 32 newest bits of h that differ from
// the sync word, read as it is or inverted (the carrier phase has a 180
// degree ambiguity), and whether the inverted reading was the closer one.
func matchSync(h uint64) (errs int, inverted bool) {
	e := bits.OnesCount32(uint32(h) ^ syncData)
	if e > 16 {
		return 32 - e, true
	}
	return e, false
}
