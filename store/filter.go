package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/jmceara/fd-datalink/message"
)

// Filter is a compound condition: either a group (Logic and Items) or one condition (Field, Op and Value, or Min and
// Max for "between"). The web interface builds it from its quick filters and its filter builder and sends it as JSON
// in the filter parameter of GET /api/messages; the same tree is evaluated in SQL for the database and in Go for the
// messages still in RAM, so a page is the same wherever its rows live.
//
// A condition with no value (an empty text box) does not filter, and a group whose conditions are all empty does not
// either: an unfinished row of the builder never empties the list.
type Filter struct {
	Logic string   `json:"logic,omitempty"` // "and" (default) or "or"
	Items []Filter `json:"items,omitempty"`
	Field string   `json:"field,omitempty"`
	Op    string   `json:"op,omitempty"`
	Value string   `json:"value,omitempty"`
	Min   string   `json:"min,omitempty"`
	Max   string   `json:"max,omitempty"`
}

// Filter limits: a tree from the interface is small, anything larger is refused.
const (
	MaxFilterDepth      = 4
	MaxFilterConditions = 64
	MaxFilterValue      = 200
	MaxFilterJSON       = 8 << 10
)

// ErrBadFilter wraps every reason ParseFilter refuses a tree.
var ErrBadFilter = errors.New("store: bad filter")

type fieldKind uint8

const (
	kindText fieldKind = iota + 1
	kindEnum
	kindNum
	kindBool
)

// filterField describes one field a condition may name: its kind, its column and, for an enumeration, the values.
type filterField struct {
	kind   fieldKind
	column string
	values []string
}

// filterFields lists the fields of a condition. Text fields compare without case; "freq" is in MHz, "level" in dB.
var filterFields = map[string]filterField{
	"reg":      {kind: kindText, column: "reg"},
	"flight":   {kind: kindText, column: "flight"},
	"label":    {kind: kindText, column: "label"},
	"icao":     {kind: kindText, column: "icao"},
	"text":     {kind: kindText, column: "body"},
	"station":  {kind: kindText, column: "station"},
	"country":  {kind: kindText, column: "country"},
	"category": {kind: kindEnum, column: "category", values: []string{"position", "weather", "atc", "oooi", "company", "engine", "load", "link", "other"}},
	"mode":     {kind: kindEnum, column: "mode", values: []string{"acars", "vdl2", "hfdl", "satcom"}},
	"dir":      {kind: kindEnum, column: "dir", values: []string{"dn", "up"}},
	"crc":      {kind: kindEnum, column: "corrected", values: []string{"ok", "fixed"}},
	"pos":      {kind: kindBool},
	"freq":     {kind: kindNum, column: "freq"},
	"level":    {kind: kindNum, column: "level"},
	"blocks":   {kind: kindNum, column: "blocks"},
}

var filterOps = map[fieldKind][]string{
	kindText: {"contains", "not_contains", "eq", "neq", "starts", "is_set", "is_not_set"},
	kindEnum: {"eq", "neq"},
	kindNum:  {"gt", "lt", "eqn", "between"},
	kindBool: {"is_true", "is_false"},
}

// FilterFieldNames returns the field names a condition may use (for documentation and tests).
func FilterFieldNames() []string {
	out := make([]string, 0, len(filterFields))
	for k := range filterFields {
		out = append(out, k)
	}
	return out
}

// freqTolerance is how far a channel may be from the asked frequency and still be "equal" (MHz).
const freqTolerance = 0.0005

// ParseFilter reads and checks a tree; the empty string is no filter (nil, nil).
func ParseFilter(s string) (*Filter, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if len(s) > MaxFilterJSON {
		return nil, fmt.Errorf("%w: longer than %d bytes", ErrBadFilter, MaxFilterJSON)
	}
	var f Filter
	if err := json.Unmarshal([]byte(s), &f); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadFilter, err)
	}
	n := 0
	if err := f.check(1, &n); err != nil {
		return nil, err
	}
	return &f, nil
}

func (f *Filter) group() bool { return f.Field == "" }

