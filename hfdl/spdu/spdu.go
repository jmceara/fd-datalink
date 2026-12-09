// Package spdu reads the HFDL squitter: the unit every ground station broadcasts once per 32 s TDMA frame on each
// of its frequencies, with its state, the TDMA frame, the slot acknowledgements and assignments, the system table
// version and the frequencies that this and two other stations have on the air.
//
// Source (public): ICAO AMCP/5-WP/72, Appendix C, Attachment 1 figure 4 and Attachment 2 fields 1, 4, 11, 12, 19,
// 41, 44, 46, 47, 53, 54 and 60. The layout was checked field by field on recordings: 66 octets, the check sequence
// at octets 64-65, every field least significant bit first.
package spdu

import (
	"github.com/jmceara/fd-datalink/hfdl/frame"
)

// Len is the length of a squitter with its check sequence (the flush octet that follows is not counted).
const Len = 66

// Change notes (field 4).
const (
	NoteNone          = 0 // no change, same frequency, ground station up
	NoteChannelDown   = 1
	NoteFreqChange    = 2 // upcoming frequency change
	NoteStationDown   = 3
	slotAcks          = 24
	slotAssignments   = 12
	assignRandom      = 0xFE
	assignReservedUp  = 0x00
	assignReservedEnd = 0xFF
)

// SPDU is one squitter.
type SPDU struct {
	// ChangeNote is the state of this station (Note*). Version is the squitter format version (0 so far); RLS and
	// ISO8208 say whether the station runs the reliable link service and the ISO 8208 subnetwork access; C is the
	// reserved frequency utilisation bit.
	ChangeNote uint8
	Version    uint8
	RLS        bool
	ISO8208    bool
	C          bool
	// GS is this station and UTCSync whether its squitters are synchronised to UTC.
	GS      uint8
	UTCSync bool
	// FrameIndex counts 32 s frames since midnight UTC (0-2699); FrameOffset is the slot offset of this frequency
	// against a master frame starting at 00:00 UTC (0-12).
	FrameIndex  uint16
	FrameOffset uint8
	// Acks acknowledge the downlinks of the 24 previous non-squitter slots, oldest first (frame n-3 slot 11 to
	// frame n-1 slot 10).
	Acks [slotAcks]SlotAck
	// Assignments are the codes of the next 12 non-squitter slots (frame n slot 3 to frame n+1 slot 2): 0 reserved
	// for an uplink, FE random access, 1-FD the aircraft the slot is for.
	Assignments [slotAssignments]uint8
	// MinPriority is the lowest priority the station accepts.
	MinPriority uint8
	// SystableVersion is the version of the system table in force.
	SystableVersion uint16
	// Stations are this station and the two others it reports, each with the frequencies it has on the air.
	Stations [3]Status
}

// SlotAck is one 12-bit acknowledgement field: the aircraft and four bits, one per LPDU (or pair of LPDUs) of the
// slot, 1 for an acknowledgement and 0 for a negative one.
type SlotAck struct {
	Aircraft uint8
	Bits     uint8
}

// Status is what a squitter says of one ground station. Freqs has bit i set when the station's frequency i is on
// the air, counted in the order of the system table (0 = the highest assigned frequency).
type Status struct {
	GS      uint8
	UTCSync bool
	Freqs   uint32
}

// FreqIDs lists the frequency indexes set in Freqs.
func (s Status) FreqIDs() []int { return BitIndexes(s.Freqs, 20) }

// BitIndexes lists the indexes of the bits set among the n low bits of v.
func BitIndexes(v uint32, n int) []int {
	var out []int
	for i := 0; i < n; i++ {
		if v>>i&1 != 0 {
			out = append(out, i)
		}
	}
	return out
}

