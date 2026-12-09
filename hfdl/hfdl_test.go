package hfdl_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jmceara/fd-datalink/apps"
	"github.com/jmceara/fd-datalink/hfdl"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
	"github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/internal/hfdlvec"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
)

// at is the reception time of the vectors: 12:35:30 UTC, 34 s after the time of their aircraft reports.
var at = time.Date(2026, 3, 1, 12, 35, 30, 0, time.UTC)

func meta() message.Meta { return message.Meta{Time: at, FreqHz: 17916e3, Channel: 2} }

// decodeAll runs the catalogue through one decoder in order and returns the results by vector name.
func decodeAll(t *testing.T, d *hfdl.Decoder) map[string]*hfdl.Decoded {
	t.Helper()
	out := map[string]*hfdl.Decoded{}
	for _, v := range hfdlvec.Catalogue() {
		dd := d.Decode(hfdlvec.Pad(v.Data, v.Mode), meta())
		if dd.Err != nil {
			t.Fatalf("%s: %v", v.Name, dd.Err)
		}
		for i, u := range dd.Units {
			if !u.OK || u.LPDU == nil || u.Err != nil {
				t.Fatalf("%s unit %d: %+v", v.Name, i, u)
			}
		}
		out[v.Name] = dd
	}
	return out
}

func TestCatalogue(t *testing.T) {
	st := systable.NewStore(nil, nil)
	d := hfdl.NewDecoder(st, hfdl.NewCache(0))
	r := decodeAll(t, d)

	if s := r["spdu"].SPDU; s == nil || s.GS != hfdlvec.Station || s.SystableVersion != 61 || r["spdu"].Summary() != "Squitter" {
		t.Fatalf("squitter: %+v", r["spdu"])
	}
	// the log-on confirm ties identifier 42 to the address: the next units of 42 carry it
	if u := r["logon-confirm"].Units[0]; u.LPDU.Type != lpdu.LogonConfirm || u.ICAO != hfdlvec.ICAO || u.LPDU.AssignedID != hfdlvec.Aircraft {
		t.Fatalf("log-on confirm: %+v", u.LPDU)
	}
	down := r["acars-down"].Units[0]
	if !down.HasICAO || down.ICAO != hfdlvec.ICAO || down.ACARS == nil {
		t.Fatalf("downlink ACARS: %+v", down)
	}
	m := down.ACARS
	if m.Mode != message.ModeHFDL || m.Direction != message.DirDownlink || m.ICAO != "E48C21" || m.Registration != "N12345" ||
		m.Label != "H1" || m.MsgNo != "D31A" || m.Flight != hfdlvec.Flight || m.Sublabel != "DF" || m.FreqHz != 17916e3 {
		t.Fatalf("downlink ACARS: %+v", m)
	}
	up := r["acars-up-acked"].Units[0]
	if up.LPDU.Type != lpdu.UnnumberedAckedData || up.ACARS == nil || up.ACARS.Direction != message.DirUplink || up.ACARS.ICAO != "E48C21" {
		t.Fatalf("uplink ACARS: %+v", up)
	}
	if a := apps.Analyze(*up.ACARS, "en"); a.Media == nil {
		t.Fatal("the application layer did not read the media advisory carried by HFDL")
	}
	if p := r["performance"].Units[0].HFNPDU.Performance; p == nil || p.FlightID != hfdlvec.Flight || p.FreqID != 2 || p.SearchCur != 7 {
		t.Fatalf("performance: %+v", p)
	}
	for _, n := range []string{"logon-request-freq", "logon-resume-freq"} {
		u := r[n].Units[0]
		if f := u.HFNPDU.Frequency; f == nil || len(f.Stations) != 3 || f.Stations[0].Heard != 2 || u.ICAO != hfdlvec.ICAO {
			t.Fatalf("%s: %+v", n, u)
		}
	}
	if u := r["logon-request-dls"].Units[0]; u.LPDU.Type != lpdu.LogonRequestDLS || u.HFNPDU != nil {
		t.Fatalf("DLS log-on: %+v", u)
	}
	if u := r["logon-denied"].Units[0]; u.LPDU.Reason != 1 || !strings.Contains(r["logon-denied"].Text(), "Aircraft ID not available") {
		t.Fatalf("denied: %s", r["logon-denied"].Text())
	}
	if u := r["systable-2"].Units[0]; u.Systable == nil || len(u.Systable.Stations) != 3 || st.Table() != u.Systable {
		t.Fatalf("system table: %+v", u)
	}
	if u := r["systable-request"].Units[0]; u.HFNPDU.Request == nil || u.HFNPDU.Request.Mask != 3 {
		t.Fatalf("request: %+v", u.HFNPDU)
	}
	if u := r["echo-up"].Units[0]; string(u.HFNPDU.Data) != "ECHO TEST 1234" {
		t.Fatal("echo")
	}
	if u := r["numbered"].Units[0]; !u.LPDU.Numbered || u.LPDU.Seq != 5 || u.LPDU.RN != 1 {
		t.Fatalf("numbered: %+v", u.LPDU)
	}
	if dd := r["two-lpdus"]; len(dd.Units) != 2 || dd.Summary() != "Downlink: Unnumbered data / Delayed echo, Unnumbered data / Performance data" {
		t.Fatalf("two LPDUs: %q", dd.Summary())
	}
	// after the table arrived the texts name the frequencies
	again := d.Decode(hfdlvec.Pad(hfdlvec.Catalogue()[0].Data, phy.Mode{BitRate: 300}), meta())
	if !strings.Contains(again.Text(), "on the air: 21997.0, 17916.0") {
		t.Fatalf("squitter text: %s", again.Text())
	}
}

