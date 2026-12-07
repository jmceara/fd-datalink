package miam

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
)

// encode85 is the inverse of base85, for building test frames.
func encode85(b []byte) string {
	var sb strings.Builder
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	for i := 0; i < len(b); i += 4 {
		v := uint32(b[i])<<24 | uint32(b[i+1])<<16 | uint32(b[i+2])<<8 | uint32(b[i+3])
		if v == 0 {
			sb.WriteByte('z')
			continue
		}
		var d [5]byte
		for j := 4; j >= 0; j-- {
			d[j] = byte(v%85) + '!'
			v /= 85
		}
		sb.Write(d[:])
	}
	return sb.String()
}

func pad4(b []byte) ([]byte, int) {
	n := (4 - len(b)%4) % 4
	return append(b, make([]byte, n)...), n
}

func buildV2Data(app string, appType byte, payload []byte, compress bool) string {
	body := payload
	comp := byte(0)
	if compress {
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		zw.Write(payload)
		zw.Close()
		body = buf.Bytes()
		comp = 1
	}
	crc := crc16Ccitt(payload)
	hdr := []byte{0x02, 3<<1 | 1, comp >> 2, comp&3<<6 | appType}
	hdr = append(hdr, app...)
	hdr = append(hdr, byte(crc>>8), byte(crc))
	hdr, hp := pad4(hdr)
	body, bp := pad4(body)
	return fmt.Sprintf("T%d%d%s|%s", bp, hp, encode85(hdr), encode85(body))
}

func TestV2DataPlainAndCompressed(t *testing.T) {
	for _, compress := range []bool{false, true} {
		text := buildV2Data("H1", 0, []byte("POSS19448W047305,KOMLU,031303"), compress)
		m, ok := Parse(text)
		if !ok || m.Frame != FrameSingleTransfer || m.Core == nil {
			t.Fatalf("compress=%v: %+v", compress, m)
		}
		c := m.Core
		if len(c.Errors) != 0 || !c.CRCOK || c.Version != 2 || c.Type != PDUData || c.AppID != "H1" ||
			string(c.Data) != "POSS19448W047305,KOMLU,031303" || c.MsgNum != 3 || !c.AckRequested {
			t.Errorf("compress=%v: %+v", compress, c)
		}
	}
}

func TestV2DataBadCRC(t *testing.T) {
	text := buildV2Data("H1", 0, []byte("hello"), false)
	// corrupt one body character
	i := strings.IndexByte(text, '|')
	b := []byte(text)
	b[i+2] = '"'
	m, ok := Parse(string(b))
	if !ok || m.Core == nil || m.Core.CRCOK || len(m.Core.Errors) == 0 {
		t.Fatalf("%+v", m)
	}
}

func TestLinkOffer(t *testing.T) {
	hdr := []byte{0x22, 0, 0, 16, 'P', 'R', '-', 'X', 'Y', 'Z', '.', 1, 0b101, 0, 0, 0}
	text := fmt.Sprintf("T%c%d%s|", '-', 0, encode85(hdr))
	m, ok := Parse(text)
	if !ok || m.Core == nil || m.Core.Type != PDUALO || m.Core.AircraftID != "PR-XYZ." && m.Core.AircraftID != "PR-XYZ" ||
		len(m.Core.Compressions) != 1 || len(m.Core.Networks) != 2 || m.Core.Networks[0] != "ACARS" || m.Core.Networks[1] != "TCP/IP" {
		t.Fatalf("%+v", m.Core)
	}
}

func TestNotMIAM(t *testing.T) {
	for _, s := range []string{"", "Q", "T", "TXX|", "T00|", "T0", "Hello world", "F"} {
		if m, ok := Parse(s); ok && m.Core != nil {
			t.Errorf("%q: %+v", s, m)
		}
	}
	// A file frame with fields of the wrong length is not MIAM.
	for _, s := range []string{"F123", "K12", "A01234", "Y12", "X12345678", "S12", "F12300100026123107000Z"} {
		if m, ok := Parse(s); ok {
			t.Errorf("%q: %+v", s, m.File)
		}
	}
}

// The file transfer frames are read field by field (layouts from libacars, miam.c).
func TestFileTransferFrames(t *testing.T) {
	cases := []struct {
		text string
		want File
	}{
		{"F123001000261231070000\r\n", File{ID: 123, Size: 1000, Until: "2026-12-31 07:00:00"}},
		{"K0423030120", File{ID: 42, SegmentSize: 3, GroundTempo: 30, AirTempo: 120}},
		{"S042007abc", File{ID: 42, Segment: 7}},
		{"A0423", File{ID: 42, Reason: 3, ReasonText: "File transfer stopped by receiver"}},
		{"YFFF", File{ID: 0xFFF, All: true}},
		{"X042010020", File{ID: 42, GroundTempo: 10, AirTempo: 20}},
	}
	for _, c := range cases {
		m, ok := Parse(c.text)
		if !ok || m.File == nil || *m.File != c.want {
			t.Errorf("%q: %v %+v", c.text, ok, m.File)
		}
	}
}

func TestInflateIsBounded(t *testing.T) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	zw.Write(bytes.Repeat([]byte("A"), 1<<20))
	zw.Close()
	out, _ := inflate(buf.Bytes())
	if len(out) > maxInflated {
		t.Fatalf("inflated %d bytes", len(out))
	}
}

func FuzzParse(f *testing.F) {
	f.Add(buildV2Data("H1", 0, []byte("hello"), true))
	f.Add("T00!!!!!|")
	f.Fuzz(func(t *testing.T, s string) { Parse(s) })
}
