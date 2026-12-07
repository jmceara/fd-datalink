// Package miam reads MIAM (Media Independent Aircraft Messaging, ARINC 841)
// frames carried in ACARS text: the single transfer frame, the CORE PDU of
// versions 1 and 2 (data, acknowledgement, link offer and request), the
// base-85 text encoding, the deflate compression and the CRC of the data.
// The file transfer frames (request, accept, segment, abort, pause and
// resume) are read field by field; their segments are not joined.
//
// The field layout was read from the libacars project (MIT, Copyright (c)
// 2018-2026 Tomasz Lemiech), files miam.c and miam-core.c; see
// THIRD_PARTY_NOTICES.md.
package miam

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"io"
)

// Frame identifies the kind of MIAM frame (first character of the text).
type Frame byte

// Frame kinds.
const (
	FrameSingleTransfer Frame = 'T'
	FrameFileRequest    Frame = 'F'
	FrameFileAccept     Frame = 'K'
	FrameFileSegment    Frame = 'S'
	FrameFileAbort      Frame = 'A'
	FrameXoff           Frame = 'Y'
	FrameXon            Frame = 'X'
)

// Name returns the English name of the frame kind.
func (f Frame) Name() string {
	switch f {
	case FrameSingleTransfer:
		return "Single Transfer"
	case FrameFileRequest:
		return "File Transfer Request"
	case FrameFileAccept:
		return "File Transfer Accept"
	case FrameFileSegment:
		return "File Segment"
	case FrameFileAbort:
		return "File Transfer Abort"
	case FrameXoff:
		return "XOFF Indication"
	case FrameXon:
		return "XON Indication"
	}
	return "Unknown"
}

// PDU types of the CORE protocol.
const (
	PDUData = 0
	PDUAck  = 1
	PDUALO  = 2 // link offer
	PDUALR  = 3 // link request
)

// Message is a decoded MIAM frame.
type Message struct {
	Frame Frame
	// Core is set for a single transfer frame whose CORE PDU could be read,
	// and for a file segment that starts with a CORE header.
	Core *Core
	// File is set for the file transfer frames.
	File *File
}

// Core is a CORE PDU.
type Core struct {
	Version int
	Type    int
	// Errors lists what went wrong, empty when the PDU is whole and its CRC
	// matched.
	Errors []string
	// AircraftID is the 7-character aircraft identifier (data, ack, ALO, ALR
	// of version 1; ALO and ALR of version 2).
	AircraftID string
	// PDULen is the length announced in the header.
	PDULen int
	// MsgNum and AckRequested are set for data PDUs; AckNum and AckResult
	// for acknowledgements (AckResult: "ack", "nack", "time_expiry",
	// "peer_abort", "local_abort").
	MsgNum       int
	AckRequested bool
	AckNum       int
	AckResult    string
	// Compression is "none" or "deflate"; AppType the 4-bit application type
	// and AppID the application identifier (for ACARS applications, the ACARS
	// label).
	Compression string
	AppType     int
	AppID       string
	// Data is the (decompressed) payload of a data PDU; CRCOK tells whether
	// the CRC of the header matched it.
	Data  []byte
	CRCOK bool
	// ALO/ALR: supported or selected compressions and networks.
	Compressions []string
	Networks     []string
}

// maxInflated bounds the decompressed size of a payload.
const maxInflated = 64 << 10

var networkNames = []string{"ACARS", "IP Middleware", "TCP/IP", "Satcom Data 3", "UDP"}

