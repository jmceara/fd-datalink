// Package store keeps decoded messages, alerts and the aircraft seen. A Backend
// is a database (SQLite by default, MariaDB or PostgreSQL through the same SQL
// code); Buffered puts a RAM layer in front of any Backend so that the
// database is written in batches and a busy channel never waits for the disk.
// Queries are paginated and see both the RAM and the database.
package store

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// Record is one stored message with the fields the interface filters on.
type Record struct {
	ID       int64
	Msg      message.Message
	Category string // apps.Category as text
	Country  string // ISO code of the registration, "" when unknown
	// Thread is the conversation the message belongs to (a CPDLC dialogue, an ADS-C contract, a message and its
	// acknowledgement), "" for none.
	Thread string
	// Events are the flight events read from the message; they are stored with it and deleted with it.
	Events []FlightEvent
}

// FlightEvent is one event of a flight (an OOOI time, an ETA, fuel, a maintenance report), stored with the
// message it was read from.
type FlightEvent struct {
	// MessageID is the id of that message (set by the store); Seq orders the events of one message.
	MessageID int64
	Seq       int
	// Key names the flight (aircraft and flight identifier).
	Key string
	// Kind is the event kind ("out", "off", "on", "in", "eta", "fuel", "maintenance").
	Kind string
	// At is when the event happens; Clock is the reported time ("HH:MM", empty when none).
	At    time.Time
	Clock string
	// Value is the fuel quantity or the maintenance text; Origin and Dest the airports when known.
	Value        string
	Origin, Dest string
}

// TimelineQuery selects the events of one flight, oldest first.
type TimelineQuery struct {
	Key          string
	Since, Until time.Time
	// Offset and Limit page the result as for messages.
	Offset, Limit int
}

// Match reports whether an event satisfies the query.
func (q TimelineQuery) Match(e FlightEvent) bool {
	return e.Key == q.Key && (q.Since.IsZero() || !e.At.Before(q.Since)) && (q.Until.IsZero() || !e.At.After(q.Until))
}

// eventLess orders events by time, then message and position in the message.
func eventLess(a, b FlightEvent) bool {
	if c := a.At.Compare(b.At); c != 0 {
		return c < 0
	}
	if a.MessageID != b.MessageID {
		return a.MessageID < b.MessageID
	}
	return a.Seq < b.Seq
}

// Alert is one hit of a watch rule on a message.
type Alert struct {
	ID        int64
	Time      time.Time
	MessageID int64
	Rule      string // "watch" or "word"
	Match     string // the registration, flight or word that matched
	Seen      bool
}

// Query selects and orders messages. Zero fields do not filter.
type Query struct {
	// Search is a case-insensitive substring of the text, registration or flight.
	Search       string
	Registration string
	Flight       string
	Label        string
	Category     string
	// NotCategory leaves out one category (the interface hides link control this way).
	NotCategory  string
	Mode         message.Mode
	Direction    message.Direction
	Since, Until time.Time
	// Thread keeps the messages of one conversation; ThreadMessage, when not zero, adds the message with that id
	// (the first message of a pair thread, which was stored before its thread existed).
	Thread        string
	ThreadMessage int64
	// Filter is the compound condition of the interface (quick filters and filter builder), nil for none.
	Filter *Filter
	// Sort is one of SortColumns; Desc reverses it. The default is time, newest first.
	Sort string
	Desc *bool
	// Offset and Limit page the result; Limit 0 means DefaultLimit, and is capped at MaxLimit.
	Offset, Limit int
}

// Paging limits.
const (
	DefaultLimit = 50
	MaxLimit     = 500
)

// SortColumns is the safe list of sort keys of a message query.
var SortColumns = []string{"time", "registration", "flight", "label", "freq", "level", "category", "country"}

// Page is one page of a result and the number of rows that match in all.
type Page[T any] struct {
	Items  []T
	Total  int
	Offset int
	Limit  int
}

// Aircraft is a registration seen in the stored messages.
type Aircraft struct {
	Registration string
	Country      string
	Messages     int
	First, Last  time.Time
	Flight       string // of the last message that had one
	FreqHz       float64
	Label        string // of the last message
}

// AircraftQuery selects aircraft; Sort is one of AircraftSortColumns.
type AircraftQuery struct {
	Search        string
	Sort          string
	Desc          *bool
	Offset, Limit int
}

// AircraftSortColumns is the safe list of sort keys of an aircraft query.
var AircraftSortColumns = []string{"last", "first", "registration", "messages", "country"}

