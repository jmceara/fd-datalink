package engine

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-sdr/driver/iqfile"
)

// The captures on disk as the operator sees them: a list with filters, one file, all of them in a zip written as it
// is sent, and a deletion. Also ReplayCapture, which runs one capture through this decoder again (for a bench).

// FailedFile is one capture on disk.
type FailedFile struct {
	// Path is relative to the capture folder, slash-separated ("2026-12-06/20261206T120000.000Z_acars_crc_ch-131550.cf32");
	// the sidecar is the same path with .json.
	Path    string    `json:"path"`
	Time    time.Time `json:"time"`
	Mode    string    `json:"mode"`
	Reason  string    `json:"reason"`
	Channel string    `json:"channel"`
	Bytes   int64     `json:"bytes"`
}

// FailFilter selects captures; zero fields select everything. From and To bound the capture time, To excluded.
type FailFilter struct {
	Mode, Channel string
	From, To      time.Time
}

func (f FailFilter) match(x FailedFile) bool {
	return (f.Mode == "" || f.Mode == x.Mode) && (f.Channel == "" || f.Channel == x.Channel) &&
		(f.From.IsZero() || !x.Time.Before(f.From)) && (f.To.IsZero() || x.Time.Before(f.To))
}

// parseFailName reads the time, mode, reason and channel back from a capture's name.
func parseFailName(name string) (FailedFile, bool) {
	parts := strings.SplitN(strings.TrimSuffix(name, filepath.Ext(name)), "_", 4)
	if len(parts) != 4 {
		return FailedFile{}, false
	}
	t, err := time.Parse(failTimeLayout, parts[0])
	if err != nil {
		return FailedFile{}, false
	}
	reason, _, _ := strings.Cut(parts[2], ".")
	return FailedFile{Time: t, Mode: parts[1], Reason: reason, Channel: parts[3]}, true
}

// List returns the captures the filter selects, newest first. It reads the folder, never the files.
func (f *FailCap) List(flt FailFilter) []FailedFile {
	if f == nil || f.o.Dir == "" {
		return nil
	}
	f.fileMu.Lock()
	files := f.walk()
	f.fileMu.Unlock()
	var out []FailedFile
	for i := len(files) - 1; i >= 0; i-- {
		ff := files[i]
		x, ok := parseFailName(filepath.Base(ff.path))
		if !ok {
			continue
		}
		x.Path, x.Bytes = ff.rel, ff.bytes
		if flt.match(x) {
			out = append(out, x)
		}
	}
	return out
}

// ErrNotCapture means a path that is not a capture (or its sidecar) inside the capture folder.
var ErrNotCapture = errors.New("engine: not a failed-frame capture")

