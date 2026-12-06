package arinc622

import (
	"encoding/hex"
	"strings"
	"testing"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Payloads of real downlinks from the recordings (CRC removed; the
// registrations around them are not kept).
func TestCPDLCRealDownlinks(t *testing.T) {
	cases := []struct {
		hexPayload string
		id, ref    int
		hasRef     bool
		time       string
		text       string
	}{
		{"61064DD100", 2, 3, true, "04:55:17", "WILCO"},
		{"62082D5D00", 4, 4, true, "02:53:29", "WILCO"},
		{"6000597A4910", 0, 0, true, "05:37:58", "VERSION 1"},
		{"210A4D8F8E", 2, 0, false, "02:36:54", "ERROR COMMANDED TERMINATION"},
		{"61862C6900", 3, 3, true, "02:49:41", "WILCO"},
		{"638EADCC00", 7, 7, true, "10:55:12", "WILCO"},
		{"600023D84910", 0, 0, true, "02:15:24", "VERSION 1"},
	}
	for _, c := range cases {
		m := ParseCPDLC(mustHex(t, c.hexPayload), false)
		if m.Err != "" {
			t.Errorf("%s: %s", c.hexPayload, m.Err)
			continue
		}
		if m.Text() != c.text {
			t.Errorf("%s: text %q want %q", c.hexPayload, m.Text(), c.text)
		}
		if c.time != "" && (!m.HasTime || m.Time != c.time) {
			t.Errorf("%s: time %q want %q", c.hexPayload, m.Time, c.time)
		}
		if m.MsgID != c.id || m.HasRef != c.hasRef {
			t.Errorf("%s: id %d ref %v/%d", c.hexPayload, m.MsgID, m.HasRef, m.MsgRef)
		}
	}
}

func TestCPDLCNoPanicOnTruncation(t *testing.T) {
	full := mustHex(t, "208A8AC6C388")
	for n := 0; n <= len(full); n++ {
		for _, up := range []bool{false, true} {
			ParseCPDLC(full[:n], up)
		}
	}
}

func TestCPDLCPartialArguments(t *testing.T) {
	// A downlink DM6 REQUEST [altitude] built by hand: header with timestamp
	// only (preamble 0 0 1), id 5, time 10:20:30, element 6, altitude choice
	// 6 (flight level) value 350.
	var w bitWriter
	w.put(0, 1)
	w.put(0, 1)
	w.put(1, 1)
	w.put(5, 6)
	w.put(10, 5)
	w.put(20, 6)
	w.put(30, 6)
	w.put(6, 8)
	w.put(6, 3)
	w.put(350-30, 10)
	m := ParseCPDLC(w.bytes(), false)
	if m.Err != "" || m.Text() != "REQUEST FL350" || m.Time != "10:20:30" || !m.Elements[0].Complete {
		t.Fatalf("got %+v", m)
	}
	// DM33 PRESENT POSITION [position] with a latitude/longitude position.
	var p bitWriter
	p.put(0, 3)
	p.put(1, 6)
	p.put(33, 8)
	p.put(3, 3)
	p.put(22, 7)
	p.put(246, 10)
	p.put(1, 1)
	p.put(47, 8)
	p.put(344, 10)
	p.put(1, 1)
	m = ParseCPDLC(p.bytes(), false)
	if m.Err != "" || m.Partial || m.Text() != "PRESENT POSITION S22 24.6 W047 34.4" {
		t.Fatalf("got %+v %q", m, m.Text())
	}
	// A position given as place/bearing/distance is not decoded: the text
	// keeps the placeholder and the message is marked partial.
	var q bitWriter
	q.put(0, 3)
	q.put(1, 6)
	q.put(33, 8)
	q.put(4, 3)
	q.put(0, 24)
	m = ParseCPDLC(q.bytes(), false)
	if m.Err != "" || !m.Partial || !strings.Contains(m.Text(), "[position]") {
		t.Fatalf("got %+v", m)
	}
}

func TestSplitArgs(t *testing.T) {
	cases := map[string]int{"NULL": 0, "Altitude": 1, "TimePositionAltitude": 3, "DistanceOffsetDirection": 2,
		"ToFromPosition": 2, "ICAOunitnameFrequency": 2, "ICAOfacilitydesignationTp4table": 2, "RemainingFuelRemainingSouls": 2}
	for in, n := range cases {
		got := splitArgs(in)
		if len(got) != n {
			t.Errorf("%s: %v", in, got)
		}
		for _, g := range got {
			if strings.HasPrefix(g, "?") {
				t.Errorf("%s: unsplit %v", in, got)
			}
		}
	}
}

func TestElementTableComplete(t *testing.T) {
	if len(uplinkElements) != 183 || len(downlinkElements) != 129 {
		t.Fatalf("tables: %d up, %d down", len(uplinkElements), len(downlinkElements))
	}
	for i, e := range uplinkElements {
		if e.num != i {
			t.Fatalf("uplink %d at index %d", e.num, i)
		}
		for _, a := range splitArgs(e.args) {
			if strings.HasPrefix(a, "?") {
				t.Errorf("uplink %d: cannot split %q", e.num, e.args)
			}
		}
	}
	for i, e := range downlinkElements {
		if e.num != i {
			t.Fatalf("downlink %d at index %d", e.num, i)
		}
	}
}

func FuzzParseCPDLC(f *testing.F) {
	f.Add([]byte{0x61, 0x06, 0x4D, 0xD1, 0x00}, false)
	f.Add([]byte{0x20, 0x8A, 0x8A, 0xC6, 0xC3, 0x88}, true)
	f.Fuzz(func(t *testing.T, b []byte, up bool) {
		m := ParseCPDLC(b, up)
		_ = m.Text()
	})
}

// bitWriter builds PER test vectors.
type bitWriter struct {
	buf  []byte
	nbit int
}

func (w *bitWriter) put(v uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.nbit%8 == 0 {
			w.buf = append(w.buf, 0)
		}
		if v>>uint(i)&1 == 1 {
			w.buf[len(w.buf)-1] |= 1 << (7 - uint(w.nbit%8))
		}
		w.nbit++
	}
}

func (w *bitWriter) bytes() []byte { return w.buf }
