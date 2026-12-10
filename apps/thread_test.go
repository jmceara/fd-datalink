package apps

import (
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/apps/arinc622"
	"github.com/jmceara/fd-datalink/message"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func cpdlcAn(ground string, uplink bool, min, ref int, hasRef bool) Analysis {
	return Analysis{Category: CatATC, ARINC622: &arinc622.Result{
		Envelope: arinc622.Envelope{GroundAddr: ground, IMI: arinc622.IMIAT1, CRCOK: true},
		CPDLC:    &arinc622.CPDLC{Uplink: uplink, MsgID: min, MsgRef: ref, HasRef: hasRef},
	}}
}

func TestThreaderCPDLCDialogue(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	down := message.Message{Registration: ".PR-XXX", Direction: message.DirDownlink, Label: "BA"}
	up := message.Message{Registration: ".PR-XXX", Direction: message.DirUplink, Label: "AA"}

	// DM6 REQUEST FL380 (MIN 3), UM0 UNABLE / UM20 CLIMB TO FL380 (MIN 7, MRN 3), DM0 WILCO (MIN 4, MRN 7).
	req := th.Assign(down, cpdlcAn("XXXXXXX", false, 3, 0, false))
	if !strings.HasPrefix(req, ThreadCPDLC+"-PR-XXX-") || !strings.HasSuffix(req, "-D3") {
		t.Fatalf("request thread %q", req)
	}
	clk.t = clk.t.Add(40 * time.Second)
	ans := th.Assign(up, cpdlcAn("XXXXXXX", true, 7, 3, true))
	clk.t = clk.t.Add(20 * time.Second)
	wilco := th.Assign(down, cpdlcAn("XXXXXXX", false, 4, 7, true))
	if ans != req || wilco != req {
		t.Fatalf("dialogue split: %q %q %q", req, ans, wilco)
	}
	// another facility numbering from the same MIN is another dialogue
	other := th.Assign(up, cpdlcAn("YYYYYYY", true, 9, 3, true))
	if other == req || other == "" {
		t.Errorf("other facility joined: %q", other)
	}
	// an answer after the numbers expired opens its own thread
	clk.t = clk.t.Add(cpdlcTTL + time.Minute)
	late := th.Assign(up, cpdlcAn("XXXXXXX", true, 8, 4, true))
	if late == req {
		t.Errorf("expired reference joined the old dialogue")
	}
}

func TestThreaderATNCPDLC(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	down := message.Message{ICAO: "E4A7AE", App: "CPDLC", Direction: message.DirDownlink,
		Text: "CPDLC send: DM6\nATN CPDLC (ProtectedAircraftPDUs):\n header:\n  messageIdNumber: 12\n  dateTime: ..."}
	up := message.Message{ICAO: "E4A7AE", App: "CPDLC", Direction: message.DirUplink,
		Text: "CPDLC send: UM0\nATN CPDLC (ProtectedGroundPDUs):\n header:\n  messageIdNumber: 2\n  messageRefNumber: 12\n"}
	a := th.Assign(down, Analysis{Category: CatATC})
	b := th.Assign(up, Analysis{Category: CatATC})
	if a == "" || a != b {
		t.Fatalf("ATN dialogue: %q %q", a, b)
	}
	if th.Assign(message.Message{ICAO: "E4A7AE", App: "CM", Direction: message.DirDownlink, Text: "messageIdNumber: 1"}, Analysis{}) != "" {
		t.Error("a CM message got a thread")
	}
}

func TestThreaderADSC(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	an := func(imi string) Analysis {
		return Analysis{ARINC622: &arinc622.Result{Envelope: arinc622.Envelope{GroundAddr: "XXXXXXX", IMI: imi, CRCOK: true}, ADSC: &arinc622.ADSC{}}}
	}
	up := message.Message{Registration: ".PR-XXX", Direction: message.DirUplink, Label: "A6"}
	down := message.Message{Registration: ".PR-XXX", Direction: message.DirDownlink, Label: "B6"}
	contract := th.Assign(up, an(arinc622.IMIADS))
	clk.t = clk.t.Add(10 * time.Minute)
	report := th.Assign(down, an(arinc622.IMIADS))
	if contract == "" || report != contract {
		t.Fatalf("contract and report: %q %q", contract, report)
	}
	dis := Analysis{ARINC622: &arinc622.Result{Envelope: arinc622.Envelope{GroundAddr: "XXXXXXX", IMI: arinc622.IMIDIS, CRCOK: true}}}
	if got := th.Assign(up, dis); got != contract {
		t.Errorf("disconnect %q, want %q", got, contract)
	}
	if got := th.Assign(down, an(arinc622.IMIADS)); got == contract {
		t.Error("a report after the disconnect joined the ended thread")
	}
	atn := message.Message{ICAO: "E4A7AE", App: "ADS-C", Direction: message.DirDownlink}
	if a, b := th.Assign(atn, Analysis{}), th.Assign(atn, Analysis{}); a == "" || a != b {
		t.Errorf("ATN ADS-C: %q %q", a, b)
	}
}

func TestThreaderAcknowledgementPair(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	up := message.Message{Mode: message.ModeACARS, Registration: ".PR-XXX", Direction: message.DirUplink, Label: "H1", BlockID: 'C'}
	if got := th.Assign(up, Analysis{}); got != "" {
		t.Fatalf("uplink alone got %q", got)
	}
	th.Note(up, 1001, "")
	ack := message.Message{Mode: message.ModeACARS, Registration: ".PR-XXX", Direction: message.DirDownlink, Label: "_d", Ack: 'C', BlockID: '8'}
	clk.t = clk.t.Add(3 * time.Second)
	got := th.Assign(ack, Analysis{})
	if got != "m1001" {
		t.Fatalf("ack thread %q", got)
	}
	if id, ok := ThreadMessageID(got); !ok || id != 1001 {
		t.Errorf("ThreadMessageID(%q) = %d %v", got, id, ok)
	}
	// the acknowledgement opens its own pair, not a chain
	th.Note(ack, 1002, got)
	reply := message.Message{Mode: message.ModeACARS, Registration: ".PR-XXX", Direction: message.DirUplink, Label: "_d", Ack: '8', BlockID: 'D'}
	if got := th.Assign(reply, Analysis{}); got != "m1002" {
		t.Errorf("second pair %q", got)
	}
	// an acknowledgement is used once, and a NAK or an expired block joins nothing
	if got := th.Assign(ack, Analysis{}); got != "" {
		t.Errorf("repeat joined %q", got)
	}
	th.Note(up, 1003, "")
	clk.t = clk.t.Add(ackTTL + time.Second)
	if got := th.Assign(ack, Analysis{}); got != "" {
		t.Errorf("expired joined %q", got)
	}
	nak := ack
	nak.Ack = 0
	if got := th.Assign(nak, Analysis{}); got != "" {
		t.Errorf("NAK joined %q", got)
	}
}

func TestThreaderAckJoinsDialogue(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	up := message.Message{Mode: message.ModeACARS, Registration: ".PR-XXX", Direction: message.DirUplink, Label: "AA", BlockID: 'E'}
	id := th.Assign(up, cpdlcAn("XXXXXXX", true, 1, 0, false))
	th.Note(up, 5, id)
	ack := message.Message{Mode: message.ModeACARS, Registration: ".PR-XXX", Direction: message.DirDownlink, Label: "_d", Ack: 'E', BlockID: '2'}
	if got := th.Assign(ack, Analysis{}); got != id {
		t.Errorf("ack of a CPDLC uplink: %q, want %q", got, id)
	}
}

func TestThreaderBounded(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	th := NewThreader(clk.now)
	for i := range threadMax + 100 {
		m := message.Message{Registration: ".PR-XXX", Direction: message.DirDownlink}
		m.Registration = "R" + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)) + string(rune('A'+(i/676)%26))
		th.Assign(m, cpdlcAn("XXXXXXX", false, i%64, 0, false))
		m.Mode, m.BlockID = message.ModeACARS, '1'
		th.Note(m, int64(i+1), "")
	}
	if len(th.cpdlc) > threadMax || len(th.acks) > threadMax {
		t.Errorf("unbounded: %d dialogues, %d blocks", len(th.cpdlc), len(th.acks))
	}
}

func TestThreadMessageID(t *testing.T) {
	for s, want := range map[string]int64{"m12": 12, "m": 0, "mx": 0, "m-1": 0, "cpdlc-A-1": 0, "": 0} {
		got, ok := ThreadMessageID(s)
		if got != want || ok != (want != 0) {
			t.Errorf("%q: %d %v", s, got, ok)
		}
	}
}
