package apps

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/apps/arinc622"
	"github.com/jmceara/fd-datalink/message"
)

// Thread kinds: the first part of a thread id.
const (
	ThreadCPDLC = "cpdlc" // a CPDLC dialogue (FANS-1/A or ATN), request to answer
	ThreadADSC  = "adsc"  // the ADS-C contracts between an aircraft and a ground facility
	ThreadPair  = "m"     // a message and the message of the other side that acknowledged it
)

// Bounds and lifetimes of the threader's memory.
const (
	threadMax = 4096
	// cpdlcTTL is how long a CPDLC message number stays answerable. The numbers wrap at 64 (DO-258A) and an
	// answer comes within minutes; half an hour keeps a wrapped number from joining an old dialogue.
	cpdlcTTL = 30 * time.Minute
	// adscTTL is the silence after which the reports of an aircraft to a facility start a new contract thread.
	adscTTL = time.Hour
	// ackTTL is how long a block waits for its technical acknowledgement (ARINC 618 retries within seconds).
	ackTTL = 2 * time.Minute
)

var (
	atnMsgID  = regexp.MustCompile(`\bmessageIdNumber: (\d+)`)
	atnMsgRef = regexp.MustCompile(`\bmessageRefNumber: (\d+)`)
)

// Threader groups messages into conversations: a CPDLC dialogue by message identification and reference numbers
// (MIN/MRN of RTCA DO-258A for FANS-1/A, the ATCMessageHeader of ICAO Doc 9705 for ATN), the ADS-C contracts of an
// aircraft with a ground facility, and a message with the block of the other side that acknowledged it (the
// technical acknowledgement character of ARINC 618 names the block it acknowledges).
//
// Assign is called for each message before it is stored and returns its thread id; Note is called after, with the
// id the store gave it. The memory is bounded and forgets with time; a restart starts empty, so an answer whose
// request came before the restart opens its own thread. Safe for concurrent use.
type Threader struct {
	now func() time.Time

	mu    sync.Mutex
	seq   uint32
	cpdlc map[cpdlcKey]memo
	adsc  map[string]memo
	acks  map[ackKey]memo
}

type cpdlcKey struct {
	aircraft, ground string
	uplink           bool
	min              int
}

type ackKey struct {
	mode     message.Mode
	aircraft string
	uplink   bool
	block    byte
}

type memo struct {
	thread string
	at     time.Time
}

// NewThreader returns an empty threader; now is the clock (nil for time.Now).
func NewThreader(now func() time.Time) *Threader {
	if now == nil {
		now = time.Now
	}
	return &Threader{now: now, cpdlc: map[cpdlcKey]memo{}, adsc: map[string]memo{}, acks: map[ackKey]memo{}}
}

// Assign returns the thread of a message, "" when it belongs to none. an is the message's analysis.
func (t *Threader) Assign(m message.Message, an Analysis) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if id, ok := t.cpdlcThread(m, an, now); ok {
		return id
	}
	if id, ok := t.adscThread(m, an, now); ok {
		return id
	}
	return t.ackThread(m, now)
}