// Resolve maps a path from List (or its .json sidecar) to the file on disk, refusing anything outside the folder.
func (f *FailCap) Resolve(rel string) (string, error) {
	if f == nil || f.o.Dir == "" || rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) ||
		strings.Contains(rel, ":") || strings.Contains(rel, `\`) {
		return "", ErrNotCapture
	}
	ext := strings.ToLower(filepath.Ext(rel))
	if ext != failCapExt && ext != ".json" {
		return "", ErrNotCapture
	}
	p := filepath.Join(f.o.Dir, filepath.FromSlash(rel))
	r, err := filepath.Rel(f.o.Dir, p)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", ErrNotCapture
	}
	if _, ok := parseFailName(filepath.Base(p)); !ok {
		return "", ErrNotCapture
	}
	return p, nil
}

// WriteZip writes the captures the filter selects, each with its sidecar, as a zip archive to w, one file after the
// other: nothing is assembled in memory. It returns how many captures went in.
func (f *FailCap) WriteZip(ctx context.Context, w io.Writer, flt FailFilter) (int, error) {
	zw := zip.NewWriter(w)
	n := 0
	for _, x := range f.List(flt) {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		data := filepath.Join(f.o.Dir, filepath.FromSlash(x.Path))
		ok := true
		for _, p := range []string{data, iqfile.SidecarPath(data)} {
			if err := zipFile(zw, p, strings.TrimSuffix(x.Path, filepath.Ext(x.Path))+filepath.Ext(p)); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					ok = false // swept while the archive was written
					continue
				}
				return n, err
			}
		}
		if ok {
			n++
		}
	}
	return n, zw.Close()
}

func zipFile(zw *zip.Writer, path, name string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: st.ModTime()}
	dst, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}

// DeleteAll removes every capture and its sidecar and returns how many captures were removed.
func (f *FailCap) DeleteAll() (int, error) {
	if f == nil || f.o.Dir == "" {
		return 0, nil
	}
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	n := 0
	var errs []error
	for _, ff := range f.walk() {
		if err := os.Remove(ff.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		_ = os.Remove(iqfile.SidecarPath(ff.path))
		removeEmptyDir(filepath.Dir(ff.path))
		n++
	}
	f.total.Store(0)
	if len(errs) > 0 {
		f.sweepTotal()
	}
	return n, errors.Join(errs...)
}

// sweepTotal recounts the bytes held (fileMu held).
func (f *FailCap) sweepTotal() {
	var total int64
	for _, ff := range f.walk() {
		total += ff.bytes
	}
	f.total.Store(total)
}

// ReadFailedSidecar reads the sidecar of a capture: the iqfile fields are checked as the iqfile reader checks them.
func ReadFailedSidecar(raw []byte) (FailedSidecar, error) {
	var s FailedSidecar
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("engine: capture sidecar: %w", err)
	}
	if err := s.Sidecar.Validate(); err != nil {
		return s, err
	}
	if s.Format != "cf32" {
		return s, fmt.Errorf("engine: a capture is cf32, not %s", s.Format)
	}
	return s, nil
}

// ReplayResult is what this decoder made of a capture.
type ReplayResult struct {
	Decoded, Failed uint64 // transmissions that passed and that failed their check
	Messages        uint64 // messages the decoded transmissions carried
}

// ReplayCapture runs a capture (its sidecar and its cf32 samples) through this decoder, on a channel of its own,
// and reports what came out.
func ReplayCapture(side FailedSidecar, raw []byte) (ReplayResult, error) {
	var res ReplayResult
	if len(raw)%8 != 0 {
		return res, errors.New("engine: cf32 samples come in 8 bytes")
	}
	be, err := store.OpenSQLite("")
	if err != nil {
		return res, err
	}
	st, err := store.NewBuffered(be, store.BufferedConfig{})
	if err != nil {
		be.Close()
		return res, err
	}
	defer st.Close()
	e, err := New(Config{Store: st})
	if err != nil {
		return res, err
	}
	mode := message.ModeACARS
	switch side.Mode {
	case "vdl2":
		mode = message.ModeVDL2
	case "hfdl":
		mode = message.ModeHFDL
	}
	freq := side.FreqHz
	if freq == 0 {
		freq = side.CenterHz
	}
	in, err := e.Input(ChannelInfo{ID: "replay", FreqHz: freq, SampleRate: float64(side.Rate), Mode: mode})
	if err != nil {
		return res, err
	}
	iq := make([]complex64, len(raw)/8+side.Rate) // and a second of silence: every burst completes
	for i := range len(raw) / 8 {
		iq[i] = complex(math.Float32frombits(binary.LittleEndian.Uint32(raw[8*i:])), math.Float32frombits(binary.LittleEndian.Uint32(raw[8*i+4:])))
	}
	at := side.CapturedAt
	if at.IsZero() {
		at = time.Unix(0, 0)
	}
	const block = 4096
	for i := 0; i < len(iq); i += block {
		in.IQ(iq[i:min(i+block, len(iq))], at.Add(time.Duration(float64(i)/float64(side.Rate)*float64(time.Second))))
	}
	q := in.q.read(e.cfg.Now())
	res.Decoded, res.Failed, res.Messages = q.Decoded, q.Failed, e.frames.Load()
	return res, nil
}
