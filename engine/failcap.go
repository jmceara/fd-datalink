package engine

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/iqfile"
)

// Failed-frame capture: the samples of every transmission that synchronised and then failed its check (the block
// check of ACARS, Reed-Solomon or the frame check of VDL mode 2, the frame check of HFDL) are written to disk, so a
// station collects the hard cases by itself, with nobody watching. Each capture is an IQ file (.cf32, interleaved
// little-endian float32 I and Q) with a JSON sidecar in the fd-sdr iqfile format, plus what the receiver knew of it
// (mode, channel, reason, level), so it replays through the iqfile driver and the bench without conversion.
//
// The demodulator never waits for the disk: a capture is handed to a bounded queue and dropped (and counted) when
// the queue is full. The disk is bounded too: a free-space floor stops new files, and a sweep keeps the folder under
// the byte budget and the age limit, oldest first.

// FailCapOptions configures NewFailCap.
type FailCapOptions struct {
	// Dir is where the captures go, one folder per UTC day; "" means the capture can never be switched on.
	Dir string
	// MinFreeMB stops writing when the disk has less free space (default 200).
	MinFreeMB int64
	// Queue is how many captures may wait for the disk (default 16).
	Queue int
	// SweepEvery is the period of the retention sweep (default 10 min).
	SweepEvery time.Duration
	// FreeMB measures the free space of the disk holding Dir (default store.FreeDiskMB).
	FreeMB func(dir string) (int64, error)
	Now    func() time.Time
	Logf   func(string, ...any)
	// OnFile is told each capture written (tests).
	OnFile func(path string)
}

// FailCapStats are the counters of the capture.
type FailCapStats struct {
	Enabled bool `json:"enabled"`
	// Files and Bytes were written since start; Kept is what the folder holds now (bytes of samples).
	Files uint64 `json:"files"`
	Bytes uint64 `json:"bytes"`
	Kept  int64  `json:"kept_bytes"`
	// Dropped counts captures lost to a full queue, Skipped those not written (disk low, write error).
	Dropped uint64 `json:"dropped"`
	Skipped uint64 `json:"skipped"`
	DiskLow bool   `json:"disk_low,omitempty"`
}

// FailedFrame is one transmission that failed its check, with the samples around it.
type FailedFrame struct {
	Mode    message.Mode
	Channel string
	// FreqHz is the channel's listed frequency, CenterHz the frequency at the centre of the samples (they differ on
	// HFDL, whose baseband sits on the carrier).
	FreqHz   int64
	CenterHz int64
	Rate     float64
	Time     time.Time
	// Reason names the check that failed: crc, parity (ACARS), rs, fcs (VDL mode 2), fcs (HFDL).
	Reason string
	// LevelDB is the signal level in dB of full scale, SNRdB its ratio to the noise floor; valid when Has… is set.
	LevelDB, SNRdB   float64
	HasLevel, HasSNR bool
	FreqErrorHz      float64
	HasFreq          bool
	Text             string // what was read, unverified, when the demodulator has it
	IQ               []complex64
}

// FailedSidecar is the JSON next to a capture: the iqfile sidecar and what the receiver knew of the transmission.
type FailedSidecar struct {
	iqfile.Sidecar
	Mode        string   `json:"mode"`
	Channel     string   `json:"channel"`
	FreqHz      int64    `json:"freq_hz"`
	Reason      string   `json:"reason"`
	LevelDB     *float64 `json:"level_db,omitempty"`
	SNRdB       *float64 `json:"snr_db,omitempty"`
	FreqErrorHz *float64 `json:"freq_error_hz,omitempty"`
	Text        string   `json:"text,omitempty"`
}

