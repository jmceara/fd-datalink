package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/internal/hfdlvec"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
	"github.com/jmceara/fd-sdr/driver/iqfile"
)

func TestFailCap_ListResolveZipDelete(t *testing.T) {
	fc, files := newFailCap(t, nil)
	fc.Configure(true, 0, 0)
	put := func(fr *FailedFrame) {
		t.Helper()
		if !fc.Offer(fr) {
			t.Fatal("refused")
		}
		waitFile(t, files)
	}
	a := frame(message.ModeACARS, t0.Add(-2*time.Hour), 100)
	a.Channel = "ch-131550"
	put(a)
	same := frame(message.ModeACARS, t0.Add(-2*time.Hour), 50) // same channel, same millisecond
	same.Channel = "ch-131550"
	put(same)
	v := frame(message.ModeVDL2, t0.Add(-time.Hour), 100)
	v.Channel, v.Reason = "vdl_2", "rs"
	put(v)
	h := frame(message.ModeHFDL, t0, 100)
	h.Channel, h.Reason = "h", "fcs"
	put(h)

	all := fc.List(FailFilter{})
	if len(all) != 4 || all[0].Mode != "hfdl" || all[1].Channel != "vdl_2" || all[1].Reason != "rs" || all[2].Reason != "crc" ||
		all[3].Channel != "ch-131550" || all[3].Bytes == 0 || !all[0].Time.Equal(t0) {
		t.Fatalf("%+v", all)
	}
	if got := fc.List(FailFilter{Mode: "acars", Channel: "ch-131550"}); len(got) != 2 {
		t.Fatalf("by channel: %+v", got)
	}
	if got := fc.List(FailFilter{From: t0.Add(-90 * time.Minute), To: t0}); len(got) != 1 || got[0].Mode != "vdl2" {
		t.Fatalf("by period: %+v", got)
	}

	for _, rel := range []string{all[0].Path, strings.TrimSuffix(all[0].Path, ".cf32") + ".json"} {
		p, err := fc.Resolve(rel)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", "../x.cf32", "/etc/passwd", `..\x.cf32`, "C:/x.cf32", "2026-12-06/notes.txt",
		"2026-12-06/../../x_acars_crc_c.cf32", "2026-12-06/plain.cf32"} {
		if _, err := fc.Resolve(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}

	var buf bytes.Buffer
	n, err := fc.WriteZip(context.Background(), &buf, FailFilter{Mode: "acars"})
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(zr.File) != 4 {
		t.Fatalf("%v %d entries", err, len(zr.File))
	}
	for _, f := range zr.File {
		if ext := filepath.Ext(f.Name); ext != ".cf32" && ext != ".json" || !strings.HasPrefix(f.Name, "2026-12-06/") {
			t.Errorf("entry %s", f.Name)
		}
	}

	if n, err := fc.DeleteAll(); err != nil || n != 4 || len(fc.List(FailFilter{})) != 0 || fc.Stats().Kept != 0 {
		t.Fatalf("%d %v", n, err)
	}
	if entries, _ := os.ReadDir(fc.Dir()); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

// replayFile reads a capture back as the bench does and runs it through the decoder again.
func replayFile(t *testing.T, path string) ReplayResult {
	t.Helper()
	side, err := os.ReadFile(iqfile.SidecarPath(path))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ReadFailedSidecar(side)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReplayCapture(s, raw)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Synthetic captures of the three modes replay through the decoder: a corrupted transmission still fails, a clean
// one (a capture the decoder would now read) decodes. No real signal: the bench has no antenna.
func TestReplayCapture_Synthetic(t *testing.T) {
	fc, files := newFailCap(t, nil)
	fc.Configure(true, 0, 0)
	e, _, ck := newEngine(t, func(c *Config) { c.FailCap = fc })

	// ACARS: a clean block, offered as a capture
	block := siggen.Block{Mode: '2', Addr: ".N123AB", Ack: 0x15, Label: "H1", BlockID: '3', Text: "M01AXYZ123/HELLO"}
	fc.Offer(&FailedFrame{Mode: message.ModeACARS, Channel: "a", FreqHz: 131550000, CenterHz: 131550000, Rate: 12000, Time: t0,
		Reason: "crc", IQ: siggen.Baseband(block, siggen.Params{Rate: 12000, SNRdB: 30, Lead: 2000, Tail: 2000, Seed: 1})})
	if r := replayFile(t, waitFile(t, files)); r.Decoded != 1 || r.Failed != 0 || r.Messages != 1 {
		t.Fatalf("clean ACARS: %+v", r)
	}

	// VDL mode 2: a burst whose frame check fails, captured by the engine
	in, err := e.Input(ChannelInfo{ID: "v", FreqHz: 136975000, SampleRate: vdl2phy.Rate, Mode: message.ModeVDL2})
	if err != nil {
		t.Fatal(err)
	}
	rr := append(avlcAddr(5, 0x10A2C4, false, false), avlcAddr(1, 0xE48C21, false, true)...)
	rr = append(rr, 0x03, 0x10, 0x01, 0xA1)
	good := avlcBurst(rr)
	bad := append([]byte(nil), good.Data...)
	bad[5] ^= 0x10
	quiet := siggen.VDL2(nil, siggen.VDL2Params{Rate: vdl2phy.Rate, Amp: 1e-9, SNRdB: -150, Tail: vdl2phy.Rate / 10, Seed: 9})
	in.IQ(quiet, ck.now())
	in.IQ(siggen.VDL2(bad, siggen.VDL2Params{Rate: vdl2phy.Rate, SNRdB: 30, Lead: 2000, Tail: 2000, Seed: 2}), ck.now())
	in.IQ(quiet, ck.now())
	if r := replayFile(t, waitFile(t, files)); r.Failed != 1 || r.Decoded != 0 {
		t.Fatalf("corrupted VDL2: %+v", r)
	}

	// HFDL: a corrupted burst captured by the engine, then a clean one offered as a capture
	e.SetHFDLTable(hfdlvec.Table())
	hin, err := e.Input(ChannelInfo{ID: "h", FreqHz: 13_270_000, SampleRate: 12000, Mode: message.ModeHFDL})
	if err != nil {
		t.Fatal(err)
	}
	var v hfdlvec.Vector
	for _, c := range hfdlvec.Catalogue() {
		if c.Name == "acars-down" {
			v = c
		}
	}
	hbad := append([]byte(nil), v.Data...)
	hbad[len(hbad)/2] ^= 0x5A
	x, err := siggen.HFDL(hbad, v.Mode, siggen.HFDLParams{Rate: 12000, SNRdB: 30, Lead: 8000, Tail: 12000, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(x); i += 4096 {
		hin.IQ(x[i:min(i+4096, len(x))], ck.now())
	}
	if r := replayFile(t, waitFile(t, files)); r.Failed != 1 || r.Decoded != 0 {
		t.Fatalf("corrupted HFDL: %+v", r)
	}
	clean, err := siggen.HFDL(v.Data, v.Mode, siggen.HFDLParams{Rate: 12000, SNRdB: 30, Lead: 6000, Tail: 6000, Seed: 2})
	if err != nil {
		t.Fatal(err)
	}
	fc.Offer(&FailedFrame{Mode: message.ModeHFDL, Channel: "h2", FreqHz: 13_270_000, CenterHz: 13_270_000 + HFDLOffsetHz, Rate: 12000,
		Time: t0.Add(time.Second), Reason: "fcs", IQ: clean})
	if r := replayFile(t, waitFile(t, files)); r.Decoded != 1 || r.Failed != 0 {
		t.Fatalf("clean HFDL: %+v", r)
	}
}

func TestReadFailedSidecar_Refuses(t *testing.T) {
	for _, raw := range []string{`{`, `{"center_hz":1,"rate":0,"format":"cf32"}`, `{"center_hz":1,"rate":12000,"format":"cu8"}`} {
		if _, err := ReadFailedSidecar([]byte(raw)); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	if _, err := ReplayCapture(FailedSidecar{}, make([]byte, 7)); err == nil {
		t.Error("a partial sample accepted")
	}
}
