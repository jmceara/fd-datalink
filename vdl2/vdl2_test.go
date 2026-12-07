package vdl2

import (
	"testing"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/vdl2/avlc"
)

func TestACARSOverAVLC(t *testing.T) {
	info := []byte{0xFF, 0xFF, 0x01}
	info = append(info, "2.N12345\x15H14\x02D31AAB0123HELLO\x03xx\x7f"...)
	m, ok := ACARS(&avlc.Frame{Info: info}, message.Meta{FreqHz: 136975000})
	if !ok {
		t.Fatal("not read")
	}
	if m.Mode != message.ModeVDL2 || m.Registration != "N12345" || m.Label != "H1" || m.MsgNo != "D31A" || m.Flight != "AB0123" || m.Text != "HELLO" {
		t.Fatalf("%+v", m)
	}
	for n := 0; n < len(info); n++ {
		ACARS(&avlc.Frame{Info: info[:n]}, message.Meta{}) // must not panic
	}
}
