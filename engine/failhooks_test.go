package engine

import (
	"os"
	"testing"

	"github.com/jmceara/fd-datalink/internal/hfdlvec"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

// A VDL mode 2 burst whose frame check fails is written with its samples, and counted as failed.
func TestFailCap_VDL2FrameCheck(t *testing.T) {
	fc, files := newFailCap(t, nil)
	fc.Configure(true, 0, 0, message.ModeVDL2)
	e, _, ck := newEngine(t, func(c *Config) { c.FailCap = fc })
	in, err := e.Input(ChannelInfo{ID: "v", FreqHz: 136975000, SampleRate: vdl2phy.Rate, Mode: message.ModeVDL2})
	if err != nil {
		t.Fatal(err)
	}
	rr := append(avlcAddr(5, 0x10A2C4, false, false), avlcAddr(1, 0xE48C21, false, true)...)
	rr = append(rr, 0x03, 0x10, 0x01, 0xA1)
	good := avlcBurst(rr)
	bad := append([]byte(nil), good.Data...)
	bad[5] ^= 0x10 // inside the address: the frame check fails
	quiet := siggen.VDL2(nil, siggen.VDL2Params{Rate: vdl2phy.Rate, Amp: 1e-9, SNRdB: -150, Tail: vdl2phy.Rate / 10, Seed: 9})
	in.IQ(quiet, ck.now())
	in.IQ(siggen.VDL2(good.Data, siggen.VDL2Params{Rate: vdl2phy.Rate, SNRdB: 30, Lead: 2000, Tail: 2000, Seed: 1}), ck.now())
	in.IQ(siggen.VDL2(bad, siggen.VDL2Params{Rate: vdl2phy.Rate, SNRdB: 30, Lead: 2000, Tail: 2000, Seed: 2}), ck.now())
	in.IQ(quiet, ck.now())
	path := waitFile(t, files)
	s := readFailedSidecar(t, path)
	if s.Mode != "vdl2" || s.Reason != "fcs" || s.Rate != vdl2phy.Rate || s.CenterHz != 136975000 || s.SNRdB == nil || *s.SNRdB < 10 {
		t.Fatalf("%+v", s)
	}
	// the burst and its margins: at least the symbols of the frame
	if min := int64(len(bad)*8/3*int(vdl2phy.Rate/vdl2phy.SymbolRate)) + 2*vdl2Margin; s.Samples < min/2 {
		t.Fatalf("%d samples", s.Samples)
	}
	q, ok := e.Quality("v")
	if !ok || q.Decoded != 1 || q.Failed != 1 || q.FailRatio != 0.5 || q.Kind != "snr" {
		t.Fatalf("%+v", q)
	}
	var n uint64
	for _, b := range q.Hist {
		n += b.Count
	}
	if n != 1 {
		t.Fatalf("histogram %+v", q.Hist)
	}
}

// An HFDL burst whose frame check fails is cut from the input ring, centred on the carrier.
func TestFailCap_HFDLFrameCheck(t *testing.T) {
	fc, files := newFailCap(t, nil)
	fc.Configure(true, 0, 0, message.ModeHFDL)
	e, _, ck := newEngine(t, func(c *Config) { c.FailCap = fc })
	e.SetHFDLTable(hfdlvec.Table())
	in, err := e.Input(ChannelInfo{ID: "h", FreqHz: 13_270_000, SampleRate: 12000, Mode: message.ModeHFDL})
	if err != nil {
		t.Fatal(err)
	}
	var v hfdlvec.Vector
	for _, c := range hfdlvec.Catalogue() {
		if c.Name == "acars-down" {
			v = c
		}
	}
	bad := append([]byte(nil), v.Data...)
	bad[len(bad)/2] ^= 0x5A
	x, err := siggen.HFDL(bad, v.Mode, siggen.HFDLParams{Rate: 12000, SNRdB: 30, Lead: 6000, Tail: 12000, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(x); i += 4096 {
		in.IQ(x[i:min(i+4096, len(x))], ck.now())
	}
	path := waitFile(t, files)
	s := readFailedSidecar(t, path)
	if s.Mode != "hfdl" || s.Reason != "fcs" || s.Rate != 12000 || s.CenterHz != 13_270_000+HFDLOffsetHz || s.FreqHz != 13_270_000 ||
		s.SNRdB == nil {
		t.Fatalf("%+v", s)
	}
	st, _ := os.Stat(path)
	if want := int64(len(x) - 6000 - 12000); s.Samples < want || st.Size() != 8*s.Samples {
		t.Fatalf("%d samples (burst %d), %d bytes", s.Samples, want, st.Size())
	}
	if q, _ := e.Quality("h"); q.Failed != 1 || q.Decoded != 0 {
		t.Fatalf("%+v", q)
	}
	// switched off, the ring is let go
	fc.Configure(false, 0, 0)
	in.IQ(x[:100], ck.now())
	if in.ring != nil {
		t.Fatal("the ring stays while the capture is off")
	}
}

func TestQuality_WindowAndBins(t *testing.T) {
	var q quality
	q.init(message.ModeACARS)
	q.note(t0, true, -100, true) // below the first bin
	q.note(t0, false, -33, true)
	q.note(t0, false, 5, true) // above the last
	q.failed(t0, 2)
	got := q.read(t0)
	if got.Decoded != 3 || got.Failed != 2 || got.Corrected != 1 || got.Kind != "level" || got.FailRatio != 0.4 ||
		got.Hist[0].Count != 1 || got.Hist[4].Count != 1 || got.Hist[10].Count != 1 || got.Hist[0].FromDB != -60 {
		t.Fatalf("%+v", got)
	}
	if later := q.read(t0.Add(QualityWindow)); later.Decoded != 0 || later.Failed != 0 {
		t.Fatalf("an hour later: %+v", later)
	}
	if in := q.read(t0.Add(QualityWindow - 61*1e9)); in.Decoded != 3 {
		t.Fatalf("inside the window: %+v", in)
	}
}