func (f *Filter) check(depth int, n *int) error {
	if depth > MaxFilterDepth {
		return fmt.Errorf("%w: deeper than %d levels", ErrBadFilter, MaxFilterDepth)
	}
	if f.group() {
		if f.Logic != "" && f.Logic != "and" && f.Logic != "or" {
			return fmt.Errorf("%w: logic %q", ErrBadFilter, f.Logic)
		}
		if f.Op != "" || f.Value != "" || f.Min != "" || f.Max != "" {
			return fmt.Errorf("%w: a group has no operator nor value", ErrBadFilter)
		}
		for i := range f.Items {
			if err := f.Items[i].check(depth+1, n); err != nil {
				return err
			}
		}
		return nil
	}
	if len(f.Items) > 0 {
		return fmt.Errorf("%w: a condition has no items", ErrBadFilter)
	}
	if *n++; *n > MaxFilterConditions {
		return fmt.Errorf("%w: more than %d conditions", ErrBadFilter, MaxFilterConditions)
	}
	fd, ok := filterFields[f.Field]
	if !ok {
		return fmt.Errorf("%w: unknown field %q", ErrBadFilter, f.Field)
	}
	if !inList(filterOps[fd.kind], f.Op) {
		return fmt.Errorf("%w: operator %q does not apply to %s", ErrBadFilter, f.Op, f.Field)
	}
	for _, v := range []string{f.Value, f.Min, f.Max} {
		if len(v) > MaxFilterValue {
			return fmt.Errorf("%w: value longer than %d characters", ErrBadFilter, MaxFilterValue)
		}
	}
	switch fd.kind {
	case kindEnum:
		if f.Value != "" && !inList(fd.values, f.Value) {
			return fmt.Errorf("%w: %s has no value %q", ErrBadFilter, f.Field, f.Value)
		}
	case kindNum:
		for _, v := range []string{f.Value, f.Min, f.Max} {
			if v == "" {
				continue
			}
			if x, err := strconv.ParseFloat(v, 64); err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
				return fmt.Errorf("%w: %s needs a number, not %q", ErrBadFilter, f.Field, v)
			}
		}
	}
	return nil
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// active reports whether a condition filters anything (a group: whether one of its conditions does).
func (f *Filter) active() bool {
	if f.group() {
		for i := range f.Items {
			if f.Items[i].active() {
				return true
			}
		}
		return false
	}
	switch f.Op {
	case "is_set", "is_not_set", "is_true", "is_false":
		return true
	case "between":
		return f.Min != "" || f.Max != ""
	}
	return f.Value != ""
}

func num(s string) float64 {
	x, _ := strconv.ParseFloat(s, 64)
	return x
}

// Match reports whether a record satisfies the tree; a nil or empty tree matches everything.
func (f *Filter) Match(r Record) bool {
	if f == nil || !f.active() {
		return true
	}
	if f.group() {
		or := f.Logic == "or"
		for i := range f.Items {
			c := &f.Items[i]
			if !c.active() {
				continue
			}
			if c.Match(r) == or {
				return or
			}
		}
		return !or
	}
	m := r.Msg
	switch f.Field {
	case "pos":
		has := m.HasPos || r.Category == "position"
		return has == (f.Op == "is_true")
	case "category":
		return (r.Category == f.Value) == (f.Op == "eq")
	case "mode":
		return (m.Mode.String() == f.Value) == (f.Op == "eq")
	case "dir":
		d := map[string]message.Direction{"dn": message.DirDownlink, "up": message.DirUplink}[f.Value]
		return (m.Direction == d) == (f.Op == "eq")
	case "crc":
		fixed := m.Corrected > 0
		return (fixed == (f.Value == "fixed")) == (f.Op == "eq")
	case "freq":
		return matchNum(m.FreqHz/1e6, f, freqTolerance)
	case "level":
		return matchNum(m.LevelDB, f, 0)
	case "blocks":
		return matchNum(float64(m.Blocks), f, 0)
	}
	v := map[string]string{"reg": m.Registration, "flight": m.Flight, "label": m.Label, "icao": m.ICAO, "text": m.Text,
		"station": m.Station, "country": r.Country}[f.Field]
	lv, want := strings.ToLower(v), strings.ToLower(f.Value)
	switch f.Op {
	case "contains":
		return strings.Contains(lv, want)
	case "not_contains":
		return !strings.Contains(lv, want)
	case "eq":
		return lv == want
	case "neq":
		return lv != want
	case "starts":
		return strings.HasPrefix(lv, want)
	case "is_set":
		return v != ""
	case "is_not_set":
		return v == ""
	}
	return true
}

