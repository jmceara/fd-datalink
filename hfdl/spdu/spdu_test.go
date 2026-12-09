package spdu_test

import (
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/internal/hfdlref"
)

func sample() *spdu.SPDU {
	s := &spdu.SPDU{ChangeNote: spdu.NoteFreqChange, Version: 1, RLS: true, ISO8208: true, GS: 13, UTCSync: false,
		FrameIndex: 2332, FrameOffset: 11, MinPriority: 7, SystableVersion: 52}
	s.Acks[2] = spdu.SlotAck{Aircraft: 104, Bits: 1}
	s.Acks[23] = spdu.SlotAck{Aircraft: 0xFD, Bits: 0xF}
	for i := range s.Assignments {
		s.Assignments[i] = 0xFE
	}
	s.Assignments[0] = 0
	s.Stations[0] = spdu.Status{GS: 13, Freqs: 0x3}
	s.Stations[1] = spdu.Status{GS: 3, UTCSync: true, Freqs: 0x26}
	s.Stations[2] = spdu.Status{GS: 4, UTCSync: true, Freqs: 0xC0001}
	return s
}

func TestRoundTrip(t *testing.T) {
	s := sample()
	data := s.Append(nil)
	if len(data) != spdu.Len || !frame.IsSPDU(data) || data[0]&2 == 0 {
		t.Fatalf("% x", data)
	}
	got, err := spdu.Parse(append(data, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, s) {
		t.Fatalf("\n got %+v\nwant %+v", got, s)
	}
	if ids := got.Stations[2].FreqIDs(); !reflect.DeepEqual(ids, []int{0, 18, 19}) {
		t.Fatalf("FreqIDs %v", ids)
	}
}

func TestErrors(t *testing.T) {
	data := sample().Append(nil)
	if _, err := spdu.Parse(data[:spdu.Len-1]); !errors.Is(err, frame.ErrShort) {
		t.Fatalf("short: %v", err)
	}
	data[20] ^= 4
	if s, err := spdu.Parse(data); !errors.Is(err, frame.ErrFCS) || s == nil || s.GS != 13 {
		t.Fatalf("corrupted: %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(sample().Append(nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := spdu.Parse(data)
		if err == nil && (s.FrameOffset > 15 || s.Stations[1].GS > 127) {
			t.Fatal("field out of range")
		}
	})
}

// TestReferenceOutput compares every squitter of the reference decoder's output in FD_HFDL_REF (a folder of
// name.raw.txt + name.raw.json pairs, see internal/hfdlref) with ours, field by field.
func TestReferenceOutput(t *testing.T) {
	dir := os.Getenv("FD_HFDL_REF")
	if dir == "" {
		t.Skip("FD_HFDL_REF not set")
	}
	files, err := hfdlref.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for name, es := range files {
		for i, e := range es {
			if e.Kind() != "spdu" {
				continue
			}
			s, err := spdu.Parse(e.Raw)
			if e.Bool("spdu", "err") {
				if err == nil {
					t.Errorf("%s #%d: reference says corrupted, we read it", name, i)
				}
				continue
			}
			n++
			if err != nil {
				t.Errorf("%s #%d: %v", name, i, err)
				continue
			}
			want := func(what string, got, w any) {
				if !reflect.DeepEqual(got, w) {
					t.Errorf("%s #%d %s: got %v, reference %v", name, i, what, got, w)
				}
			}
			want("gs", float64(s.GS), e.Num("spdu", "src", "id"))
			want("version", float64(s.Version), e.Num("spdu", "spdu_version"))
			want("rls", s.RLS, e.Bool("spdu", "rls"))
			want("iso", s.ISO8208, e.Bool("spdu", "iso"))
			want("change note", spdu.ChangeNoteName(s.ChangeNote), e.Str("spdu", "change_note"))
			want("frame index", float64(s.FrameIndex), e.Num("spdu", "frame_index"))
			want("frame offset", float64(s.FrameOffset), e.Num("spdu", "frame_offset"))
			want("min priority", float64(s.MinPriority), e.Num("spdu", "min_priority"))
			want("systable", float64(s.SystableVersion), e.Num("spdu", "systable_version"))
			st, _ := e.Get("spdu", "gs_status").([]any)
			want("stations", len(st), 3)
			for k := 0; k < len(st) && k < 3; k++ {
				ks := strconv.Itoa(k)
				want("station gs", float64(s.Stations[k].GS), e.Num("spdu", "gs_status", ks, "gs", "id"))
				want("station utc", s.Stations[k].UTCSync, e.Bool("spdu", "gs_status", ks, "utc_sync"))
				fs, _ := e.Get("spdu", "gs_status", ks, "freqs").([]any)
				var ids []int
				for j := range fs {
					ids = append(ids, int(e.Num("spdu", "gs_status", ks, "freqs", strconv.Itoa(j), "id")))
				}
				want("station freqs", s.Stations[k].FreqIDs(), ids)
			}
		}
	}
	t.Logf("%d squitters compared", n)
	if n == 0 {
		t.Fatal("no squitter in the reference output")
	}
}