// Stats count what is stored.
type Stats struct {
	Messages int
	Aircraft int
	Alerts   int
	Oldest   time.Time
	Newest   time.Time
	// Buffered is the number of records waiting in RAM, Dropped those lost
	// because the database could not be written and the RAM limit was reached.
	Buffered int
	Dropped  uint64
}

// ErrBadSort is returned for a sort key outside the safe list.
var ErrBadSort = errors.New("store: unknown sort column")

// Backend is a database of messages. Implementations are safe for concurrent use.
type Backend interface {
	// InsertBatch stores the records (their IDs are already assigned) in one transaction.
	InsertBatch(recs []Record) error
	InsertAlerts(a []Alert) error
	Query(q Query) (Page[Record], error)
	// Timeline returns the events of one flight, oldest first.
	Timeline(q TimelineQuery) (Page[FlightEvent], error)
	Aircraft(q AircraftQuery) (Page[Aircraft], error)
	Alerts(offset, limit int, onlyUnseen bool) (Page[Alert], error)
	MarkAlertsSeen() error
	Stats() (Stats, error)
	// KnownRegistrations returns how many of regs have at least one stored message.
	KnownRegistrations(regs []string) (int, error)
	// Prune deletes messages older than msgs (with their flight events) and alerts older than alerts (zero keeps
	// all).
	Prune(msgs, alerts time.Time) error
	// Clear deletes every message, flight event and alert.
	Clear() error
	Close() error
}

func norm(offset, limit int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	return offset, limit
}

func descending(d *bool, def bool) bool {
	if d == nil {
		return def
	}
	return *d
}

// validSort reports whether key is in list; the empty key is valid (the default).
func validSort(key string, list []string) bool {
	if key == "" {
		return true
	}
	for _, c := range list {
		if c == key {
			return true
		}
	}
	return false
}

// Match reports whether a record satisfies the query's filters (used for the RAM layer).
func (q Query) Match(r Record) bool {
	m := r.Msg
	if q.Registration != "" && !strings.EqualFold(m.Registration, q.Registration) {
		return false
	}
	if q.Flight != "" && !strings.EqualFold(m.Flight, q.Flight) {
		return false
	}
	if q.Thread != "" && r.Thread != q.Thread && (q.ThreadMessage == 0 || r.ID != q.ThreadMessage) {
		return false
	}
	if q.Label != "" && m.Label != q.Label {
		return false
	}
	if q.Category != "" && r.Category != q.Category {
		return false
	}
	if q.NotCategory != "" && r.Category == q.NotCategory {
		return false
	}
	if q.Mode != message.ModeUnknown && m.Mode != q.Mode {
		return false
	}
	if q.Direction != message.DirUnknown && m.Direction != q.Direction {
		return false
	}
	if !q.Since.IsZero() && m.Time.Before(q.Since) {
		return false
	}
	if !q.Until.IsZero() && m.Time.After(q.Until) {
		return false
	}
	if q.Search != "" {
		s := strings.ToLower(q.Search)
		if !strings.Contains(strings.ToLower(m.Text), s) && !strings.Contains(strings.ToLower(m.Registration), s) &&
			!strings.Contains(strings.ToLower(m.Flight), s) {
			return false
		}
	}
	return q.Filter.Match(r)
}

// less orders two records by the query's sort key; ties break on the id so the order is total.
func (q Query) less(a, b Record) bool {
	desc := descending(q.Desc, true)
	var c int
	switch q.Sort {
	case "registration":
		c = strings.Compare(a.Msg.Registration, b.Msg.Registration)
	case "flight":
		c = strings.Compare(a.Msg.Flight, b.Msg.Flight)
	case "label":
		c = strings.Compare(a.Msg.Label, b.Msg.Label)
	case "category":
		c = strings.Compare(a.Category, b.Category)
	case "country":
		c = strings.Compare(a.Country, b.Country)
	case "freq":
		c = cmpF(a.Msg.FreqHz, b.Msg.FreqHz)
	case "level":
		c = cmpF(a.Msg.LevelDB, b.Msg.LevelDB)
	default:
		c = a.Msg.Time.Compare(b.Msg.Time)
	}
	if c == 0 {
		c = cmpI(a.ID, b.ID)
	}
	if desc {
		return c > 0
	}
	return c < 0
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpI(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func sortRecords(rs []Record, q Query) {
	sort.SliceStable(rs, func(i, j int) bool { return q.less(rs[i], rs[j]) })
}
