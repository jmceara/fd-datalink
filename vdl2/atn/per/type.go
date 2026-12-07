// Package per reads and writes ASN.1 values in the unaligned variant of the Packed Encoding Rules (ITU-T X.691),
// driven by type descriptions built in Go: the reader walks a Type and returns a tree of Values, the writer turns
// such a tree back into bits. It covers what the aeronautical upper layers use: BOOLEAN, NULL, INTEGER (constrained,
// semi-constrained, unconstrained, extensible), ENUMERATED, BIT STRING, OCTET STRING, the known-multiplier character
// strings (IA5String, VisibleString, NumericString) and the others with a length, OBJECT IDENTIFIER, RELATIVE-OID,
// SEQUENCE (optional and default components, extension additions), SEQUENCE OF, CHOICE and open types.
//
// Every input is hostile: sizes are checked against the data before anything is allocated, the depth of nesting and
// the number of values are bounded, and no function panics.
package per

import (
	"fmt"
	"sort"
)

// Kind is the ASN.1 type class of a Type.
type Kind uint8

// Kinds.
const (
	KRef    Kind = iota // a reference to a named type, resolved by Registry.Link
	KBool               // BOOLEAN
	KNull               // NULL
	KInt                // INTEGER
	KEnum               // ENUMERATED
	KBits               // BIT STRING
	KOctets             // OCTET STRING
	KString             // a character string
	KOID                // OBJECT IDENTIFIER
	KRelOID             // RELATIVE-OID
	KSeq                // SEQUENCE (and SET, whose PER encoding is the same for the types used here)
	KSeqOf              // SEQUENCE OF, SET OF
	KChoice             // CHOICE
	KOpen               // an open type: ANY, ABSTRACT-SYNTAX.&Type; read as octets
)

// Charset is the character set of a KString.
type Charset uint8

// Character sets. The first three have a known multiplier (fixed bits per character); Other strings are a length
// in octets followed by the octets.
const (
	IA5 Charset = iota
	Visible
	Numeric
	Other
)

// Item is a named value of an ENUMERATED type (or a named number of an INTEGER, a named bit of a BIT STRING).
type Item struct {
	Name  string
	Value int64
}

// Field is a component of a SEQUENCE or an alternative of a CHOICE.
type Field struct {
	Name string
	T    *Type
	// Optional is set for an OPTIONAL or DEFAULT component: both take a bit of the preamble.
	Optional bool
	// Tag is the context tag number, or -1. The alternatives of a CHOICE are put in tag order by Registry.Link.
	Tag int
	// Doc is free text kept with the component: for a message element, the text an operator reads.
	Doc string
}

// Type describes one ASN.1 type and its PER-visible constraints.
type Type struct {
	// Name is the name of the type assignment ("" for a type written inside another).
	Name string
	Kind Kind
	// Ref names the type a KRef stands for; Registry.Link fills To.
	Ref string
	To  *Type

	// Lb and Ub bound the value of an INTEGER or the size of a string or a SEQUENCE OF; HasLb and HasUb say which
	// bounds exist. Ext is set when the constraint has an extension marker.
	Lb, Ub       int64
	HasLb, HasUb bool
	Ext          bool

	// Scale and Unit turn an INTEGER into the physical value an operator reads (value × Scale, then Unit).
	Scale float64
	Unit  string

	// Items are the root values of an ENUMERATED type (in their order), or the named numbers of an INTEGER or the
	// named bits of a BIT STRING; ExtItems are the extension additions of an ENUMERATED type.
	Items, ExtItems []Item

	// Charset is the character set of a KString.
	Charset Charset

	// Fields are the root components of a SEQUENCE or alternatives of a CHOICE; ExtFields their extension additions.
	// Extensible is set when the type has an extension marker.
	Fields, ExtFields []Field
	Extensible        bool

	// Elem is the element type of a SEQUENCE OF.
	Elem *Type
}

// Registry holds named types and links the references between them.
type Registry struct {
	types map[string]*Type
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{types: map[string]*Type{}} }

// Add registers named types. A later type with the same name replaces an earlier one.
func (r *Registry) Add(ts ...*Type) {
	for _, t := range ts {
		r.types[t.Name] = t
	}
}

// Get returns the type of that name, or nil.
func (r *Registry) Get(name string) *Type { return r.types[name] }

