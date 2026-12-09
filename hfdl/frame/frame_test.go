package frame_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/frame"
)

// The check value of CRC-16/X.25 over "123456789" is 906E.
func TestFCSCheckValue(t *testing.T) {
	if got := frame.FCS([]byte("123456789")); got != 0x906E {
		t.Fatalf("FCS = %04X, want 906E", got)
	}
	p := frame.AppendFCS([]byte("123456789"))
	if p[9] != 0x6E || p[10] != 0x90 || !frame.CheckFCS(p) {
		t.Fatalf("AppendFCS = % x", p)
	}
	p[3] ^= 0x10
	if frame.CheckFCS(p) {
		t.Fatal("a flipped bit passed the check")
	}
}

func TestFieldRoundTrip(t *testing.T) {
	p := make([]byte, 8)
	frame.SetField(p, 3, 20, 0xABCDE)
	frame.SetField(p, 23, 12, 0x5A5)
	if frame.Field(p, 3, 20) != 0xABCDE || frame.Field(p, 23, 12) != 0x5A5 || frame.Field(p, 0, 3) != 0 {
		t.Fatalf("% x", p)
	}
	if frame.Field(p, 60, 10) != 0 {
		t.Fatal("bits past the end must read 0")
	}
}

func lpdu(body ...byte) []byte { return frame.AppendFCS(append([]byte(nil), body...)) }

func TestDownlinkMPDU(t *testing.T) {
	in := &frame.MPDU{GS: 15, Aircraft: 54, H: true, N2: 3, N1: 5, UDR: 2, UR: 17, URVect: 0xA5}
	l1, l2 := lpdu(0x0D, 0xFF, 0xD1, 1, 2, 3), lpdu(0x1D, 0xFF, 0xFF, 1, 0x32)
	data, err := frame.AppendMPDU(nil, in, [][]byte{l1, l2})
	if err != nil {
		t.Fatal(err)
	}
	if data[0]&1 != 1 || data[0]&2 == 0 || data[0]>>2&15 != 2 {
		t.Fatalf("first octet %02x", data[0])
	}
	data = append(data, make([]byte, 20)...) // flush and fill
	m, err := frame.ParseMPDU(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.Uplink || m.GS != 15 || m.Aircraft != 54 || !m.H || m.N2 != 3 || m.N1 != 5 || m.UDR != 2 || m.UR != 17 ||
		m.URVect != 0xA5 || !m.Parity || m.HeaderLen != 8 {
		t.Fatalf("%+v", m)
	}
	if len(m.LPDUs) != 2 || !bytes.Equal(m.LPDUs[0].Data, l1) || !bytes.Equal(m.LPDUs[1].Data, l2) || !m.LPDUs[0].OK || !m.LPDUs[1].OK {
		t.Fatalf("%+v", m.LPDUs)
	}
	if frame.IsSPDU(data) {
		t.Fatal("MPDU taken for a squitter")
	}
}

func TestDownlinkSlotSelection(t *testing.T) {
	data, _ := frame.AppendMPDU(nil, &frame.MPDU{GS: 1, Aircraft: 9, SlotSel: true, NF: 100, UDR: 1}, [][]byte{lpdu(0x0D, 1)})
	m, err := frame.ParseMPDU(data)
	if err != nil || !m.SlotSel || m.NF != 100 || m.N1 != 0 || m.HeaderLen != 7 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestUplinkMPDU(t *testing.T) {
	in := &frame.MPDU{Uplink: true, GS: 13, UTCSync: true, Destinations: []frame.Destination{
		{Aircraft: 104, DDR: 3, LPDUs: 1}, {Aircraft: 0xFF, DDR: 1, LPDUs: 2}}}
	ls := [][]byte{lpdu(0x0D, 0xFF, 0xFF, 1), lpdu(0x9F, 1, 2, 3, 4, 0, 0, 0), lpdu(0x3F, 1, 2, 3, 6)}
	data, err := frame.AppendMPDU(nil, in, ls)
	if err != nil {
		t.Fatal(err)
	}
	m, err := frame.ParseMPDU(data)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Uplink || m.GS != 13 || !m.UTCSync || !m.Parity || m.HeaderLen != 2+3+4 || len(m.Destinations) != 2 ||
		m.Destinations[0] != in.Destinations[0] || m.Destinations[1] != in.Destinations[1] {
		t.Fatalf("%+v", m)
	}
	if len(m.LPDUs) != 3 || m.LPDUs[0].Aircraft != 104 || m.LPDUs[2].Aircraft != 0xFF || !bytes.Equal(m.LPDUs[1].Data, ls[1]) {
		t.Fatalf("%+v", m.LPDUs)
	}
}

func TestMPDUErrors(t *testing.T) {
	data, _ := frame.AppendMPDU(nil, &frame.MPDU{GS: 2, Aircraft: 7, UDR: 1}, [][]byte{lpdu(0x0D, 1, 2, 3, 4)})
	bad := append([]byte(nil), data...)
	bad[2] ^= 1
	if _, err := frame.ParseMPDU(bad); !errors.Is(err, frame.ErrFCS) {
		t.Fatalf("header error: %v", err)
	}
	bad = append([]byte(nil), data...)
	bad[len(bad)-3] ^= 0x80
	m, err := frame.ParseMPDU(bad)
	if err != nil || len(m.LPDUs) != 1 || m.LPDUs[0].OK {
		t.Fatalf("LPDU error: %+v %v", m, err)
	}
	m, err = frame.ParseMPDU(data[:len(data)-2])
	if err != nil || !m.LPDUs[0].Truncated || m.LPDUs[0].OK {
		t.Fatalf("truncated: %+v %v", m, err)
	}
	for n := 0; n < 9; n++ {
		if _, err := frame.ParseMPDU(data[:n]); err == nil {
			t.Fatalf("%d octets parsed", n)
		}
	}
}

// FuzzParseMPDU: any input is read without panicking and every LPDU lies inside the input.
func FuzzParseMPDU(f *testing.F) {
	d, _ := frame.AppendMPDU(nil, &frame.MPDU{GS: 2, Aircraft: 7, UDR: 1}, [][]byte{lpdu(0x0D, 1, 2, 3, 4)})
	f.Add(d)
	u, _ := frame.AppendMPDU(nil, &frame.MPDU{Uplink: true, GS: 3, Destinations: []frame.Destination{{Aircraft: 1, LPDUs: 1}}},
		[][]byte{lpdu(0x0D, 9)})
	f.Add(u)
	f.Fuzz(func(t *testing.T, data []byte) {
		m, _ := frame.ParseMPDU(data)
		if m == nil {
			return
		}
		total := m.HeaderLen
		for _, l := range m.LPDUs {
			total += len(l.Data)
		}
		if len(m.LPDUs) > 0 && total+2 > len(data) {
			t.Fatalf("LPDUs past the end")
		}
	})
}
