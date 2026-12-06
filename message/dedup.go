package message

import (
	"strings"
	"time"
)

// DedupConfig tunes a Deduper; zero values select the defaults.
type DedupConfig struct {
	// Hold is how long the first copy is kept back, so that a better copy
	// heard by another channel or dongle can replace it (default 2 s).
	Hold time.Duration
	// Window is how long a message is remembered, to drop later copies,
	// counted from its first copy (default 15 s). It must not be shorter than Hold.
	Window time.Duration
	// MaxEntries bounds the messages remembered (default 4096).
	MaxEntries int
	// Now is the clock (default time.Now); tests inject a fake.
	Now func() time.Time
}

// Deduper drops duplicate receptions of one message: the same aircraft heard
// on neighbouring channels (crosstalk of a strong transmission), by two
// dongles on one antenna (diversity) or by a local and a remote receiver. The
// copies are recognised by mode, direction, registration, label, message
// number, block identifier and text; the channel, dongle and site play no part.
// The best copy (fewest corrected bits, then the highest level) is the one
// that comes out, after Hold, with Copies set to how many were heard.
//
// A site that hands over decoded messages may leave out the message number and
// the block identifier: such a partial copy is matched by mode, registration,
// label and text instead, and never replaces a copy that has them.
//
// A genuine retransmission of the same text and message number inside Window
// is also merged: ACARS retries are sent seconds apart and carry no new information.
//
// A Deduper is not safe for concurrent use.
type Deduper struct {
	hold, window time.Duration
	maxEntries   int
	now          func() time.Time

	index   map[dedupKey]*dedupEntry
	loose   map[looseKey]*dedupEntry
	waiting []*dedupEntry // first copy not released yet, oldest first
	seen    []*dedupEntry // released, remembered until Window, oldest first
}

type dedupKey struct {
	mode  Mode
	dir   Direction
	reg   string
	label string
	msgno string
	block byte
	text  string
}

// looseKey is what a partial copy and a full one still share.
type looseKey struct {
	mode  Mode
	reg   string
	label string
	text  string
}

// partialCopy reports a reception that cannot be matched by the full key.
func partialCopy(m *Message) bool { return m.Origin == OriginRemote && m.MsgNo == "" && m.BlockID == 0 }

func looseKeyOf(m *Message) looseKey {
	return looseKey{m.Mode, m.Registration, m.Label, strings.TrimSpace(m.Text)}
}

type dedupEntry struct {
	key      dedupKey
	best     Message
	first    time.Time
	copies   int
	released bool
}

// NewDeduper returns a Deduper.
func NewDeduper(cfg DedupConfig) *Deduper {
	d := &Deduper{hold: cfg.Hold, window: cfg.Window, maxEntries: cfg.MaxEntries, now: cfg.Now,
		index: map[dedupKey]*dedupEntry{}, loose: map[looseKey]*dedupEntry{}}
	if d.hold <= 0 {
		d.hold = 2 * time.Second
	}
	if d.window < d.hold {
		d.window = 15 * time.Second
		if d.window < d.hold {
			d.window = d.hold
		}
	}
	if d.maxEntries <= 0 {
		d.maxEntries = 4096
	}
	if d.now == nil {
		d.now = time.Now
	}
	return d
}

// Len returns the number of messages remembered.
func (d *Deduper) Len() int { return len(d.index) }

// better reports whether a is a better copy than b.
func better(a, b *Message) bool {
	if pa, pb := partialCopy(a), partialCopy(b); pa != pb {
		return pb
	}
	if a.Corrected != b.Corrected {
		return a.Corrected < b.Corrected
	}
	return a.LevelDB > b.LevelDB
}

// Add takes one reception. It returns nothing: messages come out of Poll once
// their hold time is over. A message that overflows the table is released
// at once, so nothing is lost.
func (d *Deduper) Add(m Message) []Message {
	k := dedupKey{m.Mode, m.Direction, m.Registration, m.Label, m.MsgNo, m.BlockID, m.Text}
	lk := looseKeyOf(&m)
	e := d.index[k]
	if l := d.loose[lk]; e == nil && l != nil && lk.text != "" && (partialCopy(&m) || partialCopy(&l.best)) {
		e = l
	}
	if e != nil {
		e.copies++
		if !e.released && better(&m, &e.best) {
			m.Copies = 0
			e.best = m
		}
		return nil
	}
	var out []Message
	if len(d.index) >= d.maxEntries {
		out = d.makeRoom()
	}
	e = &dedupEntry{key: k, best: m, first: d.now(), copies: 1}
	d.index[k] = e
	d.loose[lk] = e
	d.waiting = append(d.waiting, e)
	return out
}

// makeRoom drops the oldest remembered message (releasing it if it was still
// waiting) and returns what was released.
func (d *Deduper) makeRoom() []Message {
	if len(d.seen) > 0 {
		e := d.seen[0]
		d.seen = d.seen[1:]
		d.forget(e)
		return nil
	}
	e := d.waiting[0]
	d.waiting = d.waiting[1:]
	d.forget(e)
	return []Message{e.out()}
}

// forget removes an entry from both tables.
func (d *Deduper) forget(e *dedupEntry) {
	delete(d.index, e.key)
	if lk := looseKeyOf(&e.best); d.loose[lk] == e {
		delete(d.loose, lk)
	}
}

func (e *dedupEntry) out() Message {
	m := e.best
	m.Copies = e.copies
	return m
}

// Poll returns the messages whose hold time is over, oldest first, and forgets
// those older than Window.
func (d *Deduper) Poll() []Message {
	now := d.now()
	var out []Message
	n := 0
	for ; n < len(d.waiting); n++ {
		e := d.waiting[n]
		if now.Sub(e.first) < d.hold {
			break
		}
		e.released = true
		out = append(out, e.out())
		d.seen = append(d.seen, e)
	}
	d.waiting = d.waiting[n:]
	n = 0
	for ; n < len(d.seen); n++ {
		if now.Sub(d.seen[n].first) < d.window {
			break
		}
		d.forget(d.seen[n])
	}
	d.seen = d.seen[n:]
	return out
}

// Flush releases every message still waiting (at shutdown).
func (d *Deduper) Flush() []Message {
	out := make([]Message, 0, len(d.waiting))
	for _, e := range d.waiting {
		e.released = true
		out = append(out, e.out())
	}
	d.seen = append(d.seen, d.waiting...)
	d.waiting = nil
	return out
}
