package apps

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
)

// OHMA is an Onboard Health Management Application message (Boeing 787, label H1): a zlib stream in base 64 whose
// content is a JSON object with the message (often JSON itself), its version and, for a message split over
// several ACARS messages, the conversation it belongs to and the part number. The recognition rule and the field
// names were read from libacars (MIT, Copyright (c) 2018-2026 Tomasz Lemiech, file ohma.c; see
// THIRD_PARTY_NOTICES.md). The parts of a split message are not joined: each shows its own part.
type OHMA struct {
	// Err is empty when the message was read; otherwise it names the step that failed ("Message too short",
	// "Unknown compression algorithm", "Decompression failed", "Failed to decode message as JSON", "Unexpected
	// JSON structure").
	Err string `json:"err,omitempty"`
	// Version, MsgID (the conversation), Seq and Total (part n of m) come from the JSON object.
	Version string `json:"version,omitempty"`
	MsgID   string `json:"msg_id,omitempty"`
	Seq     int    `json:"msg_seq,omitempty"`
	Total   int    `json:"msg_total,omitempty"`
	// SymKey, IV and Signature are present on encrypted or signed messages (base 64 decoded, then hex).
	SymKey    string `json:"sym_key,omitempty"`
	IV        string `json:"iv,omitempty"`
	Signature string `json:"signature,omitempty"`
	// Message is the content: the message text, or the decompressed data when it was not JSON.
	Message string `json:"message,omitempty"`
}

// maxOHMA bounds the decompressed size of a message.
const maxOHMA = 256 << 10

// ParseOHMA reads an OHMA message from the text of an H1 message (its body, without the H1 header). Downlinks start
// with "OHMA" or "RYKO", optionally after "/", a seven-character ground address and "." ("/RTNBOCR.OHMA"); uplinks
// after "/", two characters and ".". The second result is false when the text is not OHMA (no marker, or no base 64
// after it).
func ParseOHMA(text string) (OHMA, bool) {
	p := text
	for {
		switch {
		case len(p) >= 13 && p[0] == '/' && p[8] == '.':
			p = p[9:]
		case len(p) >= 8 && p[0] == '/' && p[3] == '.':
			p = p[4:]
		}
		if !strings.HasPrefix(p, "OHMA") && !strings.HasPrefix(p, "RYKO") {
			return OHMA{}, false
		}
		p = p[4:]
		// A reassembled text sometimes repeats its first block: when the prefix up to the marker occurs again, the
		// message starts there.
		prefix := text[:len(text)-len(p)]
		i := strings.Index(p, prefix)
		if i < 0 {
			break
		}
		p, text = p[i:], p[i:]
	}
	raw, ok := decodeBase64(strings.TrimRight(p, "\r\n"))
	if !ok {
		return OHMA{}, false
	}
	var o OHMA
	if len(raw) < 3 {
		o.Err = "Message too short"
		return o, true
	}
	if raw[0]&0x0F != 8 { // RFC 1950: compression method 8 is deflate
		o.Err = "Unknown compression algorithm"
		return o, true
	}
	data, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(raw[2:])), maxOHMA+1))
	if (err != nil && len(data) == 0) || len(data) > maxOHMA {
		o.Err = "Decompression failed"
		return o, true
	}
	var obj map[string]any
	if json.Unmarshal(data, &obj) != nil {
		o.Err = "Failed to decode message as JSON"
		o.Message = printableText(data)
		return o, true
	}
	str := func(k string) (string, bool) { s, ok := obj[k].(string); return s, ok }
	num := func(k string) int {
		if f, ok := obj[k].(float64); ok && f >= 0 && f < 1e6 {
			return int(f)
		}
		return 0
	}
	v, ok1 := str("version")
	msg, ok2 := str("message")
	if !ok1 || !ok2 {
		o.Err = "Unexpected JSON structure"
		o.Message = printableText(data)
		return o, true
	}
	o.Version, o.Message = v, printableText([]byte(msg))
	o.MsgID, _ = str("convo_id")
	o.Seq, o.Total = num("msg_seq"), num("msg_total")
	if o.Seq > 0 && (o.MsgID == "" || (o.Seq == 1 && o.Total == 0)) {
		o.Err = "Unexpected JSON structure"
	}
	for k, dst := range map[string]*string{"sym_key": &o.SymKey, "iv": &o.IV, "signature": &o.Signature} {
		if s, ok := str(k); ok {
			if b, ok := decodeBase64(s); ok {
				*dst = hexString(b)
			}
		}
	}
	return o, true
}

// decodeBase64 reads standard base 64, with or without padding.
func decodeBase64(s string) ([]byte, bool) {
	if s == "" {
		return nil, false
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, true
	}
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	return b, err == nil
}

func hexString(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}

// printableText keeps printable ASCII, tabs and line breaks; other octets become '.'.
func printableText(b []byte) string {
	out := make([]byte, len(b))
	for i, c := range b {
		if c == '\n' || c == '\t' || (c >= ' ' && c < 0x7F) {
			out[i] = c
		} else {
			out[i] = '.'
		}
	}
	return string(out)
}
