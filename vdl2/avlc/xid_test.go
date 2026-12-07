package avlc

import (
	"encoding/hex"
	"strings"
	"testing"
)

// A handoff initiation XID received on 136.975 MHz (aircraft to ground station), without its check sequence.
const realXID = "f482bc3af048ecf9bf828000140109383838353a3139393302020001030320a488f00012000156010105030107040125830453424a48"

func TestXIDFromTheAir_RegressionSameNames(t *testing.T) {
	raw, _ := hex.DecodeString(realXID)
	f := Frame{Dst: AddressOf(raw), Src: AddressOf(raw[4:]), Control: raw[8], Info: raw[9:]}
	if f.Kind() != "XID" || f.Src.Type != TypeAircraft || !f.Dst.Ground() {
		t.Fatalf("%s %v %v", f.Kind(), f.Src, f.Dst)
	}
	x, err := ParseXID(f.Info)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, p := range x.Params {
		want[p.Name()] = p.Text()
	}
	if len(x.Params) != 8 || len(want) != 8 {
		t.Errorf("%d parameters, %d names: %v", len(x.Params), len(want), want)
	}
	var b strings.Builder
	for k, v := range want {
		b.WriteString(k + "=" + v + "; ")
	}
	s := b.String()
	for _, part := range []string{"8885:1993", "SBJH"} {
		if !strings.Contains(s, part) {
			t.Errorf("%q missing from %s", part, s)
		}
	}
	if k := x.Kind(f.Response(), f.PollFinal(), false); !strings.Contains(k, "HO") {
		t.Errorf("kind %q", k)
	}
}

// Truncated and random XID fields return an error or fewer parameters, never panic.
func TestXIDHostile(t *testing.T) {
	raw, _ := hex.DecodeString(realXID)
	info := raw[9:]
	for n := 0; n <= len(info); n++ {
		x, _ := ParseXID(info[:n])
		for _, p := range x.Params {
			_ = p.Name() + p.Text()
		}
		x.GroundLocation()
		x.AircraftLocation()
		x.Kind(false, true, false)
	}
	for i := range info {
		b := append([]byte(nil), info...)
		b[i] ^= 0xFF
		x, _ := ParseXID(b)
		for _, p := range x.Params {
			_ = p.Name() + p.Text()
		}
	}
}
