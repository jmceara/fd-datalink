package phy_test

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/acars/phy"
	"github.com/jmceara/fd-sdr/dsp"
)

// The real recordings are far too large for the repository (and are not
// committed). Point FD_DATALINK_CORPUS at a folder holding the .cu8 files, their
// .json sidecars and a ref/ folder with the reference decoder's .ref.jsonl, and
// the test replays a window around every reference message. FD_DATALINK_CORPUS_FILES
// (comma separated, default: the first file) picks the recordings and
// FD_DATALINK_CORPUS_MAX caps the messages replayed per file.

type refMsg struct {
	T       float64 `json:"t"`
	Freq    float64 `json:"freq"`
	Label   string  `json:"label"`
	BlockID string  `json:"block_id"`
	Text    string  `json:"text"`
	Err     int     `json:"error"`
	Level   float64 `json:"level"`
	Tail    string  `json:"tail"`
}

type sidecar struct {
	CenterHz int64  `json:"center_hz"`
	Rate     int    `json:"rate"`
	Format   string `json:"format"`
}

// key makes the two decoders comparable: the reference prints DEL as "d" and
// takes the "#" + 3-letter message-function prefix off the text (an
// application-layer step, not the physical layer's).
func key(label, block, text string) string {
	label = strings.ReplaceAll(label, "", "d")
	if strings.HasPrefix(text, "#") && len(text) >= 4 {
		text = text[4:]
	}
	return label + "|" + block + "|" + text
}

func TestCorpus_RealRecordings(t *testing.T) {
	dir := os.Getenv("FD_DATALINK_CORPUS")
	if dir == "" {
		t.Skip("FD_DATALINK_CORPUS not set")
	}
	files := strings.Split(os.Getenv("FD_DATALINK_CORPUS_FILES"), ",")
	if files[0] == "" {
		m, _ := filepath.Glob(filepath.Join(dir, "*.cu8"))
		sort.Strings(m)
		if len(m) == 0 {
			t.Fatal("no .cu8 in corpus")
		}
		files = []string{filepath.Base(m[0])}
	}
	maxMsgs, _ := strconv.Atoi(os.Getenv("FD_DATALINK_CORPUS_MAX"))
	var totRef, totFound, totMissing, totExtra, totCorr int
	for _, name := range files {
		iq := filepath.Join(dir, name)
		base := strings.TrimSuffix(name, ".cu8")
		var sc sidecar
		b, err := os.ReadFile(filepath.Join(dir, base+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &sc); err != nil || sc.Format != "cu8" || sc.Rate%12000 != 0 {
			t.Fatalf("sidecar: %v %+v", err, sc)
		}
		refPath := filepath.Join(dir, "ref", base+".ref.jsonl")
		if _, err := os.Stat(refPath); err != nil {
			refPath = filepath.Join(dir, base+".ref.jsonl") // the golden clips keep it next to the recording
		}
		refs := readRefs(t, refPath)
		if maxMsgs > 0 && len(refs) > maxMsgs {
			refs = refs[:maxMsgs]
		}
		f, err := os.Open(iq)
		if err != nil {
			t.Fatal(err)
		}
		// Group reference messages by channel and window.
		for _, r := range refs {
			frames, st := replayStats(t, f, sc, r)
			want := key(r.Label, r.BlockID, r.Text)
			found := false
			for _, g := range frames {
				if key(g.label, g.block, g.text) == want {
					found = true
					if g.corrected > 0 {
						totCorr++
					}
				}
			}
			totRef++
			if found {
				totFound++
			} else {
				totMissing++
				var gk []string
				for _, g := range frames {
					gk = append(gk, key(g.label, g.block, g.text))
				}
				t.Logf("MISSING t=%.1f %.3f ref=%.60q err=%d lvl=%.0f got=%.60q sync=%d crc=%d par=%d abort=%d(soh %d, par %d, long %d)", r.T, r.Freq, key(r.Label, r.BlockID, r.Text), r.Err, r.Level, gk, st.SyncHits, st.CRCFail, st.ParityFail, st.Aborted, st.AbortSOH, st.AbortPar, st.AbortLong)
			}
			// Frames in the window that the reference does not list: other messages of the
			// same channel (real, BCS verified) or, if wrong, a bug.
			for _, g := range frames {
				if !refHas(refs, r.Freq, g) {
					totExtra++
					t.Logf("EXTRA %.3f %q/%q %.40q corrected=%d", r.Freq, g.label, g.block, g.text, g.corrected)
				}
			}
		}
		f.Close()
	}
	t.Logf("reference %d · decoded the same %d · missing %d · decoded and not in reference %d · of the decoded, corrected %d",
		totRef, totFound, totMissing, totExtra, totCorr)
}

type rg struct {
	label, block, text string
	corrected          int
}

func refHas(refs []refMsg, freq float64, g rg) bool {
	for _, r := range refs {
		if r.Freq == freq && key(r.Label, r.BlockID, r.Text) == key(g.label, g.block, g.text) {
			return true
		}
	}
	return false
}

func readRefs(t *testing.T, path string) []refMsg {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []refMsg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var r refMsg
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Freq > 0 {
			out = append(out, r)
		}
	}
	return out
}

// replay decodes the window [t-2.5 s, t+0.5 s] of the recording at the message's frequency.
func replay(t *testing.T, f *os.File, sc sidecar, r refMsg) (out []rg) {
	out, _ = replayStats(t, f, sc, r)
	return
}

func replayStats(t *testing.T, f *os.File, sc sidecar, r refMsg) ([]rg, phy.Stats) {
	const lead, tail = 2.5, 0.5
	chRate := 12000
	if v, err := strconv.Atoi(os.Getenv("FD_DATALINK_CORPUS_RATE")); err == nil {
		chRate = v
	}
	rate := float64(sc.Rate)
	start := int64((r.T - lead) * rate)
	if start < 0 {
		start = 0
	}
	n := int((lead + tail) * rate)
	raw := make([]byte, 2*n)
	got, err := f.ReadAt(raw, 2*start)
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	raw = raw[:got]
	off := r.Freq*1e6 - float64(sc.CenterHz)
	nco, _ := dsp.NewNCO(rate, -off)
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: rate, PassbandHz: 4500, TransitionHz: 3500, AttenuationDB: 60})
	if err != nil {
		t.Fatal(err)
	}
	dec := sc.Rate / chRate
	fir, _ := dsp.NewFIRDecimator(taps, dec)
	var out []rg
	d, err := phy.New(phy.Config{SampleRate: float64(chRate), AlwaysOn: os.Getenv("FD_DATALINK_CORPUS_ALWAYS") != "", OnFrame: func(fr *phy.Frame) {
		out = append(out, rg{string(fr.Label[:]), string(fr.BlockID), string(fr.Text), fr.Corrected})
	}})
	if err != nil {
		t.Fatal(err)
	}
	const chunk = 1 << 16
	cx := make([]complex64, chunk)
	mx := make([]complex64, chunk)
	bb := make([]complex64, chunk/dec+2)
	for p := 0; p < len(raw); p += 2 * chunk {
		m := dsp.ConvertCU8(cx, raw[p:min(p+2*chunk, len(raw))])
		nco.Process(mx[:m], cx[:m])
		no, _ := fir.Process(bb, mx[:m])
		d.ProcessIQ(bb[:no])
	}
	if os.Getenv("FD_DATALINK_CORPUS_DEBUG") != "" {
		t.Logf("window t=%.1f read %d bytes, stats %+v", r.T, len(raw), d.Stats())
	}
	return out, d.Stats()
}
