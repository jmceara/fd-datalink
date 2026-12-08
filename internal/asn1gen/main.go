// Command asn1gen turns the text of ASN.1 modules into Go descriptions for the vdl2/atn/per reader: one function that
// returns every type assignment of the modules as a *per.Type.
//
//	go run ./internal/asn1gen -pkg atn -func cpdlcTypes -o vdl2/atn/cpdlc_types.go module.asn [module2.asn ...]
//
// It reads the subset of X.680 that the aeronautical application modules use: type assignments with SEQUENCE,
// SEQUENCE OF, SET OF, CHOICE, INTEGER, ENUMERATED, BOOLEAN, NULL, BIT STRING, OCTET STRING, the character strings,
// OBJECT IDENTIFIER, RELATIVE-OID and open types, with tags, OPTIONAL and DEFAULT, extension markers and the
// PER-visible size and value constraints. Value assignments and information object classes are skipped. Comments
// are kept where they help the reader: the text above a CHOICE alternative (a message element's wording) and the
// "unit = ..., resolution = ..." note after an INTEGER (its physical unit and scale).
//
// The module texts themselves are published by the standards bodies and are not part of this repository.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

func main() {
	pkg := flag.String("pkg", "atn", "package of the generated file")
	fn := flag.String("func", "types", "name of the generated function")
	out := flag.String("o", "", "output file (stdout when empty)")
	src := flag.String("source", "", "a line naming where the module text comes from, written in the file header")
	docs := flag.Bool("docs", true, "keep the comment above each CHOICE alternative as its text")
	asn1c := flag.String("asn1c", "", "read the C tables written by asn1c in this folder, instead of module texts")
	modules := flag.String("modules", "", "with -asn1c: the ASN.1 modules to take, comma separated")
	flag.Parse()
	keepDocs = *docs
	if flag.NArg() == 0 && *asn1c == "" {
		fmt.Fprintln(os.Stderr, "asn1gen: no module files")
		os.Exit(2)
	}
	var all []*assign
	for _, path := range flag.Args() {
		text, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "asn1gen:", err)
			os.Exit(1)
		}
		as, err := parseFile(string(text))
		if err != nil {
			fmt.Fprintf(os.Stderr, "asn1gen: %s: %v\n", path, err)
			os.Exit(1)
		}
		all = append(all, as...)
	}
	if *asn1c != "" {
		var err error
		if all, err = readASN1C(*asn1c, strings.Split(*modules, ",")); err != nil {
			fmt.Fprintln(os.Stderr, "asn1gen:", err)
			os.Exit(1)
		}
	}
	code, err := emit(*pkg, *fn, *src, all)
	if err != nil {
		fmt.Fprintln(os.Stderr, "asn1gen:", err)
		os.Exit(1)
	}
	if *out == "" {
		os.Stdout.Write(code)
		return
	}
	if err := os.WriteFile(*out, code, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "asn1gen:", err)
		os.Exit(1)
	}
}

// ---- lexer ----

type token struct {
	s    string
	line int
	num  bool
}

type comment struct {
	line int
	text string
}

