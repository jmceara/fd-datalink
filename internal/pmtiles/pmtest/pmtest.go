// Package pmtest writes small PMTiles archives for tests.
package pmtest

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"slices"
)

// Tile is one tile of a test archive; ID is its number along the pyramid.
type Tile struct {
	ID   uint64
	Data []byte
}

// Options shape the archive.
type Options struct {
	Type     byte // 1 mvt, 2 png, 3 jpeg, 4 webp (default png)
	Gzip     bool // compress directories and metadata
	Leaf     bool // put the entries in a leaf directory
	Metadata string
	MaxZoom  byte
}

func pack(b []byte, on bool) []byte {
	if !on {
		return b
	}
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	w.Write(b)
	w.Close()
	return out.Bytes()
}

type entry struct {
	id, off, length, run uint64
}

func directory(es []entry) []byte {
	b := binary.AppendUvarint(nil, uint64(len(es)))
	var last uint64
	for _, e := range es {
		b = binary.AppendUvarint(b, e.id-last)
		last = e.id
	}
	for _, e := range es {
		b = binary.AppendUvarint(b, e.run)
	}
	for _, e := range es {
		b = binary.AppendUvarint(b, e.length)
	}
	for i, e := range es {
		if i > 0 && e.off == es[i-1].off+es[i-1].length {
			b = binary.AppendUvarint(b, 0)
		} else {
			b = binary.AppendUvarint(b, e.off+1)
		}
	}
	return b
}

// Write makes the archive at path.
func Write(path string, tiles []Tile, o Options) error {
	if o.Type == 0 {
		o.Type = 2
	}
	slices.SortFunc(tiles, func(a, b Tile) int { return int(a.ID) - int(b.ID) })
	var data []byte
	var es []entry
	for _, t := range tiles {
		es = append(es, entry{id: t.ID, off: uint64(len(data)), length: uint64(len(t.Data)), run: 1})
		data = append(data, t.Data...)
	}
	root, leaves := pack(directory(es), o.Gzip), []byte(nil)
	if o.Leaf && len(es) > 0 {
		leaves = root
		root = pack(directory([]entry{{id: es[0].id, length: uint64(len(leaves))}}), o.Gzip)
	}
	var meta []byte
	if o.Metadata != "" {
		meta = pack([]byte(o.Metadata), o.Gzip)
	}
	h := make([]byte, 127)
	copy(h, "PMTiles\x03")
	at := uint64(len(h))
	for i, s := range [][]byte{root, meta, leaves, data} {
		binary.LittleEndian.PutUint64(h[8+16*i:], at)
		binary.LittleEndian.PutUint64(h[16+16*i:], uint64(len(s)))
		at += uint64(len(s))
	}
	h[97], h[98], h[99], h[101] = 1, 1, o.Type, o.MaxZoom
	if o.Gzip {
		h[97] = 2
	}
	return os.WriteFile(path, slices.Concat(h, root, meta, leaves, data), 0o644)
}