// Parse reads a MIAM frame from the text of an ACARS message. The second
// result is false when the text is not a MIAM frame.
func Parse(text string) (Message, bool) {
	if text == "" {
		return Message{}, false
	}
	f := Frame(text[0])
	switch f {
	case FrameSingleTransfer, FrameFileRequest, FrameFileAccept, FrameFileSegment, FrameFileAbort, FrameXoff, FrameXon:
	default:
		return Message{}, false
	}
	m := Message{Frame: f}
	if f == FrameSingleTransfer {
		c, ok := ParseCore(text[1:])
		if !ok {
			return Message{}, false
		}
		m.Core = &c
		return m, true
	}
	x, c, ok := parseFile(f, text[1:])
	if !ok {
		return Message{}, false
	}
	m.File, m.Core = &x, c
	return m, true
}

// ParseCore reads a CORE PDU: two padding digits, the header in base 85, a
// "|" and the body (base 85, or plain text when the body padding is "-").
func ParseCore(txt string) (Core, bool) {
	if len(txt) < 3 {
		return Core{}, false
	}
	bpad, hpad := txt[0], txt[1]
	if !((bpad >= '0' && bpad <= '3') || bpad == '-' || bpad == '.') || hpad < '0' || hpad > '3' {
		return Core{}, false
	}
	txt = txt[2:]
	bar := bytes.IndexByte([]byte(txt), '|')
	if bar <= 0 {
		return Core{}, false
	}
	hdr, ok := base85(txt[:bar])
	hp := int(hpad - '0')
	if !ok || len(hdr) < hp || len(hdr) == 0 {
		return Core{}, false
	}
	var body []byte
	if rest := txt[bar+1:]; rest != "" {
		switch {
		case bpad >= '0' && bpad <= '3':
			b, _ := base85(rest)
			if n := int(bpad - '0'); len(b) >= n {
				b = b[:len(b)-n]
			}
			body = b
		case bpad == '-':
			body = []byte(rest)
		}
	}
	hdr = hdr[:len(hdr)-hp]
	if len(hdr) == 0 {
		return Core{}, false
	}
	c := Core{Version: int(hdr[0] & 0xf), Type: int(hdr[0] >> 4 & 0xf)}
	if c.Version != 1 && c.Version != 2 {
		c.Errors = append(c.Errors, "unsupported MIAM version")
		return c, true
	}
	switch c.Type {
	case PDUData:
		c.parseData(hdr, body)
	case PDUAck:
		c.parseAck(hdr)
	case PDUALO, PDUALR:
		c.parseLink(hdr)
	default:
		c.Errors = append(c.Errors, "unknown PDU type")
	}
	return c, true
}

func (c *Core) parseLink(h []byte) {
	if len(h) < 13 {
		c.Errors = append(c.Errors, "header truncated")
		return
	}
	c.PDULen = int(h[1])<<16 | int(h[2])<<8 | int(h[3])
	c.AircraftID = ascii(h[4:11])
	if h[11]&1 != 0 {
		c.Compressions = append(c.Compressions, "deflate")
	}
	for i, n := range networkNames {
		if h[12]&(1<<uint(i)) != 0 {
			c.Networks = append(c.Networks, n)
		}
	}
}

func (c *Core) parseAck(h []byte) {
	need := 20
	if c.Version == 2 {
		need = 7
	}
	if len(h) < need {
		c.Errors = append(c.Errors, "header truncated")
		return
	}
	if c.Version == 1 {
		c.PDULen = int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		c.AircraftID = ascii(h[4:11])
		c.AckNum = int(h[11]>>1) & 0x7f
		c.AckResult = ackResults(int(h[12] >> 4 & 0xf))
		return
	}
	c.AckNum = int(h[1]>>1) & 0x7f
	c.AckResult = ackResults(int(h[2] >> 4 & 0xf))
}

func ackResults(v int) string {
	names := []string{"ack", "nack", "time_expiry", "peer_abort", "local_abort"}
	if v < len(names) {
		return names[v]
	}
	return "unknown"
}

