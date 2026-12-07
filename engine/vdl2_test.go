package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

// avlcAddr encodes a link address (ETSI EN 301 841-2 table 5.1a): 27 bits, least significant first, 7 per octet.
func avlcAddr(typ byte, addr uint32, status, last bool) []byte {
	v := uint32(typ)<<24 | addr
	if status {
		v |= 1 << 27
	}
	var raw uint32
	for i := 0; i < 28; i++ {
		raw |= (v >> (27 - i) & 1) << i
	}
	out := make([]byte, 4)
	for i := range out {
		out[i] = byte(raw>>(7*i)&0x7F) << 1
	}
	if last {
		out[3] |= 1
	}
	return out
}

// avlcBurst builds the bits of a burst holding one frame (flags, bit stuffing, check sequence).
func avlcBurst(p []byte) vdl2phy.Burst {
	crc := uint16(0xFFFF)
	for _, b := range p {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			crc = crc>>1 ^ 0x8408*(crc&1)
		}
	}
	p = append(append([]byte(nil), p...), byte(^crc), byte(^crc>>8))
	var data []byte
	n := 0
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
	return vdl2phy.Burst{Data: data, Bits: n, LevelDB: -20}
}

func TestVDL2ChannelReadsEveryLayer(t *testing.T) {
	e, _, ck := newEngine(t, nil)
	in, err := e.Input(ChannelInfo{ID: "v", FreqHz: 136975000, SampleRate: vdl2phy.Rate, Mode: message.ModeVDL2})
	if err != nil {
		t.Fatal(err)
	}
	in.IQ(make([]complex64, 100), t0)
	sub, cancel := e.Subscribe(4)
	defer cancel()

	// A ground station information frame with the station's location (22.9 S 43.2 W).
	gsif := append(avlcAddr(7, 0xFFFFFF, false, false), avlcAddr(5, 0x10A2C4, false, true)...)
	gsif = append(gsif, 0xAF, 0x82, 0xF0, 0x00, 0x05, 0xC8, 0x03, 0xF1, 0xBE, 0x50)
	in.onBurst(avlcBurst(gsif))
	// An ACARS downlink.
	acars := append(avlcAddr(5, 0x10A2C4, false, false), avlcAddr(1, 0xE48C21, false, true)...)
	acars = append(acars, 0x03, 0xFF, 0xFF, 0x01)
	acars = append(acars, "2.PR-XYZ\x15H14\x02D31AAB0123HELLO\x03"...)
	in.onBurst(avlcBurst(acars))
	// An ISO 8208 receive ready.
	rr := append(avlcAddr(5, 0x10A2C4, false, false), avlcAddr(1, 0xE48C21, false, true)...)
	rr = append(rr, 0x03, 0x10, 0x01, 0xA1)
	in.onBurst(avlcBurst(rr))

	gs := e.GroundStations()
	if len(gs) != 1 || gs[0].Address != "10A2C4" || !gs[0].HasPos || gs[0].Lat != -22.9 || gs[0].Lon != -43.2 {
		t.Fatalf("%+v", gs)
	}
	st := e.Status()
	if len(st.Channels) != 1 || st.Channels[0].Mode != message.ModeVDL2 {
		t.Fatalf("%+v", st.Channels)
	}
	if v := st.Channels[0].VDL2; v.XID != 1 || v.ACARS != 1 || v.ATN != 1 {
		t.Errorf("%+v", v)
	}
	tel, _ := e.Telemetry("v")
	if len(tel.Frames) != 3 || tel.Frames[0].Summary != "X.25 Receive Ready" || !strings.HasPrefix(tel.Frames[2].Summary, "XID") {
		t.Errorf("%+v", tel.Frames)
	}
	ck.t = t0.Add(time.Hour)
	e.Tick()
	select {
	case ev := <-sub:
		if m := ev.Record.Msg; m.ICAO != "E48C21" || m.Registration != "PR-XYZ" || m.Mode != message.ModeVDL2 {
			t.Errorf("%+v", m)
		}
	default:
		t.Error("the ACARS message did not come out")
	}
}
