package app

import (
	"encoding/json"
	"os"
	"slices"
	"sync"
	"time"
)

// The HFDL band planner. HF propagation follows the sun: a band that is full of traffic in the afternoon is silent
// at night, when the lower bands open, and the hours move with the season and the solar cycle. A receiver that
// cannot hear every HFDL frequency at once (an Airspy HF+ takes under 1 MHz, an RTL-SDR 2.4 MHz) listens to one band
// for a dwell of minutes, then chooses the next one from what each frequency gave at this hour of the day before:
// the frequencies are what is learnt, so receivers of different widths share what they learn. Every so often, and
// always while an hour has not been tried, it visits the band it knows least; with several HF receivers each takes
// a band the others do not hold.

// bandHours are the hours of the day the planner tells apart (UTC).
const bandHours = 24

// exploreEvery is how often (in dwells) a receiver visits the band of this hour it heard least recently instead of
// the best one.
const exploreEvery = 4

// learnWeight is the weight of a new dwell in a frequency's mean once it has a few: enough to follow the season, not
// so much that one quiet dwell erases a good band.
const learnWeight = 0.3

// freqStat is what one frequency gave at one hour: transmissions per minute, a running mean.
type freqStat struct {
	Mean float64   `json:"mean"`
	N    int       `json:"n"`
	Last time.Time `json:"last"`
}

// bandFile is the planner's memory on disk: by frequency in kHz, then by UTC hour; only hours with a dwell.
type bandFile struct {
	Freqs map[string]map[int]freqStat `json:"freqs"`
}

// bandPlanner chooses bands for the HF receivers and learns from what they heard. Safe for concurrent use.
type bandPlanner struct {
	mu    sync.Mutex
	stats map[int64]*[bandHours]freqStat // by frequency in Hz
	held  map[string][]int64             // the frequencies each receiver holds now
	turns map[string]int                 // dwells of each receiver
	path  string
	dirty bool
	saved time.Time
}

func newBandPlanner(path string) *bandPlanner {
	b := &bandPlanner{stats: map[int64]*[bandHours]freqStat{}, held: map[string][]int64{}, turns: map[string]int{}, path: path}
	if path == "" {
		return b
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return b
	}
	var f bandFile
	if json.Unmarshal(raw, &f) != nil {
		return b
	}
	for k, v := range f.Freqs {
		var khz float64
		if _, err := fmtSscan(k, &khz); err != nil {
			continue
		}
		var hours [bandHours]freqStat
		for h, st := range v {
			if h >= 0 && h < bandHours {
				hours[h] = st
			}
		}
		b.stats[int64(khz*1000+0.5)] = &hours
	}
	return b
}

// learn takes what a receiver heard on each frequency of its band (count of transmissions over d, ending at now).
func (b *bandPlanner) learn(count map[int64]uint64, d time.Duration, now time.Time) {
	if d < time.Minute {
		return // too short to say anything about the band
	}
	h := now.UTC().Hour()
	b.mu.Lock()
	defer b.mu.Unlock()
	for f, n := range count {
		st := b.stats[f]
		if st == nil {
			st = &[bandHours]freqStat{}
			b.stats[f] = st
		}
		s := &st[h]
		rate := float64(n) / d.Minutes()
		w := max(learnWeight, 1/float64(s.N+1))
		s.Mean += w * (rate - s.Mean)
		s.N++
		s.Last = now
	}
	b.dirty = true
}

// bandScore is what the planner expects of a band at hour h: the sum of its frequencies' means, the fewest dwells
// any of them was heard and the oldest of their visits.
func (b *bandPlanner) bandScore(band []int64, h int) (mean float64, n int, last time.Time) {
	n = -1
	for _, f := range band {
		var s freqStat
		if st := b.stats[f]; st != nil {
			s = st[h]
		}
		mean += s.Mean
		if n < 0 || s.N < n {
			n = s.N
		}
		if last.IsZero() || s.Last.Before(last) {
			last = s.Last
		}
	}
	return mean, max(n, 0), last
}

