package main

// This file reads the type descriptors that the asn1c compiler writes in C (asn_TYPE_descriptor_t and the tables
// they point to) and turns them into the same syntax tree as the ASN.1 text reader. It is for modules whose text is
// not published but whose compiled form is available under a permissive licence. Only the tables are read (types,
// component names, tags, PER constraints, extension positions, enumeration names); no C code is translated.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	cModule  = regexp.MustCompile(`From ASN\.1 module "([^"]+)"`)
	cCons    = regexp.MustCompile(`asn_per_constraints_t (asn_PER_\w+) GCC_NOTUSED = \{\s*\{ ([A-Z_| ]+),\s*-?\d+,\s*-?\d+,\s*(-?\d+)L*,\s*(-?\d+)L* \}[^\n]*\n\s*\{ ([A-Z_| ]+),\s*-?\d+,\s*-?\d+,\s*(-?\d+)L*,\s*(-?\d+)L* \}`)
	cMembers = regexp.MustCompile(`(?s)asn_TYPE_member_t asn_MBR_(\w+)\[\] = \{(.*?)\n\};`)
	cMember  = regexp.MustCompile(`\{ (ATF_\w+), (\d+), [^\n]*\n\s*([^\n]*),\n[^\n]*\n\s*&asn_DEF_(\w+),\n[^\n]*\n\s*(0|&asn_PER_\w+),[^\n]*\n[^\n]*\n\s*"([^"]*)"`)
	cDesc    = regexp.MustCompile(`(?s)asn_TYPE_descriptor_t asn_DEF_(\w+) = \{\s*"([^"]*)",(.*?)\n\};`)
	cEnumMap = regexp.MustCompile(`(?s)asn_MAP_(\w+?)_value2enum_(\d+)\[\] = \{(.*?)\n\};`)
	cEnum    = regexp.MustCompile(`\{ (-?\d+),\s*\d+,\s*"([^"]*)" \}`)
	cBase    = regexp.MustCompile(`td->uper_decoder\s*=\s*asn_DEF_(\w+)\.uper_decoder`)
	cSeqExt  = regexp.MustCompile(`(-?\d+),\s*/\* Start extensions \*/\s*(-?\d+)\s*/\* Stop extensions \*/`)
	cChExt   = regexp.MustCompile(`(-?\d+)\s*/\* Extensions start \*/`)
	cTag     = regexp.MustCompile(`ASN_TAG_CLASS_CONTEXT \| \((\d+) << 2\)`)
	cDecoder = regexp.MustCompile(`(\w+)_decode_uper,`)
	cPerRef  = regexp.MustCompile(`&(asn_PER_\w+)`)
	cMbrRef  = regexp.MustCompile(`asn_MBR_(\w+),`)
	cSpcRef  = regexp.MustCompile(`&asn_SPC_(\w+?)_specs_(\d+)`)
)

// primitives are the built-in types of the asn1c runtime.
var primitives = map[string]typ{
	"NativeInteger": {kind: "int"}, "INTEGER": {kind: "int"}, "NativeEnumerated": {kind: "enum"}, "ENUMERATED": {kind: "enum"},
	"BOOLEAN": {kind: "bool"}, "NULL": {kind: "null"}, "BIT_STRING": {kind: "bits"}, "OCTET_STRING": {kind: "octets"},
	"OBJECT_IDENTIFIER": {kind: "oid"}, "RELATIVE_OID": {kind: "reloid"}, "ANY": {kind: "open"},
	"IA5String": {kind: "string", charset: "IA5"}, "VisibleString": {kind: "string", charset: "Visible"},
	"NumericString": {kind: "string", charset: "Numeric"}, "GraphicString": {kind: "string", charset: "Other"},
}

type cCon struct {
	flags  string
	lb, ub int64
}

type cDef struct {
	name, body string
	file       *cFile
}

type cFile struct {
	module, base string
	cons         map[string][2]cCon
	members      map[string]string
	enums        map[string]string
	defs         map[string]*cDef // by the name after asn_DEF_
	text         string
}

type cSet struct {
	files []*cFile
	top   map[string]*cDef // the type assignments, by C name
}

