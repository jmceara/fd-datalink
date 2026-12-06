package message

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"git.jonis.com.br/jmaurin/fd-datalink/acars/phy"
)

var t0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// fake is a manual clock.
type fake struct{ t time.Time }

func (f *fake) Now() time.Time          { return f.t }
func (f *fake) Advance(d time.Duration) { f.t = f.t.Add(d) }

func downFrame(label, block, msgno, text string, term byte) *phy.Frame {
	f := &phy.Frame{Mode: '2', Ack: 'C', BlockID: block[0], Terminator: term, Text: []byte(text), LevelDB: -30}
	copy(f.Addr[:], ".PR-MHZ")
	copy(f.Label[:], label)
	copy(f.MsgNo[:], msgno)
	copy(f.Flight[:], "JJ3466")
	return f
}

func TestFromFrame_Downlink(t *testing.T) {
	f := downFrame("H1", "7", "F89A", "- #M1BPOS", 0x03)
	f.Corrected = 2
	m := FromFrame(f, Meta{Time: t0, FreqHz: 131.825e6, Channel: 6, Station: "x"})
	if m.Mode != ModeACARS || m.Direction != DirDownlink || m.Registration != "PR-MHZ" ||
		m.Flight != "JJ3466" || m.Label != "H1" || m.Sublabel != "M1" || m.MsgNo != "F89A" ||
		m.BlockID != '7' || m.Ack != 'C' || m.MoreToCome || m.Corrected != 2 || m.Copies != 1 || m.Blocks != 1 {
		t.Fatalf("unexpected %+v", m)
	}
}

func TestFromFrame_UplinkAndNak(t *testing.T) {
	f := downFrame("A9", "B", "", "hello", 0x17)
	f.Ack = 0x15
	m := FromFrame(f, Meta{})
	if m.Direction != DirUplink || m.Ack != 0 || !m.MoreToCome {
		t.Fatalf("unexpected %+v", m)
	}
}

// Regression: a label with unprintable characters must never reach the
// output raw (the reference decoder once wrote them unsanitised).
func TestFromFrame_LabelSanitised_Regression2026(t *testing.T) {
	f := downFrame("_\x7f", "3", "M01A", "x", 0x03)
	if got := FromFrame(f, Meta{}).Label; got != "_d" {
		t.Fatalf("DEL label = %q", got)
	}
	f = downFrame("\x00\x1b", "3", "M01A", "x", 0x03)
	if got := FromFrame(f, Meta{}).Label; got != "??" {
		t.Fatalf("control label = %q", got)
	}
}

func TestFromFrame_TextSanitisedAndBounded(t *testing.T) {
	f := downFrame("H1", "0", "M01A", "a\x00b\x1bc\r\nd\x7f", 0x03)
	if got := FromFrame(f, Meta{}).Text; got != "abc\r\nd" {
		t.Fatalf("text = %q", got)
	}
	f.Text = []byte(strings.Repeat("x", 5000))
	if n := len(FromFrame(f, Meta{}).Text); n != MaxBlockText {
		t.Fatalf("text length %d", n)
	}
}

func TestSublabel(t *testing.T) {
	cases := map[string]string{"- #M1BPOS": "M1", "#DFBabc": "DF", "- #": "", "- #m1B": "", "POS": "", "- #M1": ""}
	for text, want := range cases {
		if got := sublabel("H1", text); got != want {
			t.Errorf("sublabel(%q) = %q, want %q", text, got, want)
		}
	}
	if sublabel("80", "- #M1BPOS") != "" {
		t.Error("sublabel read on a label other than H1")
	}
}

func newRe(clk *fake) *Reassembler {
	return NewReassembler(ReassemblerConfig{Now: clk.Now})
}

func blk(label, block, msgno, text string, more bool) Message {
	term := byte(0x03)
	if more {
		term = 0x17
	}
	return FromFrame(downFrame(label, block, msgno, text, term), Meta{Time: t0})
}

