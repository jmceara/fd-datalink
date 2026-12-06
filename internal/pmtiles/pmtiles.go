// Package pmtiles reads raster tiles from a PMTiles version 3 archive (one file holding a whole tile pyramid), written
// from the public specification of the format. It keeps no file open: the header and the root directory stay in
// memory and each tile opens the file, so the archive can be replaced while the program runs.
package pmtiles

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	headerLen = 127
	maxDir    = 16 << 20 // largest directory or metadata accepted, compressed or not
	maxTile   = 1 << 20
	maxDepth  = 4

	compressNone = 1
	compressGzip = 2
)

var (
	// ErrNotFound says the archive has no such tile.
	ErrNotFound = errors.New("pmtiles: no such tile")
	// ErrFormat says the file is not an archive this reader can serve.
	ErrFormat = errors.New("pmtiles: not a PMTiles v3 archive")
	// ErrVector says the archive holds vector tiles, which a raster map cannot draw.
	ErrVector = errors.New("pmtiles: the archive holds vector tiles; only png, jpeg or webp tiles can be shown")
)

var tileTypes = map[byte]string{2: "image/png", 3: "image/jpeg", 4: "image/webp"}

type entry struct {
	id     uint64
	offset uint64
	length uint32
	run    uint32 // tiles in a row with this content; 0: a leaf directory
}

// Archive is an opened archive.
type Archive struct {
	// ContentType of every tile.
	ContentType      string
	MinZoom, MaxZoom int
	// Attribution of the data, as plain text, "" when the archive states none.
	Attribution string

	path           string
	size           int64
	mod            time.Time
	root           []entry
	leaves, data   uint64
	internal, tile byte
}

// Open reads the header, the root directory and the attribution of the archive.
func Open(path string) (*Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	h := make([]byte, headerLen)
	if _, err := f.ReadAt(h, 0); err != nil || string(h[:7]) != "PMTiles" || h[7] != 3 {
		return nil, ErrFormat
	}
	u := func(at int) uint64 { return binary.LittleEndian.Uint64(h[at:]) }
	a := &Archive{
		path: path, size: st.Size(), mod: st.ModTime(),
		leaves: u(40), data: u(56),
		internal: h[97], tile: h[98],
		MinZoom: int(h[100]), MaxZoom: int(h[101]),
	}
	if h[99] == 1 {
		return nil, ErrVector
	}
	if a.ContentType = tileTypes[h[99]]; a.ContentType == "" {
		return nil, fmt.Errorf("%w: unknown tile type %d", ErrFormat, h[99])
	}
	if a.tile > compressGzip || a.internal != compressNone && a.internal != compressGzip {
		return nil, fmt.Errorf("%w: only gzip or no compression is supported", ErrFormat)
	}
	if a.root, err = a.directory(f, u(8), u(16)); err != nil {
		return nil, err
	}
	if n := u(32); n > 0 {
		if raw, err := a.section(f, u(24), n, a.internal); err == nil {
			var meta struct {
				Attribution string `json:"attribution"`
			}
			if json.Unmarshal(raw, &meta) == nil {
				a.Attribution = plain(meta.Attribution)
			}
		}
	}
	return a, nil
}

// Changed reports whether the file is no longer the one that was opened.
func (a *Archive) Changed() bool {
	st, err := os.Stat(a.path)
	return err != nil || st.Size() != a.size || !st.ModTime().Equal(a.mod)
}

// Path is the file the archive was opened from.
func (a *Archive) Path() string { return a.path }