func (c *Core) parseData(h, body []byte) {
	off := 1
	need := 20
	if c.Version == 2 {
		need = 7
	} else {
		if len(h) < need {
			c.Errors = append(c.Errors, "header truncated")
			return
		}
		c.PDULen = int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		c.AircraftID = ascii(h[4:11])
		off = 11
	}
	if len(h) < need {
		c.Errors = append(c.Errors, "header truncated")
		return
	}
	c.MsgNum = int(h[off]>>1) & 0x7f
	c.AckRequested = h[off]&1 == 1
	comp := (int(h[off+1])<<2 | int(h[off+2]>>6&3)) & 7
	c.AppType = int(h[off+2] & 0xf)
	off += 3
	var idLen int
	switch {
	case c.AppType == 0:
		idLen = 2
	case c.AppType == 1:
		idLen = 4
	case c.AppType == 2 || c.AppType == 3:
		idLen = 6
	case c.Version == 2 && c.AppType&8 != 0 && c.AppType != 0xd:
		idLen = c.AppType&7 + 1
	default:
		c.Errors = append(c.Errors, "unknown application type")
		return
	}
	crcLen := 4
	if c.Version == 2 {
		crcLen = 2
	}
	if len(h) < off+idLen+crcLen {
		c.Errors = append(c.Errors, "header truncated")
		return
	}
	c.AppID = ascii(h[off : off+idLen])
	off += idLen
	var crc uint32
	for _, b := range h[off : off+crcLen] {
		crc = crc<<8 | uint32(b)
	}
	if c.Version == 1 && c.PDULen > len(h)+len(body) {
		c.Errors = append(c.Errors, "message truncated")
	}
	switch comp {
	case 0:
		c.Compression = "none"
		c.Data = body
	case 1:
		c.Compression = "deflate"
		d, err := inflate(body)
		c.Data = d
		if err != nil {
			c.Errors = append(c.Errors, "decompression failed")
		}
	default:
		c.Compression = "unsupported"
		c.Errors = append(c.Errors, "unsupported compression")
		return
	}
	if len(body) == 0 {
		return
	}
	if c.Version == 1 {
		c.CRCOK = crc32Arinc665(c.Data) == crc
	} else {
		c.CRCOK = crc16Ccitt(c.Data) == uint16(crc)
	}
	if !c.CRCOK {
		c.Errors = append(c.Errors, "CRC check failed")
	}
}

// inflate decompresses a zlib or raw deflate stream, at most maxInflated bytes.
func inflate(b []byte) ([]byte, error) {
	if zr, err := zlib.NewReader(bytes.NewReader(b)); err == nil {
		out, err := io.ReadAll(io.LimitReader(zr, maxInflated))
		if err == nil || len(out) > 0 && !errors.Is(err, io.ErrUnexpectedEOF) {
			return out, err
		}
	}
	return io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(b)), maxInflated))
}

func ascii(b []byte) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c > 0x20 && c < 0x7f {
			out = append(out, c)
		}
	}
	return string(out)
}

// base85 decodes the Adobe-style ASCII85 used by MIAM: groups of five
// characters from "!" make a 32-bit word, "z" is a zero word; a trailing
// partial group is ignored.
func base85(s string) ([]byte, bool) {
	out := make([]byte, 0, len(s)/5*4+4)
	for i := 0; i < len(s); {
		if s[i] == 'z' {
			out = append(out, 0, 0, 0, 0)
			i++
			continue
		}
		if len(s)-i < 5 {
			break
		}
		var v uint32
		for j := 0; j < 5; j++ {
			c := s[i+j]
			if c < '!' || c > 'u' {
				return out, false
			}
			v = v*85 + uint32(c-'!')
		}
		out = append(out, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
		i += 5
	}
	return out, true
}

// crc16Ccitt is CRC-16/CCITT-FALSE (poly 0x1021, init 0xFFFF).
func crc16Ccitt(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// crc32Arinc665 is the CRC-32 of ARINC 665 (poly 0x04C11DB7, not reflected,
// init 0xFFFFFFFF, result inverted).
func crc32Arinc665(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return ^crc
}
