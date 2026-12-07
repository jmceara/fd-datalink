package avlc

import (
	"math/rand"
	"testing"
)

// stuff builds the bit stream of one frame between flags, check sequence added.
func stuff(p []byte) (data []byte, n int) {
	crc := uint16(0xFFFF)
	for _, b := range p {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			crc = crc>>1 ^ 0x8408*(crc&1)
		}
	}
	p = append(append([]byte(nil), p...), byte(^crc), byte(^crc>>8))
	put := func(b byte) {
		if n%8 == 0 {
			data = append(data, 0)
		}
		data[n/8] |= b << (7 - n%8)
		n++
	}
	flag := func() {
		for _, b := range []byte{0, 1, 1, 1, 1, 1, 1, 0} {
			put(b)
		}
	}
	flag()
	ones := 0
	for _, o := range p {
		for i := 0; i < 8; i++ {
			b := o >> i & 1
			put(b)
			if b == 0 {
				ones = 0
			} else if ones++; ones == 5 {
				put(0)
				ones = 0
			}
		}
	}
	flag()
	return data, n
}

func TestFrames(t *testing.T) {
	// Addresses as received from a ground station.
	p := []byte{0xF4, 0x82, 0x2C, 0x3E, 0xB0, 0x30, 0xAC, 0x69, 0x03, 0xFF, 0xFF, 0x7E}
	data, n := stuff(p)
	got, bad := Frames(data, n)
	if len(got) != 1 || bad != 0 || got[0].Kind() != "UI" || string(got[0].Info) != "\xff\xff\x7e" {
		t.Fatalf("%d frames %d bad", len(got), bad)
	}
	data[len(data)/2] ^= 0x10
	if got, _ := Frames(data, n); len(got) != 0 {
		t.Fatal("accepted a damaged frame")
	}
}

func TestHostileInput(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	for i := 0; i < 2000; i++ {
		p := make([]byte, r.Intn(200))
		r.Read(p)
		Frames(p, r.Intn(2000))
	}
}
