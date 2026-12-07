package vdl2

import (
	"errors"
	"fmt"
	"time"
)

// CompressedCLNP is a CLNP data unit whose header the mobile SNDCF of the ATN replaced by a local reference (LREF
// compression): the addresses and the fixed part were agreed when the reference was set up, and only a short
// header travels. Layout of the header: one octet with the type (high four bits) and the priority, the lifetime in
// half seconds, an octet of flags, the local reference (seven bits, or fifteen with a second octet when the high
// bit of the first is set), then the data unit identifier when segmenting is permitted, and the offset and total
// length of a segment.
type CompressedCLNP struct {
	Type, Priority byte
	LifetimeMS     int
	Flags          byte
	LRef           uint16
	// Segmenting is set when the unit carries a data unit identifier (ID); Derived when it is a segment
	// (Offset, Total), More when more segments follow.
	Segmenting, Derived, More bool
	ID                        uint16
	Offset, Total             int
	Data                      []byte
	// Reassembled is the data unit this segment completed.
	Reassembled []byte
}

// isCompressedCLNP tells whether the first octet of a network unit is a compressed CLNP header: types 0 to 3 for
// whole units, 6, 7, 9 and 10 for segments.
func isCompressedCLNP(b byte) bool {
	switch b >> 4 {
	case 0, 1, 2, 3, 6, 7, 9, 10:
		return true
	}
	return false
}

var errLREFShort = errors.New("compressed CLNP header (LREF) truncated")

// parseCompressedCLNP reads a compressed header and returns the unit with its data.
func parseCompressedCLNP(p []byte) (*CompressedCLNP, error) {
	if len(p) < 4 {
		return nil, errLREFShort
	}
	c := &CompressedCLNP{Type: p[0] >> 4, Priority: p[0] & 0x0F, LifetimeMS: int(p[1]) * 500, Flags: p[2]}
	switch c.Type {
	case 6, 7, 9, 10:
		c.Derived = true
	}
	c.Segmenting = c.Type == 1 || c.Type == 3 || c.Derived
	c.More = c.Type == 7 || c.Type == 10
	c.LRef = uint16(p[3] & 0x7F)
	q := p[4:]
	if p[3]&0x80 != 0 {
		if len(q) < 1 {
			return nil, errLREFShort
		}
		c.LRef = c.LRef<<8 | uint16(q[0])
		q = q[1:]
	}
	if c.Segmenting {
		if len(q) < 2 {
			return nil, errLREFShort
		}
		c.ID = uint16(q[0])<<8 | uint16(q[1])
		q = q[2:]
	}
	if c.Derived {
		if len(q) < 4 {
			return nil, errLREFShort
		}
		c.Offset, c.Total = int(q[0])<<8|int(q[1]), int(q[2])<<8|int(q[3])
		q = q[4:]
		if len(q) == 0 || c.Offset+len(q) > c.Total {
			return nil, fmt.Errorf("compressed CLNP segment: offset %d + %d octets beyond the total %d", c.Offset, len(q), c.Total)
		}
	}
	c.Data = q
	return c, nil
}

// lrefSegment places a segment of a compressed unit; it returns the data unit when the last segment arrived and
// every octet before it is there.
func (u *upper) lrefSegment(key string, c *CompressedCLNP, now time.Time) ([]byte, bool) {
	if c.Total > reassemblyBytes {
		return nil, false
	}
	p := u.clnp[key]
	if p == nil {
		expire(u.clnp, now)
		p = &part{data: make([]byte, c.Total), have: make([]bool, c.Total), total: -1}
		u.clnp[key] = p
	}
	p.last = now
	if c.Offset+len(c.Data) > len(p.data) {
		delete(u.clnp, key)
		return nil, false
	}
	copy(p.data[c.Offset:], c.Data)
	for i := range c.Data {
		p.have[c.Offset+i] = true
	}
	if !c.More {
		p.total = c.Offset + len(c.Data)
	}
	if p.total < 0 {
		return nil, false
	}
	for _, h := range p.have[:p.total] {
		if !h {
			return nil, false
		}
	}
	delete(u.clnp, key)
	return p.data[:p.total], true
}

// compressed reads a unit with a compressed header and the transport units it carries.
func (u *upper) compressed(pk *Packet, p []byte, f ends, src, dst string, now time.Time) error {
	c, err := parseCompressedCLNP(p)
	if err != nil {
		return err
	}
	pk.LREF = c
	data := c.Data
	route := fmt.Sprintf("%s>%s/lref%04X", src, dst, c.LRef)
	if c.Derived {
		whole, ok := u.lrefSegment(fmt.Sprintf("%s/%d", route, c.ID), c, now)
		if !ok {
			pk.Note = "compressed CLNP segment; the data unit is not complete yet"
			return nil
		}
		c.Reassembled, data = whole, whole
	}
	if len(data) > 0 && data[0] == 0x85 {
		// IDRP travels in CLNP data units: the routers of the aircraft and the ground exchange routes.
		pk.IDRP, err = parseIDRP(data)
		return err
	}
	t, err := parseTPDUs(data)
	pk.TPDUs = t
	u.applications(pk, route, f, now)
	return err
}