func TestMessages(t *testing.T) {
	d := hfdl.NewDecoder(nil, nil)
	r := decodeAll(t, d)
	ms := r["acars-down"].Messages(meta())
	if len(ms) != 1 || ms[0].App != "" || ms[0].ICAO != "E48C21" {
		t.Fatalf("%+v", ms)
	}
	ms = r["performance"].Messages(meta())
	if len(ms) != 1 || ms[0].App != hfdl.App || !ms[0].HasPos || ms[0].Flight != hfdlvec.Flight || ms[0].ICAO != "E48C21" ||
		!strings.Contains(ms[0].Text, "Performance data") {
		t.Fatalf("%+v", ms)
	}
	if a := apps.Analyze(ms[0], "en"); a.Position == nil || a.Category != apps.CatLink {
		t.Fatalf("analysis %+v", a)
	}
	// a report older than five minutes keeps its text but gives no position
	late := meta()
	late.Time = at.Add(6 * time.Minute)
	if ms = r["performance"].Messages(late); len(ms) != 1 || ms[0].HasPos {
		t.Fatalf("stale report: %+v", ms)
	}
	// the log-on request names its address itself; without a cache entry a downlink has none
	if ms = r["logon-request-freq"].Messages(meta()); len(ms) != 1 || !ms[0].HasPos {
		t.Fatalf("frequency data: %+v", ms)
	}
	fresh := hfdl.NewDecoder(nil, nil)
	v := hfdlvec.Catalogue()[4] // performance, never logged on with this decoder
	if ms = fresh.Decode(hfdlvec.Pad(v.Data, v.Mode), meta()).Messages(meta()); len(ms) != 1 || ms[0].HasPos || ms[0].ICAO != "" {
		t.Fatalf("report without an address: %+v", ms)
	}
	if ms = r["spdu"].Messages(meta()); ms != nil {
		t.Fatal("a squitter became a message")
	}
}

// Multiblock ACARS over HFDL joins in the same reassembler as every other link.
func TestReassembly(t *testing.T) {
	d := hfdl.NewDecoder(nil, nil)
	ra := message.NewReassembler(message.ReassemblerConfig{Now: func() time.Time { return at }})
	var got []message.Message
	for i, blk := range []siggen.Block{
		{Addr: ".N12345", Label: "H1", BlockID: '1', Text: "M01A" + hfdlvec.Flight + "FIRST PART ", ETB: true},
		{Addr: ".N12345", Label: "H1", BlockID: '2', Text: "M01A" + hfdlvec.Flight + "SECOND PART"},
	} {
		data := hfdlvec.Downlink(hfdlvec.Station, hfdlvec.Aircraft, hfdlvec.Unnumbered(hfdlvec.Enveloped(blk.Bytes())))
		for _, m := range d.Decode(hfdlvec.Pad(data, hfdlvec.Fit(len(data))), meta()).Messages(meta()) {
			got = append(got, ra.Add(m)...)
		}
		if i == 0 && len(got) != 0 {
			t.Fatal("first block released alone")
		}
	}
	if len(got) != 1 || got[0].Text != "FIRST PART SECOND PART" || got[0].Blocks != 2 || got[0].Mode != message.ModeHFDL {
		t.Fatalf("%+v", got)
	}
}