// Parse reads a squitter from the start of a data segment. It returns frame.ErrShort when the data is shorter
// than Len and frame.ErrFCS when the check sequence does not match (with the fields read anyway).
func Parse(data []byte) (*SPDU, error) {
	if len(data) < Len {
		return nil, frame.ErrShort
	}
	p := data[:Len]
	f := func(off, n int) uint32 { return frame.Field(p, off, n) }
	s := &SPDU{
		RLS:         f(1, 1) != 0,
		Version:     uint8(f(2, 2)),
		C:           f(4, 1) != 0,
		ISO8208:     f(5, 1) != 0,
		ChangeNote:  uint8(f(6, 2)),
		GS:          uint8(f(8, 7)),
		UTCSync:     f(15, 1) != 0,
		FrameIndex:  uint16(f(16, 12)),
		FrameOffset: uint8(f(28, 4)),
		MinPriority: uint8(f(52*8, 4)),
	}
	for i := range s.Acks {
		v := f(32+12*i, 12)
		s.Acks[i] = SlotAck{Aircraft: uint8(v), Bits: uint8(v >> 8)}
	}
	copy(s.Assignments[:], p[40:52])
	s.SystableVersion = uint16(f(53*8, 12))
	s.Stations[0] = Status{GS: s.GS, UTCSync: s.UTCSync, Freqs: f(53*8+12, 20)}
	s.Stations[1] = Status{GS: uint8(f(57*8, 7)), UTCSync: f(57*8+7, 1) != 0, Freqs: f(58*8, 20)}
	s.Stations[2] = Status{GS: uint8(f(60*8+4, 7)), UTCSync: f(61*8+3, 1) != 0, Freqs: f(61*8+4, 20)}
	if !frame.CheckFCS(p) {
		return s, frame.ErrFCS
	}
	return s, nil
}

// Append encodes s as Parse reads it, check sequence included. Stations[0] takes GS and UTCSync from s.
func (s *SPDU) Append(dst []byte) []byte {
	p := make([]byte, Len-2)
	set := func(off, n int, v uint32) { frame.SetField(p, off, n, v) }
	b := func(x bool) uint32 {
		if x {
			return 1
		}
		return 0
	}
	set(1, 1, b(s.RLS))
	set(2, 2, uint32(s.Version))
	set(4, 1, b(s.C))
	set(5, 1, b(s.ISO8208))
	set(6, 2, uint32(s.ChangeNote))
	set(8, 7, uint32(s.GS))
	set(15, 1, b(s.UTCSync))
	set(16, 12, uint32(s.FrameIndex))
	set(28, 4, uint32(s.FrameOffset))
	for i, a := range s.Acks {
		set(32+12*i, 12, uint32(a.Aircraft)|uint32(a.Bits&0x0F)<<8)
	}
	copy(p[40:52], s.Assignments[:])
	set(52*8, 4, uint32(s.MinPriority))
	set(53*8, 12, uint32(s.SystableVersion))
	set(53*8+12, 20, s.Stations[0].Freqs)
	set(57*8, 7, uint32(s.Stations[1].GS))
	set(57*8+7, 1, b(s.Stations[1].UTCSync))
	set(58*8, 20, s.Stations[1].Freqs)
	set(60*8+4, 7, uint32(s.Stations[2].GS))
	set(61*8+3, 1, b(s.Stations[2].UTCSync))
	set(61*8+4, 20, s.Stations[2].Freqs)
	return frame.AppendFCS(append(dst, p...))
}

// ChangeNoteName names a change note the way an operator reads it.
func ChangeNoteName(n uint8) string {
	switch n {
	case NoteNone:
		return "None"
	case NoteChannelDown:
		return "Channel down"
	case NoteFreqChange:
		return "Upcoming frequency change"
	case NoteStationDown:
		return "Ground station down"
	}
	return "Unknown"
}

// AssignmentName names a slot assignment code.
func AssignmentName(c uint8) string {
	switch c {
	case assignReservedUp:
		return "uplink"
	case assignRandom:
		return "random access"
	case assignReservedEnd:
		return "reserved"
	}
	return "aircraft"
}
