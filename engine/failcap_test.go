package engine

import (
	"context"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-sdr/driver/iqfile"
)

func newFailCap(t *testing.T, mut func(*FailCapOptions), hooks ...func(*FailCap)) (*FailCap, chan string) {
	t.Helper()
	files := make(chan string, 64)
	o := FailCapOptions{Dir: testtmp.Dir(t), Now: func() time.Time { return t0 },
		FreeMB: func(string) (int64, error) { return 1 << 20, nil },
		OnFile: func(p string) { files <- p }, Logf: t.Logf}
	if mut != nil {
		mut(&o)
	}
	fc := NewFailCap(o)
	for _, h := range hooks {
		h(fc) // before Start: the writer reads them
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); fc.Close() })
	fc.Start(ctx)
	return fc, files
}

func waitFile(t *testing.T, files chan string) string {
	t.Helper()
	select {
	case p := <-files:
		return p
	case <-time.After(10 * time.Second):
		t.Fatal("no capture written")
	}
	return ""
}

func frame(mode message.Mode, at time.Time, n int) *FailedFrame {
	return &FailedFrame{Mode: mode, Channel: "ch_1", FreqHz: 131550000, CenterHz: 131550000, Rate: 12000, Time: at,
		Reason: "crc", IQ: make([]complex64, n)}
}

