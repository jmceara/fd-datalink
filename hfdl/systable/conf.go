package systable

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseConf reads a table written in the libconfig-style text that other HFDL decoders use for their system table
// files ("version = N; stations = ( { id = …; name = "…"; lat = …; lon = …; frequencies = ( …, … ); }, … );"),
// so that an operator can bring the file he already keeps. Settings other than these are ignored.
func ParseConf(src string) (*Table, error) {
	p := &confParser{toks: confTokens(src)}
	t := &Table{}
	for !p.done() {
		name := p.next()
		if err := p.expect("=", ":"); err != nil {
			return nil, err
		}
		switch name {
		case "version":
			v, err := p.number()
			if err != nil {
				return nil, err
			}
			t.Version = uint16(v)
		case "stations":
			ss, err := p.stations()
			if err != nil {
				return nil, err
			}
			t.Stations = ss
		default:
			if err := p.skipValue(); err != nil {
				return nil, err
			}
		}
		p.accept(";")
		p.accept(",")
	}
	return t, t.Validate()
}

type confParser struct {
	toks []string
	pos  int
}

func (p *confParser) done() bool { return p.pos >= len(p.toks) }

func (p *confParser) next() string {
	if p.done() {
		return ""
	}
	p.pos++
	return p.toks[p.pos-1]
}

func (p *confParser) peek() string {
	if p.done() {
		return ""
	}
	return p.toks[p.pos]
}

func (p *confParser) accept(s string) bool {
	if p.peek() == s {
		p.pos++
		return true
	}
	return false
}

func (p *confParser) expect(alts ...string) error {
	t := p.next()
	for _, a := range alts {
		if t == a {
			return nil
		}
	}
	return fmt.Errorf("systable: expected %q, found %q", alts[0], t)
}

func (p *confParser) number() (float64, error) {
	t := p.next()
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("systable: expected a number, found %q", t)
	}
	return v, nil
}

func (p *confParser) skipValue() error {
	depth := 0
	for !p.done() {
		t := p.next()
		switch t {
		case "(", "{", "[":
			depth++
		case ")", "}", "]":
			depth--
		}
		if depth <= 0 && (p.peek() == ";" || p.peek() == "," || p.peek() == ")" || p.peek() == "}") {
			return nil
		}
	}
	return nil
}

func (p *confParser) stations() ([]Station, error) {
	if err := p.expect("(", "["); err != nil {
		return nil, err
	}
	var out []Station
	for !p.done() && !p.accept(")") && !p.accept("]") {
		if p.accept(",") {
			continue
		}
		if err := p.expect("{"); err != nil {
			return nil, err
		}
		var s Station
		for !p.done() && !p.accept("}") {
			if p.accept(";") || p.accept(",") {
				continue
			}
			name := p.next()
			if err := p.expect("=", ":"); err != nil {
				return nil, err
			}
			var err error
			var v float64
			switch name {
			case "id":
				v, err = p.number()
				s.ID = uint8(v)
			case "lat":
				s.Lat, err = p.number()
			case "lon":
				s.Lon, err = p.number()
			case "name":
				s.Name, err = unquote(p.next())
			case "frequencies":
				if err = p.expect("(", "["); err == nil {
					for !p.done() && !p.accept(")") && !p.accept("]") {
						if p.accept(",") {
							continue
						}
						if v, err = p.number(); err != nil {
							break
						}
						s.FreqsKHz = append(s.FreqsKHz, v)
					}
				}
			default:
				err = p.skipValue()
			}
			if err != nil {
				return nil, err
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func unquote(t string) (string, error) {
	if len(t) < 2 || t[0] != '"' {
		return "", fmt.Errorf("systable: expected a string, found %q", t)
	}
	return strconv.Unquote(t)
}

// confTokens splits the text into numbers, names, strings and punctuation, dropping comments (#, //, /* */).
func confTokens(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '#' || strings.HasPrefix(s[i:], "//"):
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case strings.HasPrefix(s[i:], "/*"):
			if j := strings.Index(s[i+2:], "*/"); j >= 0 {
				i += j + 4
			} else {
				i = len(s)
			}
		case c == '"':
			j := i + 1
			for j < len(s) && s[j] != '"' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(s))
			out = append(out, s[i:j])
			i = j
		case strings.IndexByte("(){}[]=:;,", c) >= 0:
			out = append(out, s[i:i+1])
			i++
		default:
			j := i
			for j < len(s) && strings.IndexByte(" \t\r\n(){}[]=:;,\"#", s[j]) < 0 {
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}