func readASN1C(dir string, modules []string) ([]*assign, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.c"))
	if err != nil {
		return nil, err
	}
	set := &cSet{top: map[string]*cDef{}}
	var order []string
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		m := cModule.FindStringSubmatch(text)
		if m == nil || !slices.Contains(modules, m[1]) {
			continue
		}
		f := &cFile{module: m[1], base: strings.TrimSuffix(filepath.Base(p), ".c"), cons: map[string][2]cCon{},
			members: map[string]string{}, enums: map[string]string{}, defs: map[string]*cDef{}, text: text}
		for _, c := range cCons.FindAllStringSubmatch(text, -1) {
			num := func(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }
			f.cons[c[1]] = [2]cCon{{c[2], num(c[3]), num(c[4])}, {c[5], num(c[6]), num(c[7])}}
		}
		for _, c := range cMembers.FindAllStringSubmatch(text, -1) {
			f.members[c[1]] = c[2]
		}
		for _, c := range cEnumMap.FindAllStringSubmatch(text, -1) {
			f.enums[c[1]+"_"+c[2]] = c[3]
		}
		for _, c := range cDesc.FindAllStringSubmatch(text, -1) {
			f.defs[c[1]] = &cDef{name: c[2], body: c[3], file: f}
		}
		d := f.defs[strings.ReplaceAll(f.base, "-", "_")]
		if d == nil {
			return nil, fmt.Errorf("%s: no type descriptor", p)
		}
		set.top[f.base] = d
		order = append(order, f.base)
	}
	var out []*assign
	for _, name := range order {
		t, err := set.build(set.top[name], 0)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, &assign{name: strings.ReplaceAll(name, "_", "-"), t: t})
	}
	return out, nil
}

// build makes the syntax tree of one descriptor.
func (s *cSet) build(d *cDef, depth int) (*typ, error) {
	if depth > 16 {
		return nil, fmt.Errorf("%s: nested too deeply", d.name)
	}
	f := d.file
	dec := cDecoder.FindStringSubmatch(d.body)
	if dec == nil {
		return nil, fmt.Errorf("%s: no PER decoder", d.name)
	}
	var cons *[2]cCon
	if m := cPerRef.FindStringSubmatch(d.body); m != nil {
		c, ok := f.cons[m[1]]
		if !ok {
			return nil, fmt.Errorf("%s: constraint %s not read", d.name, m[1])
		}
		cons = &c
	}
	var t *typ
	switch kind := dec[1]; kind {
	case "SEQUENCE", "CHOICE", "SEQUENCE_OF", "SET_OF":
		mbr := cMbrRef.FindStringSubmatch(d.body)
		var list []field
		if mbr != nil {
			var err error
			if list, err = s.fields(f, mbr[1], depth); err != nil {
				return nil, err
			}
		}
		spec := f.specs(d)
		switch kind {
		case "SEQUENCE":
			t = &typ{kind: "seq", fields: list}
			if m := cSeqExt.FindStringSubmatch(spec); m != nil {
				after, _ := strconv.Atoi(m[1])
				before, _ := strconv.Atoi(m[2])
				if before >= 0 {
					t.extMarker = true
					if after+1 < len(list) {
						t.fields, t.extFields = list[:after+1], list[after+1:]
					}
				}
			}
		case "CHOICE":
			t = &typ{kind: "choice", fields: list}
			if m := cChExt.FindStringSubmatch(spec); m != nil {
				n, _ := strconv.Atoi(m[1])
				if n >= 0 {
					t.extMarker = true
					if n < len(list) {
						t.fields, t.extFields = list[:n], list[n:]
					}
				}
			}
		default:
			if len(list) != 1 {
				return nil, fmt.Errorf("%s: a list needs one element type", d.name)
			}
			t = &typ{kind: "seqof", elem: list[0].t}
			bounds(t, cons)
		}
		return t, nil
	default:
		base := ""
		if p, ok := primitives[kind]; ok {
			base = kind
			t = &p
		} else if m := cBase.FindStringSubmatch(f.text); m != nil && kind == strings.ReplaceAll(f.base, "-", "_") {
			base = m[1]
		} else {
			return nil, fmt.Errorf("%s: base type of %s not found", d.name, kind)
		}
		if p, ok := primitives[base]; ok {
			c := p
			t = &c
		} else {
			to := s.top[base]
			if to == nil {
				return nil, fmt.Errorf("%s: type %s not read", d.name, base)
			}
			if cons == nil {
				return &typ{kind: "ref", ref: strings.ReplaceAll(base, "_", "-")}, nil
			}
			var err error
			if t, err = s.build(to, depth+1); err != nil {
				return nil, err
			}
		}
		bounds(t, cons)
		if t.kind == "enum" {
			if err := f.enumValues(t, d, cons); err != nil {
				return nil, err
			}
		}
		return t, nil
	}
}