func readFailedSidecar(t *testing.T, data string) FailedSidecar {
	t.Helper()
	if _, err := iqfile.ReadSidecar(iqfile.SidecarPath(data)); err != nil {
		t.Fatalf("the iqfile reader refuses the sidecar: %v", err)
	}
	raw, err := os.ReadFile(iqfile.SidecarPath(data))
	if err != nil {
		t.Fatal(err)
	}
	var s FailedSidecar
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// With the capture on and nobody watching the channel, an ACARS block that fails its check is written to disk.
func TestFailCap_ACARSLostBlockWithoutWatcher(t *testing.T) {
	fc, files := newFailCap(t, nil)
	fc.Configure(true, 0, 0, message.ModeACARS)
	e, _, ck := newEngine(t, func(c *Config) { c.FailCap = fc })
	in, err := e.Input(ChannelInfo{ID: "ch-131550", FreqHz: 131550000, SampleRate: 12000})
	if err != nil {
		t.Fatal(err)
	}
	block := siggen.Block{Mode: '2', Addr: ".N123AB", Ack: 0x15, Label: "H1", BlockID: '3', Text: "M01AXYZ123/HELLO"}
	for seed := uint64(3); seed < 300 && fc.taken.Load() == 0; seed++ {
		in.IQ(siggen.Baseband(block, siggen.Params{Rate: 12000, SNRdB: 8, Lead: 3000, Tail: 3000, Seed: seed}), ck.now())
	}
	if fc.taken.Load() == 0 {
		t.Fatal("no block was lost")
	}
	path := waitFile(t, files)
	s := readFailedSidecar(t, path)
	if s.Mode != "acars" || s.Channel != "ch-131550" || s.Rate != 12000 || s.CenterHz != 131550000 || s.Format != "cf32" ||
		(s.Reason != "crc" && s.Reason != "parity") || s.LevelDB == nil {
		t.Fatalf("%+v", s)
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() != 8*s.Samples || s.Samples == 0 {
		t.Fatalf("%v: %d bytes for %d samples", err, st.Size(), s.Samples)
	}
	if !strings.HasPrefix(filepath.Base(path), "20261206T") || filepath.Base(filepath.Dir(path)) != "2026-12-06" {
		t.Fatalf("named %s", path)
	}
}

// A full queue drops the capture at once: the demodulator never waits for the disk.
func TestFailCap_FullQueueDoesNotBlock(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	fc, files := newFailCap(t, func(o *FailCapOptions) { o.Queue = 1 }, func(fc *FailCap) {
		fc.hold = func() {
			once.Do(func() {
				close(entered)
				<-release
			})
		}
	})
	fc.Configure(true, 0, 0)
	if !fc.Offer(frame(message.ModeACARS, t0, 100)) {
		t.Fatal("the first capture was refused")
	}
	<-entered // the writer holds the first; the queue has one place
	done := make(chan int)
	go func() {
		taken := 0
		for range 10 {
			if fc.Offer(frame(message.ModeVDL2, t0, 100)) {
				taken++
			}
		}
		done <- taken
	}()
	select {
	case taken := <-done:
		if taken != 1 || fc.Stats().Dropped != 9 {
			t.Fatalf("taken %d, dropped %d", taken, fc.Stats().Dropped)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Offer blocked on the disk")
	}
	close(release)
	waitFile(t, files)
	waitFile(t, files)
}

func TestFailCap_DiskLowSkips(t *testing.T) {
	done := make(chan struct{}, 8)
	fc, _ := newFailCap(t, func(o *FailCapOptions) { o.FreeMB = func(string) (int64, error) { return 10, nil } },
		func(fc *FailCap) { fc.processed = func() { done <- struct{}{} } })
	fc.Configure(true, 0, 0)
	fc.Offer(frame(message.ModeHFDL, t0, 100))
	<-done
	if s := fc.Stats(); s.Skipped != 1 || s.Files != 0 || !s.DiskLow {
		t.Fatalf("%+v", s)
	}
	if got := fc.walk(); len(got) != 0 {
		t.Fatalf("written with the disk low: %v", got)
	}
}

func TestFailCap_OffOrOtherModeIsNotTaken(t *testing.T) {
	fc, _ := newFailCap(t, nil)
	if fc.Offer(frame(message.ModeACARS, t0, 10)) {
		t.Fatal("taken while off")
	}
	fc.Configure(true, 0, 0, message.ModeHFDL)
	if fc.Offer(frame(message.ModeACARS, t0, 10)) || !fc.Wants(message.ModeHFDL) || fc.Wants(message.ModeVDL2) {
		t.Fatal("mode filter")
	}
	var nilCap *FailCap
	if nilCap.Wants(message.ModeACARS) || nilCap.Offer(frame(message.ModeACARS, t0, 10)) {
		t.Fatal("a nil capture takes nothing")
	}
	if NewFailCap(FailCapOptions{}).Configure(true, 0, 0); NewFailCap(FailCapOptions{}).Wants(message.ModeACARS) {
		t.Fatal("a capture with no folder cannot be on")
	}
}

// The sweep removes the captures older than the age limit, then the oldest until the folder fits the budget.
func TestFailCap_SweepKeepsAgeAndBudget(t *testing.T) {
	written, swept := make(chan struct{}, 64), make(chan struct{}, 64)
	fc, files := newFailCap(t, nil, func(fc *FailCap) {
		fc.processed = func() { written <- struct{}{} }
		fc.swept = func() { swept <- struct{}{} }
	})
	fc.Configure(true, 0, 3*24*time.Hour)
	<-swept // a shorter age than the default
	at := []time.Time{t0.Add(-5 * 24 * time.Hour), t0.Add(-2 * time.Hour), t0.Add(-time.Hour), t0}
	for _, a := range at {
		fc.Offer(frame(message.ModeACARS, a, 1000)) // 8000 bytes each
		waitFile(t, files)
		<-written
	}
	fc.sweep()
	if got := fc.walk(); len(got) != 3 || !got[0].at.Equal(at[1]) {
		t.Fatalf("age: %+v", got)
	}
	fc.Configure(true, 16000, 3*24*time.Hour) // a smaller budget sweeps at once
	<-swept
	got := fc.walk()
	if len(got) != 2 || !got[0].at.Equal(at[2]) || fc.Stats().Kept != 16000 {
		t.Fatalf("budget: %+v, kept %d", got, fc.Stats().Kept)
	}
	if _, err := os.Stat(filepath.Join(fc.Dir(), "2026-12-01")); !os.IsNotExist(err) {
		t.Fatalf("the empty day folder stayed: %v", err)
	}
	for _, g := range got {
		if _, err := os.Stat(iqfile.SidecarPath(g.path)); err != nil {
			t.Fatal(err)
		}
	}
}

// Many channels offer at once while the writer runs (run with -race).
func TestFailCap_ConcurrentOffers(t *testing.T) {
	done := make(chan struct{}, 1024)
	fc, _ := newFailCap(t, func(o *FailCapOptions) { o.OnFile = nil; o.Queue = 4 },
		func(fc *FailCap) { fc.processed = func() { done <- struct{}{} } })
	fc.Configure(true, 0, 0)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				fc.Offer(frame(message.Mode(1+g%3), t0.Add(time.Duration(g*100+i)*time.Millisecond), 64))
				if i%10 == 0 {
					fc.Configure(true, 1<<20, 0)
				}
				_ = fc.Stats()
			}
		}()
	}
	wg.Wait()
	for range fc.taken.Load() {
		<-done
	}
	if s := fc.Stats(); s.Files+s.Dropped+s.Skipped != 400 || fc.taken.Load()+s.Dropped != 400 {
		t.Fatalf("%+v, taken %d", s, fc.taken.Load())
	}
}
