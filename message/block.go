package message

import "github.com/jmceara/fd-datalink/acars/phy"

// Octets of an ACARS block that matter when reading one carried by another link.
const (
	soh, stx, etx = 0x01, 0x02, 0x03
	// blockHeader is mode, address (7), acknowledgement, label (2), block identifier.
	blockHeader = 12
)

// FromBlock reads an ACARS block carried as octets by another link (VDL mode 2, HFDL): SOH, the header, the
// optional STX and text, then ETX or ETB (ARINC 618); the parity bits are dropped and what follows the terminator
// is ignored. It reports false when p is not such a block. The message has mode ModeACARS: the caller sets its own.
func FromBlock(p []byte, meta Meta) (Message, bool) {
	if len(p) < 1+blockHeader+1 || p[0]&0x7F != soh {
		return Message{}, false
	}
	c := make([]byte, 0, len(p)-1)
	for _, b := range p[1:] {
		c = append(c, b&0x7F)
	}
	end := -1
	for i := blockHeader; i < len(c); i++ {
		if c[i] == etx || c[i] == etb {
			end = i
			break
		}
	}
	if end < 0 {
		return Message{}, false
	}
	a := phy.Frame{Mode: c[0], Ack: c[8], BlockID: c[11], Terminator: c[end]}
	copy(a.Addr[:], c[1:8])
	copy(a.Label[:], c[9:11])
	text := c[blockHeader:end]
	if len(text) > 0 && text[0] == stx {
		a.HasSTX, text = true, text[1:]
	}
	if a.Downlink() && len(text) >= 10 {
		copy(a.MsgNo[:], text[:4])
		copy(a.Flight[:], text[4:10])
		text = text[10:]
	}
	a.Text = text
	return FromFrame(&a, meta), true
}