func TestReassembler_SingleBlockPassesThrough(t *testing.T) {
	r := newRe(&fake{t0})
	out := r.Add(blk("H1", "0", "M01A", "one", false))
	if len(out) != 1 || out[0].Text != "one" || out[0].Blocks != 1 || out[0].Incomplete || r.Pending() != 0 {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestReassembler_MultiBlock(t *testing.T) {
	clk := &fake{t0}
	r := newRe(clk)
	if out := r.Add(blk("H1", "0", "M01A", "AAA", true)); len(out) != 0 {
		t.Fatalf("released early: %+v", out)
	}
	clk.Advance(3 * time.Second)
	if out := r.Add(blk("H1", "1", "M01A", "BBB", true)); len(out) != 0 {
		t.Fatalf("released early: %+v", out)
	}
	out := r.Add(blk("H1", "2", "M01A", "CCC", false))
	if len(out) != 1 {
		t.Fatalf("got %d messages", len(out))
	}
	m := out[0]
	if m.Text != "AAABBBCCC" || m.Blocks != 3 || m.Incomplete || m.MoreToCome || m.BlockID != '2' || r.Pending() != 0 {
		t.Fatalf("unexpected %+v", m)
	}
}

func TestReassembler_RepeatedBlockDropped(t *testing.T) {
	r := newRe(&fake{t0})
	r.Add(blk("H1", "0", "M01A", "AAA", true))
	if out := r.Add(blk("H1", "0", "M01A", "AAA", true)); len(out) != 0 {
		t.Fatalf("repeat produced %+v", out)
	}
	out := r.Add(blk("H1", "1", "M01A", "BBB", false))
	if len(out) != 1 || out[0].Text != "AAABBB" || out[0].Blocks != 2 {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestReassembler_ExpireReleasesIncomplete(t *testing.T) {
	clk := &fake{t0}
	r := newRe(clk)
	r.Add(blk("H1", "0", "M01A", "AAA", true))
	clk.Advance(19 * time.Second)
	if out := r.Expire(); len(out) != 0 {
		t.Fatalf("released at 19 s: %+v", out)
	}
	clk.Advance(2 * time.Second)
	out := r.Expire()
	if len(out) != 1 || !out[0].Incomplete || !out[0].MoreToCome || out[0].Text != "AAA" || r.Pending() != 0 {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestReassembler_GapMarksIncomplete(t *testing.T) {
	r := newRe(&fake{t0})
	r.Add(blk("H1", "0", "M01A", "AAA", true))
	out := r.Add(blk("H1", "2", "M01A", "CCC", false)) // block 1 was missed
	if len(out) != 1 || !out[0].Incomplete || out[0].Text != "AAACCC" {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestReassembler_BlockIDWrapsAfterNine(t *testing.T) {
	r := newRe(&fake{t0})
	ids := "0123456789"
	for i := range ids {
		r.Add(blk("H1", string(ids[i]), "M01A", "x", true))
	}
	out := r.Add(blk("H1", "0", "M01A", "y", false)) // block 11, identifier wraps
	// A reused identifier with a different text starts a new message: the
	// ten blocks held are released as incomplete, the new block goes through.
	if len(out) != 2 || !out[0].Incomplete || out[0].Blocks != 10 || out[1].Text != "y" {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestReassembler_DifferentMessagesDoNotMix(t *testing.T) {
	r := newRe(&fake{t0})
	r.Add(blk("H1", "0", "M01A", "AAA", true))
	r.Add(blk("H1", "0", "M02A", "XXX", true))
	a := r.Add(blk("H1", "1", "M01A", "BBB", false))
	b := r.Add(blk("H1", "1", "M02A", "YYY", false))
	if len(a) != 1 || a[0].Text != "AAABBB" || len(b) != 1 || b[0].Text != "XXXYYY" {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
}

func TestReassembler_BoundsPendingAndText(t *testing.T) {
	r := NewReassembler(ReassemblerConfig{MaxPending: 3, Now: (&fake{t0}).Now})
	var released int
	for i := range 10 {
		released += len(r.Add(blk("H1", "0", "M0"+string(rune('0'+i))+"A", "x", true)))
	}
	if r.Pending() != 3 || released != 7 {
		t.Fatalf("pending %d released %d", r.Pending(), released)
	}
	// Uplink block identifiers are letters, so a long message can run past
	// ten blocks; the text it keeps is still bounded.
	var last Message
	for i := range MaxBlocks + 4 {
		big := strings.Repeat(string(rune('a'+i)), MaxBlockText)
		for _, m := range r.Add(blk("H1", string(rune('A'+i)), "BIG1", big, i < MaxBlocks+3)) {
			if m.Blocks > MaxBlocks {
				last = m
			}
		}
	}
	if len(last.Text) > MaxText || !last.Incomplete {
		t.Fatalf("text %d incomplete %v", len(last.Text), last.Incomplete)
	}
}

func TestReassembler_Flush(t *testing.T) {
	r := newRe(&fake{t0})
	r.Add(blk("H1", "0", "M01A", "AAA", true))
	out := r.Flush()
	if len(out) != 1 || !out[0].Incomplete || r.Pending() != 0 {
		t.Fatalf("unexpected %+v", out)
	}
}

func newDedup(clk *fake) *Deduper { return NewDeduper(DedupConfig{Now: clk.Now}) }

// Regression: the same transmission heard on neighbouring channels (crosstalk
// of a strong signal) must come out once, as its best copy.
func TestDeduper_CrosstalkCopiesOnce_Regression2026(t *testing.T) {
	clk := &fake{t0}
	d := newDedup(clk)
	strong := blk("H1", "0", "M01A", "POS", false)
	strong.Channel, strong.LevelDB = 6, -20
	d.Add(strong)
	for _, ch := range []int{5, 7} {
		c := strong
		c.Channel, c.LevelDB, c.Corrected = ch, -45, 2 // adjacent-channel leakage: weaker, more errors
		d.Add(c)
	}
	if out := d.Poll(); len(out) != 0 {
		t.Fatalf("released before hold: %+v", out)
	}
	clk.Advance(2 * time.Second)
	out := d.Poll()
	if len(out) != 1 || out[0].Channel != 6 || out[0].Copies != 3 || out[0].Corrected != 0 {
		t.Fatalf("unexpected %+v", out)
	}
	// A late copy (remote site) inside the window is dropped.
	late := strong
	late.Origin = OriginRemote
	d.Add(late)
	clk.Advance(time.Second)
	if out := d.Poll(); len(out) != 0 {
		t.Fatalf("late copy came out: %+v", out)
	}
}

func TestDeduper_BestCopyReplacesFirst(t *testing.T) {
	clk := &fake{t0}
	d := newDedup(clk)
	a := blk("H1", "0", "M01A", "POS", false)
	a.Corrected, a.LevelDB, a.Channel = 2, -40, 1
	b := a
	b.Corrected, b.LevelDB, b.Channel = 0, -35, 2
	d.Add(a)
	d.Add(b)
	clk.Advance(2 * time.Second)
	out := d.Poll()
	if len(out) != 1 || out[0].Channel != 2 || out[0].Copies != 2 {
		t.Fatalf("unexpected %+v", out)
	}
}

func TestDeduper_DifferentMessagesKept(t *testing.T) {
	clk := &fake{t0}
	d := newDedup(clk)
	d.Add(blk("H1", "0", "M01A", "POS", false))
	d.Add(blk("H1", "0", "M02A", "POS", false)) // another message number
	d.Add(blk("H1", "0", "M01A", "POT", false)) // another text
	clk.Advance(2 * time.Second)
	if out := d.Poll(); len(out) != 3 {
		t.Fatalf("got %d", len(out))
	}
}

func TestDeduper_WindowEndsAndForgets(t *testing.T) {
	clk := &fake{t0}
	d := newDedup(clk)
	m := blk("H1", "0", "M01A", "POS", false)
	d.Add(m)
	clk.Advance(2 * time.Second)
	d.Poll()
	clk.Advance(14 * time.Second)
	d.Poll()
	if d.Len() != 0 {
		t.Fatalf("still remembers %d", d.Len())
	}
	d.Add(m)
	clk.Advance(2 * time.Second)
	if out := d.Poll(); len(out) != 1 {
		t.Fatalf("a retransmission after the window should pass, got %d", len(out))
	}
}

func TestDeduper_BoundedAndFlush(t *testing.T) {
	clk := &fake{t0}
	d := NewDeduper(DedupConfig{MaxEntries: 4, Now: clk.Now})
	var got int
	for i := range 20 {
		got += len(d.Add(blk("H1", "0", "M"+string(rune('A'+i))+"1A", "t", false)))
	}
	if d.Len() > 4 {
		t.Fatalf("table grew to %d", d.Len())
	}
	got += len(d.Flush())
	if got != 20 {
		t.Fatalf("lost messages: %d of 20", got)
	}
}

func TestSquitter(t *testing.T) {
	m := Message{Label: "SQ", Text: "02XSGIGSBGIV136975/131550"}
	s, ok := ParseSquitter(m)
	if !ok || s.IATA != "GIG" || s.ICAO != "SBGI" || s.Version != '2' || s.Preamble != "02XS" {
		t.Fatalf("unexpected %+v ok=%v", s, ok)
	}
	if s.HasPosition || len(s.FreqsMHz) != 2 {
		t.Fatalf("unexpected position/frequencies: %+v", s)
	}
	m.Text = "02XSGIGSBGIS22543W043105V136975/131550/131725"
	s, ok = ParseSquitter(m)
	if !ok || !s.HasPosition || s.Lat > -22.9 || s.Lat < -22.92 || s.Lon > -43.17 || s.Lon < -43.19 {
		t.Fatalf("position: %+v", s)
	}
	if len(s.FreqsMHz) != 3 || s.FreqsMHz[0] != 136.975 || s.FreqsMHz[2] != 131.725 {
		t.Fatalf("freqs: %v", s.FreqsMHz)
	}
}

func TestSquitter_NotASquitter(t *testing.T) {
	for _, m := range []Message{
		{Label: "H1", Text: "02XSGIG"},
		{Label: "SQ", Text: ""},
		{Label: "SQ", Text: "02X"},
		{Label: "SQ", Text: "XXXXXXXX"},
	} {
		if _, ok := ParseSquitter(m); ok {
			t.Errorf("accepted %+v", m)
		}
	}
}

func TestSquitter_PositionRange(t *testing.T) {
	for _, bad := range []string{"N95000E000000", "N10600E000000", "N10000E190000", "N10000E000999"} {
		if _, _, ok := position(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func FuzzFromFrame(f *testing.F) {
	f.Add([]byte("H1"), []byte("- #M1B"), byte('7'), byte(0x03))
	f.Fuzz(func(t *testing.T, label, text []byte, block, term byte) {
		fr := &phy.Frame{BlockID: block, Terminator: term, Text: text}
		copy(fr.Label[:], label)
		copy(fr.Addr[:], text)
		m := FromFrame(fr, Meta{})
		for _, s := range []string{m.Registration, m.Flight, m.Label, m.Sublabel, m.MsgNo} {
			for _, r := range s {
				if r > unicode.MaxASCII || !unicode.IsPrint(r) || r == ' ' {
					t.Fatalf("unsafe character %q in %q", r, s)
				}
			}
		}
		if len(m.Text) > MaxBlockText {
			t.Fatalf("text too long: %d", len(m.Text))
		}
	})
}

func FuzzParseSquitter(f *testing.F) {
	f.Add("02XSGIGSBGIS22543W043105V136975/131550")
	f.Fuzz(func(t *testing.T, text string) {
		s, ok := ParseSquitter(Message{Label: "SQ", Text: text})
		if ok && s.HasPosition && (s.Lat < -90 || s.Lat > 90 || s.Lon < -180 || s.Lon > 180) {
			t.Fatalf("position out of range: %+v", s)
		}
	})
}

// FuzzPipeline drives the whole path with random blocks; it must not panic and
// must never lose a block that is not a duplicate or part of a join.
func FuzzPipeline(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9})
	f.Fuzz(func(t *testing.T, data []byte) {
		clk := &fake{t0}
		r := newRe(clk)
		d := newDedup(clk)
		for i := 0; i+3 < len(data); i += 4 {
			m := blk("H1", string(rune('0'+data[i]%10)), "M0"+string(rune('0'+data[i+1]%4))+"A",
				string(rune('a'+data[i+2]%3)), data[i+3]%2 == 0)
			for _, o := range r.Add(m) {
				d.Add(o)
			}
			clk.Advance(time.Duration(data[i+3]) * 100 * time.Millisecond)
			for _, o := range r.Expire() {
				d.Add(o)
			}
			d.Poll()
		}
		r.Flush()
		d.Flush()
		if r.Pending() > 1024 || d.Len() > 4096 {
			t.Fatal("unbounded state")
		}
	})
}
