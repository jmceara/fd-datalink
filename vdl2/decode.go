package vdl2

import (
	"fmt"
	"strings"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// Decoder reads AVLC frames up through every layer it knows. It keeps the state that spans frames (reassembly of
// packets split over several frames); it is not safe for concurrent use: one per channel, or behind a lock.
type Decoder struct {
	up *upper
}

// NewDecoder returns a decoder.
func NewDecoder() *Decoder { return &Decoder{up: newUpper()} }

// Decoded is one AVLC frame read as far as its layers go. Exactly one of the content fields is set when the frame
// carries something above the link (none for supervisory frames and frames without information).
type Decoded struct {
	Frame *avlc.Frame
	// XID is the content of an XID frame.
	XID *avlc.XID
	// ACARS is the ACARS block of the frame (Mode, Text and the block fields set; Time and the channel from meta).
	ACARS *message.Message
	// Packet is what an information frame of the ATN subnetwork carried (ISO 8208 and the layers above).
	Packet *Packet
	// Err says why the information field could not be read further, when it could not.
	Err string
}

// Decode reads one frame. meta describes the reception (it fills the ACARS message).
func (d *Decoder) Decode(f *avlc.Frame, meta message.Meta) *Decoded {
	out := &Decoded{Frame: f}
	switch f.Kind() {
	case "XID":
		x, err := avlc.ParseXID(f.Info)
		if err != nil {
			out.Err = err.Error()
			break
		}
		out.XID = &x
	case "I", "UI":
		if m, ok := ACARS(f, meta); ok {
			out.ACARS = &m
			break
		}
		if len(f.Info) > 0 {
			out.Packet = d.up.packet(f, meta.Time)
		}
	}
	return out
}

// XIDKind names an XID frame (ETSI EN 301 841-2 table 5.12) the way it reads: "Ground Station Information
// Frame", "Link Establishment", "Handoff Initiation" and so on, with "Response" after a response's name.
func (dd *Decoded) XIDKind() string {
	if dd.XID == nil {
		return ""
	}
	f := dd.Frame
	k := dd.XID.Kind(f.Response(), f.PollFinal(), f.Dst.Type == avlc.TypeAllStations)
	name := map[string]string{
		"GSIF": "Ground Station Information Frame", "LE": "Link Establishment", "LCR": "Link Connection Refused",
		"LPM": "Link Parameter Modification", "HO": "Handoff Initiation", "HO (broadcast)": "Broadcast Handoff",
		"HO (request)": "Handoff Request",
	}
	short := strings.TrimPrefix(strings.TrimPrefix(k, "XID_CMD_"), "XID_RSP_")
	n := name[short]
	if n == "" {
		n = short
	}
	if strings.HasPrefix(k, "XID_RSP_") {
		if short == "HO" {
			n = "Handoff"
		}
		n += " Response"
	}
	return n
}

// Summary is a short name of what the frame carried: "ACARS", "XID: Link Establishment", "X.25 Data / CLNP / COTP DT
// / CPDLC", or "" for a frame with nothing above the link.
func (dd *Decoded) Summary() string {
	switch {
	case dd.ACARS != nil:
		return "ACARS"
	case dd.XID != nil:
		return "XID: " + dd.XIDKind()
	case dd.Packet != nil:
		return dd.Packet.Summary()
	case dd.Err != "":
		return "unreadable"
	}
	return ""
}

// Text describes the frame and everything it carried, one item per line, the way an operator reads it.
func (dd *Decoded) Text() string {
	var b strings.Builder
	f := dd.Frame
	cr := "Command"
	if f.Response() {
		cr = "Response"
	}
	fmt.Fprintf(&b, "%s -> %s: %s, %s\n", describe(f.Src, true, f.OnGround()), describe(f.Dst, false, false), cr, linkControl(f))
	switch {
	case dd.ACARS != nil:
		m := dd.ACARS
		fmt.Fprintf(&b, "ACARS: Reg %s Flight %s Mode %c Label %s Block %c", m.Registration, m.Flight, nz(m.ModeChar), m.Label, nz(m.BlockID))
		if m.MsgNo != "" {
			fmt.Fprintf(&b, " Msg %s", m.MsgNo)
		}
		if m.MoreToCome {
			b.WriteString(" More")
		}
		b.WriteString("\n")
		if m.Text != "" {
			b.WriteString(m.Text)
			b.WriteString("\n")
		}
	case dd.XID != nil:
		fmt.Fprintf(&b, "XID: %s\n", dd.XIDKind())
		for _, p := range dd.XID.Params {
			fmt.Fprintf(&b, " %s: %s\n", p.Name(), p.Text())
		}
	case dd.Packet != nil:
		dd.Packet.write(&b)
	case dd.Err != "":
		fmt.Fprintf(&b, "%s\n", dd.Err)
	}
	return strings.TrimRight(b.String(), "\n")
}

func nz(c byte) byte {
	if c == 0 {
		return ' '
	}
	return c
}

// describe names an address with its type, and the air/ground state for the sender.
func describe(a avlc.Address, source, ground bool) string {
	s := fmt.Sprintf("%06X", a.Addr)
	switch a.Type {
	case avlc.TypeAircraft:
		if source {
			if ground {
				return s + " (Aircraft, On ground)"
			}
			return s + " (Aircraft, Airborne)"
		}
		return s + " (Aircraft)"
	case avlc.TypeGroundICAO, avlc.TypeGroundDelegated:
		return s + " (Ground station)"
	case avlc.TypeAllStations:
		return s + " (All stations)"
	}
	return fmt.Sprintf("%s (type %d)", s, a.Type)
}

// linkControl describes the control field.
func linkControl(f *avlc.Frame) string {
	k := f.Kind()
	switch {
	case k == "I":
		return fmt.Sprintf("I N(S)=%d N(R)=%d P=%d", f.SendSeq(), f.RecvSeq(), b2i(f.PollFinal()))
	case k == "RR" || k == "RNR" || k == "REJ" || k == "SREJ":
		return fmt.Sprintf("%s N(R)=%d P/F=%d", k, f.RecvSeq(), b2i(f.PollFinal()))
	}
	return fmt.Sprintf("%s P/F=%d", k, b2i(f.PollFinal()))
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
