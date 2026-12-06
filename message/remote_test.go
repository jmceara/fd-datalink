package message

import (
	"strings"
	"testing"
	"time"
)

func TestFromRemoteSanitisesWhatASiteSends(t *testing.T) {
	m := FromRemote(Remote{Mode: ModeACARS, Registration: " .PR-XYZ\x00", Flight: "G3 1234", Label: "H1x",
		BlockID: "3", Text: "A\x1bB\r\nC" + strings.Repeat("x", MaxText), Station: "site\x07.example"})
	if m.Registration != "PR-XYZ" || m.Flight != "G31234" || m.Label != "H1" || m.Direction != DirDownlink ||
		m.Origin != OriginRemote || m.Station != "site.example" || len(m.Text) > MaxText || !strings.HasPrefix(m.Text, "AB\r\nC") {
		t.Fatalf("%+v", m)
	}
}

func TestDedupMatchesAPartialSiteCopyWithTheLocalOne(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, remoteFirst := range []bool{false, true} {
		d := NewDeduper(DedupConfig{Now: func() time.Time { return now }})
		local := Message{Mode: ModeACARS, Direction: DirDownlink, Registration: "PR-XYZ", Label: "H1", MsgNo: "M01A", BlockID: '3', Text: "POS 1", Corrected: 2}
		remote := FromRemote(Remote{Mode: ModeACARS, Registration: "PR-XYZ", Label: "H1", Text: "POS 1\r\n", Station: "site"})
		a, b := local, remote
		if remoteFirst {
			a, b = remote, local
		}
		d.Add(a)
		d.Add(b)
		now = now.Add(3 * time.Second)
		out := d.Poll()
		if len(out) != 1 || out[0].Copies != 2 || out[0].MsgNo != "M01A" {
			t.Fatalf("remote first %v: %+v", remoteFirst, out)
		}
		now = now.Add(time.Minute)
		d.Poll()
		if d.Len() != 0 || len(d.loose) != 0 {
			t.Fatalf("the entry stayed: %d %d", d.Len(), len(d.loose))
		}
	}
}

func TestDedupKeepsTwoLocalMessagesThatDifferOnlyInTheirNumber(t *testing.T) {
	now := time.Unix(1000, 0)
	d := NewDeduper(DedupConfig{Now: func() time.Time { return now }})
	m := Message{Mode: ModeACARS, Registration: "PR-XYZ", Label: "Q0", MsgNo: "S01A", BlockID: '1', Text: "SAME"}
	d.Add(m)
	m.MsgNo = "S02A"
	d.Add(m)
	now = now.Add(3 * time.Second)
	if out := d.Poll(); len(out) != 2 {
		t.Fatalf("%+v", out)
	}
}
