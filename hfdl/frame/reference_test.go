package frame_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/internal/hfdlref"
)

// TestReferenceOutput compares every MPDU the reference decoder printed in FD_HFDL_REF (see internal/hfdlref) with
// ours: direction, ground station, aircraft, LPDU count, and the LPDUs it printed next, octet for octet with the
// same check result.
func TestReferenceOutput(t *testing.T) {
	dir := os.Getenv("FD_HFDL_REF")
	if dir == "" {
		t.Skip("FD_HFDL_REF not set")
	}
	files, err := hfdlref.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	mpdus, lpdus := 0, 0
	for name, es := range files {
		for i := 0; i < len(es); i++ {
			e := es[i]
			if e.Kind() != "mpdu" {
				continue
			}
			m, err := frame.ParseMPDU(e.Raw)
			if e.Bool("mpdu", "err") {
				if err == nil {
					t.Errorf("%s #%d: reference says corrupted, we read it", name, i)
				}
				continue
			}
			mpdus++
			if err != nil {
				t.Errorf("%s #%d: %v", name, i, err)
				continue
			}
			if m.Uplink {
				if float64(m.GS) != e.Num("mpdu", "src", "id") || len(m.Destinations) != len(e.Get("mpdu", "dsts").([]any)) {
					t.Errorf("%s #%d: uplink %+v", name, i, m)
				}
				for k, d := range m.Destinations {
					p := []string{"mpdu", "dsts", string(rune('0' + k))}
					if float64(d.Aircraft) != e.Num(append(p, "dst", "id")...) || float64(d.LPDUs) != e.Num(append(p, "lpdu_cnt")...) {
						t.Errorf("%s #%d: destination %d %+v", name, i, k, d)
					}
				}
			} else if float64(m.GS) != e.Num("mpdu", "dst", "id") || float64(m.Aircraft) != e.Num("mpdu", "src", "id") {
				t.Errorf("%s #%d: downlink %+v", name, i, m)
			}
			for k, l := range m.LPDUs {
				if i+1+k >= len(es) || es[i+1+k].Kind() != "lpdu" {
					t.Errorf("%s #%d: LPDU %d not in the reference", name, i, k)
					break
				}
				r := es[i+1+k]
				lpdus++
				if !bytes.Equal(r.Raw, l.Data) || r.Bool("lpdu", "err") == l.OK {
					t.Errorf("%s #%d LPDU %d: ours ok=%v % x\nreference err=%v % x", name, i, k, l.OK, l.Data, r.Bool("lpdu", "err"), r.Raw)
				}
			}
		}
	}
	t.Logf("%d MPDUs, %d LPDUs compared", mpdus, lpdus)
	if mpdus == 0 {
		t.Fatal("no MPDU in the reference output")
	}
}
