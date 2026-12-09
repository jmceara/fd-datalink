package phy_test

import (
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/phy"
)

// TestRecording decodes a recording named by FD_HFDL_IQ: FD_HFDL_FORMAT (cu8 or cf32), FD_HFDL_RATE (samples per
// second), FD_HFDL_CENTER (Hz), FD_HFDL_FREQS (comma-separated channel frequencies in Hz) and, optionally,
// FD_HFDL_SECONDS. It logs every burst.
func TestRecording(t *testing.T) {
	name := os.Getenv("FD_HFDL_IQ")
	if name == "" {
		t.Skip("FD_HFDL_IQ not set")
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rate, _ := strconv.Atoi(os.Getenv("FD_HFDL_RATE"))
	centre, _ := strconv.ParseFloat(os.Getenv("FD_HFDL_CENTER"), 64)
	var freqs []float64
	for _, s := range strings.Split(os.Getenv("FD_HFDL_FREQS"), ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			t.Fatalf("FD_HFDL_FREQS: %v", err)
		}
		freqs = append(freqs, v)
	}
	limit, _ := strconv.Atoi(os.Getenv("FD_HFDL_SECONDS"))
	if limit == 0 {
		limit = 1 << 30
	}
	cf32 := os.Getenv("FD_HFDL_FORMAT") == "cf32"
	bursts := 0
	rx, err := phy.NewReceiver(rate, centre, freqs, func(ch int, b phy.Burst) {
		bursts++
		t.Logf("%8.3f s %.1f kHz %-24v off %+6.1f Hz sig %6.1f noise %6.1f snr %5.1f mer %5.1f err %4d %s",
			float64(b.Start)/phy.InputRate, freqs[ch]/1e3, b.Mode, b.OffsetHz, b.SignalDB, b.NoiseDB, b.SNRdB, b.MERdB, b.Errors,
			hex.EncodeToString(b.Data))
	})
	if err != nil {
		t.Fatal(err)
	}
	block := rate / 10
	bytesPer := 2
	if cf32 {
		bytesPer = 8
	}
	raw := make([]byte, block*bytesPer)
	x := make([]complex64, block)
	for s := 0; s < limit*10; s++ {
		if _, err := io.ReadFull(f, raw); err != nil {
			break
		}
		if cf32 {
			for i := range x {
				x[i] = complex(math.Float32frombits(binary.LittleEndian.Uint32(raw[8*i:])), math.Float32frombits(binary.LittleEndian.Uint32(raw[8*i+4:])))
			}
			rx.Push(x)
		} else {
			rx.PushCU8(raw)
		}
	}
	rx.Flush()
	for i := range freqs {
		c := rx.Demod(i).Counters()
		t.Logf("%.1f kHz: %+v noise %.1f dB", freqs[i]/1e3, c, rx.Demod(i).NoiseDB())
	}
	t.Logf("%d bursts", bursts)
}