func lex(src string) ([]token, []comment) {
	var toks []token
	var coms []comment
	line := 1
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r' || c == '\f':
			i++
		case strings.HasPrefix(src[i:], "--"):
			j := i + 2
			for j < len(src) && src[j] != '\n' && !strings.HasPrefix(src[j:], "--") {
				j++
			}
			coms = append(coms, comment{line, strings.TrimSpace(src[i+2 : j])})
			if strings.HasPrefix(src[j:], "--") {
				j += 2
			}
			i = j
		case strings.HasPrefix(src[i:], "/*"):
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				j = len(src) - i - 2
			}
			line += strings.Count(src[i:i+2+j], "\n")
			i += j + 4
		case strings.HasPrefix(src[i:], "::="):
			toks = append(toks, token{s: "::=", line: line})
			i += 3
		case strings.HasPrefix(src[i:], "..."):
			toks = append(toks, token{s: "...", line: line})
			i += 3
		case strings.HasPrefix(src[i:], ".."):
			toks = append(toks, token{s: "..", line: line})
			i += 2
		case strings.HasPrefix(src[i:], "[["), strings.HasPrefix(src[i:], "]]"):
			toks = append(toks, token{s: src[i : i+2], line: line})
			i += 2
		case unicode.IsDigit(rune(c)) || (c == '-' && i+1 < len(src) && unicode.IsDigit(rune(src[i+1]))):
			j := i + 1
			for j < len(src) && unicode.IsDigit(rune(src[j])) {
				j++
			}
			toks = append(toks, token{s: src[i:j], line: line, num: true})
			i = j
		case unicode.IsLetter(rune(c)) || c == '&':
			j := i + 1
			for j < len(src) {
				d := src[j]
				if unicode.IsLetter(rune(d)) || unicode.IsDigit(rune(d)) || d == '&' {
					j++
					continue
				}
				if d == '-' && j+1 < len(src) && src[j+1] != '-' && (unicode.IsLetter(rune(src[j+1])) || unicode.IsDigit(rune(src[j+1]))) {
					j++
					continue
				}
				if d == '.' && j+1 < len(src) && src[j+1] == '&' {
					j++
					continue
				}
				break
			}
			toks = append(toks, token{s: src[i:j], line: line})
			i = j
		default:
			toks = append(toks, token{s: string(c), line: line})
			i++
		}
	}
	return toks, coms
}

// ---- syntax tree ----

type field struct {
	name     string
	t        *typ
	optional bool
	tag      int
	doc      string
}

type typ struct {
	kind      string // ref, bool, null, int, enum, bits, octets, string, oid, reloid, seq, seqof, choice, open
	ref       string
	charset   string // IA5, Visible, Numeric, Other
	lb, ub    int64
	hasLb     bool
	hasUb     bool
	ext       bool
	items     []item // enum root items, int named numbers, bit names
	extItems  []item
	fields    []field
	extFields []field
	extMarker bool
	elem      *typ
	scale     float64
	unit      string
}

type item struct {
	name  string
	value int64
}

type assign struct {
	name string
	t    *typ
	line int // line of the last token of the assignment
	next int // line where the next assignment starts
}

// ---- parser ----

type parser struct {
	toks      []token
	coms      []comment
	pos       int
	automatic bool
	lastEnd   int // line of the last token consumed
}

func (p *parser) peek(k int) string {
	if p.pos+k < len(p.toks) {
		return p.toks[p.pos+k].s
	}
	return ""
}

func (p *parser) next() token {
	if p.pos >= len(p.toks) {
		return token{}
	}
	t := p.toks[p.pos]
	p.pos++
	p.lastEnd = t.line
	return t
}

func (p *parser) expect(s string) error {
	t := p.next()
	if t.s != s {
		return fmt.Errorf("line %d: %q where %q was expected", t.line, t.s, s)
	}
	return nil
}

