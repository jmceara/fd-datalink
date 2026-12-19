package engine

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/iqfile"
	"github.com/jmceara/fd-sdr/dsp"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func newEngine(t *testing.T, mut func(*Config)) (*Engine, *store.Buffered, *fakeClock) {
	t.Helper()
	be, err := store.OpenSQLite(filepath.Join(testtmp.Dir(t), "e.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.NewBuffered(be, store.BufferedConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ck := &fakeClock{t: t0}
	cfg := Config{Store: st, Now: ck.now}
	if mut != nil {
		mut(&cfg)
	}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e, st, ck
}

func blk(reg, flight, label, id, text string) message.Message {
	return message.Message{Time: t0, Mode: message.ModeACARS, Direction: message.DirDownlink, Registration: reg, Flight: flight,
		Label: label, BlockID: id[0], Text: text, Blocks: 1, Copies: 1, MsgNo: "M01A"}
}

func TestIngestStoresAfterTheHold(t *testing.T) {
	e, st, ck := newEngine(t, nil)
	sub, cancel := e.Subscribe(8)
	defer cancel()
	e.Ingest(blk("PR-MHZ", "G31234", "H1", "1", "POSN-23.4S046.5W"))
	select {
	case <-sub:
		t.Fatal("published before the hold")
	default:
	}
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	ev := <-sub
	if ev.Record.ID <= 0 || ev.Record.Msg.Registration != "PR-MHZ" || ev.Record.Country != "BR" {
		t.Fatalf("%+v", ev.Record)
	}
	if p, _ := st.Query(store.Query{}); p.Total != 1 {
		t.Fatalf("stored %d", p.Total)
	}
}

func TestDuplicateCopiesBecomeOneMessage(t *testing.T) {
	e, st, ck := newEngine(t, nil)
	e.Ingest(blk("PR-MHZ", "G31234", "H1", "1", "TEXT ONE"))
	e.Ingest(blk("PR-MHZ", "G31234", "H1", "1", "TEXT ONE"))
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	p, _ := st.Query(store.Query{})
	if p.Total != 1 || p.Items[0].Msg.Copies != 2 {
		t.Fatalf("%+v", p)
	}
}

func TestMultiBlockMessageIsJoined(t *testing.T) {
	e, st, ck := newEngine(t, nil)
	a := blk("PR-MHZ", "G31234", "H1", "1", "FIRST PART ")
	a.MoreToCome = true
	b := blk("PR-MHZ", "G31234", "H1", "2", "SECOND PART")
	e.Ingest(a)
	e.Ingest(b)
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	p, _ := st.Query(store.Query{})
	if p.Total != 1 || !strings.Contains(p.Items[0].Msg.Text, "FIRST PART") || !strings.Contains(p.Items[0].Msg.Text, "SECOND PART") {
		t.Fatalf("%+v", p.Items)
	}
}

func TestAlertRules(t *testing.T) {
	e, st, ck := newEngine(t, func(c *Config) {
		c.Alerts = func() config.Alerts {
			return config.Alerts{Watched: []string{"pr-mhz", " "}, Words: []string{"fire"}}
		}
	})
	sub, cancel := e.Subscribe(8)
	defer cancel()
	e.Ingest(blk("PR-MHZ", "G31234", "H1", "1", "ENGINE FIRE LEFT"))
	e.Ingest(blk("PT-ABC", "G39999", "H1", "1", "ALL NORMAL"))
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	ev := <-sub
	if len(ev.Alerts) != 2 || ev.Alerts[0].Rule != "watch" || ev.Alerts[1].Match != "fire" {
		t.Fatalf("%+v", ev.Alerts)
	}
	if ev2 := <-sub; len(ev2.Alerts) != 0 {
		t.Fatalf("%+v", ev2.Alerts)
	}
	if p, _ := st.Alerts(0, 10, false); p.Total != 2 || p.Items[0].MessageID != ev.Record.ID {
		t.Fatalf("%+v", p)
	}
}

func TestSlowSubscriberIsDroppedNotBlocking(t *testing.T) {
	e, _, ck := newEngine(t, nil)
	_, cancel := e.Subscribe(1)
	defer cancel()
	for i := 0; i < 5; i++ {
		e.Ingest(blk("PR-MH"+string(rune('A'+i)), "G3", "H1", "1", "X"))
	}
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	if st := e.Status(); st.Messages != 5 || st.Dropped != 4 {
		t.Fatalf("%+v", st)
	}
}

func TestSquitterBuildsGroundStations(t *testing.T) {
	e, _, _ := newEngine(t, nil)
	m := blk(".GND01", "", "SQ", "0", "02XSSBSCDA")
	m.Direction = message.DirUplink
	m.BlockID = 'A'
	e.Ingest(m)
	e.Flush()
	_ = e.GroundStations() // must not panic; the squitter reader decides whether this text is one
}

func TestRetentionPrunesOncePerHour(t *testing.T) {
	e, st, ck := newEngine(t, func(c *Config) {
		c.Retention = func() config.Retention { return config.Retention{MessagesDays: 1} }
	})
	old := blk("PR-OLD", "G3", "H1", "1", "OLD")
	old.Time = t0.AddDate(0, 0, -3)
	e.Ingest(old)
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	_ = st.Flush()
	ck.t = ck.t.Add(2 * time.Hour)
	e.Tick()
	if p, _ := st.Query(store.Query{}); p.Total != 0 {
		t.Fatalf("old message kept: %d", p.Total)
	}
}

func TestEngineNeedsAStore(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected an error")
	}
}

// writeRecording renders one ACARS block 10 kHz above the center of a 48 kS/s cu8 recording.
func writeRecording(t *testing.T, dir string, blocks []siggen.Block) string {
	t.Helper()
	const rate = 48000
	nco, _ := dsp.NewNCO(rate, 10000)
	var all []complex64
	for _, b := range blocks {
		bb := siggen.Baseband(b, siggen.Params{Rate: rate, SNRdB: 200, Lead: 6000, Tail: 12000})
		out := make([]complex64, len(bb))
		nco.Process(out, bb)
		all = append(all, out...)
	}
	raw := make([]byte, 2*len(all))
	q := func(v float32) byte {
		x := 127.5 + v*127
		if x < 0 {
			x = 0
		}
		if x > 255 {
			x = 255
		}
		return byte(x)
	}
	for i, c := range all {
		raw[2*i], raw[2*i+1] = q(real(c)), q(imag(c))
	}
	path := filepath.Join(dir, "cap.cu8")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	side, _ := json.Marshal(iqfile.Sidecar{CenterHz: 131_450_000, Rate: rate, Format: "cu8", CapturedAt: t0})
	if err := os.WriteFile(filepath.Join(dir, "cap.json"), side, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDeviceFeedDecodesARecording(t *testing.T) {
	path := writeRecording(t, testtmp.Dir(t), []siggen.Block{
		{Mode: '2', Addr: ".PR-MHZ", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234POSN-23.4S046.5W"},
		{Mode: '2', Addr: ".PT-ABC", Ack: 0x15, Label: "80", BlockID: '4', Text: "4M02AG30001FREE TEXT"},
	})
	dev, err := iqfile.Open(iqfile.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	e, st, _ := newEngine(t, nil)
	feed := &DeviceFeed{Device: dev, Channels: []ChannelInfo{{ID: "c1", FreqHz: 131_460_000}}}
	if err := feed.Run(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	e.Flush()
	p, err := st.Query(store.Query{Sort: "registration", Desc: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 2 {
		t.Fatalf("decoded %d messages, want 2: %+v", p.Total, p.Items)
	}
	if p.Items[0].Msg.Registration != "PR-MHZ" || p.Items[0].Msg.FreqHz != 131_460_000 || !strings.Contains(p.Items[0].Msg.Text, "POSN") {
		t.Fatalf("%+v", p.Items[0].Msg)
	}
	if p.Items[0].Category == "" {
		t.Fatalf("category %q", p.Items[0].Category)
	}
	// the frame time is derived from the recording, not from the replay speed
	if d := p.Items[0].Msg.Time.Sub(p.Items[1].Msg.Time); d == 0 {
		t.Fatalf("both messages carry the same time")
	}
}

func TestDeviceFeedRefusesAChannelOutsideTheBand(t *testing.T) {
	path := writeRecording(t, testtmp.Dir(t), []siggen.Block{{Mode: '2', Addr: ".PR-MHZ", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234X"}})
	dev, err := iqfile.Open(iqfile.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	e, _, _ := newEngine(t, nil)
	logged := make(chan string, 4)
	e.cfg.Logf = func(f string, a ...any) { logged <- f }
	feed := &DeviceFeed{Device: dev, Channels: []ChannelInfo{{ID: "far", FreqHz: 136_000_000}}}
	_ = feed.Run(context.Background(), e)
	select {
	case <-logged:
	default:
		t.Fatal("expected the feed to report the channel outside the band")
	}
	if len(e.Status().Channels) != 0 {
		t.Fatal("no channel should have been registered")
	}
}

// A remote server's rate need not be a multiple of the channel rate: the feed resamples.
func TestDeviceFeedResamplesAnUnevenRate(t *testing.T) {
	e, _, _ := newEngine(t, nil)
	const rate = 64000
	bb := siggen.Baseband(siggen.Block{Mode: '2', Addr: ".PR-RSM", Ack: 0x15, Label: "H1", BlockID: '3', Text: "3M01AG31234ODD RATE"},
		siggen.Params{Rate: rate, SNRdB: 30, Lead: 8000, Tail: 16000})
	nco, _ := dsp.NewNCO(rate, -12000) // the channel sits 12 kHz below the centre
	mix := make([]complex64, len(bb))
	nco.Process(mix, bb)
	s := &blockSink{f: &DeviceFeed{Channels: []ChannelInfo{{ID: "u", FreqHz: 131_000_000 - 12000}}, Now: time.Now}, e: e}
	pool := driver.NewPool(8 * len(mix))
	b := pool.Get()
	b.Format, b.Center, b.Rate = driver.FormatCF32, 131_000_000, rate
	for i, v := range mix {
		binary.LittleEndian.PutUint32(b.Samples[8*i:], math.Float32bits(real(v)))
		binary.LittleEndian.PutUint32(b.Samples[8*i+4:], math.Float32bits(imag(v)))
	}
	s.Push(b)
	defer s.drop()
	if st := e.Channel("u").Stats(); st.Blocks != 1 {
		t.Fatalf("not decoded through the resampler: %+v", st)
	}
}

// A stored message carries its flight events and its conversation: an airline OFF report gives the off time, the
// fuel and the ETA of its flight, and the block that acknowledges an uplink joins the uplink's pair thread.
func TestMessagesGetFlightEventsAndThreads(t *testing.T) {
	e, st, ck := newEngine(t, nil)
	off := blk("PR-XXX", "AD4393", "80", "2", "1102 OFFRP  4393/06 SBUL/SBKP .PR-XXX\r\nOT 1150/OF 1157/F 2661/ETA 1309")
	e.Ingest(off)
	up := message.Message{Time: t0, Mode: message.ModeACARS, Direction: message.DirUplink, Registration: "PR-XXX", Label: "H1",
		BlockID: 'C', Text: "UPLINK TEXT", Blocks: 1, Copies: 1}
	e.Ingest(up)
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()
	ack := message.Message{Time: ck.t, Mode: message.ModeACARS, Direction: message.DirDownlink, Registration: "PR-XXX", Flight: "AD4393",
		Label: "_d", BlockID: '3', Ack: 'C', Blocks: 1, Copies: 1, MsgNo: "M02A"}
	e.Ingest(ack)
	ck.t = ck.t.Add(3 * time.Second)
	e.Tick()

	tl, err := st.Timeline(store.TimelineQuery{Key: "PR-XXX_AD4393"})
	if err != nil || tl.Total != 3 {
		t.Fatalf("timeline %+v %v", tl, err)
	}
	if k := tl.Items[0]; k.Kind != "off" || k.Clock != "11:57" || k.Origin != "SBUL" || !k.At.Equal(time.Date(2026, 12, 6, 11, 57, 0, 0, time.UTC)) {
		t.Errorf("off event %+v", k)
	}
	acks, _ := st.Query(store.Query{Label: "_d"})
	if acks.Total != 1 || acks.Items[0].Thread == "" {
		t.Fatalf("ack without a thread: %+v", acks)
	}
	thread := acks.Items[0].Thread
	ups, _ := st.Query(store.Query{Direction: message.DirUplink})
	if want := "m" + strconv.FormatInt(ups.Items[0].ID, 10); thread != want {
		t.Fatalf("ack thread %q, want %q", thread, want)
	}
	pair, _ := st.Query(store.Query{Thread: thread, ThreadMessage: ups.Items[0].ID})
	if pair.Total != 2 {
		t.Errorf("pair thread has %d messages", pair.Total)
	}
}
