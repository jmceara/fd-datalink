package frame

import (
	"bytes"
	"testing"

	"github.com/jmceara/fd-datalink/satcom/fec"
)

func TestFindUW_BothPolaritiesAndTolerance(t *testing.T) {
	pre := []byte{0, 1, 1, 0, 1}
	bits := append(append([]byte(nil), pre...), UWBits()...)
	bits = append(bits, 1, 0, 1)
	n, inv, ok := FindUW(bits, 0)
	if !ok || inv || n != len(pre)+32 {
		t.Fatalf("direct: %d %v %v", n, inv, ok)
	}
	for i := range bits {
		bits[i] ^= 1
	}
	if _, inv, ok = FindUW(bits, 0); !ok || !inv {
		t.Fatal("inverted word not found")
	}
	bits[10] ^= 1
	bits[20] ^= 1
	if _, _, ok = FindUW(bits, 1); ok {
		t.Fatal("two errors accepted with tolerance 1")
	}
	if _, _, ok = FindUW(bits, 2); !ok {
		t.Fatal("two errors rejected with tolerance 2")
	}
}

func TestSURoundTripAndCorruption(t *testing.T) {
	u1 := BuildSU(0x71, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9})
	u2 := BuildSU(0x10, []byte{0xAA})
	info := append(append([]byte(nil), u1...), u2...)
	info = append(info, make([]byte, SULen)...) // all-zero fill unit
	su := ParseSUs(info)
	if len(su) != 3 || !su[0].CRCOK || !su[1].CRCOK || !su[2].CRCOK {
		t.Fatalf("%+v", su)
	}
	if su[0].Type != 0x71 || su[0].Payload[8] != 9 || TypeName(su[1].Type) != "log-on request" {
		t.Fatalf("fields: %+v", su[0])
	}
	info[3] ^= 0x40
	if ParseSUs(info)[0].CRCOK {
		t.Fatal("corrupted unit accepted")
	}
}

func TestPackUnpackBytes(t *testing.T) {
	b := []byte{0x00, 0xFF, 0xA5, 0x3C}
	if !bytes.Equal(PackBytes(UnpackBytes(b)), b) {
		t.Fatal("pack/unpack mismatch")
	}
}

// A whole burst through every block: SUs -> bits -> convolutional code -> scramble ->
// interleave -> (soft channel with errors) -> back to the units.
func TestWholeBurstChain(t *testing.T) {
	var info []byte
	for k := 0; k < 4; k++ {
		info = append(info, BuildSU(0x71, []byte{byte(k), 9, 8, 7})...)
	}
	bits := fec.Encode(UnpackBytes(info))
	cols := (len(bits) + fec.Rows - 1) / fec.Rows
	padded := make([]byte, fec.Rows*cols)
	copy(padded, bits)
	sc := fec.NewScrambler(len(padded))
	sc.Apply(padded)
	tx, err := fec.Interleave(padded, cols)
	if err != nil {
		t.Fatal(err)
	}
	soft := make([]byte, len(tx))
	for i, b := range tx {
		soft[i] = 255 * b
	}
	for _, i := range []int{3, 77, 150, 201, 260} { // scattered channel errors
		if i < len(soft) {
			soft[i] = 255 - soft[i]
		}
	}
	de, _ := fec.Deinterleave(soft, cols)
	for i := range de {
		if sc.Seq(i) == 1 {
			de[i] = 255 - de[i]
		}
	}
	got := PackBytes(fec.Decode(de[:len(bits)]))
	su := ParseSUs(got)
	if len(su) != 4 {
		t.Fatalf("%d units", len(su))
	}
	for k, u := range su {
		if !u.CRCOK || u.Payload[0] != byte(k) {
			t.Fatalf("unit %d: %+v", k, u)
		}
	}
}
