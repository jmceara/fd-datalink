package vdl2

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

// The vectors below are built field by field from the public descriptions of the protocols (ITU-T X.25, X.233,
// X.224, ISO 9542 and ISO 10747 headers; ETSI EN 303 214 tables 5 and 6), not taken from another decoder.

var (
	air = avlc.Address{Type: avlc.TypeAircraft, Addr: 0xE48C21}
	gnd = avlc.Address{Type: avlc.TypeGroundDelegated, Addr: 0x10A2C4}
	t0  = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
)

func iframe(info []byte) *avlc.Frame {
	return &avlc.Frame{Src: air, Dst: gnd, Control: 0x00, Info: info}
}

// x25data is a modulo 8 data packet on LCN 1.
func x25data(more bool, ps int, data []byte) []byte {
	t := byte(ps<<1) & 0x0E
	if more {
		t |= 0x10
	}
	return append([]byte{0x10, 0x01, t}, data...)
}

var (
	nsapDst = []byte{0x47, 0x00, 0x27, 0x81, 0x42, 0x52, 0x41, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x10, 0x00, 0x00, 0x00, 0x00, 0x01}
	nsapSrc = []byte{0x47, 0x00, 0x27, 0x41, 0x42, 0x52, 0x41, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0xE4, 0x8C, 0x21, 0x00, 0x00, 0x02}
)

// clnpDT builds a CLNP data PDU; seg != nil adds the segmentation part (id, offset, total) with the more flag.
func clnpDT(data []byte, seg []int, more bool) []byte {
	h := []byte{0x81, 0, 0x01, 20, 0x1C, 0, 0, 0, 0, byte(len(nsapDst))}
	h = append(h, nsapDst...)
	h = append(h, byte(len(nsapSrc)))
	h = append(h, nsapSrc...)
	if seg != nil {
		h[4] |= 0x80
		if more {
			h[4] |= 0x40
		}
		h = append(h, byte(seg[0]>>8), byte(seg[0]), byte(seg[1]>>8), byte(seg[1]), 0, 0)
	}
	h = append(h, 0xC3, 0x02, 0x01, 0x00) // a QoS option
	h[1] = byte(len(h))
	if seg != nil {
		n := len(h) + seg[2]
		h[len(h)-6], h[len(h)-5] = byte(n>>8), byte(n)
	}
	n := len(h) + len(data)
	h[5], h[6] = byte(n>>8), byte(n)
	return append(h, data...)
}

// The connection request of an ATN transport connection carrying the session and presentation short connects.
var cotpCR = append([]byte{
	0x11, 0xE0 | 0x0F, 0x00, 0x00, 0x12, 0x34, 0x40, // CR, credit 15, dst ref 0, src ref 1234, class 4
	0xC1, 0x02, 0x00, 0x01, // calling TSAP
	0xC2, 0x02, 0x00, 0x02, // called TSAP
	0xC4, 0x01, 0x01, // version
}, 0xE8, 0x02, 0xAA, 0xBB)

func TestPacket_CallRequest(t *testing.T) {
	d := NewDecoder()
	info := []byte{0x10, 0x01, 0x0B, 0x04, 0x12, 0x34, 0x02, 0x42, 0x07, 0xC1, 0x01, 0x80}
	dd := d.Decode(iframe(info), message.Meta{Time: t0})
	p := dd.Packet
	if p == nil || p.X25.Type != "Call Request" || p.X25.Modulo != 8 || p.X25.LCN != 1 || p.X25.Called != "1234" || p.X25.Calling != "" {
		t.Fatalf("%+v", p)
	}
	if !bytes.Equal(p.X25.Facilities, []byte{0x42, 0x07}) || p.X25.SNDCF() != "ATN mobile SNDCF" {
		t.Errorf("facilities %x sndcf %q", p.X25.Facilities, p.X25.SNDCF())
	}
	if dd.Summary() != "X.25 Call Request" || !strings.Contains(dd.Text(), "ATN mobile SNDCF") {
		t.Errorf("%q\n%s", dd.Summary(), dd.Text())
	}
}

func TestPacket_ClearAndFlowControl(t *testing.T) {
	u := newUpper()
	p := u.packet(iframe([]byte{0x10, 0x01, 0x13, 0x00, 0x7A}), t0)
	if p.X25.Type != "Clear Request" || !p.X25.HasCause || p.X25.Diag != 0x7A {
		t.Errorf("%+v", p.X25)
	}
	p = u.packet(iframe([]byte{0x10, 0x01, 0xA1}), t0) // RR modulo 8, P(R)=5
	if p.X25.Type != "Receive Ready" || p.X25.PR != 5 {
		t.Errorf("%+v", p.X25)
	}
	p = u.packet(iframe([]byte{0x20, 0x01, 0x06, 0x0B, 0x81}), t0) // modulo 128 data, P(S)=3 P(R)=5 M
	if p.X25.Modulo != 128 || p.X25.Type != "Data" || p.X25.PS != 3 || p.X25.PR != 5 || !p.X25.More {
		t.Errorf("%+v", p.X25)
	}
}