// skipBalanced skips a bracketed group starting at the current open bracket.
func (p *parser) skipBalanced() {
	open := p.peek(0)
	closeTok := map[string]string{"{": "}", "(": ")", "[": "]"}[open]
	if closeTok == "" {
		p.next()
		return
	}
	depth := 0
	for p.pos < len(p.toks) {
		t := p.next().s
		if t == open {
			depth++
		} else if t == closeTok {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func parseFile(src string) ([]*assign, error) {
	toks, coms := lex(src)
	p := &parser{toks: toks, coms: coms}
	var out []*assign
	for p.pos < len(p.toks) {
		as, err := p.module()
		if err != nil {
			return nil, err
		}
		out = append(out, as...)
	}
	for _, a := range out {
		units(a, coms)
	}
	return out, nil
}

func (p *parser) module() ([]*assign, error) {
	p.next() // module name
	if p.peek(0) == "{" {
		p.skipBalanced()
	}
	if err := p.expect("DEFINITIONS"); err != nil {
		return nil, err
	}
	p.automatic = false
	for p.peek(0) != "::=" && p.pos < len(p.toks) {
		if p.next().s == "AUTOMATIC" {
			p.automatic = true
		}
	}
	if err := p.expect("::="); err != nil {
		return nil, err
	}
	if err := p.expect("BEGIN"); err != nil {
		return nil, err
	}
	for p.peek(0) == "EXPORTS" || p.peek(0) == "IMPORTS" {
		for p.pos < len(p.toks) && p.next().s != ";" {
		}
	}
	var out []*assign
	for p.pos < len(p.toks) && p.peek(0) != "END" {
		name := p.next().s
		if p.peek(0) == "::=" && isUpper(name) && p.peek(1) != "TYPE-IDENTIFIER" && p.peek(1) != "CLASS" {
			p.next()
			t, err := p.typ()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			if p.automatic {
				autoTags(t)
			}
			out = append(out, &assign{name: name, t: t, line: p.lastEnd})
			continue
		}
		// A value assignment, an object set or a class: skip past its "::=" and the value after it.
		for p.pos < len(p.toks) && p.peek(0) != "::=" {
			p.next()
		}
		p.next()
		if p.peek(0) == "{" {
			p.skipBalanced()
		} else {
			p.next()
		}
	}
	p.next() // END
	for i := range out {
		if i+1 < len(out) {
			out[i].next = out[i+1].line
		} else {
			out[i].next = math.MaxInt32
		}
	}
	return out, nil
}

func isUpper(s string) bool { return s != "" && unicode.IsUpper(rune(s[0])) }

func (p *parser) typ() (*typ, error) {
	// Tag and tagging mode: they do not change the PER encoding.
	if p.peek(0) == "[" {
		for p.pos < len(p.toks) && p.next().s != "]" {
		}
	}
	if p.peek(0) == "IMPLICIT" || p.peek(0) == "EXPLICIT" {
		p.next()
	}
	t := &typ{}
	switch w := p.next().s; w {
	case "SEQUENCE", "SET":
		switch p.peek(0) {
		case "{":
			t.kind = "seq"
			if err := p.components(t, false); err != nil {
				return nil, err
			}
			return t, p.constraints(t)
		case "SIZE":
			p.next()
			if err := p.constraintBody(t, true); err != nil {
				return nil, err
			}
		case "(":
			if err := p.constraint(t); err != nil {
				return nil, err
			}
		}
		if err := p.expect("OF"); err != nil {
			return nil, err
		}
		t.kind = "seqof"
		elem, err := p.typ()
		if err != nil {
			return nil, err
		}
		if p.peek(0) == "," || p.peek(0) == "}" {
			// fine
		}
		t.elem = elem
		return t, nil
	case "CHOICE":
		t.kind = "choice"
		if err := p.components(t, true); err != nil {
			return nil, err
		}
	case "INTEGER":
		t.kind = "int"
		if p.peek(0) == "{" {
			t.items = p.named()
		}
	case "ENUMERATED":
		t.kind = "enum"
		if err := p.enumItems(t); err != nil {
			return nil, err
		}
	case "BOOLEAN":
		t.kind = "bool"
	case "NULL":
		t.kind = "null"
	case "BIT":
		if err := p.expect("STRING"); err != nil {
			return nil, err
		}
		t.kind = "bits"
		if p.peek(0) == "{" {
			t.items = p.named()
		}
	case "OCTET":
		if err := p.expect("STRING"); err != nil {
			return nil, err
		}
		t.kind = "octets"
	case "OBJECT":
		if err := p.expect("IDENTIFIER"); err != nil {
			return nil, err
		}
		t.kind = "oid"
	case "RELATIVE-OID":
		t.kind = "reloid"
	case "IA5String":
		t.kind, t.charset = "string", "IA5"
	case "VisibleString":
		t.kind, t.charset = "string", "Visible"
	case "NumericString":
		t.kind, t.charset = "string", "Numeric"
	case "GraphicString", "ObjectDescriptor", "UTF8String", "GeneralString":
		t.kind, t.charset = "string", "Other"
	case "ANY", "ABSTRACT-SYNTAX.&Type":
		t.kind = "open"
	case "EXTERNAL":
		t.kind, t.ref = "ref", "EXTERNALt"
	default:
		if !isUpper(w) {
			return nil, fmt.Errorf("line %d: type expected, %q found", p.lastEnd, w)
		}
		t.kind, t.ref = "ref", w
	}
	return t, p.constraints(t)
}

// named reads "{ name (n), ... }" of an INTEGER or BIT STRING.
func (p *parser) named() []item {
	var out []item
	p.next() // {
	for p.pos < len(p.toks) {
		s := p.next().s
		if s == "}" {
			break
		}
		if s == "," {
			continue
		}
		if p.peek(0) == "(" {
			p.next()
			v, _ := strconv.ParseInt(p.next().s, 10, 64)
			p.next() // )
			out = append(out, item{s, v})
		}
	}
	return out
}

func (p *parser) enumItems(t *typ) error {
	if err := p.expect("{"); err != nil {
		return err
	}
	inExt := false
	next := int64(0)
	for p.pos < len(p.toks) {
		s := p.next().s
		switch s {
		case "}":
			// PER numbers the root items in the order of their values.
			sort.SliceStable(t.items, func(i, j int) bool { return t.items[i].value < t.items[j].value })
			return nil
		case ",":
			continue
		case "...":
			inExt, t.extMarker = true, true
			continue
		}
		v := next
		if p.peek(0) == "(" {
			p.next()
			v, _ = strconv.ParseInt(p.next().s, 10, 64)
			p.next()
		}
		next = v + 1
		if inExt {
			t.extItems = append(t.extItems, item{s, v})
		} else {
			t.items = append(t.items, item{s, v})
		}
	}
	return fmt.Errorf("ENUMERATED not closed")
}

// components reads the body of a SEQUENCE or a CHOICE.
func (p *parser) components(t *typ, choice bool) error {
	if err := p.expect("{"); err != nil {
		return err
	}
	markers := 0
	prevLine := p.lastEnd
	for p.pos < len(p.toks) {
		switch p.peek(0) {
		case "}":
			p.next()
			return nil
		case ",":
			p.next()
			prevLine = p.lastEnd
			continue
		case "...":
			p.next()
			markers++
			t.extMarker = true
			if p.peek(0) == "!" {
				p.next()
				p.next()
			}
			continue
		case "[[", "]]":
			p.next()
			continue
		}
		nameTok := p.next()
		f := field{name: nameTok.s, tag: -1}
		if p.peek(0) == "[" && p.peek(2) == "]" {
			f.tag, _ = strconv.Atoi(p.peek(1))
		}
		ft, err := p.typ()
		if err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		f.t = ft
		switch p.peek(0) {
		case "OPTIONAL":
			p.next()
			f.optional = true
		case "DEFAULT":
			p.next()
			f.optional = true
			if p.peek(0) == "{" || p.peek(0) == "(" {
				p.skipBalanced()
			} else {
				p.next()
			}
		}
		if choice && keepDocs {
			f.doc = p.docBetween(prevLine, nameTok.line)
		}
		if markers == 1 {
			t.extFields = append(t.extFields, f)
		} else {
			t.fields = append(t.fields, f)
		}
		prevLine = p.lastEnd
	}
	return fmt.Errorf("components not closed")
}

// keepDocs says whether the comments above CHOICE alternatives are kept.
var keepDocs = true

var urgency = regexp.MustCompile(`\s*Urg\([^)]*\)\s*/\s*Alr\([^)]*\)\s*/\s*Resp\([^)]*\)\s*`)

// docBetween joins the comments on the lines after from and up to the line of the alternative.
func (p *parser) docBetween(from, to int) string {
	var parts []string
	for _, c := range p.coms {
		if c.line > from && c.line <= to {
			s := strings.TrimSpace(urgency.ReplaceAllString(c.text, " "))
			if s != "" && !strings.HasPrefix(s, "X") && !strings.Contains(s, "ATN") {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

// autoTags numbers the alternatives of the CHOICEs of an AUTOMATIC TAGS module when none carries a tag.
func autoTags(t *typ) {
	if t == nil {
		return
	}
	if t.kind == "choice" {
		tagged := false
		for _, f := range append(append([]field{}, t.fields...), t.extFields...) {
			if f.tag >= 0 {
				tagged = true
			}
		}
		if !tagged {
			n := 0
			for i := range t.fields {
				t.fields[i].tag = n
				n++
			}
			for i := range t.extFields {
				t.extFields[i].tag = n
				n++
			}
		}
	}
	for _, f := range t.fields {
		autoTags(f.t)
	}
	for _, f := range t.extFields {
		autoTags(f.t)
	}
	autoTags(t.elem)
}

// constraints reads any number of parenthesised constraints after a type.
func (p *parser) constraints(t *typ) error {
	for p.peek(0) == "(" {
		if err := p.constraint(t); err != nil {
			return err
		}
	}
	return nil
}

func (p *parser) constraint(t *typ) error {
	if err := p.expect("("); err != nil {
		return err
	}
	switch p.peek(0) {
	case "SIZE":
		p.next()
		if err := p.constraintBody(t, true); err != nil {
			return err
		}
		return p.expect(")")
	case "CONSTRAINED", "WITH", "FROM":
		p.pos--
		p.skipBalanced()
		return nil
	}
	p.pos--
	return p.constraintBody(t, t.kind != "int")
}

// constraintBody reads "( a..b | c, ..., d )" and keeps the bounds of the root.
func (p *parser) constraintBody(t *typ, size bool) error {
	if err := p.expect("("); err != nil {
		return err
	}
	var lo, hi []int64
	ext := false
	maxUb := false
	for p.pos < len(p.toks) {
		s := p.next().s
		switch s {
		case ")":
			if len(lo) == 0 {
				return nil
			}
			l, h := lo[0], hi[0]
			for i := range lo {
				l, h = min(l, lo[i]), max(h, hi[i])
			}
			t.lb, t.hasLb = l, true
			t.ub, t.hasUb = h, !maxUb
			t.ext = ext
			return nil
		case "|", ",":
			continue
		case "...":
			ext = true
			continue
		case "(":
			p.pos--
			p.skipBalanced()
			continue
		}
		if ext {
			// values after the marker are extension additions: not part of the root
			if p.peek(0) == ".." {
				p.next()
				p.next()
			}
			continue
		}
		a, err := p.bound(s)
		if err != nil {
			return err
		}
		b := a
		if p.peek(0) == ".." {
			p.next()
			e := p.next().s
			if e == "MAX" {
				maxUb = true
				b = a
			} else if b, err = p.bound(e); err != nil {
				return err
			}
		}
		lo, hi = append(lo, a), append(hi, b)
	}
	return fmt.Errorf("constraint not closed")
}

func (p *parser) bound(s string) (int64, error) {
	if s == "MIN" {
		return math.MinInt64 / 2, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("line %d: bound %q not a number", p.lastEnd, s)
	}
	return v, nil
}

// ---- units ----

var (
	unitRe  = regexp.MustCompile(`(?i)units?\s*=\s*([^,(]+?)\s*(?:,|\(|Range)`)
	rangeRe = regexp.MustCompile(`\(\s*(-?[0-9.]+)\s*(?:\.\.|to)\s*(-?[0-9.]+)\s*\)`)
	resRe   = regexp.MustCompile(`(?i)resolution\s*=\s*([0-9.]+)`)
)

// units reads the "unit = X, Range (a..b), resolution = r" note that follows an INTEGER assignment.
func units(a *assign, coms []comment) {
	if a.t.kind != "int" {
		return
	}
	for _, c := range coms {
		if c.line < a.line || c.line >= a.next || c.line > a.line+3 {
			continue
		}
		u := unitRe.FindStringSubmatch(c.text + ",")
		r := resRe.FindStringSubmatch(c.text)
		if u == nil {
			continue
		}
		a.t.unit = strings.TrimSpace(u[1])
		a.t.scale = 1
		switch strings.ToLower(a.t.unit) {
		case "day", "year", "1 month", "month", "hour", "level":
			a.t.unit = "" // a date, a time of day or a flight level reads better without it
		}
		if r == nil {
			return
		}
		res, _ := strconv.ParseFloat(r[1], 64)
		rg := rangeRe.FindStringSubmatch(c.text)
		if rg == nil || res == 0 || !a.t.hasUb {
			return
		}
		hiPhys, _ := strconv.ParseFloat(rg[2], 64)
		// The note gives the physical range: the INTEGER is in units of the resolution when its upper bound times
		// the resolution is that range's end.
		if math.Abs(float64(a.t.ub)*res-hiPhys) < math.Abs(float64(a.t.ub)-hiPhys) {
			a.t.scale = res
		}
		return
	}
}

// ---- emitter ----

func emit(pkg, fn, src string, as []*assign) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by internal/asn1gen; DO NOT EDIT.\n")
	if src != "" {
		fmt.Fprintf(&b, "// Source: %s\n", src)
	}
	fmt.Fprintf(&b, "\npackage %s\n\nimport \"github.com/jmceara/fd-datalink/vdl2/atn/per\"\n\n", pkg)
	fmt.Fprintf(&b, "// %s returns the type assignments of the module, to be added to a per.Registry and linked.\n", fn)
	fmt.Fprintf(&b, "func %s() []*per.Type {\n\treturn []*per.Type{\n", fn)
	for _, a := range as {
		var e bytes.Buffer
		writeType(&e, a.t, a.name)
		fmt.Fprintf(&b, "\t\t%s,\n", e.String())
	}
	b.WriteString("\t}\n}\n")
	code, err := format.Source(b.Bytes())
	if err != nil {
		return b.Bytes(), err
	}
	return code, nil
}

var kinds = map[string]string{
	"ref": "KRef", "bool": "KBool", "null": "KNull", "int": "KInt", "enum": "KEnum", "bits": "KBits", "octets": "KOctets",
	"string": "KString", "oid": "KOID", "reloid": "KRelOID", "seq": "KSeq", "seqof": "KSeqOf", "choice": "KChoice", "open": "KOpen",
}

func writeType(b *bytes.Buffer, t *typ, name string) {
	b.WriteString("&per.Type{")
	if name != "" {
		fmt.Fprintf(b, "Name: %q, ", name)
	}
	fmt.Fprintf(b, "Kind: per.%s", kinds[t.kind])
	if t.ref != "" {
		fmt.Fprintf(b, ", Ref: %q", t.ref)
	}
	if t.hasLb {
		fmt.Fprintf(b, ", Lb: %d, HasLb: true", t.lb)
	}
	if t.hasUb {
		fmt.Fprintf(b, ", Ub: %d, HasUb: true", t.ub)
	}
	if t.ext {
		b.WriteString(", Ext: true")
	}
	if t.unit != "" {
		fmt.Fprintf(b, ", Unit: %q", t.unit)
	}
	if t.scale != 0 && t.scale != 1 {
		fmt.Fprintf(b, ", Scale: %s", strconv.FormatFloat(t.scale, 'g', -1, 64))
	}
	if t.charset != "" && t.charset != "IA5" {
		fmt.Fprintf(b, ", Charset: per.%s", t.charset)
	}
	if len(t.items) > 0 {
		b.WriteString(", Items: []per.Item{")
		for _, it := range t.items {
			fmt.Fprintf(b, "{Name: %q, Value: %d}, ", it.name, it.value)
		}
		b.WriteString("}")
	}
	if len(t.extItems) > 0 {
		b.WriteString(", ExtItems: []per.Item{")
		for _, it := range t.extItems {
			fmt.Fprintf(b, "{Name: %q, Value: %d}, ", it.name, it.value)
		}
		b.WriteString("}")
	}
	if t.extMarker {
		b.WriteString(", Extensible: true")
	}
	for _, part := range []struct {
		label string
		fs    []field
	}{{"Fields", t.fields}, {"ExtFields", t.extFields}} {
		if len(part.fs) == 0 {
			continue
		}
		fmt.Fprintf(b, ",\n%s: []per.Field{\n", part.label)
		for _, f := range part.fs {
			fmt.Fprintf(b, "{Name: %q, Tag: %d", f.name, f.tag)
			if f.optional {
				b.WriteString(", Optional: true")
			}
			if f.doc != "" {
				fmt.Fprintf(b, ", Doc: %q", f.doc)
			}
			b.WriteString(", T: ")
			writeType(b, f.t, "")
			b.WriteString("},\n")
		}
		b.WriteString("}")
	}
	if t.elem != nil {
		b.WriteString(", Elem: ")
		writeType(b, t.elem, "")
	}
	b.WriteString("}")
}
