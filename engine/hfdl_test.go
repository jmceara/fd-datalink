package engine

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/hfdl"
	"github.com/jmceara/fd-datalink/internal/hfdlvec"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-sdr/driver"
)

// hfdlVectors are the transmissions of one log-on and what follows it: a squitter, the log-on confirm that ties the
// aircraft identifier to its address, an ACARS downlink and a performance report.
func hfdlVectors(t *testing.T) []hfdlvec.Vector {
	t.Helper()
	want := map[string]bool{"spdu": true, "logon-confirm": true, "acars-down": true, "performance": true}
	var out []hfdlvec.Vector
	for _, v := range hfdlvec.Catalogue() {
		if want[v.Name] {
			out = append(out, v)
		}
	}
	if len(out) != len(want) {
		t.Fatalf("catalogue: %d of %d vectors", len(out), len(want))
	}
	return out
}

// TestHFDLChannelThroughTheReceiverBand puts HFDL bursts 37 kHz from the centre of a wideband block, as a receiver
// delivers them, and reads them on an HFDL channel: the channel is cut on the carrier 1440 Hz above the listed
// frequency, the aircraft address comes from the log-on, the station from the system table.
func TestHFDLChannelThroughTheReceiverBand(t *testing.T) {
	const (
		rate   = 96000
		centre = 13_270_000
		freq   = centre + 37_000
	)
	e, _, ck := newEngine(t, nil)
	e.SetHFDLTable(hfdlvec.Table())
	x, err := hfdlvec.Render(hfdlVectors(t), rate, freq+HFDLOffsetHz-centre, 25, rate/2)
	if err != nil {
		t.Fatal(err)
	}
	sub, cancel := e.Subscribe(16)
	defer cancel()
	s := &blockSink{f: &DeviceFeed{Channels: []ChannelInfo{{ID: "h", FreqHz: freq, Mode: message.ModeHFDL}}, Now: time.Now}, e: e}
	defer s.drop()
	pool := driver.NewPool(8 * 8192)
	for i := 0; i < len(x); i += 8192 {
		n := min(8192, len(x)-i)
		b := pool.Get()
		b.Format, b.Center, b.Rate, b.CaptureNs = driver.FormatCF32, centre, rate, t0.Add(time.Duration(i)*time.Second/rate).UnixNano()
		b.Samples = b.Samples[:8*n]
		for k, v := range x[i : i+n] {
			binary.LittleEndian.PutUint32(b.Samples[8*k:], math.Float32bits(real(v)))
			binary.LittleEndian.PutUint32(b.Samples[8*k+4:], math.Float32bits(imag(v)))
		}
		s.Push(b)
	}
	st := e.Status()
	if len(st.Channels) != 1 || st.Channels[0].Mode != message.ModeHFDL {
		t.Fatalf("%+v", st.Channels)
	}
	h := st.Channels[0].HFDL
	if h.Squitters != 1 || h.MPDUs != 3 || h.ACARS != 1 || h.Reports != 1 || h.Bad != 0 {
		t.Errorf("counters %+v", h)
	}
	if st.Channels[0].Phy.Blocks != 4 {
		t.Errorf("bursts %+v", st.Channels[0].Phy)
	}
	gs := e.GroundStations()
	if len(gs) != 1 || gs[0].Mode != message.ModeHFDL || !gs[0].HasPos || gs[0].Lat != -17.75 || gs[0].Name != "GS 13" ||
		gs[0].Address != "HFDL-13" {
		t.Errorf("stations %+v", gs)
	}
	if e.HFDLAircraft() != 1 {
		t.Errorf("cache holds %d aircraft", e.HFDLAircraft())
	}
	tel, _ := e.Telemetry("h")
	if len(tel.Frames) != 4 || tel.Frames[3].Summary != "Squitter" || !strings.Contains(tel.Frames[0].Text, "bit/s") {
		t.Errorf("frames %+v", tel.Frames)
	}
	ck.t = t0.Add(time.Hour)
	e.Tick()
	var acars, report bool
	for len(sub) > 0 {
		m := (<-sub).Record.Msg
		if m.Mode != message.ModeHFDL || m.ICAO != strings.ToUpper(hfdlICAO()) || m.FreqHz != freq {
			t.Errorf("%+v", m)
		}
		switch m.App {
		case "":
			acars = m.Label == hfdlvec.ACARSDown.Label
		case hfdl.App:
			report = strings.Contains(m.Text, "Performance")
		}
	}
	if !acars || !report {
		t.Errorf("ACARS %v, report %v", acars, report)
	}
}

func hfdlICAO() string {
	const hex = "0123456789ABCDEF"
	b := make([]byte, 6)
	for i, a := 5, uint32(hfdlvec.ICAO); i >= 0; i, a = i-1, a>>4 {
		b[i] = hex[a&0xF]
	}
	return string(b)
}

// TestHFDLChannelNeedsItsRate refuses an HFDL channel at a rate the demodulator does not read.
func TestHFDLChannelNeedsItsRate(t *testing.T) {
	e, _, _ := newEngine(t, nil)
	if _, err := e.Input(ChannelInfo{ID: "h", FreqHz: 8_927_000, SampleRate: 24000, Mode: message.ModeHFDL}); err == nil {
		t.Fatal("accepted")
	}
}
