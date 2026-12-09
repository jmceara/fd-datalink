// Package systable keeps the HFDL system table: the ground stations with their positions and the frequencies they
// may use, in the order that the frequency indexes of the squitters, performance data and frequency data count
// (index 0 = the highest frequency). It is read from a file, updated from the air (the parts of a newer table
// broadcast by the ground stations, joined here) and saved again; names are not broadcast, so a station of a new
// table keeps the name it had when its identifier is the same and its position moved by at most 1°.
//
// Source (public): ICAO AMCP/5-WP/72, Appendix C, Attachment 1 figure 5 (the system table unit) and Attachment 2
// fields 5, 19 to 21, 30, 36, 37, 40, 45, 53, 68 and 69.
package systable

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
)

// Station is one ground station of the table.
type Station struct {
	ID   uint8  `json:"id"`
	Name string `json:"name,omitempty"`
	// Lat and Lon are in degrees; UTCSync and SPDUVersion are as broadcast.
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	UTCSync     bool    `json:"utc_sync,omitempty"`
	SPDUVersion uint8   `json:"spdu_version,omitempty"`
	// FreqsKHz lists the frequencies, highest first: their position is the frequency index.
	FreqsKHz []float64 `json:"freqs_khz"`
	// Slots are the master frame slot offsets of the squitters on each frequency (same order; may be empty when
	// the table came from a file without them).
	Slots []uint8 `json:"slots,omitempty"`
}

// Table is a system table. It is not changed once built: updates make a new one.
type Table struct {
	Version  uint16    `json:"version"`
	Stations []Station `json:"stations"`
}

// Station returns the station with identifier id, nil when the table has none (or t is nil).
func (t *Table) Station(id uint8) *Station {
	if t == nil {
		return nil
	}
	for i := range t.Stations {
		if t.Stations[i].ID == id {
			return &t.Stations[i]
		}
	}
	return nil
}

// Name returns the name of station id, "" when unknown.
func (t *Table) Name(id uint8) string {
	if s := t.Station(id); s != nil {
		return s.Name
	}
	return ""
}

// FreqKHz returns frequency index i of station id.
func (t *Table) FreqKHz(id uint8, i int) (float64, bool) {
	s := t.Station(id)
	if s == nil || i < 0 || i >= len(s.FreqsKHz) {
		return 0, false
	}
	return s.FreqsKHz[i], true
}

// StationOfFreq returns the station that has khz among its frequencies (within 0.05 kHz), nil when none.
func (t *Table) StationOfFreq(khz float64) *Station {
	if t == nil {
		return nil
	}
	for i := range t.Stations {
		for _, f := range t.Stations[i].FreqsKHz {
			if math.Abs(f-khz) < 0.05 {
				return &t.Stations[i]
			}
		}
	}
	return nil
}

// Validate checks what a file or the air gave: identifiers 1-127, each once, positions on the globe, 1-20
// frequencies between 2 and 30 MHz, highest first.
func (t *Table) Validate() error {
	if t.Version > 4095 {
		return fmt.Errorf("systable: version %d", t.Version)
	}
	seen := map[uint8]bool{}
	for _, s := range t.Stations {
		switch {
		case s.ID == 0 || s.ID > 127:
			return fmt.Errorf("systable: station id %d", s.ID)
		case seen[s.ID]:
			return fmt.Errorf("systable: station %d twice", s.ID)
		case math.Abs(s.Lat) > 90 || math.Abs(s.Lon) > 180:
			return fmt.Errorf("systable: station %d position", s.ID)
		case len(s.FreqsKHz) == 0 || len(s.FreqsKHz) > 20:
			return fmt.Errorf("systable: station %d has %d frequencies", s.ID, len(s.FreqsKHz))
		case len(s.Slots) != 0 && len(s.Slots) != len(s.FreqsKHz):
			return fmt.Errorf("systable: station %d has %d slots for %d frequencies", s.ID, len(s.Slots), len(s.FreqsKHz))
		}
		seen[s.ID] = true
		for i, f := range s.FreqsKHz {
			if f < 2000 || f > 30000 || i > 0 && f >= s.FreqsKHz[i-1] {
				return fmt.Errorf("systable: station %d frequency %.1f kHz", s.ID, f)
			}
		}
	}
	return nil
}

// Load reads a table file: the JSON that Save writes or, when the file does not start with "{", the
// libconfig-style text of ParseConf.
func Load(name string) (*Table, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	t, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return t, nil
}

// Parse reads the content of a table file (an upload, say): JSON as Save writes it or, when it does not start
// with "{", the libconfig-style text of ParseConf.
func Parse(b []byte) (*Table, error) {
	if s := strings.TrimSpace(string(b)); !strings.HasPrefix(s, "{") {
		return ParseConf(s)
	}
	var t Table
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("systable: %w", err)
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return &t, nil
}

// Save writes the table as indented JSON, replacing name atomically.
func (t *Table) Save(name string) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// Merge returns next with the names of prev: a station keeps its name when prev has the same identifier within
// 1° of latitude and longitude. A station of next that already has a name keeps it.
func Merge(prev, next *Table) *Table {
	out := &Table{Version: next.Version, Stations: append([]Station(nil), next.Stations...)}
	for i := range out.Stations {
		s := &out.Stations[i]
		if o := prev.Station(s.ID); s.Name == "" && o != nil && math.Abs(o.Lat-s.Lat) <= 1 && math.Abs(o.Lon-s.Lon) <= 1 {
			s.Name = o.Name
		}
	}
	return out
}