// Tile returns the image of one tile.
func (a *Archive) Tile(z, x, y int) ([]byte, error) {
	if z < a.MinZoom || z > a.MaxZoom || z > 26 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		return nil, ErrNotFound
	}
	f, err := os.Open(a.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	id, dir := tileID(z, uint64(x), uint64(y)), a.root
	for range maxDepth {
		i := sort.Search(len(dir), func(i int) bool { return dir[i].id > id }) - 1
		if i < 0 {
			return nil, ErrNotFound
		}
		e := dir[i]
		if e.run == 0 {
			if dir, err = a.directory(f, a.leaves+e.offset, uint64(e.length)); err != nil {
				return nil, err
			}
			continue
		}
		if id >= e.id+uint64(e.run) {
			return nil, ErrNotFound
		}
		if e.length > maxTile {
			return nil, fmt.Errorf("%w: a tile of %d bytes", ErrFormat, e.length)
		}
		return a.section(f, a.data+e.offset, uint64(e.length), a.tile)
	}
	return nil, fmt.Errorf("%w: directories nested too deep", ErrFormat)
}

// section reads n bytes at off and undoes their compression.
func (a *Archive) section(f *os.File, off, n uint64, compression byte) ([]byte, error) {
	if n > maxDir || off > uint64(a.size) || n > uint64(a.size)-off {
		return nil, fmt.Errorf("%w: a section outside the file", ErrFormat)
	}
	b := make([]byte, n)
	if _, err := f.ReadAt(b, int64(off)); err != nil {
		return nil, err
	}
	if compression != compressGzip {
		return b, nil
	}
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	out, err := io.ReadAll(io.LimitReader(z, maxDir+1))
	if err != nil || len(out) > maxDir {
		return nil, fmt.Errorf("%w: a bad compressed section", ErrFormat)
	}
	return out, nil
}

// directory decodes one directory: the count, then a column each of tile id steps, run lengths, lengths and offsets,
// all varints.
func (a *Archive) directory(f *os.File, off, n uint64) ([]entry, error) {
	b, err := a.section(f, off, n, a.internal)
	if err != nil {
		return nil, err
	}
	bad := false
	next := func() uint64 {
		v, k := binary.Uvarint(b)
		if k <= 0 {
			bad, b = true, nil
			return 0
		}
		b = b[k:]
		return v
	}
	count := next()
	if bad || count > uint64(len(b))/4 {
		return nil, fmt.Errorf("%w: a bad directory", ErrFormat)
	}
	d := make([]entry, count)
	var id uint64
	for i := range d {
		id += next()
		d[i].id = id
	}
	for i := range d {
		d[i].run = uint32(next())
	}
	for i := range d {
		d[i].length = uint32(next())
	}
	for i := range d {
		switch v := next(); {
		case v == 0 && i > 0: // right after the one before
			d[i].offset = d[i-1].offset + uint64(d[i-1].length)
		case v > 0:
			d[i].offset = v - 1
		default:
			bad = true
		}
	}
	if bad {
		return nil, fmt.Errorf("%w: a bad directory", ErrFormat)
	}
	return d, nil
}

// tileID numbers the tiles of all zooms: those of the lower zooms first, then along a Hilbert curve.
func tileID(z int, x, y uint64) uint64 {
	id := (uint64(1)<<(2*z) - 1) / 3
	if z == 0 {
		return id
	}
	for s := uint64(1) << (z - 1); s > 0; s >>= 1 {
		var rx, ry uint64
		if x&s != 0 {
			rx = 1
		}
		if y&s != 0 {
			ry = 1
		}
		id += s * s * ((3 * rx) ^ ry)
		if ry == 0 {
			if rx == 1 { // only the bits below s matter from here on
				x, y = s-1-x, s-1-y
			}
			x, y = y, x
		}
	}
	return id
}

// plain drops the markup of an attribution (archives often carry links).
func plain(s string) string {
	var b strings.Builder
	tag := false
	for _, r := range s {
		switch {
		case r == '<':
			tag = true
		case r == '>':
			tag = false
		case !tag:
			b.WriteRune(r)
		}
	}
	out := strings.NewReplacer("&copy;", "©", "&amp;", "&").Replace(strings.TrimSpace(b.String()))
	if r := []rune(out); len(r) > 200 {
		out = string(r[:200])
	}
	return out
}