// FailCap writes the failed frames to disk. Safe for concurrent use; a nil *FailCap captures nothing.
type FailCap struct {
	o FailCapOptions

	enabled  atomic.Bool
	modes    atomic.Uint32 // bit per message.Mode
	maxBytes atomic.Int64
	maxAge   atomic.Int64 // nanoseconds

	queue chan *FailedFrame
	kick  chan struct{}

	files, bytes, dropped, skipped atomic.Uint64
	diskLow                        atomic.Bool
	total                          atomic.Int64 // bytes of samples in Dir after the last sweep plus those written since

	// fileMu keeps a write, a sweep and a deletion apart.
	fileMu sync.Mutex
	// taken counts the frames Offer accepted. Tests: hold runs before each write (holds the writer to fill the
	// queue), processed after each queued frame, swept after each sweep a smaller limit asked for.
	taken     atomic.Uint64
	hold      func()
	processed func()
	swept     func()

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Defaults of the failed-frame capture.
const (
	DefaultFailCapMaxBytes = 256 << 20
	DefaultFailCapMaxAge   = 14 * 24 * time.Hour
	failCapExt             = ".cf32"
)

// NewFailCap returns a capture, off until Configure; call Start.
func NewFailCap(o FailCapOptions) *FailCap {
	if o.MinFreeMB <= 0 {
		o.MinFreeMB = 200
	}
	if o.Queue <= 0 {
		o.Queue = 16
	}
	if o.SweepEvery <= 0 {
		o.SweepEvery = 10 * time.Minute
	}
	if o.FreeMB == nil {
		o.FreeMB = func(dir string) (int64, error) { return store.FreeDiskMB(filepath.Join(dir, "x")) }
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	f := &FailCap{o: o, queue: make(chan *FailedFrame, o.Queue), kick: make(chan struct{}, 1)}
	f.maxBytes.Store(DefaultFailCapMaxBytes)
	f.maxAge.Store(int64(DefaultFailCapMaxAge))
	return f
}

// Dir is the folder of the captures.
func (f *FailCap) Dir() string {
	if f == nil {
		return ""
	}
	return f.o.Dir
}

// Configure switches the capture on or off, chooses the modes (none = every mode) and sets the disk budget and the
// age limit (≤ 0 keeps the defaults). A smaller budget or age is applied by a sweep at once.
func (f *FailCap) Configure(on bool, maxBytes int64, maxAge time.Duration, modes ...message.Mode) {
	if f == nil {
		return
	}
	if maxBytes <= 0 {
		maxBytes = DefaultFailCapMaxBytes
	}
	if maxAge <= 0 {
		maxAge = DefaultFailCapMaxAge
	}
	var bits uint32
	for _, m := range modes {
		bits |= 1 << modeBit(m)
	}
	if bits == 0 {
		bits = 1<<modeBit(message.ModeACARS) | 1<<modeBit(message.ModeVDL2) | 1<<modeBit(message.ModeHFDL)
	}
	f.modes.Store(bits)
	oldB, oldA := f.maxBytes.Swap(maxBytes), f.maxAge.Swap(int64(maxAge))
	f.enabled.Store(on && f.o.Dir != "")
	if maxBytes < oldB || int64(maxAge) < oldA {
		select {
		case f.kick <- struct{}{}:
		default:
		}
	}
}

// modeBit is the bit of a mode; ACARS for any value that is not VDL mode 2 or HFDL (as ChannelInfo.Mode says).
func modeBit(m message.Mode) uint {
	switch m {
	case message.ModeVDL2, message.ModeHFDL:
		return uint(m)
	}
	return uint(message.ModeACARS)
}

// Wants reports whether failed frames of the mode are being captured. It is cheap: the demodulators ask per block.
func (f *FailCap) Wants(m message.Mode) bool {
	return f != nil && f.enabled.Load() && f.modes.Load()&(1<<modeBit(m)) != 0
}

// Offer hands a failed frame to the writer without blocking; the frame and its samples belong to the capture from
// now on. It reports false when the frame was not taken (the capture is off for its mode, or the queue is full).
func (f *FailCap) Offer(fr *FailedFrame) bool {
	if !f.Wants(fr.Mode) || len(fr.IQ) == 0 {
		return false
	}
	select {
	case f.queue <- fr:
		f.taken.Add(1)
		return true
	default:
		f.dropped.Add(1)
		return false
	}
}

// Stats returns the counters.
func (f *FailCap) Stats() FailCapStats {
	if f == nil {
		return FailCapStats{}
	}
	return FailCapStats{Enabled: f.enabled.Load(), Files: f.files.Load(), Bytes: f.bytes.Load(), Kept: f.total.Load(),
		Dropped: f.dropped.Load(), Skipped: f.skipped.Load(), DiskLow: f.diskLow.Load()}
}

// Start runs the writer and the retention sweep until ctx ends or Close.
func (f *FailCap) Start(ctx context.Context) {
	if f == nil {
		return
	}
	ctx, f.cancel = context.WithCancel(ctx)
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		defer func() {
			if p := recover(); p != nil {
				f.o.Logf("failed-frame capture stopped: %v", p)
			}
		}()
		t := time.NewTicker(f.o.SweepEvery)
		defer t.Stop()
		f.sweep()
		for {
			select {
			case <-ctx.Done():
				return
			case fr := <-f.queue:
				if f.hold != nil {
					f.hold()
				}
				f.write(fr)
				if f.total.Load() > f.maxBytes.Load() {
					f.sweep()
				}
				if f.processed != nil {
					f.processed()
				}
			case <-t.C:
				f.sweep()
			case <-f.kick:
				f.sweep()
				if f.swept != nil {
					f.swept()
				}
			}
		}
	}()
}

// Close stops the writer; captures still queued are dropped.
func (f *FailCap) Close() {
	if f == nil || f.cancel == nil {
		return
	}
	f.cancel()
	f.wg.Wait()
}

func (f *FailCap) write(fr *FailedFrame) {
	if !f.Wants(fr.Mode) {
		return // switched off while it waited
	}
	if free, err := f.o.FreeMB(f.o.Dir); err == nil {
		low := free < f.o.MinFreeMB
		f.diskLow.Store(low)
		if low {
			f.skipped.Add(1)
			return
		}
	}
	f.fileMu.Lock()
	path, n, err := f.writeFile(fr)
	f.fileMu.Unlock()
	if err != nil {
		f.skipped.Add(1)
		f.o.Logf("failed-frame capture of %s: %v", fr.Channel, err)
		return
	}
	f.files.Add(1)
	f.bytes.Add(uint64(n))
	f.total.Add(n)
	if f.o.OnFile != nil {
		f.o.OnFile(path)
	}
}

// failName is the base name of a capture: time first (names sort by time), then the mode and the reason (with
// ".n" when another capture of the same channel took the name in the same millisecond), then the channel (which may
// hold underscores).
func failName(fr *FailedFrame, n int) string {
	reason := strings.ReplaceAll(safeName(fr.Reason), "_", "-")
	if n > 0 {
		reason += fmt.Sprintf(".%d", n)
	}
	return fr.Time.UTC().Format(failTimeLayout) + "_" + fr.Mode.String() + "_" + reason + "_" + safeName(fr.Channel)
}

const failTimeLayout = "20060102T150405.000Z"

// safeName keeps letters, digits, '-' and '_' of a name.
func safeName(s string) string {
	b := []byte(s)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			b[i] = '-'
		}
	}
	if len(b) == 0 {
		return "x"
	}
	return string(b)
}