func TestPacket_CLNPTransportSession(t *testing.T) {
	u := newUpper()
	p := u.packet(iframe(x25data(false, 0, clnpDT(cotpCR, nil, false))), t0)
	if p.CLNP == nil || p.CLNP.Type != "DT" || !bytes.Equal(p.CLNP.Dst, nsapDst) || !bytes.Equal(p.CLNP.Src, nsapSrc) || p.CLNP.LifetimeMS != 10000 {
		t.Fatalf("%+v %s", p.CLNP, p.Note)
	}
	if len(p.TPDUs) != 1 {
		t.Fatalf("%d TPDUs: %s", len(p.TPDUs), p.Note)
	}
	cr := p.TPDUs[0]
	if cr.Type != "CR" || cr.SrcRef != 0x1234 || cr.Class != 4 || cr.Credit != 15 || !bytes.Equal(cr.CalledTSAP, []byte{0, 2}) {
		t.Errorf("%+v", cr)
	}
	if cr.Session != "Short Connect (SCN)" || !strings.HasPrefix(cr.Presentation, "Short Connect (SHORT-CP)") {
		t.Errorf("session %q presentation %q", cr.Session, cr.Presentation)
	}
	if got := p.Summary(); got != "X.25 Data / CLNP DT / COTP CR / Session Short Connect (SCN)" {
		t.Errorf("summary %q", got)
	}
}

func TestPacket_MBitReassembly(t *testing.T) {
	u := newUpper()
	whole := x25data(false, 0, clnpDT(cotpCR, nil, false))[3:]
	p := u.packet(iframe(x25data(true, 0, whole[:30])), t0)
	if p.CLNP != nil || p.Note == "" {
		t.Fatalf("first part read as a whole: %+v", p)
	}
	// A packet on another logical channel does not join the sequence.
	other := x25data(false, 1, []byte{0x82})
	other[1] = 2
	u.packet(iframe(other), t0)
	p = u.packet(iframe(x25data(false, 1, whole[30:])), t0.Add(time.Second))
	if !bytes.Equal(p.X25.Reassembled, whole) || p.CLNP == nil || len(p.TPDUs) != 1 || p.TPDUs[0].Type != "CR" {
		t.Fatalf("%+v %s", p, p.Note)
	}
	if len(u.x25) != 0 {
		t.Errorf("%d units left", len(u.x25))
	}
}

func TestPacket_CLNPSegments(t *testing.T) {
	u := newUpper()
	// Two segments, the second first.
	a, b := cotpCR[:10], cotpCR[10:]
	p := u.packet(iframe(x25data(false, 0, clnpDT(b, []int{7, len(a), len(cotpCR)}, false))), t0)
	if len(p.TPDUs) != 0 || p.Note == "" {
		t.Fatalf("incomplete unit read: %+v", p)
	}
	p = u.packet(iframe(x25data(false, 1, clnpDT(a, []int{7, 0, len(cotpCR)}, true))), t0)
	if !bytes.Equal(p.CLNP.Reassembled, cotpCR) || len(p.TPDUs) != 1 || p.TPDUs[0].Type != "CR" {
		t.Fatalf("%+v %s", p.CLNP, p.Note)
	}
}

func TestPacket_DTReassemblyAndConcatenation(t *testing.T) {
	u := newUpper()
	// An AK concatenated before a DT without EOT, then the DT with EOT.
	ak := []byte{0x05, 0x6F, 0x12, 0x34, 0x03, 0xC3, 0x00} // a checksum parameter of length 0 keeps the normal format
	ak[0] = 6
	dt1 := []byte{0x04, 0xF0, 0x00, 0x01, 0x00, 0xE8, 0x02}
	dt2 := []byte{0x04, 0xF0, 0x00, 0x01, 0x81, 0x11, 0x22}
	p := u.packet(iframe(x25data(false, 0, clnpDT(append(ak, dt1...), nil, false))), t0)
	if len(p.TPDUs) != 2 || p.TPDUs[0].Type != "AK" || p.TPDUs[0].NR != 3 || p.TPDUs[1].Type != "DT" || p.TPDUs[1].EOT {
		t.Fatalf("%+v %s", p.TPDUs, p.Note)
	}
	p = u.packet(iframe(x25data(false, 1, clnpDT(dt2, nil, false))), t0)
	if len(p.TPDUs) != 1 || !p.TPDUs[0].EOT || p.TPDUs[0].NR != 1 || !bytes.Equal(p.TPDUs[0].Reassembled, []byte{0xE8, 0x02, 0x11, 0x22}) {
		t.Fatalf("%+v %s", p.TPDUs, p.Note)
	}
	if p.TPDUs[0].Session != "Short Connect (SCN)" {
		t.Errorf("session %q", p.TPDUs[0].Session)
	}
}