func matchNum(v float64, f *Filter, tol float64) bool {
	switch f.Op {
	case "gt":
		return v > num(f.Value)
	case "lt":
		return v < num(f.Value)
	case "eqn":
		return math.Abs(v-num(f.Value)) <= tol
	case "between":
		if f.Min != "" && v < num(f.Min)-tol {
			return false
		}
		return f.Max == "" || v <= num(f.Max)+tol
	}
	return true
}

func likeEscape(s string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(s))
}

// sql writes the tree as a WHERE fragment ("" when it filters nothing); the values go to p as arguments.
func (f *Filter) sql(p *ph) string {
	if f == nil || !f.active() {
		return ""
	}
	if f.group() {
		var parts []string
		for i := range f.Items {
			if s := f.Items[i].sql(p); s != "" {
				parts = append(parts, s)
			}
		}
		join := " AND "
		if f.Logic == "or" {
			join = " OR "
		}
		return "(" + strings.Join(parts, join) + ")"
	}
	fd := filterFields[f.Field]
	col := fd.column
	neg := func(s string) string {
		if f.Op == "neq" {
			return "NOT " + s
		}
		return s
	}
	switch f.Field {
	case "pos":
		s := "(pos <> '' OR category = " + p.add("position") + ")"
		if f.Op == "is_false" {
			return "NOT " + s
		}
		return s
	case "category":
		return neg("(category = " + p.add(f.Value) + ")")
	case "mode":
		m := map[string]message.Mode{"acars": message.ModeACARS, "vdl2": message.ModeVDL2, "hfdl": message.ModeHFDL, "satcom": message.ModeSatellite}[f.Value]
		return neg("(mode = " + p.add(int(m)) + ")")
	case "dir":
		d := map[string]message.Direction{"dn": message.DirDownlink, "up": message.DirUplink}[f.Value]
		return neg("(dir = " + p.add(int(d)) + ")")
	case "crc":
		if f.Value == "fixed" {
			return neg("(corrected > 0)")
		}
		return neg("(corrected = 0)")
	case "freq":
		return numSQL(col, f, p, 1e6, freqTolerance)
	case "level", "blocks":
		return numSQL(col, f, p, 1, 0)
	}
	lc := "LOWER(" + col + ")"
	switch f.Op {
	case "contains":
		return "(" + lc + " LIKE " + p.add("%"+likeEscape(f.Value)+"%") + " ESCAPE '!')"
	case "not_contains":
		return "(" + lc + " NOT LIKE " + p.add("%"+likeEscape(f.Value)+"%") + " ESCAPE '!')"
	case "starts":
		return "(" + lc + " LIKE " + p.add(likeEscape(f.Value)+"%") + " ESCAPE '!')"
	case "eq":
		return "(" + lc + " = " + p.add(strings.ToLower(f.Value)) + ")"
	case "neq":
		return "(" + lc + " <> " + p.add(strings.ToLower(f.Value)) + ")"
	case "is_set":
		return "(" + col + " <> '')"
	case "is_not_set":
		return "(" + col + " = '')"
	}
	return ""
}

// numSQL compares a numeric column; scale converts the value of the condition to the column's unit (MHz to Hz).
func numSQL(col string, f *Filter, p *ph, scale, tol float64) string {
	switch f.Op {
	case "gt":
		return "(" + col + " > " + p.add(num(f.Value)*scale) + ")"
	case "lt":
		return "(" + col + " < " + p.add(num(f.Value)*scale) + ")"
	case "eqn":
		v := num(f.Value)
		return "(" + col + " BETWEEN " + p.add((v-tol)*scale) + " AND " + p.add((v+tol)*scale) + ")"
	case "between":
		var w []string
		if f.Min != "" {
			w = append(w, col+" >= "+p.add((num(f.Min)-tol)*scale))
		}
		if f.Max != "" {
			w = append(w, col+" <= "+p.add((num(f.Max)+tol)*scale))
		}
		return "(" + strings.Join(w, " AND ") + ")"
	}
	return ""
}
