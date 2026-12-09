package hfdlvec_test

import (
	"os"
	"testing"

	"github.com/jmceara/fd-datalink/internal/hfdlvec"
)

// TestWriteIQ writes the catalogue as CF32 at 48 kS/s to the file named by FD_HFDL_VEC_OUT, the channel 1440 Hz
// below the bursts' carrier: give it to a reference decoder with the centre and the channel at the same frequency.
func TestWriteIQ(t *testing.T) {
	name := os.Getenv("FD_HFDL_VEC_OUT")
	if name == "" {
		t.Skip("FD_HFDL_VEC_OUT not set")
	}
	vs := hfdlvec.Catalogue()
	x, err := hfdlvec.Render(vs, 48000, 1440, 25, 48000)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := hfdlvec.WriteCF32(f, x); err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		t.Logf("%-22s %v %d octets", v.Name, v.Mode, len(v.Data))
	}
}
