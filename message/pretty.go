package message

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Pretty returns text with an embedded XML document or JSON value laid out for reading (indented, one element or
// member per line), and whether it found one. The text before it is kept as it is; text that is neither, or that
// does not parse to its end, comes back unchanged.
func Pretty(text string) (string, bool) {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c != '<' && c != '{' && c != '[' {
			continue
		}
		body := strings.TrimRight(text[i:], " \t\r\n")
		var out string
		var ok bool
		if c == '<' {
			out, ok = prettyXML(body)
		} else {
			out, ok = prettyJSON(body)
		}
		if ok {
			head := strings.TrimRight(text[:i], " \t")
			if head != "" && !strings.HasSuffix(head, "\n") {
				head += "\n"
			}
			return head + out, true
		}
		if c == '<' || len(body) > 2 { // the first candidate decides: a later brace is part of plain text
			return text, false
		}
	}
	return text, false
}

func prettyJSON(s string) (string, bool) {
	if len(s) < 2 || !json.Valid([]byte(s)) {
		return "", false
	}
	var b bytes.Buffer
	if json.Indent(&b, []byte(s), "", "  ") != nil {
		return "", false
	}
	return b.String(), true
}

// prettyXML re-indents a well-formed XML document; a document with no element, or text after its end, is not one.
func prettyXML(s string) (string, bool) {
	if !strings.HasSuffix(s, ">") {
		return "", false
	}
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = true
	var b bytes.Buffer
	e := xml.NewEncoder(&b)
	e.Indent("", "  ")
	depth, elements := 0, 0
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			elements++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if len(bytes.TrimSpace(t)) == 0 {
				continue // the layout is ours
			}
			tok = xml.CharData(bytes.TrimSpace(t))
		case xml.ProcInst: // the encoder would keep the element on its line
			if e.Flush() != nil {
				return "", false
			}
			b.WriteString("<?" + t.Target)
			if len(t.Inst) > 0 {
				b.WriteString(" " + string(t.Inst))
			}
			b.WriteString("?>\n")
			continue
		}
		if err := e.EncodeToken(xml.CopyToken(tok)); err != nil {
			return "", false
		}
	}
	if depth != 0 || elements == 0 || e.Flush() != nil {
		return "", false
	}
	return b.String(), true
}
