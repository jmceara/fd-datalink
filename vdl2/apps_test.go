package vdl2_test

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/internal/atnvec"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

var meta = message.Meta{Time: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), FreqHz: 136975000}

// The test transmissions go through every layer: bit stream with flags and stuffing, AVLC, ISO 8208, CLNP,
// transport, session, presentation, ACSE and the application; each comes out as a message with its address,
// direction, application and, for the position report, the position.
func TestATNTransmissionsBecomeMessages(t *testing.T) {
	vs, err := atnvec.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	d := vdl2.NewDecoder()
	for i, v := range vs {
		burst := atnvec.Burst(atnvec.Wrap(v.FromAir, v.Ref, i, v.TSDU))
		frames, bad := avlc.Frames(burst, len(burst)*8)
		if len(frames) != 1 || bad != 0 {
			t.Fatalf("%s: %d frames, %d bad", v.Name, len(frames), bad)
		}
		dd := d.Decode(&frames[0], meta)
		ms := dd.Messages(meta)
		if len(ms) != 1 {
			t.Fatalf("%s: %d messages\n%s", v.Name, len(ms), dd.Text())
		}
		m := ms[0]
		dir := message.DirUplink
		if v.FromAir {
			dir = message.DirDownlink
		}
		if m.Mode != message.ModeVDL2 || m.Direction != dir || m.ICAO != "E48C21" || m.App == "" {
			t.Errorf("%s: %+v", v.Name, m)
		}
		for _, w := range v.Want {
			if !strings.Contains(m.Text, w) || !strings.Contains(dd.Summary()+dd.Text(), w) {
				t.Errorf("%s: %q missing\n%s\n---\n%s", v.Name, w, m.Text, dd.Text())
			}
		}
		switch v.Name {
		case "CM logon request":
			if m.App != "CM" || m.Flight != "BAW123" || !strings.Contains(dd.Summary(), "CM cmLogonRequest") {
				t.Errorf("%s %q %q", m.App, m.Flight, dd.Summary())
			}
		case "CPDLC DM48 position report":
			if !m.HasPos || m.Lat != 52.5 || m.Lon != -0.25 || !m.HasAlt || m.AltFt != 35000 || m.App != "CPDLC" {
				t.Errorf("position %+v", m)
			}
		}
	}
}

// An XID with the aircraft location parameter (0x84) gives the aircraft's position.
func TestXIDAircraftLocationBecomesAMessage(t *testing.T) {
	// The addresses and control field of an aircraft's XID, and an information field with one private group
	// holding the aircraft location: 23.4 S 46.5 W, FL350.
	hdr, _ := hex.DecodeString("f482bc3af048ecf9bf")
	info := []byte{0x82, 0xF0, 0x00, 0x06, 0x84, 0x04, 0xF1, 0x6E, 0x2F, 35}
	f := avlc.Frame{Dst: avlc.AddressOf(hdr), Src: avlc.AddressOf(hdr[4:]), Control: hdr[8], Info: info}
	dd := vdl2.NewDecoder().Decode(&f, meta)
	ms := dd.Messages(meta)
	if len(ms) != 1 {
		t.Fatalf("%d messages: %s", len(ms), dd.Text())
	}
	m := ms[0]
	if m.App != "XID" || !m.HasPos || m.Lat != -23.4 || m.Lon != -46.5 || m.AltFt != 35000 || m.Direction != message.DirDownlink {
		t.Fatalf("%+v", m)
	}
}

// Damaged transmissions never panic and never produce a message without an aircraft.
func TestDamagedATNTransmissions(t *testing.T) {
	vs, err := atnvec.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	d := vdl2.NewDecoder()
	for i, v := range vs {
		frame := atnvec.Wrap(v.FromAir, v.Ref, i, v.TSDU)
		for j := 9; j < len(frame); j++ {
			for _, x := range []byte{0x01, 0x80, 0xFF} {
				b := append([]byte(nil), frame...)
				b[j] ^= x
				f := avlc.Frame{Dst: avlc.AddressOf(b), Src: avlc.AddressOf(b[4:]), Control: b[8], Info: b[9:]}
				dd := d.Decode(&f, meta)
				_ = dd.Text()
				for _, m := range dd.Messages(meta) {
					if m.ICAO == "" {
						t.Fatalf("message without aircraft: %+v", m)
					}
				}
			}
		}
		for n := 9; n < len(frame); n++ {
			b := frame[:n]
			f := avlc.Frame{Dst: avlc.AddressOf(b), Src: avlc.AddressOf(b[4:]), Control: b[8], Info: b[9:]}
			_ = d.Decode(&f, meta).Messages(meta)
		}
	}
}

// Real ATN traffic over VDL2 mostly uses the compressed CLNP header of the mobile SNDCF (LREF); the transport
// units and the applications are read behind it the same way.
func TestATNBehindCompressedCLNPHeader(t *testing.T) {
	vs, err := atnvec.Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	d := vdl2.NewDecoder()
	for i, v := range vs {
		raw := atnvec.WrapLREF(v.FromAir, v.Ref, i, 0x1234, v.TSDU)
		f := avlc.Frame{Dst: avlc.AddressOf(raw), Src: avlc.AddressOf(raw[4:]), Control: raw[8], Info: raw[9:]}
		dd := d.Decode(&f, meta)
		if dd.Packet == nil || dd.Packet.LREF == nil || dd.Packet.LREF.LRef != 0x1234 {
			t.Fatalf("%s: %s", v.Name, dd.Text())
		}
		ms := dd.Messages(meta)
		if len(ms) != 1 || !strings.Contains(dd.Summary(), "CLNP compressed") {
			t.Fatalf("%s: %d messages %q\n%s", v.Name, len(ms), dd.Summary(), dd.Text())
		}
		for _, w := range v.Want {
			if !strings.Contains(ms[0].Text, w) {
				t.Errorf("%s: %q missing", v.Name, w)
			}
		}
	}
}

// A compressed unit split in two segments (types 7 then 6), the second first, is joined before the transport
// layer.
func TestCompressedCLNPSegments(t *testing.T) {
	vs, _ := atnvec.Catalogue()
	v := vs[3] // the position report
	tpdu := atnvec.TPDU(v.Ref, 0, v.TSDU)
	cut := len(tpdu) / 2
	seg := func(typ byte, off int, data []byte) []byte {
		h := []byte{typ << 4, 20, 0, 0x45, 0x00, 0x09, byte(off >> 8), byte(off), byte(len(tpdu) >> 8), byte(len(tpdu))}
		return atnvec.Frame(true, 0, 0, atnvec.X25(0, 0, append(h, data...)))
	}
	d := vdl2.NewDecoder()
	for i, raw := range [][]byte{seg(6, cut, tpdu[cut:]), seg(7, 0, tpdu[:cut])} {
		f := avlc.Frame{Dst: avlc.AddressOf(raw), Src: avlc.AddressOf(raw[4:]), Control: raw[8], Info: raw[9:]}
		dd := d.Decode(&f, meta)
		ms := dd.Messages(meta)
		if i == 0 && len(ms) != 0 {
			t.Fatal("a lone segment was read")
		}
		if i == 1 && (len(ms) != 1 || !ms[0].HasPos || dd.Packet.LREF.Reassembled == nil) {
			t.Fatalf("%d messages\n%s", len(ms), dd.Text())
		}
	}
}
