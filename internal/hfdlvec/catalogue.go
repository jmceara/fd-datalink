package hfdlvec

import (
	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
	"github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/internal/siggen"
)

// Vector is one test transmission: a name, the data segment (unpadded) and the slowest single-slot mode it fits.
type Vector struct {
	Name string
	Data []byte
	Mode phy.Mode
}

// Table is the system table of the vectors: three stations with different frequency counts.
func Table() *systable.Table {
	return &systable.Table{Version: 61, Stations: []systable.Station{
		{ID: 1, Lat: 37.5, Lon: -122.25, UTCSync: true, FreqsKHz: []float64{21934, 17919, 13276, 10081, 8927, 6559, 5508, 4672, 2947}},
		{ID: Station, Lat: -17.75, Lon: -63.125, UTCSync: true, FreqsKHz: []float64{21997, 17916, 13315}, Slots: []uint8{11, 4, 9}},
		{ID: 17, Lat: 27.875, Lon: -15.375, FreqsKHz: []float64{21955, 17928, 13303, 11348, 8948, 6529}, SPDUVersion: 1, Slots: []uint8{3, 3, 5, 7, 12, 0}},
	}}
}

// ACARSDown and ACARSUp are the ACARS blocks of the vectors.
var (
	ACARSDown = siggen.Block{Addr: ".N12345", Ack: 0x15, Label: "H1", BlockID: '2', Text: "D31A" + Flight + "#DFBHELLO"}
	ACARSUp   = siggen.Block{Addr: ".N12345", Ack: 0x15, Label: "SA", BlockID: 'A', Text: "0EV123456V/"}
)

// Catalogue returns one vector per kind of unit the decoder reads.
func Catalogue() []Vector {
	sq := &spdu.SPDU{GS: Station, UTCSync: false, FrameIndex: 1234, FrameOffset: 11, MinPriority: 7, SystableVersion: 61}
	sq.Stations[0] = spdu.Status{GS: Station, Freqs: 0x3}
	sq.Stations[1] = spdu.Status{GS: 1, UTCSync: true, Freqs: 0x24}
	sq.Stations[2] = spdu.Status{GS: 17, UTCSync: true, Freqs: 0x0C}
	for i := range sq.Assignments {
		sq.Assignments[i] = 0xFE
	}
	pos := hfnpdu.Position{FlightID: Flight, Lat: -22.5, Lon: -43.25, Seconds: 3600*12 + 34*60 + 56}
	perf := hfnpdu.Performance{Position: pos, Version: 12, FlightLeg: 193, GS: 17, FreqID: 2, SearchPrev: 1, SearchCur: 7,
		DisabledPrev: 30, DisabledCur: 12584, RxOK: [4]uint8{6, 1, 0, 0}, RxErr: [4]uint8{2, 0, 0, 0}, SPDUOK: 11,
		SPDUMissed: 3, Tx: [4]uint8{3, 0, 0, 0}, Delivered: [4]uint8{2, 0, 0, 0}, ChangeCode: 1}
	freq := hfnpdu.Frequency{Position: pos, Stations: []hfnpdu.Propagation{
		{GS: Station, Heard: 0x2, Tuned: 0x7}, {GS: 1, Heard: 0, Tuned: 0x24}, {GS: 17, Heard: 0x8, Tuned: 0xC}}}
	parts := SystableParts(Table(), 2)
	ll := func(l lpdu.LPDU) []byte { return l.Append(nil) }
	vs := []Vector{
		{Name: "spdu", Data: sq.Append(nil)},
		{Name: "logon-confirm", Data: Uplink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonConfirm, ICAO: ICAO, AssignedID: Aircraft, K: 4}))},
		{Name: "acars-down", Data: Downlink(Station, Aircraft, Unnumbered(Enveloped(ACARSDown.Bytes())))},
		{Name: "acars-up-acked", Data: Uplink(Station, Aircraft, ll(lpdu.LPDU{Type: lpdu.UnnumberedAckedData, Payload: Enveloped(ACARSUp.Bytes())}))},
		{Name: "performance", Data: Downlink(Station, Aircraft, Unnumbered(Performance(perf)))},
		{Name: "logon-request-freq", Data: Downlink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonRequest, ICAO: ICAO, Payload: Frequency(freq)}))},
		{Name: "logon-request-dls", Data: Downlink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonRequestDLS, ICAO: ICAO}))},
		{Name: "logon-resume-freq", Data: Downlink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonResume, ICAO: ICAO, Payload: Frequency(freq)}))},
		{Name: "logon-resume-confirm", Data: Uplink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonResumeConfirm, ICAO: ICAO, AssignedID: Aircraft + 1, K: 1, DR: 3, DRVect: 0x81}))},
		{Name: "logon-denied", Data: Uplink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogonDenied, ICAO: ICAO, Reason: 1}))},
		{Name: "logoff", Data: Uplink(Station, 0xFF, ll(lpdu.LPDU{Type: lpdu.LogoffRequest, ICAO: ICAO, Reason: 6}))},
		{Name: "systable-1", Data: Uplink(Station, 0, Unnumbered(parts[0]))},
		{Name: "systable-2", Data: Uplink(Station, 0, Unnumbered(parts[1]))},
		{Name: "systable-request", Data: Downlink(Station, Aircraft, Unnumbered(SystableRequest(0x0003)))},
		{Name: "echo-up", Data: Uplink(Station, Aircraft, Unnumbered(Echo([]byte("ECHO TEST 1234"))))},
		{Name: "echo-down", Data: Downlink(Station, Aircraft, Unnumbered(Echo([]byte("ECHO TEST 1234"))))},
		{Name: "numbered", Data: Downlink(Station, Aircraft, ll(lpdu.LPDU{Numbered: true, RN: 1, Seq: 5, Payload: []byte{0x07, 1, 2, 3}}))},
		{Name: "two-lpdus", Data: Downlink(Station, Aircraft, Unnumbered(Echo([]byte("A"))), Unnumbered(Performance(perf)))},
	}
	for i := range vs {
		vs[i].Mode = Fit(len(vs[i].Data))
	}
	return vs
}

// Fit returns the slowest single-slot mode whose data segment holds n octets and the flush octet (the fastest
// double-slot mode when none does).
func Fit(n int) phy.Mode {
	for _, r := range []int{300, 600, 1200, 1800} {
		if m := (phy.Mode{BitRate: r}); m.Bits()/8 >= n+1 {
			return m
		}
	}
	return phy.Mode{BitRate: 1800, Long: true}
}
