package engine

import (
	"math"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/message"
)

// Channel quality: over the last hour, how many transmissions of a channel passed their check, how many failed it,
// how many were read only thanks to a correction, and how strong the decoded ones were. Counted per transmission
// (ACARS block, VDL mode 2 burst, HFDL burst), always on, in RAM: 60 one-minute buckets per channel.

// QualityWindow is the span Quality covers.
const QualityWindow = time.Hour

// Quality is how well a channel decoded over the last QualityWindow.
type Quality struct {
	Decoded uint64 // transmissions that passed their check
	Failed  uint64 // transmissions that synchronised and failed it
	// Corrected are the decoded ones read only thanks to a correction (ACARS bits flipped, VDL mode 2 header bits or
	// Reed-Solomon octets fixed, HFDL chips the Viterbi decoder corrected).
	Corrected uint64
	// FailRatio is Failed / (Decoded + Failed), 0 when there was nothing.
	FailRatio float64
	// Kind says what Hist counts: "snr" (dB over the noise floor: VDL mode 2 and HFDL) or "level" (dB of full scale:
	// ACARS, whose demodulator keeps no noise floor).
	Kind string
	// Hist is the decoded transmissions by SNR or level.
	Hist []QualityBin
}

// QualityBin is one bin of the histogram: transmissions from FromDB to the next bin's FromDB. The first bin also
// holds everything below it, the last everything above.
type QualityBin struct {
	FromDB float64
	Count  uint64
}

const (
	qualityMinutes = 60
	qualityBins    = 11
)

type qualityMinute struct {
	minute          int64 // Unix minute the bucket holds; buckets of older minutes are stale
	dec, fail, corr uint32
	hist            [qualityBins]uint32
}

type quality struct {
	mu   sync.Mutex
	m    [qualityMinutes]qualityMinute
	snr  bool    // the histogram counts SNR (else level)
	from float64 // first bin edge
	step float64
	// acarsFails is the ACARS demodulator's failure count already noted (feeding goroutine only).
	acarsFails uint64
}

func (q *quality) init(mode message.Mode) {
	switch mode {
	case message.ModeVDL2, message.ModeHFDL:
		q.snr, q.from, q.step = true, 0, 3
	default:
		q.from, q.step = -60, 6
	}
}

// note counts one decoded transmission at now (corrected, with its SNR or level when hasDB).
func (q *quality) note(now time.Time, corrected bool, db float64, hasDB bool) {
	q.add(now, true, 0, corrected, db, hasDB)
}

// failed counts n failed transmissions at now.
func (q *quality) failed(now time.Time, n int) { q.add(now, false, n, false, 0, false) }

func (q *quality) add(now time.Time, ok bool, fails int, corrected bool, db float64, hasDB bool) {
	minute := now.Unix() / 60
	q.mu.Lock()
	defer q.mu.Unlock()
	b := &q.m[minute%qualityMinutes]
	if b.minute != minute {
		*b = qualityMinute{minute: minute}
	}
	if !ok {
		b.fail += uint32(fails)
		return
	}
	b.dec++
	if corrected {
		b.corr++
	}
	if hasDB && !math.IsNaN(db) && !math.IsInf(db, 0) {
		i := int(math.Floor((db - q.from) / q.step))
		b.hist[max(0, min(qualityBins-1, i))]++
	}
}

func (q *quality) read(now time.Time) Quality {
	out := Quality{Kind: "level", Hist: make([]QualityBin, qualityBins)}
	if q.snr {
		out.Kind = "snr"
	}
	for i := range out.Hist {
		out.Hist[i].FromDB = q.from + float64(i)*q.step
	}
	minute := now.Unix() / 60
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := range q.m {
		b := &q.m[i]
		if b.minute <= minute-qualityMinutes || b.minute > minute {
			continue
		}
		out.Decoded += uint64(b.dec)
		out.Failed += uint64(b.fail)
		out.Corrected += uint64(b.corr)
		for k, c := range b.hist {
			out.Hist[k].Count += uint64(c)
		}
	}
	if n := out.Decoded + out.Failed; n > 0 {
		out.FailRatio = float64(out.Failed) / float64(n)
	}
	return out
}

// noteACARSFails counts the blocks the ACARS demodulator refused since the last call (feeding goroutine).
func (in *Input) noteACARSFails() {
	st := in.dem.Stats()
	n := st.CRCFail + st.ParityFail
	if n <= in.q.acarsFails {
		return
	}
	in.q.failed(in.e.cfg.Now(), int(min(n-in.q.acarsFails, 1<<20)))
	in.q.acarsFails = n
}

// Quality returns how well the channel decoded over the last QualityWindow; false for a channel not being received.
// It answers from memory and does not turn the telemetry on.
func (e *Engine) Quality(id string) (Quality, bool) {
	in := e.input(id)
	if in == nil {
		return Quality{}, false
	}
	return in.q.read(e.cfg.Now()), true
}
