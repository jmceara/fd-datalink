package lpdu_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
)

// The address goes most significant bit first: E48C21 is sent as the octets 27 31 84.
func TestICAOBitOrder(t *testing.T) {
	b := lpdu.AppendICAO(nil, 0xE48C21)
	if !reflect.DeepEqual(b, []byte{0x27, 0x31, 0x84}) || lpdu.ICAO(b) != 0xE48C21 {
		t.Fatalf("% x", b)
	}
}

func TestRoundTrip(t *testing.T) {
	cases := []lpdu.LPDU{
		{Type: lpdu.UnnumberedData, Payload: []byte{0xFF, 0xFF, 1, 2}},
		{Type: lpdu.UnnumberedAckedData, Payload: []byte{0xFF, 0xDE}},
		{Type: lpdu.LogonRequest, ICAO: 0xABCDEF, HasICAO: true, Payload: []byte{0xFF, 0xD5, 1}},
		{Type: lpdu.LogonRequestDLS, ICAO: 0x000001, HasICAO: true, Payload: []byte{}},
		{Type: lpdu.LogonResume, ICAO: 0x800000, HasICAO: true, Payload: []byte{}},
		{Type: lpdu.LogonConfirm, ICAO: 0x123456, HasICAO: true, AssignedID: 119, K: 15, DR: 31, DRVect: 0xA5},
		{Type: lpdu.LogonResumeConfirm, ICAO: 0x654321, HasICAO: true, AssignedID: 1, K: 1},
		{Type: lpdu.LogonDenied, ICAO: 0x0A0B0C, HasICAO: true, Reason: 2},
		{Type: lpdu.LogoffRequest, ICAO: 0x0A0B0C, HasICAO: true, Reason: 6},
		{Numbered: true, RN: 2, Seq: 17, Payload: []byte{0x47, 9, 9}},
	}
	for _, c := range cases {
		data := c.Append(nil)
		got, err := lpdu.Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", lpdu.Name(c.Type), err)
		}
		want := c
		if c.Numbered {
			want.Type = c.RN<<1 | c.Seq<<3
		}
		if !reflect.DeepEqual(*got, want) {
			t.Fatalf("\n got %+v\nwant %+v", *got, want)
		}
	}
}

func TestNamesAndReasons(t *testing.T) {
	if lpdu.Name(lpdu.LogonRequestDLS) != "Logon request (DLS)" || lpdu.Name(0x2A) != "Numbered data" || lpdu.Name(0x01) != "Unknown (01)" {
		t.Fatal("names")
	}
	if lpdu.ReasonName(lpdu.LogoffRequest, 6) != "Other" || lpdu.ReasonName(lpdu.LogonDenied, 1) != "Aircraft ID not available" ||
		lpdu.ReasonName(lpdu.LogonDenied, 9) != "Reserved" {
		t.Fatal("reasons")
	}
}

func TestErrors(t *testing.T) {
	d := (&lpdu.LPDU{Type: lpdu.LogonConfirm, ICAO: 1}).Append(nil)
	d[2] ^= 1
	if _, err := lpdu.Parse(d); !errors.Is(err, frame.ErrFCS) {
		t.Fatal(err)
	}
	short := frame.AppendFCS([]byte{lpdu.LogonConfirm, 1, 2})
	if _, err := lpdu.Parse(short); !errors.Is(err, frame.ErrShort) {
		t.Fatal(err)
	}
	if _, err := lpdu.Parse(frame.AppendFCS([]byte{0x01, 2})); err == nil {
		t.Fatal("unknown type accepted")
	}
}

func FuzzParse(f *testing.F) {
	f.Add((&lpdu.LPDU{Type: lpdu.LogonConfirm, ICAO: 1}).Append(nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		lpdu.Parse(data)
		lpdu.Parse(frame.AppendFCS(append([]byte(nil), data...)))
	})
}