// Newer reports whether version v follows cur in the 0-4095 cycle (field 5): within half the cycle ahead.
func Newer(v, cur uint16) bool {
	d := (int(v) - int(cur) + 4096) % 4096
	return d > 0 && d < 2048
}

// ErrIncomplete is returned by Decode when the data ends inside a station.
var ErrIncomplete = errors.New("systable: data ends inside a station")

// Decode reads the station data of the parts of a table joined in order: for each station the identifier and UTC
// bit, the position (2 × 20 bits), an octet with the number of frequencies (bits 4-8) and the squitter version
// (bits 1-3), then four octets per frequency: the frequency (six BCD digits) and an octet whose low four bits are
// the master frame slot offset of the squitters on it. The text draws the frequency count over six bits and the
// version over two; the five and three bits used here are what a reference decoder reads.
func Decode(version uint16, data []byte) (*Table, error) {
	t := &Table{Version: version}
	for p := 0; p < len(data); {
		if len(data)-p < 7 {
			if allZero(data[p:]) {
				break
			}
			return t, ErrIncomplete
		}
		s := Station{ID: data[p] & 0x7F, UTCSync: data[p]&0x80 != 0,
			Lat: hfnpdu.Coord(frame.Field(data[p+1:], 0, 20)), Lon: hfnpdu.Coord(frame.Field(data[p+1:], 20, 20)),
			SPDUVersion: data[p+6] & 7}
		n := int(data[p+6] >> 3)
		p += 7
		if len(data)-p < 4*n {
			return t, ErrIncomplete
		}
		for i := 0; i < n; i++ {
			f, ok := hfnpdu.FreqKHz(data[p : p+3])
			if !ok {
				return t, fmt.Errorf("systable: station %d frequency %d is not BCD", s.ID, i)
			}
			s.FreqsKHz = append(s.FreqsKHz, f)
			s.Slots = append(s.Slots, data[p+3]&0x0F)
			p += 4
		}
		t.Stations = append(t.Stations, s)
	}
	return t, nil
}

// Encode writes the station data the way Decode reads it.
func (t *Table) Encode() []byte {
	var out []byte
	for _, s := range t.Stations {
		var b [6]byte
		b[0] = s.ID&0x7F | b2b(s.UTCSync)<<7
		frame.SetField(b[1:], 0, 20, hfnpdu.CoordBits(s.Lat))
		frame.SetField(b[1:], 20, 20, hfnpdu.CoordBits(s.Lon))
		out = append(out, b[:]...)
		out = append(out, byte(len(s.FreqsKHz))<<3|s.SPDUVersion&7)
		for i, f := range s.FreqsKHz {
			var slot uint8
			if i < len(s.Slots) {
				slot = s.Slots[i] & 0x0F
			}
			out = append(hfnpdu.AppendFreq(out, f), slot)
		}
	}
	return out
}

func allZero(p []byte) bool {
	for _, c := range p {
		if c != 0 {
			return false
		}
	}
	return true
}

func b2b(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// Assembler joins the parts of a table broadcast over the air. Parts of another version or another part count
// start over. It is not safe for concurrent use (Store wraps one).
type Assembler struct {
	version uint16
	total   int
	parts   map[int][]byte
}

// Add takes one part; when it completes a table it returns the table decoded (or the decoding error).
func (a *Assembler) Add(p *hfnpdu.SystablePart) (*Table, error) {
	if p == nil || p.Seq >= p.Total {
		return nil, nil
	}
	if a.parts == nil || a.version != p.Version || a.total != p.Total {
		a.version, a.total, a.parts = p.Version, p.Total, map[int][]byte{}
	}
	a.parts[p.Seq] = append([]byte(nil), p.Data...)
	if len(a.parts) < a.total {
		return nil, nil
	}
	keys := make([]int, 0, len(a.parts))
	for k := range a.parts {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var all []byte
	for _, k := range keys {
		all = append(all, a.parts[k]...)
	}
	a.parts = nil
	t, err := Decode(a.version, all)
	if err != nil {
		return nil, err
	}
	return t, t.Validate()
}

// Store holds the table in force for every channel: readers take snapshots, the air updates it.
type Store struct {
	mu   sync.Mutex
	cur  *Table
	asm  Assembler
	save func(*Table)
}

// NewStore starts with t (nil for none). save, when not nil, is called (on the caller's goroutine, outside the
// lock) with each table learnt from the air, names merged, so that the host can write it out.
func NewStore(t *Table, save func(*Table)) *Store { return &Store{cur: t, save: save} }

// Table returns the table in force (nil when there is none). It must not be changed.
func (s *Store) Table() *Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// Set replaces the table in force (a file loaded again, say).
func (s *Store) Set(t *Table) {
	s.mu.Lock()
	s.cur = t
	s.mu.Unlock()
}

// Add takes a part heard on the air. A table it completes replaces the one in force when its version is newer
// (or there was none), and is returned; otherwise Add returns nil.
func (s *Store) Add(p *hfnpdu.SystablePart) (*Table, error) {
	s.mu.Lock()
	if s.cur != nil && !Newer(p.Version, s.cur.Version) {
		s.mu.Unlock()
		return nil, nil
	}
	t, err := s.asm.Add(p)
	if err != nil || t == nil {
		s.mu.Unlock()
		return nil, err
	}
	if s.cur != nil {
		t = Merge(s.cur, t)
	}
	s.cur = t
	save := s.save
	s.mu.Unlock()
	if save != nil {
		save(t)
	}
	return t, nil
}
