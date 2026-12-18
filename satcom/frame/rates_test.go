package frame

import "testing"

func TestHeaderRoundTripAndMismatch(t *testing.T) {
	h := FrameHeader{FormatID: 1, SuperFrame: 3, Counter: 9, CounterCheck: 9}
	got, ok := ParseHeader(BuildHeader(h))
	if !ok || got != h {
		t.Fatalf("%+v %v", got, ok)
	}
	h.CounterCheck = 2
	if _, ok := ParseHeader(BuildHeader(h)); ok {
		t.Fatal("counter mismatch accepted")
	}
	if _, ok := ParseHeader(make([]byte, 5)); ok {
		t.Fatal("short header accepted")
	}
}

func TestRateTable(t *testing.T) {
	for _, br := range []int{600, 1200, 10500} {
		r, ok := RateFor(br)
		if !ok || !r.Supported || r.Cols == 0 {
			t.Fatalf("%d not supported", br)
		}
	}
	if r, _ := RateFor(8400); r.Supported {
		t.Fatal("punctured rate must not be marked supported")
	}
	if _, ok := RateFor(777); ok {
		t.Fatal("unknown rate found")
	}
}

func TestChannelControlDecode(t *testing.T) {
	u := BuildChannelControl(0x40, 10500, 0x1234, true)
	su := ParseSUs(u)[0]
	m, ok := Decode(su)
	if !ok || m.Control == nil {
		t.Fatal("not decoded")
	}
	c := m.Control
	if c.BitRate != 10500 || !c.SpotBeam || c.Channel != 0x1234 || c.FreqMHz != ChannelFreqMHz(0x1234) {
		t.Fatalf("%+v", c)
	}
	u[5] ^= 1
	if _, ok := Decode(ParseSUs(u)[0]); ok {
		t.Fatal("bad CRC decoded")
	}
	if m, _ := Decode(ParseSUs(BuildSU(0xEE, nil))[0]); m.Name != "type 0xEE" {
		t.Fatalf("unknown name %q", m.Name)
	}
}