func (f *FailCap) writeFile(fr *FailedFrame) (string, int64, error) {
	at := fr.Time.UTC()
	if at.IsZero() {
		at = f.o.Now().UTC()
		fr.Time = at
	}
	day := filepath.Join(f.o.Dir, at.Format("2006-01-02"))
	if err := os.MkdirAll(day, 0o755); err != nil {
		return "", 0, err
	}
	path := filepath.Join(day, failName(fr, 0)+failCapExt)
	for i := 1; i < 100; i++ {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			break
		}
		path = filepath.Join(day, failName(fr, i)+failCapExt)
	}
	raw := make([]byte, 8*len(fr.IQ))
	var power float64
	for i, x := range fr.IQ {
		binary.LittleEndian.PutUint32(raw[8*i:], math.Float32bits(real(x)))
		binary.LittleEndian.PutUint32(raw[8*i+4:], math.Float32bits(imag(x)))
		power += float64(real(x)*real(x) + imag(x)*imag(x))
	}
	rate := int(math.Round(fr.Rate))
	side := iqfile.Sidecar{CenterHz: fr.CenterHz, Rate: rate, CapturedAt: at, Source: fr.Channel}
	w, err := iqfile.Create(path, side)
	if err != nil {
		return "", 0, err
	}
	_, werr := w.Write(&driver.Block{Format: driver.FormatCF32, Samples: raw, Center: fr.CenterHz, Rate: rate}, -1)
	if err := errors.Join(werr, w.Close()); err != nil {
		_ = os.Remove(path)
		_ = os.Remove(iqfile.SidecarPath(path))
		return "", 0, err
	}
	side.Format, side.Samples = "cf32", int64(len(fr.IQ))
	ext := FailedSidecar{Sidecar: side, Mode: fr.Mode.String(), Channel: fr.Channel, FreqHz: fr.FreqHz, Reason: fr.Reason, Text: fr.Text}
	if !fr.HasLevel && len(fr.IQ) > 0 {
		fr.LevelDB, fr.HasLevel = 10*math.Log10(power/float64(len(fr.IQ))+1e-20), true
	}
	ext.LevelDB = finite(fr.LevelDB, fr.HasLevel)
	ext.SNRdB = finite(fr.SNRdB, fr.HasSNR)
	ext.FreqErrorHz = finite(fr.FreqErrorHz, fr.HasFreq)
	if err := writeJSONFile(iqfile.SidecarPath(path), ext); err != nil {
		_ = os.Remove(path)
		_ = os.Remove(iqfile.SidecarPath(path))
		return "", 0, err
	}
	return path, int64(len(raw)), nil
}