func TestCache(t *testing.T) {
	c := hfdl.NewCache(time.Minute)
	c.Set(13, 17916, 42, 0xABCDEF, at)
	if a, ok := c.Get(13, 17916.0, 42, at.Add(50*time.Second)); !ok || a != 0xABCDEF {
		t.Fatal("not found")
	}
	if _, ok := c.Get(13, 17919, 42, at); ok {
		t.Fatal("found on another frequency")
	}
	if _, ok := c.Get(13, 17916, 42, at.Add(3*time.Minute)); ok {
		t.Fatal("not expired")
	}
	c.Set(13, 17916, 42, 0xABCDEF, at)
	c.Set(13, 17916, 43, 0xABCDEF, at) // the same aircraft logged on again
	if _, ok := c.Get(13, 17916, 42, at); ok || c.Len() != 1 {
		t.Fatal("old identifier kept")
	}
	c.Drop(13, 17916, 0xABCDEF)
	c.Set(13, 17916, 0xFF, 1, at)
	if c.Len() != 0 {
		t.Fatal("log-on identifier cached")
	}
	c.Set(1, 5000, 9, 1, at)
	c.Expire(at.Add(2 * time.Minute))
	if c.Len() != 0 {
		t.Fatal("Expire kept an old entry")
	}
}

func TestFresh(t *testing.T) {
	midnight := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	if !hfdl.Fresh(86390, midnight) || hfdl.Fresh(3600, midnight) || !hfdl.Fresh(0, midnight) {
		t.Fatal("Fresh across midnight")
	}
}

func TestCorruptedUnits(t *testing.T) {
	d := hfdl.NewDecoder(nil, nil)
	v := hfdlvec.Catalogue()[2]
	data := hfdlvec.Pad(v.Data, v.Mode)
	data[20] ^= 0x40 // inside the LPDU
	dd := d.Decode(data, meta())
	if dd.Err != nil || len(dd.Units) != 1 || dd.Units[0].OK || dd.Summary() != "Downlink: check failed" || dd.Messages(meta()) != nil {
		t.Fatalf("%+v", dd)
	}
	data[3] ^= 0x01 // the header
	if dd = d.Decode(data, meta()); dd.Err == nil || dd.MPDU != nil || !strings.HasPrefix(dd.Text(), "Unreadable") {
		t.Fatalf("%+v", dd)
	}
	sq := hfdlvec.Pad(hfdlvec.Catalogue()[0].Data, phy.Mode{BitRate: 300})
	sq[30] ^= 1
	if dd = d.Decode(sq, meta()); dd.SPDU == nil || dd.Err == nil || dd.Summary() != "Squitter (check failed)" {
		t.Fatalf("%+v", dd)
	}
}

// The catalogue through the signal generator and the physical layer decodes the same.
func TestLoopbackThroughPHY(t *testing.T) {
	vs := hfdlvec.Catalogue()
	x, err := hfdlvec.Render(vs, phy.InputRate, 0, 20, phy.InputRate)
	if err != nil {
		t.Fatal(err)
	}
	d := hfdl.NewDecoder(nil, nil)
	var got []*hfdl.Decoded
	dm := phy.New(func(b phy.Burst) { got = append(got, d.Decode(b.Data, meta())) })
	dm.Push(x)
	dm.Push(make([]complex64, 6*phy.InputRate))
	if len(got) != len(vs) {
		t.Fatalf("%d of %d segments", len(got), len(vs))
	}
	want := decodeAll(t, hfdl.NewDecoder(nil, nil))
	for i, v := range vs {
		if got[i].Text() != want[v.Name].Text() {
			t.Fatalf("%s:\n%s\nwant\n%s", v.Name, got[i].Text(), want[v.Name].Text())
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, v := range hfdlvec.Catalogue() {
		f.Add(v.Data)
	}
	d := hfdl.NewDecoder(nil, nil)
	f.Fuzz(func(t *testing.T, data []byte) {
		dd := d.Decode(data, meta())
		_ = dd.Text()
		_ = dd.Summary()
		_ = dd.Messages(meta())
	})
}
