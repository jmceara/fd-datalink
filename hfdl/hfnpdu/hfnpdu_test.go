package hfnpdu_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/internal/hfdlvec"
)

// Field 20: 7FFFF is 180°, 80001 is -180°.
func TestCoord(t *testing.T) {
	if hfnpdu.Coord(0x7FFFF) != 180 || hfnpdu.Coord(0x80001) != -180 || hfnpdu.Coord(0) != 0 {
		t.Fatal("full scale")
	}
	for _, d := range []float64{-179.9, -45.123, 0.001, 37.5, 89.99} {
		if got := hfnpdu.Coord(hfnpdu.CoordBits(d)); math.Abs(got-d) > 180.0/0x7FFFF {
			t.Fatalf("%v -> %v", d, got)
		}
	}
}

func TestFreqBCD(t *testing.T) {
	b := hfnpdu.AppendFreq(nil, 21997.5)
	if !reflect.DeepEqual(b, []byte{0x75, 0x99, 0x21}) {
		t.Fatalf("% x", b)
	}
	if f, ok := hfnpdu.FreqKHz(b); !ok || f != 21997.5 {
		t.Fatal(f)
	}
	if _, ok := hfnpdu.FreqKHz([]byte{0x0A, 0, 0}); ok {
		t.Fatal("non-BCD digit accepted")
	}
}

func TestPerformance(t *testing.T) {
	q := hfnpdu.Performance{Position: hfnpdu.Position{FlightID: "AB12", Lat: -10.5, Lon: 120.25, Seconds: 86398},
		Version: 2, FlightLeg: 181, GS: 1, FreqID: 4, SearchPrev: 25, SearchCur: 22, DisabledPrev: 3182, RxOK: [4]uint8{133, 3, 1, 2},
		RxErr: [4]uint8{11, 0, 0, 4}, SPDUOK: 168, SPDUMissed: 9, Tx: [4]uint8{10, 1, 0, 0}, Delivered: [4]uint8{9, 1, 0, 0}, ChangeCode: 7}
	b := hfdlvec.Performance(q)
	if len(b) != 47 {
		t.Fatalf("%d octets", len(b))
	}
	h, err := hfnpdu.Parse(b)
	if err != nil || h.Performance == nil {
		t.Fatal(err)
	}
	got := *h.Performance
	if math.Abs(got.Lat-q.Lat) > 1e-3 || math.Abs(got.Lon-q.Lon) > 1e-3 {
		t.Fatalf("position %v %v", got.Lat, got.Lon)
	}
	got.Lat, got.Lon = q.Lat, q.Lon
	if !reflect.DeepEqual(got, q) {
		t.Fatalf("\n got %+v\nwant %+v", got, q)
	}
	if hfnpdu.ChangeCodeName(7) != "No change" || hfnpdu.ChangeCodeName(1) != "Too many NACKs" {
		t.Fatal("change code names")
	}
}

func TestFrequency(t *testing.T) {
	f := hfnpdu.Frequency{Position: hfnpdu.Position{FlightID: "XYZ9", Seconds: 4}, Stations: []hfnpdu.Propagation{
		{GS: 6, Heard: 0x4, Tuned: 0x25, Reserved: true}, {GS: 127, Heard: 0, Tuned: 0xFFFFF}}}
	h, err := hfnpdu.Parse(hfdlvec.Frequency(f))
	if err != nil || h.Frequency == nil || !reflect.DeepEqual(*h.Frequency, f) {
		t.Fatalf("%+v %v", h, err)
	}
}

func TestOtherTypes(t *testing.T) {
	if h, err := hfnpdu.Parse(hfdlvec.SystableRequest(0x8001)); err != nil || h.Request.Mask != 0x8001 {
		t.Fatal(err)
	}
	if h, err := hfnpdu.Parse(hfdlvec.Echo([]byte("hi"))); err != nil || string(h.Data) != "hi" || h.Type != hfnpdu.DelayedEcho {
		t.Fatal(err)
	}
	if h, err := hfnpdu.Parse([]byte{0x20, 1, 2}); err != nil || !h.ISO8208 || len(h.Data) != 3 {
		t.Fatal(err)
	}
	if _, err := hfnpdu.Parse([]byte{0xFF, 0xD3}); err == nil {
		t.Fatal("reserved type accepted")
	}
	parts := hfdlvec.SystableParts(hfdlvec.Table(), 3)
	h, err := hfnpdu.Parse(parts[2])
	if err != nil || h.Systable.Total != 3 || h.Systable.Seq != 2 || h.Systable.Version != 61 {
		t.Fatalf("%+v %v", h.Systable, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(hfdlvec.Performance(hfnpdu.Performance{}))
	f.Add(hfdlvec.Frequency(hfnpdu.Frequency{Stations: make([]hfnpdu.Propagation, 2)}))
	f.Fuzz(func(t *testing.T, data []byte) { hfnpdu.Parse(data) })
}