// finite is v rounded to a tenth, or nil when it is not known or not a finite number (a noise floor of silence).
func finite(v float64, known bool) *float64 {
	if !known || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	v = math.Round(v*10) / 10
	return &v
}

// writeJSONFile writes v atomically (temporary file and rename).
func writeJSONFile(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// failFile is one capture found on disk.
type failFile struct {
	path  string
	rel   string
	at    time.Time
	bytes int64
}

// walk lists the captures on disk, oldest first.
func (f *FailCap) walk() []failFile {
	var out []failFile
	_ = filepath.WalkDir(f.o.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == f.o.Dir {
				return filepath.SkipAll
			}
			return nil
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(d.Name()), failCapExt) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(f.o.Dir, p)
		if err != nil {
			return nil
		}
		ff := failFile{path: p, rel: filepath.ToSlash(rel), bytes: info.Size(), at: info.ModTime().UTC()}
		if t, err := time.Parse(failTimeLayout, strings.SplitN(d.Name(), "_", 2)[0]); err == nil {
			ff.at = t
		}
		out = append(out, ff)
		return nil
	})
	slices.SortFunc(out, func(a, b failFile) int { return a.at.Compare(b.at) })
	return out
}

// sweep removes the captures older than the age limit, then the oldest until the folder fits the budget.
func (f *FailCap) sweep() {
	if f.o.Dir == "" {
		return
	}
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	files := f.walk()
	var total int64
	for _, ff := range files {
		total += ff.bytes
	}
	cut := f.o.Now().Add(-time.Duration(f.maxAge.Load()))
	budget := f.maxBytes.Load()
	for _, ff := range files {
		if !ff.at.Before(cut) && total <= budget {
			break
		}
		if err := os.Remove(ff.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		_ = os.Remove(iqfile.SidecarPath(ff.path))
		total -= ff.bytes
		removeEmptyDir(filepath.Dir(ff.path)) // the day folder, once empty
	}
	f.total.Store(total)
}
