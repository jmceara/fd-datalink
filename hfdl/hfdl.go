// Package hfdl turns the data segments the HFDL physical layer (hfdl/phy) delivers into what they carry: squitters,
// MPDUs and their link units, the network units inside, ACARS blocks as datalink messages and the aircraft
// reports (performance and frequency data) with their positions. It keeps the state that spans transmissions: the
// aircraft identifiers that ground stations assign at log-on (Cache) and the system table (systable.Store), both
// shared by every channel of a receiver.
//
// Layers: hfdl/frame (check sequences, MPDU), hfdl/spdu, hfdl/lpdu, hfdl/hfnpdu, hfdl/systable. The applications
// carried in ACARS (ARINC 622, MIAM, OHMA, media advisory) are read by the apps package like those of every other
// link.
package hfdl

import (
	"errors"
	"math"
	"time"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
	"github.com/jmceara/fd-datalink/hfdl/spdu"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/message"
)

// MaxReportAge is how far the time of an aircraft report may be from its reception for its position to count.
const MaxReportAge = 5 * time.Minute

// Decoder reads the data segments of one channel. It is not safe for concurrent use: one per channel.
type Decoder struct {
	table *systable.Store
	cache *Cache
}

// NewDecoder returns a decoder that names stations and frequencies from table and ties aircraft identifiers to
// addresses through cache. Either may be shared between decoders; nil means none (a private cache is made).
func NewDecoder(table *systable.Store, cache *Cache) *Decoder {
	if cache == nil {
		cache = NewCache(0)
	}
	if table == nil {
		table = systable.NewStore(nil, nil)
	}
	return &Decoder{table: table, cache: cache}
}

// Decoded is one data segment read as far as its layers go.
type Decoded struct {
	// Time and FreqKHz are the reception (from the meta given to Decode).
	Time    time.Time
	FreqKHz float64
	// Raw is the data segment as received.
	Raw []byte
	// Exactly one of SPDU and MPDU is set when the segment could be read; Err says why it could not (or why the
	// squitter is not trusted: a squitter whose check failed keeps its fields with Err set).
	SPDU *spdu.SPDU
	MPDU *frame.MPDU
	Err  error
	// Units are the LPDUs of the MPDU, in order.
	Units []Unit
	// Table is the system table in force when the segment was read (nil when there is none).
	Table *systable.Table
}

// Unit is one LPDU read as far as it goes.
type Unit struct {
	// Aircraft is the aircraft identifier the MPDU gives for this unit (sender of a downlink, addressee of an
	// uplink) and ICAO its address when known (from the unit itself or from the cache), HasICAO set.
	Aircraft uint8
	ICAO     uint32
	HasICAO  bool
	// Raw is the unit with its check sequence; OK false means the check failed and nothing else is set.
	Raw []byte
	OK  bool
	// LPDU and HFNPDU are the unit and the network unit it carried; Err says why reading stopped.
	LPDU   *lpdu.LPDU
	HFNPDU *hfnpdu.HFNPDU
	Err    error
	// ACARS is the block enveloped data carried, as a message (Mode HFDL, ICAO set when known).
	ACARS *message.Message
	// Systable is the table this unit completed, when it was the last missing part of a newer one.
	Systable *systable.Table
}

// Uplink reports whether the segment was sent by a ground station (squitters and uplink MPDUs).
func (dd *Decoded) Uplink() bool { return dd.SPDU != nil || dd.MPDU != nil && dd.MPDU.Uplink }

// Station is the ground station of the segment: sender of an uplink or a squitter, addressee of a downlink.
func (dd *Decoded) Station() (uint8, bool) {
	switch {
	case dd.SPDU != nil:
		return dd.SPDU.GS, true
	case dd.MPDU != nil:
		return dd.MPDU.GS, true
	}
	return 0, false
}

// Decode reads one data segment received on meta.FreqHz at meta.Time.
func (d *Decoder) Decode(data []byte, meta message.Meta) *Decoded {
	dd := &Decoded{Time: meta.Time, FreqKHz: meta.FreqHz / 1e3, Raw: data, Table: d.table.Table()}
	if frame.IsSPDU(data) {
		dd.SPDU, dd.Err = spdu.Parse(data)
		if dd.Err != nil && !errors.Is(dd.Err, frame.ErrFCS) {
			dd.SPDU = nil
		}
		return dd
	}
	m, err := frame.ParseMPDU(data)
	if err != nil {
		dd.Err = err
		return dd
	}
	dd.MPDU = m
	for _, l := range m.LPDUs {
		u := Unit{Aircraft: l.Aircraft, Raw: l.Data, OK: l.OK}
		if !l.OK {
			dd.Units = append(dd.Units, u)
			continue
		}
		d.unit(dd, &u, meta)
		dd.Units = append(dd.Units, u)
	}
	return dd
}

func (d *Decoder) unit(dd *Decoded, u *Unit, meta message.Meta) {
	m := dd.MPDU
	l, err := lpdu.Parse(u.Raw)
	u.LPDU, u.Err = l, err
	if l == nil {
		return
	}
	if l.HasICAO {
		u.ICAO, u.HasICAO = l.ICAO, true
		switch l.Type {
		case lpdu.LogonConfirm, lpdu.LogonResumeConfirm:
			if m.Uplink {
				d.cache.Set(m.GS, dd.FreqKHz, l.AssignedID, l.ICAO, meta.Time)
			}
		case lpdu.LogoffRequest:
			d.cache.Drop(m.GS, dd.FreqKHz, l.ICAO)
		}
	} else if a, ok := d.cache.Get(m.GS, dd.FreqKHz, u.Aircraft, meta.Time); ok {
		u.ICAO, u.HasICAO = a, true
	}
	if err != nil || l.Numbered || len(l.Payload) == 0 {
		return
	}
	h, err := hfnpdu.Parse(l.Payload)
	u.HFNPDU, u.Err = h, err
	if h == nil {
		return
	}
	switch {
	case h.Type == hfnpdu.EnvelopedData && !h.ISO8208:
		if msg, ok := message.FromBlock(h.Data, meta); ok {
			msg.Mode = message.ModeHFDL
			if m.Uplink {
				msg.Direction = message.DirUplink
			} else {
				msg.Direction = message.DirDownlink
			}
			if u.HasICAO {
				msg.ICAO = icaoText(u.ICAO)
			}
			u.ACARS = &msg
		}
	case h.Systable != nil && m.Uplink:
		t, err := d.table.Add(h.Systable)
		if err != nil {
			u.Err = err
		}
		u.Systable = t
	}
}

func icaoText(a uint32) string {
	const hex = "0123456789ABCDEF"
	b := make([]byte, 6)
	for i := 5; i >= 0; i-- {
		b[i] = hex[a&0xF]
		a >>= 4
	}
	return string(b)
}

// Fresh reports whether a report made at secs seconds of the UTC day is within MaxReportAge of t.
func Fresh(secs int, t time.Time) bool {
	t = t.UTC()
	now := t.Hour()*3600 + t.Minute()*60 + t.Second()
	d := math.Abs(float64(now - secs))
	if d > 43200 {
		d = 86400 - d
	}
	return d <= MaxReportAge.Seconds()
}
