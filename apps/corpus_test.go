package apps

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// TestCorpusReference runs the application layer over the reference decoder's
// JSON lines (one file per recording hour) from the folder named by
// FD_DATALINK_CORPUS_REF, and checks the invariants that must hold for every
// real message. Without the variable the test is skipped: no recording or
// message of the corpus is kept in the repository.
func TestCorpusReference(t *testing.T) {
	dir := os.Getenv("FD_DATALINK_CORPUS_REF")
	if dir == "" {
		t.Skip("FD_DATALINK_CORPUS_REF not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) == 0 {
		t.Skip("no .jsonl files in " + dir)
	}
	var total, withPos, withWx, withCountry, with622, crcBad, cpdlcErr, cpdlcPartial, withMedia int
	events := map[EventKind]int{}
	threads := map[string]int{}
	th := NewThreader(func() time.Time { return time.Unix(0, 0) })
	var nextID int64
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var d struct {
				Label, Sublabel, Tail, Text, Flight string
				BlockID                             string `json:"block_id"`
				Ack                                 any
			}
			if json.Unmarshal(sc.Bytes(), &d) != nil || d.Label == "" {
				continue
			}
			m := message.Message{Mode: message.ModeACARS, Label: d.Label, Sublabel: d.Sublabel, Registration: d.Tail, Flight: d.Flight, Text: d.Text}
			if len(d.BlockID) == 1 {
				m.BlockID = d.BlockID[0]
			}
			if a, ok := d.Ack.(string); ok && len(a) == 1 {
				m.Ack = a[0]
			}
			if d.Label == "BA" || d.Label == "B0" || d.Label == "B6" || d.Label == "H1" {
				m.Direction = message.DirDownlink
			}
			total++
			if c := Classify(m); !c.Valid() {
				t.Fatalf("invalid category %q for label %q", c, d.Label)
			}
			if p, ok := ParsePosition(m); ok {
				withPos++
				if p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
					t.Errorf("out of range %+v from %q", p, d.Text)
				}
			}
			an := Analyze(m, "en")
			if m.BlockID >= '0' && m.BlockID <= '9' {
				m.Direction = message.DirDownlink
			} else if m.BlockID != 0 {
				m.Direction = message.DirUplink
			}
			for _, e := range FlightEvents(m) {
				events[e.Kind]++
				if e.Kind != EventFuel && e.Kind != EventMaintenance && e.Clock == "" {
					t.Errorf("%s event without a time from %q", e.Kind, d.Text)
				}
			}
			nextID++
			thr := th.Assign(m, an)
			th.Note(m, nextID, thr)
			if thr != "" {
				threads[thr]++
			}
			if an.Media != nil {
				withMedia++
			}
			if r := an.ARINC622; r != nil {
				with622++
				if !r.CRCOK {
					crcBad++
					t.Errorf("CRC failed on a real message: %q", d.Text)
				}
				if r.CPDLC != nil {
					if r.CPDLC.Err != "" {
						cpdlcErr++
						t.Errorf("CPDLC error %q on %q", r.CPDLC.Err, d.Text)
					}
					if r.CPDLC.Partial {
						cpdlcPartial++
					}
				}
			}
			if len(ExtractWeather(d.Text)) > 0 {
				withWx++
			}
			if _, ok := CountryOf(d.Tail); ok {
				withCountry++
			}
		}
		fh.Close()
	}
	t.Logf("%d messages: %d positions, %d with weather, %d with a country, %d media advisories; %d ARINC 622 (%d CRC failures, %d CPDLC errors, %d CPDLC partial)",
		total, withPos, withWx, withCountry, withMedia, with622, crcBad, cpdlcErr, cpdlcPartial)
	multi := 0
	for _, n := range threads {
		if n > 1 {
			multi++
		}
	}
	t.Logf("flight events %v; %d threads, %d with more than one message", events, len(threads), multi)
	if total > 50 && withPos == 0 {
		t.Error("no position found in a corpus with positions")
	}
	if total > 500 && (events[EventETA] == 0 || events[EventFuel] == 0) {
		t.Error("no ETA or fuel event in a corpus with airline reports")
	}
}
