package output

import (
	"fmt"
	"strings"

	"git.jonis.com.br/jmaurin/fd-datalink/apps"
	"git.jonis.com.br/jmaurin/fd-datalink/message"
)

// Filter selects which messages an output sends. The text form is space-separated terms that must all match:
//
//	label=H1  category=position  reg=PR-*  flight=G3*  dir=uplink  mode=acars  -  a bare word is a
//	case-insensitive substring of the text.
//
// Values compare case-insensitively; a trailing * matches any ending. The empty filter matches everything.
type Filter struct {
	terms []term
}

type term struct {
	key, val string
	prefix   bool
}

var filterKeys = map[string]bool{"label": true, "category": true, "reg": true, "flight": true, "dir": true, "mode": true}

// ParseFilter reads a filter; an unknown key is an error, never silently ignored.
func ParseFilter(s string) (*Filter, error) {
	f := &Filter{}
	for _, tok := range strings.Fields(s) {
		t := term{}
		if k, v, ok := strings.Cut(tok, "="); ok {
			if !filterKeys[strings.ToLower(k)] || v == "" {
				return nil, fmt.Errorf("filter: unknown term %q", tok)
			}
			t.key, t.val = strings.ToLower(k), v
		} else {
			t.key, t.val = "text", tok
		}
		if t.key != "text" && strings.HasSuffix(t.val, "*") {
			t.prefix, t.val = true, strings.TrimSuffix(t.val, "*")
		}
		t.val = strings.ToLower(t.val)
		f.terms = append(f.terms, t)
	}
	return f, nil
}

// Match reports whether m passes the filter. A nil Filter passes everything.
func (f *Filter) Match(m message.Message, category string) bool {
	if f == nil {
		return true
	}
	for _, t := range f.terms {
		var have string
		switch t.key {
		case "label":
			have = m.Label
		case "category":
			have = category
		case "reg":
			have = m.Registration
		case "flight":
			have = m.Flight
		case "dir":
			have = m.Direction.String()
		case "mode":
			have = m.Mode.String()
		default:
			if !strings.Contains(strings.ToLower(m.Text), t.val) {
				return false
			}
			continue
		}
		have = strings.ToLower(have)
		if t.prefix && !strings.HasPrefix(have, t.val) || !t.prefix && have != t.val {
			return false
		}
	}
	return true
}

// categoryOf is the category of a message, for filters.
func categoryOf(m message.Message) string { return string(apps.Classify(m)) }