// Link resolves every reference, puts the alternatives of each CHOICE in tag order (the canonical order of X.691
// for alternatives with context tags) and checks the types. It must run once, after every Add and before any use.
func (r *Registry) Link() error {
	seen := map[*Type]bool{}
	var walk func(t *Type, where string) error
	walk = func(t *Type, where string) error {
		if t == nil {
			return fmt.Errorf("per: %s: no type", where)
		}
		if seen[t] {
			return nil
		}
		seen[t] = true
		switch t.Kind {
		case KRef:
			to := r.types[t.Ref]
			if to == nil {
				return fmt.Errorf("per: %s: type %q not defined", where, t.Ref)
			}
			t.To = to
			return walk(to, t.Ref)
		case KSeqOf:
			return walk(t.Elem, where+" OF")
		case KChoice:
			sortByTag(t.Fields)
			sortByTag(t.ExtFields)
		case KInt:
			if t.Scale == 0 {
				t.Scale = 1
			}
		case KEnum:
			if len(t.Items) == 0 {
				return fmt.Errorf("per: %s: ENUMERATED without items", where)
			}
		}
		for _, fs := range [][]Field{t.Fields, t.ExtFields} {
			for i := range fs {
				if err := walk(fs[i].T, where+"."+fs[i].Name); err != nil {
					return err
				}
			}
		}
		return nil
	}
	names := make([]string, 0, len(r.types))
	for n := range r.types {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := walk(r.types[n], n); err != nil {
			return err
		}
	}
	// A reference to a reference: follow the chain once more so that To is never a KRef.
	for t := range seen {
		for t.Kind == KRef && t.To != nil && t.To.Kind == KRef {
			if t.To == t {
				return fmt.Errorf("per: type %q refers to itself", t.Ref)
			}
			t.To = t.To.To
		}
	}
	return nil
}

// sortByTag orders alternatives by their context tag when every one has a tag; the textual order stays otherwise.
func sortByTag(fs []Field) {
	for _, f := range fs {
		if f.Tag < 0 {
			return
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].Tag < fs[j].Tag })
}

// resolve follows a reference to the type it names.
func resolve(t *Type) *Type {
	for i := 0; t != nil && t.Kind == KRef && i < 8; i++ {
		t = t.To
	}
	return t
}

// TypeName is the name of the assignment a type comes from: the name of the type itself, else the name it refers
// to, else "".
func (t *Type) TypeName() string {
	if t == nil {
		return ""
	}
	if t.Name != "" {
		return t.Name
	}
	if t.Kind == KRef {
		return t.Ref
	}
	return ""
}

// Constructors used by hand-written and generated descriptions.

// Ref is a reference to the named type.
func Ref(name string) *Type { return &Type{Kind: KRef, Ref: name} }

// Int is an INTEGER (lb..ub).
func Int(lb, ub int64) *Type {
	return &Type{Kind: KInt, Lb: lb, Ub: ub, HasLb: true, HasUb: true, Scale: 1}
}

// Enum is an ENUMERATED type whose root items are the names, numbered from 0.
func Enum(names ...string) *Type {
	t := &Type{Kind: KEnum}
	for i, n := range names {
		t.Items = append(t.Items, Item{n, int64(i)})
	}
	return t
}

// Seq is a SEQUENCE of the fields.
func Seq(fields ...Field) *Type { return &Type{Kind: KSeq, Fields: fields} }

// Choice is a CHOICE among the fields.
func Choice(fields ...Field) *Type { return &Type{Kind: KChoice, Fields: fields} }

// F is a mandatory component (or an alternative) without a tag.
func F(name string, t *Type) Field { return Field{Name: name, T: t, Tag: -1} }

// Opt is an OPTIONAL component.
func Opt(name string, t *Type) Field { return Field{Name: name, T: t, Optional: true, Tag: -1} }

// SeqOf is a SEQUENCE SIZE (lb..ub) OF elem.
func SeqOf(lb, ub int64, elem *Type) *Type {
	return &Type{Kind: KSeqOf, Lb: lb, Ub: ub, HasLb: true, HasUb: true, Elem: elem}
}

// String is a character string of the set with SIZE (lb..ub); ub < 0 leaves the size without an upper bound.
func String(cs Charset, lb, ub int64) *Type {
	return &Type{Kind: KString, Charset: cs, Lb: lb, Ub: ub, HasLb: true, HasUb: ub >= 0}
}

// Bits is a BIT STRING with SIZE (lb..ub); ub < 0 leaves the size without an upper bound.
func Bits(lb, ub int64) *Type {
	return &Type{Kind: KBits, Lb: lb, Ub: ub, HasLb: lb > 0 || ub >= 0, HasUb: ub >= 0}
}

// Octets is an OCTET STRING with SIZE (lb..ub); ub < 0 leaves the size without an upper bound.
func Octets(lb, ub int64) *Type {
	return &Type{Kind: KOctets, Lb: lb, Ub: ub, HasLb: lb > 0 || ub >= 0, HasUb: ub >= 0}
}

// Simple types without constraints.
var (
	Bool = func() *Type { return &Type{Kind: KBool} }
	Null = func() *Type { return &Type{Kind: KNull} }
	OID  = func() *Type { return &Type{Kind: KOID} }
	Open = func() *Type { return &Type{Kind: KOpen} }
)