// Note remembers a stored message so that the block acknowledging it joins its thread (a dialogue or ADS-C thread
// it is in, else the pair thread named after id). id is the store's id of the message and thread what Assign
// returned for it.
func (t *Threader) Note(m message.Message, id int64, thread string) {
	if m.App != "" || m.BlockID == 0 || m.Direction == message.DirUnknown {
		return
	}
	ac := aircraftOf(m, nil)
	if ac == "" {
		return
	}
	// A message outside a dialogue opens a pair of its own, also when it acknowledged a block itself: a chain of
	// blocks acknowledging each other would otherwise make one thread of the whole flight.
	if _, pair := ThreadMessageID(thread); thread == "" || pair {
		thread = ThreadPair + strconv.FormatInt(id, 10)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	k := ackKey{m.Mode, ac, m.Direction == message.DirUplink, m.BlockID}
	if _, ok := t.acks[k]; !ok && len(t.acks) >= threadMax {
		prune(t.acks, now, ackTTL)
	}
	if len(t.acks) < threadMax {
		t.acks[k] = memo{thread, now}
	}
}

// ackThread puts a block that acknowledges a remembered block of the other side in that block's thread.
func (t *Threader) ackThread(m message.Message, now time.Time) string {
	if m.App != "" || m.Ack == 0 || m.Direction == message.DirUnknown {
		return ""
	}
	ac := aircraftOf(m, nil)
	k := ackKey{m.Mode, ac, m.Direction != message.DirUplink, m.Ack}
	if mm, ok := t.acks[k]; ok && now.Sub(mm.at) <= ackTTL {
		delete(t.acks, k)
		return mm.thread
	}
	return ""
}

// cpdlcThread places a CPDLC message: an answer joins the thread of the message it refers to, anything else opens
// a thread. The message's own number is remembered so that its answer can follow.
func (t *Threader) cpdlcThread(m message.Message, an Analysis, now time.Time) (string, bool) {
	var min, ref int
	var hasRef bool
	var ground string
	uplink := m.Direction == message.DirUplink
	switch {
	case an.ARINC622 != nil && an.ARINC622.CPDLC != nil && an.ARINC622.CPDLC.Err == "":
		c := an.ARINC622.CPDLC
		min, ref, hasRef, ground, uplink = c.MsgID, c.MsgRef, c.HasRef, an.ARINC622.GroundAddr, c.Uplink
	case m.App == "CPDLC":
		s := atnMsgID.FindStringSubmatch(m.Text)
		if s == nil || m.Direction == message.DirUnknown {
			return "", false
		}
		min, _ = strconv.Atoi(s[1])
		if r := atnMsgRef.FindStringSubmatch(m.Text); r != nil {
			ref, _ = strconv.Atoi(r[1])
			hasRef = true
		}
	default:
		return "", false
	}
	ac := aircraftOf(m, an.ARINC622)
	if ac == "" {
		return "", false
	}
	id := ""
	if hasRef {
		k := cpdlcKey{ac, ground, !uplink, ref}
		if mm, ok := t.cpdlc[k]; ok && now.Sub(mm.at) <= cpdlcTTL {
			id = mm.thread
		}
	}
	if id == "" {
		dir := "D"
		if uplink {
			dir = "U"
		}
		id = t.newID(ThreadCPDLC, ac, now) + "-" + dir + strconv.Itoa(min)
	}
	k := cpdlcKey{ac, ground, uplink, min}
	if _, ok := t.cpdlc[k]; !ok && len(t.cpdlc) >= threadMax {
		prune(t.cpdlc, now, cpdlcTTL)
	}
	if len(t.cpdlc) < threadMax {
		t.cpdlc[k] = memo{id, now}
	}
	return id, true
}

// adscThread places an ADS-C message (FANS-1/A over ACARS, or ATN) in the thread of its aircraft and ground
// facility; a disconnect ends that thread after joining it.
func (t *Threader) adscThread(m message.Message, an Analysis, now time.Time) (string, bool) {
	var ground string
	disconnect := false
	switch {
	case an.ARINC622 != nil && (an.ARINC622.ADSC != nil || an.ARINC622.IMI == arinc622.IMIADS || an.ARINC622.IMI == arinc622.IMIDIS):
		ground, disconnect = an.ARINC622.GroundAddr, an.ARINC622.IMI == arinc622.IMIDIS
	case m.App == "ADS-C":
	default:
		return "", false
	}
	ac := aircraftOf(m, an.ARINC622)
	if ac == "" {
		return "", false
	}
	k := ac + "|" + ground
	mm, ok := t.adsc[k]
	if !ok || now.Sub(mm.at) > adscTTL {
		mm.thread = t.newID(ThreadADSC, ac, now)
	}
	if disconnect {
		delete(t.adsc, k)
		return mm.thread, true
	}
	if _, ok := t.adsc[k]; !ok && len(t.adsc) >= threadMax {
		prune(t.adsc, now, adscTTL)
	}
	if len(t.adsc) < threadMax {
		t.adsc[k] = memo{mm.thread, now}
	}
	return mm.thread, true
}

// newID builds a thread id: kind, aircraft, the clock in base 36 milliseconds and a sequence number, so that
// two threads opened in the same millisecond differ. Only letters, digits and "-".
func (t *Threader) newID(kind, aircraft string, now time.Time) string {
	t.seq++
	return kind + "-" + aircraft + "-" + strconv.FormatInt(now.UnixMilli(), 36) + strconv.FormatUint(uint64(t.seq%1296), 36)
}

// aircraftOf names the aircraft of a message for threading: the registration (from the ARINC 622 envelope when
// the message has none), else the ICAO address.
func aircraftOf(m message.Message, r *arinc622.Result) string {
	reg := m.Registration
	if reg == "" && r != nil {
		reg = r.Registration
	}
	if ac := keyPart(strings.TrimLeft(reg, ".")); ac != "" {
		return ac
	}
	return keyPart(m.ICAO)
}

// prune drops the entries older than ttl; when none is that old it drops the oldest one, so an insert always fits.
func prune[K comparable](m map[K]memo, now time.Time, ttl time.Duration) {
	var oldest K
	var oldestAt time.Time
	first := true
	for k, v := range m {
		if now.Sub(v.at) > ttl {
			delete(m, k)
			continue
		}
		if first || v.at.Before(oldestAt) {
			oldest, oldestAt, first = k, v.at, false
		}
	}
	if len(m) >= threadMax && !first {
		delete(m, oldest)
	}
}

// ThreadMessageID returns the id of the message that opened a pair thread ("m" and the id), or false for a thread
// of another kind.
func ThreadMessageID(thread string) (int64, bool) {
	if !strings.HasPrefix(thread, ThreadPair) || len(thread) < 2 {
		return 0, false
	}
	id, err := strconv.ParseInt(thread[1:], 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
