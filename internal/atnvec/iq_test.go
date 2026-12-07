package atnvec

import (
	"os"
	"testing"

	"github.com/jmceara/fd-datalink/internal/siggen"
)

// TestCatalogueEncodes builds every vector.
func TestCatalogueEncodes(t *testing.T) {
	vs, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) < 8 {
		t.Fatalf("%d vectors", len(vs))
	}
}

// TestWriteIQ writes the catalogue as an 8-bit unsigned I/Q recording at 1.05 MS/s (centred on the channel) when
// ATN_IQ names the file: input for an external decoder used as a reference. ATN_LREF=1 sends them with the
// compressed CLNP header of the mobile SNDCF.
func TestWriteIQ(t *testing.T) {
	path := os.Getenv("ATN_IQ")
	if path == "" {
		t.Skip("ATN_IQ not set")
	}
	vs, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	const rate = 1050000
	var out []byte
	for i, v := range vs {
		frame := Wrap(v.FromAir, v.Ref, i, v.TSDU)
		if os.Getenv("ATN_LREF") == "1" {
			frame = WrapLREF(v.FromAir, v.Ref, i, 0x1234, v.TSDU)
		}
		data := Burst(frame)
		iq := siggen.VDL2(data, siggen.VDL2Params{Rate: rate, Amp: 0.5, SNRdB: 35, Lead: rate / 20, Tail: rate / 20, Seed: uint64(i + 1)})
		for _, s := range iq {
			out = append(out, u8(real(s)), u8(imag(s)))
		}
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bursts, %d samples", len(vs), len(out)/2)
}

func u8(x float32) byte {
	v := 127.5 + 127*x
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}
