// Package vdl2 turns what a VDL mode 2 channel carries into datalink messages:
// ACARS over AVLC becomes a message.Message of ModeVDL2.
package vdl2

import (
	"github.com/jmceara/fd-datalink/acars/phy"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// MinFreqHz is where the channels allocated to VDL mode 2 start (136.650 to
// 136.975 MHz): a channel at or above it is received as VDL mode 2.
const MinFreqHz = 136_650_000

// IsChannel reports whether a frequency is a VDL mode 2 channel.
func IsChannel(freqHz int64) bool { return freqHz >= MinFreqHz }

const (
	soh, stx, etx, etb = 0x01, 0x02, 0x03, 0x17
	// header is mode, address (7), acknowledgement, label (2), block identifier.
	header = 12
)

// ACARS reads an ACARS block carried in an AVLC information field (the octets
// FF FF 01 followed by the block as on a VHF ACARS channel, ARINC 618). It
// reports false for any other content. Only the message text fields are set;
// the caller adds nothing but what it knows about the reception.
func ACARS(f *avlc.Frame, meta message.Meta) (message.Message, bool) {
	p := f.Info
	if len(p) < 3+header+1 || p[0] != 0xFF || p[1] != 0xFF || p[2] != soh {
		return message.Message{}, false
	}
	c := make([]byte, 0, len(p)-3)
	for _, b := range p[3:] {
		c = append(c, b&0x7F)
	}
	end := -1
	for i := header; i < len(c); i++ {
		if c[i] == etx || c[i] == etb {
			end = i
			break
		}
	}
	if end < 0 {
		return message.Message{}, false
	}
	a := phy.Frame{Mode: c[0], Ack: c[8], BlockID: c[11], Terminator: c[end]}
	copy(a.Addr[:], c[1:8])
	copy(a.Label[:], c[9:11])
	text := c[header:end]
	if len(text) > 0 && text[0] == stx {
		a.HasSTX, text = true, text[1:]
	}
	if a.Downlink() && len(text) >= 10 {
		copy(a.MsgNo[:], text[:4])
		copy(a.Flight[:], text[4:10])
		text = text[10:]
	}
	a.Text = text
	m := message.FromFrame(&a, meta)
	m.Mode = message.ModeVDL2
	return m, true
}
