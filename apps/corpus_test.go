package apps

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/message"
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
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var d struct {
				Label, Sublabel, Tail, Text string
			}
			if json.Unmarshal(sc.Bytes(), &d) != nil || d.Label == "" {
				continue
			}
			m := message.Message{Label: d.Label, Sublabel: d.Sublabel, Registration: d.Tail, Text: d.Text}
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
	if total > 50 && withPos == 0 {
		t.Error("no position found in a corpus with positions")
	}
}
