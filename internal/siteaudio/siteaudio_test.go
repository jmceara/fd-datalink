package siteaudio

import (
	"math"
	"testing"
)

func TestADPCMRoundTripAcrossFrameCuts(t *testing.T) {
	src := make([]float32, 12000)
	for i := range src {
		src[i] = float32(0.5 * math.Sin(2*math.Pi*1800*float64(i)/12000))
	}
	var e Encoder
	stream := e.Encode(nil, src)
	if string(stream[:4]) != "SYNC" || string(stream[1009:1013]) != "SYNC" {
		t.Fatal("a marker every 1009 bytes")
	}
	var d Decoder
	var out []float32
	for i := 0; i < len(stream); i += 7 { // any cut, markers split in two included
		out = d.Decode(out, stream[i:min(i+7, len(stream))])
	}
	if len(out) != len(src) {
		t.Fatalf("%d samples, want %d", len(out), len(src))
	}
	var sig, noise float64
	for i := 200; i < len(src); i++ {
		sig += float64(src[i] * src[i])
		noise += float64((out[i] - src[i]) * (out[i] - src[i]))
	}
	if snr := 10 * math.Log10(sig/noise); snr < 15 {
		t.Fatalf("signal to coding noise %.1f dB", snr)
	}
}

func TestDecoderJoinsInTheMiddle(t *testing.T) {
	var e Encoder
	stream := e.Encode(nil, make([]float32, 6000))
	var d Decoder
	if out := d.Decode(nil, stream[500:]); len(out) != 6000-2*1001 {
		t.Fatalf("%d samples after joining late", len(out))
	}
}

func TestPCM(t *testing.T) {
	out := PCM(nil, []byte{0, 0x40, 0, 0xC0, 7})
	if len(out) != 2 || out[0] != 0.5 || out[1] != -0.5 {
		t.Fatalf("%v", out)
	}
}