func TestPacket_ESISAndIDRP(t *testing.T) {
	u := newUpper()
	ish := append([]byte{0x82, 0, 0x01, 0x00, 0x04, 0x00, 0x3C, 0x00, 0x00, byte(len(nsapDst))}, nsapDst...)
	ish[1] = byte(len(ish))
	p := u.packet(iframe(x25data(false, 0, ish)), t0)
	if p.ESIS == nil || p.ESIS.Type != "IS Hello" || p.ESIS.HoldingTime != 60 || !bytes.Equal(p.ESIS.Addresses[0], nsapDst) {
		t.Fatalf("%+v %s", p.ESIS, p.Note)
	}
	ka := make([]byte, 30)
	ka[0], ka[2], ka[3], ka[7], ka[11], ka[12] = 0x85, 30, 4, 9, 8, 5
	p = u.packet(iframe(x25data(false, 1, ka)), t0)
	if p.IDRP == nil || p.IDRP.Type != "KEEPALIVE" || p.IDRP.Seq != 9 || p.IDRP.Ack != 8 || p.IDRP.CreditOffered != 5 {
		t.Fatalf("%+v %s", p.IDRP, p.Note)
	}
	if p.Summary() != "X.25 Data / IDRP KEEPALIVE" {
		t.Errorf("%q", p.Summary())
	}
}

// Units that never complete are bounded in number and dropped after the TTL.
func TestPacket_ReassemblyBounded(t *testing.T) {
	u := newUpper()
	for i := 0; i < 3*reassemblyMax; i++ {
		f := iframe(x25data(true, 0, []byte{1, 2, 3}))
		f.Src.Addr = uint32(i)
		u.packet(f, t0)
	}
	if len(u.x25) > reassemblyMax {
		t.Errorf("%d partial units kept", len(u.x25))
	}
	f := iframe(x25data(true, 0, []byte{1}))
	f.Src.Addr = 0xFFFFFF
	u.packet(f, t0.Add(reassemblyTTL+time.Minute))
	if len(u.x25) != 1 {
		t.Errorf("%d units after the TTL", len(u.x25))
	}
	// An endless sequence is cut at the byte limit.
	big := make([]byte, 4096)
	for i := 0; i < 2*reassemblyBytes/len(big); i++ {
		u.packet(iframe(x25data(true, 0, big)), t0.Add(reassemblyTTL+time.Minute))
	}
	for _, p := range u.x25 {
		if len(p.data) > reassemblyBytes {
			t.Errorf("unit of %d octets", len(p.data))
		}
	}
}

// Random information fields never panic, whatever layer they reach.
func TestPacket_RandomNeverPanics(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	d := NewDecoder()
	seeds := [][]byte{x25data(false, 0, clnpDT(cotpCR, nil, false)), x25data(false, 0, clnpDT(cotpCR, []int{1, 0, 40}, true))}
	for n := 0; n < 20000; n++ {
		var b []byte
		if n%2 == 0 {
			b = make([]byte, r.Intn(80))
			r.Read(b)
		} else {
			b = append([]byte{}, seeds[n%4/2]...)
			for k := 0; k < 1+r.Intn(4); k++ {
				b[r.Intn(len(b))] = byte(r.Intn(256))
			}
			b = b[:r.Intn(len(b)+1)]
		}
		dd := d.Decode(iframe(b), message.Meta{Time: t0})
		_ = dd.Text()
		_ = dd.Summary()
	}
}

// IDRP between the aircraft and ground routers travels inside CLNP data units, compressed or not.
func TestPacket_IDRPInsideCLNP_RegressionLREF(t *testing.T) {
	ka := make([]byte, 30)
	ka[0], ka[2], ka[3], ka[7], ka[11], ka[12] = 0x85, 30, 4, 9, 8, 5
	u := newUpper()
	// compressed header: type 1, priority 14, lifetime 20 s, flags F6, LRef 0x40, PDU id 196
	lref := append([]byte{0x1E, 40, 0xF6, 0x40, 0x00, 0xC4}, ka...)
	p := u.packet(iframe(x25data(false, 0, lref)), t0)
	if p.LREF == nil || p.LREF.LRef != 0x40 || p.LREF.Priority != 14 || p.IDRP == nil || p.IDRP.Type != "KEEPALIVE" {
		t.Fatalf("%+v %+v %s", p.LREF, p.IDRP, p.Note)
	}
	if s := p.Summary(); s != "X.25 Data / CLNP compressed / IDRP KEEPALIVE" {
		t.Errorf("%q", s)
	}
	p = u.packet(iframe(x25data(false, 1, clnpDT(ka, nil, false))), t0)
	if p.CLNP == nil || p.IDRP == nil || len(p.TPDUs) != 0 {
		t.Fatalf("%+v %s", p.IDRP, p.Note)
	}
}