// specs is the text of the specifics table of a descriptor.
func (f *cFile) specs(d *cDef) string {
	m := cSpcRef.FindStringSubmatch(d.body)
	if m == nil {
		return ""
	}
	_, rest, ok := strings.Cut(f.text, "asn_SPC_"+m[1]+"_specs_"+m[2]+" = {")
	if !ok {
		return ""
	}
	rest, _, _ = strings.Cut(rest, "\n};")
	return rest
}

func (f *cFile) enumValues(t *typ, d *cDef, cons *[2]cCon) error {
	m := cSpcRef.FindStringSubmatch(d.body)
	if m == nil {
		return fmt.Errorf("%s: ENUMERATED without a value map", d.name)
	}
	var items []item
	for _, e := range cEnum.FindAllStringSubmatch(f.enums[m[1]+"_"+m[2]], -1) {
		v, _ := strconv.ParseInt(e[1], 10, 64)
		items = append(items, item{e[2], v})
	}
	if len(items) == 0 {
		return fmt.Errorf("%s: no enumeration values", d.name)
	}
	t.hasLb, t.hasUb, t.lb, t.ub, t.ext = false, false, 0, 0, false
	t.items = items
	if cons != nil && strings.Contains(cons[0].flags, "EXTENSIBLE") {
		t.extMarker = true
		if n := int(cons[0].ub-cons[0].lb) + 1; n < len(items) {
			t.items, t.extItems = items[:n], items[n:]
		}
	}
	return nil
}

// bounds keeps the PER-visible constraint: the value one for an INTEGER, the size one for the others.
func bounds(t *typ, cons *[2]cCon) {
	if cons == nil {
		return
	}
	var c cCon
	switch t.kind {
	case "int":
		c = cons[0]
	case "bits", "octets", "string", "seqof":
		c = cons[1]
	default:
		return
	}
	t.hasLb, t.hasUb, t.lb, t.ub = false, false, 0, 0
	t.ext = strings.Contains(c.flags, "EXTENSIBLE")
	switch {
	case strings.Contains(c.flags, "SEMI_CONSTRAINED"):
		t.hasLb, t.lb = true, c.lb
	case strings.Contains(c.flags, "APC_CONSTRAINED"):
		t.hasLb, t.lb = true, c.lb
		if c.ub < math.MaxInt32*4 {
			t.hasUb, t.ub = true, c.ub
		}
	}
}

// fields reads a member table.
func (s *cSet) fields(f *cFile, table string, depth int) ([]field, error) {
	body, ok := f.members[table]
	if !ok {
		return nil, fmt.Errorf("member table %s not found", table)
	}
	ms := cMember.FindAllStringSubmatch(body, -1)
	if len(ms) != strings.Count(body, "{ ATF_") {
		return nil, fmt.Errorf("member table %s: %d of %d members read", table, len(ms), strings.Count(body, "{ ATF_"))
	}
	var out []field
	for _, m := range ms {
		flags, optional, tag, ref, per, name := m[1], m[2], m[3], m[4], m[5], m[6]
		fd := field{name: name, tag: -1, optional: flags == "ATF_POINTER" && optional != "0"}
		if c := cTag.FindStringSubmatch(tag); c != nil {
			fd.tag, _ = strconv.Atoi(c[1])
		}
		var cons *[2]cCon
		if per != "0" {
			c, ok := f.cons[per[1:]]
			if !ok {
				return nil, fmt.Errorf("%s: constraint %s not read", name, per[1:])
			}
			cons = &c
		}
		var err error
		switch {
		case primitives[ref].kind != "":
			c := primitives[ref]
			fd.t = &c
			bounds(fd.t, cons)
		case f.defs[ref] != nil && s.top[ref] == nil: // a type written inside this one
			fd.t, err = s.build(f.defs[ref], depth+1)
		case s.top[ref] != nil:
			fd.t = &typ{kind: "ref", ref: strings.ReplaceAll(ref, "_", "-")}
			if cons != nil {
				if fd.t, err = s.build(s.top[ref], depth+1); err == nil {
					bounds(fd.t, cons)
				}
			}
		default:
			err = fmt.Errorf("%s: type %s not read", name, ref)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, fd)
	}
	return out, nil
}