// choose returns the index of the band receiver id listens to next. bands are the frequencies of each band (as
// the receiver's plan cut them); bands that another receiver holds are left to it while there is another.
func (b *bandPlanner) choose(id string, bands [][]int64, now time.Time) int {
	if len(bands) == 0 {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	h := now.UTC().Hour()
	free := make([]int, 0, len(bands))
	for i, band := range bands {
		if !b.heldByOther(id, band) {
			free = append(free, i)
		}
	}
	if len(free) == 0 {
		for i := range bands {
			free = append(free, i)
		}
	}
	turn := b.turns[id]
	b.turns[id]++
	best := free[0]
	switch {
	case slices.ContainsFunc(free, func(i int) bool { _, n, _ := b.bandScore(bands[i], h); return n == 0 }):
		// an hour not tried on every band: the least tried first, in order after the band in hand
		bn := -1
		for k := range free {
			i := free[(k+turn)%len(free)]
			if _, n, _ := b.bandScore(bands[i], h); bn < 0 || n < bn {
				best, bn = i, n
			}
		}
	case turn%exploreEvery == exploreEvery-1:
		var oldest time.Time
		for _, i := range free {
			if _, _, last := b.bandScore(bands[i], h); oldest.IsZero() || last.Before(oldest) {
				best, oldest = i, last
			}
		}
	default:
		bm := -1.0
		for _, i := range free {
			if m, _, _ := b.bandScore(bands[i], h); m > bm {
				best, bm = i, m
			}
		}
	}
	b.held[id] = bands[best]
	return best
}

func (b *bandPlanner) heldByOther(id string, band []int64) bool {
	for other, fs := range b.held {
		if other == id {
			continue
		}
		for _, f := range band {
			if slices.Contains(fs, f) {
				return true
			}
		}
	}
	return false
}

// release forgets the band of a receiver that stopped.
func (b *bandPlanner) release(id string) {
	b.mu.Lock()
	delete(b.held, id)
	b.mu.Unlock()
}

// HourStat is what the planner learnt of one frequency at one hour, for the interface.
type HourStat struct {
	FreqHz  int64   `json:"freq_hz"`
	Hour    int     `json:"hour"`
	PerMin  float64 `json:"per_min"`
	Dwells  int     `json:"dwells"`
	LastSec int64   `json:"last,omitempty"`
}

// snapshot lists everything learnt.
func (b *bandPlanner) snapshot() []HourStat {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []HourStat
	for f, st := range b.stats {
		for h, s := range st {
			if s.N > 0 {
				out = append(out, HourStat{FreqHz: f, Hour: h, PerMin: s.Mean, Dwells: s.N, LastSec: s.Last.Unix()})
			}
		}
	}
	slices.SortFunc(out, func(a, c HourStat) int {
		if a.FreqHz != c.FreqHz {
			return int(a.FreqHz - c.FreqHz)
		}
		return a.Hour - c.Hour
	})
	return out
}

// saveEvery bounds how often the memory is written (the SD card of a small computer).
const saveEvery = time.Hour

// save writes the memory when it changed and saveEvery passed, or always with force (shutdown).
func (b *bandPlanner) save(now time.Time, force bool) error {
	b.mu.Lock()
	if b.path == "" || !b.dirty || !force && now.Sub(b.saved) < saveEvery {
		b.mu.Unlock()
		return nil
	}
	f := bandFile{Freqs: map[string]map[int]freqStat{}}
	for k, v := range b.stats {
		hours := map[int]freqStat{}
		for h, st := range v {
			if st.N > 0 {
				hours[h] = st
			}
		}
		if len(hours) > 0 {
			f.Freqs[fmtKHz(k)] = hours
		}
	}
	b.dirty, b.saved = false, now
	path := b.path
	b.mu.Unlock()
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
