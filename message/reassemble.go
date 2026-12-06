package message

import (
	"sort"
	"strings"
	"time"
)

// ReassemblerConfig tunes a Reassembler; zero values select the defaults.
type ReassemblerConfig struct {
	// Wait is how long a partial message waits for its next block before it
	// is released as incomplete (default 20 s).
	Wait time.Duration
	// MaxPending bounds the messages held at once (default 1024); beyond it
	// the oldest is released as incomplete.
	MaxPending int
	// Now is the clock (default time.Now); tests inject a fake.
	Now func() time.Time
}

// Reassembler joins the blocks of multi-block messages. A one-block message
// passes straight through. Blocks of one message share the mode, direction,
// registration, label and message number; a block repeated with the same
// identifier and text is dropped; a message that stops arriving is released
// as incomplete after Wait. Call Expire periodically (a second is plenty).
//
// A Reassembler is not safe for concurrent use.
type Reassembler struct {
	wait       time.Duration
	maxPending int
	now        func() time.Time
	pending    map[reKey]*partial
}

type reKey struct {
	mode  Mode
	dir   Direction
	reg   string
	label string
	msgno string
}

type partial struct {
	msg      Message
	text     strings.Builder
	ids      []byte // block identifiers, arrival order
	texts    []string
	lastSeen time.Time
	gap      bool
}

// NewReassembler returns a Reassembler.
func NewReassembler(cfg ReassemblerConfig) *Reassembler {
	r := &Reassembler{wait: cfg.Wait, maxPending: cfg.MaxPending, now: cfg.Now, pending: map[reKey]*partial{}}
	if r.wait <= 0 {
		r.wait = 20 * time.Second
	}
	if r.maxPending <= 0 {
		r.maxPending = 1024
	}
	if r.now == nil {
		r.now = time.Now
	}
	return r
}

// Pending returns the number of messages waiting for more blocks.
func (r *Reassembler) Pending() int { return len(r.pending) }

// Add takes one block and returns the messages that became ready: the block
// itself when it is a whole message, the joined message when it was the last
// block, and any partial it displaced (a stale message with the same key, or
// the oldest one when the table is full).
func (r *Reassembler) Add(m Message) []Message {
	var out []Message
	k := reKey{m.Mode, m.Direction, m.Registration, m.Label, m.MsgNo}
	p := r.pending[k]
	if p != nil {
		// Same block identifier: the same block again, or a new message that
		// reuses the number. Only the first is a repeat.
		if i := indexByte(p.ids, m.BlockID); i >= 0 {
			if p.texts[i] == m.Text {
				return nil
			}
			out = append(out, r.release(k, true))
			p = nil
		}
	}
	if p == nil {
		if !m.MoreToCome {
			m.Blocks = 1
			return append(out, m)
		}
		if len(r.pending) >= r.maxPending {
			out = append(out, r.releaseOldest())
		}
		p = &partial{msg: m}
		p.msg.Blocks, p.msg.Corrected, p.msg.Text = 0, 0, ""
		r.pending[k] = p
	}
	p.join(m, r.now())
	if !m.MoreToCome {
		out = append(out, r.release(k, false))
	}
	return out
}

// join adds block m to the partial.
func (p *partial) join(m Message, now time.Time) {
	if n := len(p.ids); n > 0 && m.BlockID != nextBlockID(p.ids[n-1]) {
		p.gap = true
	}
	p.ids = append(p.ids, m.BlockID)
	p.texts = append(p.texts, m.Text)
	if p.text.Len()+len(m.Text) <= MaxText {
		p.text.WriteString(m.Text)
	} else {
		p.gap = true // text beyond the limit is cut: not the whole message
	}
	p.msg.Blocks++
	p.msg.Corrected += m.Corrected
	p.msg.BlockID = m.BlockID
	p.msg.Ack = m.Ack
	p.msg.MoreToCome = m.MoreToCome
	if m.LevelDB > p.msg.LevelDB || p.msg.Blocks == 1 {
		p.msg.LevelDB = m.LevelDB
	}
	if p.msg.Flight == "" {
		p.msg.Flight = m.Flight
	}
	p.lastSeen = now
	if len(p.ids) >= MaxBlocks {
		p.gap = true
	}
}

// nextBlockID is the identifier that follows id: digits 0-9 on the downlink,
// letters on the uplink, wrapping.
func nextBlockID(id byte) byte {
	switch {
	case id >= '0' && id <= '9':
		return '0' + (id-'0'+1)%10
	case id >= 'A' && id <= 'Z':
		return 'A' + (id-'A'+1)%26
	case id >= 'a' && id <= 'z':
		return 'a' + (id-'a'+1)%26
	}
	return 0
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// release removes the partial for k and returns it as a message; incomplete
// is true when the message did not end with its last block.
func (r *Reassembler) release(k reKey, incomplete bool) Message {
	p := r.pending[k]
	delete(r.pending, k)
	m := p.msg
	m.Text = p.text.String()
	m.Incomplete = incomplete || p.gap
	if incomplete {
		m.MoreToCome = true
	}
	return m
}

func (r *Reassembler) releaseOldest() Message {
	var oldest reKey
	var t time.Time
	first := true
	for k, p := range r.pending {
		if first || p.lastSeen.Before(t) {
			oldest, t, first = k, p.lastSeen, false
		}
	}
	return r.release(oldest, true)
}

// Expire releases, as incomplete, every partial message that has waited longer
// than Wait for its next block. Messages come out in the order they were last
// heard.
func (r *Reassembler) Expire() []Message {
	now := r.now()
	var due []reKey
	for k, p := range r.pending {
		if now.Sub(p.lastSeen) >= r.wait {
			due = append(due, k)
		}
	}
	return r.releaseKeys(due)
}

// Flush releases every partial message, as incomplete (at shutdown).
func (r *Reassembler) Flush() []Message {
	keys := make([]reKey, 0, len(r.pending))
	for k := range r.pending {
		keys = append(keys, k)
	}
	return r.releaseKeys(keys)
}

func (r *Reassembler) releaseKeys(keys []reKey) []Message {
	sort.Slice(keys, func(i, j int) bool {
		return r.pending[keys[i]].lastSeen.Before(r.pending[keys[j]].lastSeen)
	})
	out := make([]Message, 0, len(keys))
	for _, k := range keys {
		out = append(out, r.release(k, true))
	}
	return out
}
