// Package vdl2 turns what a VDL mode 2 channel carries into datalink messages:
// ACARS over AVLC becomes a message.Message of ModeVDL2.
package vdl2

import (
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// ACARS reads an ACARS block carried in an AVLC information field (the octets
// FF FF 01 followed by the block as on a VHF ACARS channel, ARINC 618). It
// reports false for any other content. Only the message text fields are set;
// the caller adds nothing but what it knows about the reception.
func ACARS(f *avlc.Frame, meta message.Meta) (message.Message, bool) {
	p := f.Info
	if len(p) < 3 || p[0] != 0xFF || p[1] != 0xFF || p[2] != 0x01 {
		return message.Message{}, false
	}
	m, ok := message.FromBlock(p[2:], meta)
	m.Mode = message.ModeVDL2
	return m, ok
}
