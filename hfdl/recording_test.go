package hfdl_test

import (
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/hfdl"
	"github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/internal/hfdlref"
	"github.com/jmceara/fd-datalink/message"
)

// TestRecordingAgainstReference decodes the recording named by FD_HFDL_IQ (FD_HFDL_FORMAT cu8 or cf32,
// FD_HFDL_RATE, FD_HFDL_CENTER and FD_HFDL_FREQS in Hz, as the physical layer's TestRecording) through the physical
// layer and the decoder, and compares the squitters and LPDUs with those the reference decoder printed for the same
// file in FD_HFDL_REF (name.raw.txt + name.raw.json, name being the recording's name without extension): the same
// octets count as identical. It logs what only one side has.
func TestRecordingAgainstReference(t *testing.T) {
	name, refDir := os.Getenv("FD_HFDL_IQ"), os.Getenv("FD_HFDL_REF")
	if name == "" || refDir == "" {
		t.Skip("FD_HFDL_IQ or FD_HFDL_REF not set")
	}
	files, err := hfdlref.Load(refDir)
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	ref, ok := files[base]
	if !ok {
		t.Fatalf("no reference for %s in %s", base, refDir)
	}
	refUnits := map[string]int{}
	for _, e := range ref {
		switch {
		case e.Kind() == "spdu" && !e.Bool("spdu", "err") && len(e.Raw) >= spdu.Len:
			refUnits[hex.EncodeToString(e.Raw[:spdu.Len])]++
		case e.Kind() == "lpdu" && !e.Bool("lpdu", "err"):
			refUnits[hex.EncodeToString(e.Raw)]++
		}
	}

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
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cache := hfdl.NewCache(0)
	decs := make([]*hfdl.Decoder, len(freqs))
	for i := range decs {
		decs[i] = hfdl.NewDecoder(nil, cache)
	}
	ours := map[string]int{}
	messages := 0
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rx, err := phy.NewReceiver(rate, centre, freqs, func(ch int, b phy.Burst) {
		meta := message.Meta{Time: t0.Add(time.Duration(b.Start) * time.Second / phy.InputRate), FreqHz: freqs[ch], Channel: ch}
		dd := decs[ch].Decode(b.Data, meta)
		switch {
		case dd.SPDU != nil && dd.Err == nil:
			ours[hex.EncodeToString(b.Data[:spdu.Len])]++
		case dd.MPDU != nil:
			for _, u := range dd.Units {
				if u.OK {
					ours[hex.EncodeToString(u.Raw)]++
				}
			}
		}
		messages += len(dd.Messages(meta))
		t.Logf("%8.3f s %.1f kHz %v: %s", float64(b.Start)/phy.InputRate, freqs[ch]/1e3, b.Mode, dd.Summary())
	})
	if err != nil {
		t.Fatal(err)
	}
	cf32 := os.Getenv("FD_HFDL_FORMAT") == "cf32"
	block, bytesPer := rate/10, 2
	if cf32 {
		bytesPer = 8
	}
	raw := make([]byte, block*bytesPer)
	x := make([]complex64, block)
	for {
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
	same, onlyRef, onlyOurs := 0, 0, 0
	for k, n := range refUnits {
		m := min(n, ours[k])
		same += m
		if n > m {
			onlyRef += n - m
			t.Logf("only in the reference: %s", k)
		}
	}
	for k, n := range ours {
		if n > refUnits[k] {
			onlyOurs += n - refUnits[k]
		}
	}
	t.Logf("units: %d identical, %d only in the reference, %d only ours; %d messages", same, onlyRef, onlyOurs, messages)
	if onlyRef > 0 {
		t.Errorf("%d units of the reference not decoded", onlyRef)
	}
}
