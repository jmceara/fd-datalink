package per

import (
	"errors"
	"fmt"
	"math/bits"
)

// Limits against hostile input.
const (
	// MaxDepth bounds the nesting of values.
	MaxDepth = 48
	// MaxValues bounds the number of values in one tree.
	MaxValues = 20000
)

// ErrShort is returned when the data ends inside a value.
var ErrShort = errors.New("per: data ended inside a value")

// Value is one decoded value. Which fields are set depends on the kind of T.
type Value struct {
	// Name is the name of the component or alternative this value is ("" for the top value or an element of a
	// SEQUENCE OF).
	Name string
	T    *Type
	// Int is an INTEGER, the number of an ENUMERATED item, 1 or 0 for a BOOLEAN, and the number of the alternative
	// of a CHOICE (counting the root ones first).
	Int int64
	// Str is a character string, the name of an ENUMERATED item, or the name of the chosen CHOICE alternative.
	Str string
	// Bits holds a BIT STRING (NBits long), an OCTET STRING, the contents octets of an OBJECT IDENTIFIER or a
	// RELATIVE-OID, or the octets of an open type or of an extension addition not known here.
	Bits  []byte
	NBits int
	// Kids are the present components of a SEQUENCE, the one alternative of a CHOICE, or the elements of a
	// SEQUENCE OF.
	Kids []*Value
	// Unknown is set for an extension addition this description does not know: Bits holds its octets.
	Unknown bool
}

// Kid returns the component or alternative of that name, or nil.
func (v *Value) Kid(name string) *Value {
	if v == nil {
		return nil
	}
	for _, k := range v.Kids {
		if k.Name == name {
			return k
		}
	}
	return nil
}

// Path follows component and alternative names: v.Path("a", "b") is v.Kid("a").Kid("b"). It returns nil when one
// is missing.
func (v *Value) Path(names ...string) *Value {
	for _, n := range names {
		v = v.Kid(n)
	}
	return v
}

// reader reads bits, most significant first.
type reader struct {
	b      []byte
	pos    int
	values int
}

func (r *reader) left() int { return len(r.b)*8 - r.pos }

// bits reads n (0..64) bits as an unsigned number.
func (r *reader) bits(n int) (uint64, error) {
	if n < 0 || n > 64 {
		return 0, fmt.Errorf("per: field of %d bits", n)
	}
	if r.left() < n {
		return 0, ErrShort
	}
	var v uint64
	for i := 0; i < n; i++ {
		v = v<<1 | uint64(r.b[r.pos>>3]>>(7-uint(r.pos&7))&1)
		r.pos++
	}
	return v, nil
}

func (r *reader) bit() (bool, error) {
	v, err := r.bits(1)
	return v == 1, err
}

// take copies n bits into a new slice, left-aligned.
func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || r.left() < n {
		return nil, ErrShort
	}
	out := make([]byte, (n+7)/8)
	for i := 0; i < n; i++ {
		if r.b[r.pos>>3]>>(7-uint(r.pos&7))&1 != 0 {
			out[i>>3] |= 0x80 >> uint(i&7)
		}
		r.pos++
	}
	return out, nil
}

// width is the number of bits of a constrained whole number with range values (X.691 11.5.7.1).
func width(rangeSize uint64) int {
	if rangeSize <= 1 {
		return 0
	}
	return bits.Len64(rangeSize - 1)
}

// length reads an unconstrained length determinant (X.691 11.9.4.2, unaligned). Fragmented lengths (more than
// 16383) are refused: nothing in these protocols is that large.
func (r *reader) length() (int, error) {
	b, err := r.bits(8)
	if err != nil {
		return 0, err
	}
	switch {
	case b&0x80 == 0:
		return int(b), nil
	case b&0xC0 == 0x80:
		lo, err := r.bits(8)
		if err != nil {
			return 0, err
		}
		return int(b&0x3F)<<8 | int(lo), nil
	}
	return 0, errors.New("per: fragmented length not supported")
}

// smallNumber reads a normally small non-negative whole number (X.691 11.6).
func (r *reader) smallNumber() (int, error) {
	big, err := r.bit()
	if err != nil {
		return 0, err
	}
	if !big {
		v, err := r.bits(6)
		return int(v), err
	}
	n, err := r.length()
	if err != nil {
		return 0, err
	}
	if n > 4 {
		return 0, errors.New("per: normally small number too large")
	}
	v, err := r.bits(8 * n)
	return int(v), err
}

// constrainedLen reads a length bounded by lb..ub (with ub known) or unconstrained otherwise.
func (r *reader) sizeOf(t *Type) (int, error) {
	if t.Ext {
		ext, err := r.bit()
		if err != nil {
			return 0, err
		}
		if ext {
			return r.length()
		}
	}
	if t.HasUb && t.Ub < 65536 {
		lb := t.Lb
		if !t.HasLb {
			lb = 0
		}
		if t.Ub < lb {
			return 0, fmt.Errorf("per: size range %d..%d", lb, t.Ub)
		}
		v, err := r.bits(width(uint64(t.Ub-lb) + 1))
		return int(lb) + int(v), err
	}
	return r.length()
}

// Decode reads a value of type t from the start of data. It returns the value and the number of bits read.
func Decode(t *Type, data []byte) (*Value, int, error) {
	r := &reader{b: data}
	v, err := r.value(t, "", 0)
	return v, r.pos, err
}

// DecodeAll reads a value of type t and checks that what is left is at most the padding of the last octet, all
// zeros: the way a complete encoding ends.
func DecodeAll(t *Type, data []byte) (*Value, error) {
	v, n, err := Decode(t, data)
	if err != nil {
		return v, err
	}
	if len(data)*8-n >= 8 {
		return v, fmt.Errorf("per: %d octets left after the value", (len(data)*8-n)/8)
	}
	for i := n; i < len(data)*8; i++ {
		if data[i>>3]>>(7-uint(i&7))&1 != 0 {
			return v, errors.New("per: padding bits not zero")
		}
	}
	return v, nil
}

func (r *reader) value(t *Type, name string, depth int) (*Value, error) {
	if depth > MaxDepth {
		return nil, errors.New("per: values nested too deep")
	}
	r.values++
	if r.values > MaxValues {
		return nil, errors.New("per: too many values")
	}
	rt := resolve(t)
	if rt == nil {
		return nil, fmt.Errorf("per: type %q not linked", t.Ref)
	}
	v := &Value{Name: name, T: t}
	var err error
	switch rt.Kind {
	case KBool:
		var b bool
		b, err = r.bit()
		if b {
			v.Int = 1
		}
	case KNull:
	case KInt:
		v.Int, err = r.integer(rt)
	case KEnum:
		err = r.enum(rt, v)
	case KBits:
		var n int
		n, err = r.sizeOf(rt)
		if err == nil {
			v.NBits = n
			v.Bits, err = r.take(n)
		}
	case KOctets:
		var n int
		n, err = r.sizeOf(rt)
		if err == nil {
			v.NBits = 8 * n
			v.Bits, err = r.take(8 * n)
		}
	case KString:
		v.Str, err = r.str(rt)
	case KOID, KRelOID, KOpen:
		var n int
		n, err = r.length()
		if err == nil {
			v.NBits = 8 * n
			v.Bits, err = r.take(8 * n)
		}
	case KSeq:
		err = r.seq(rt, v, depth)
	case KSeqOf:
		var n int
		n, err = r.sizeOf(rt)
		if err == nil && n > r.left()+1 && n > 64 {
			err = ErrShort // each element takes at least one bit, except NULL: refuse absurd counts early
		}
		for i := 0; err == nil && i < n; i++ {
			var k *Value
			k, err = r.value(rt.Elem, "", depth+1)
			if k != nil {
				v.Kids = append(v.Kids, k)
			}
		}
	case KChoice:
		err = r.choice(rt, v, depth)
	default:
		err = fmt.Errorf("per: kind %d not supported", rt.Kind)
	}
	if err != nil {
		where := name
		if where == "" {
			where = rt.TypeName()
		}
		if where == "" {
			where = t.TypeName()
		}
		if where != "" {
			err = fmt.Errorf("%s: %w", where, err)
		}
	}
	return v, err
}

func (r *reader) integer(t *Type) (int64, error) {
	if t.Ext {
		ext, err := r.bit()
		if err != nil {
			return 0, err
		}
		if ext {
			return r.unconstrained(true)
		}
	}
	switch {
	case t.HasLb && t.HasUb:
		if t.Ub < t.Lb {
			return 0, fmt.Errorf("per: range %d..%d", t.Lb, t.Ub)
		}
		v, err := r.bits(width(uint64(t.Ub-t.Lb) + 1))
		return t.Lb + int64(v), err
	case t.HasLb:
		v, err := r.unconstrained(false)
		return t.Lb + v, err
	}
	return r.unconstrained(true)
}

// unconstrained reads a length in octets and a two's complement (signed) or non-negative binary number.
func (r *reader) unconstrained(signed bool) (int64, error) {
	n, err := r.length()
	if err != nil {
		return 0, err
	}
	if n < 1 || n > 8 {
		return 0, fmt.Errorf("per: integer of %d octets", n)
	}
	u, err := r.bits(8 * n)
	if err != nil {
		return 0, err
	}
	if signed && n < 8 && u&(1<<(8*uint(n)-1)) != 0 {
		u |= ^uint64(0) << (8 * uint(n))
	}
	return int64(u), nil
}

func (r *reader) enum(t *Type, v *Value) error {
	ext := false
	var err error
	if t.Extensible {
		if ext, err = r.bit(); err != nil {
			return err
		}
	}
	if ext {
		i, err := r.smallNumber()
		if err != nil {
			return err
		}
		if i < len(t.ExtItems) {
			v.Int, v.Str = t.ExtItems[i].Value, t.ExtItems[i].Name
		} else {
			v.Int, v.Str, v.Unknown = int64(len(t.Items)+i), fmt.Sprintf("extension value %d", i), true
		}
		return nil
	}
	i, err := r.bits(width(uint64(len(t.Items))))
	if err != nil {
		return err
	}
	if int(i) >= len(t.Items) {
		return fmt.Errorf("per: enumeration index %d of %d", i, len(t.Items))
	}
	v.Int, v.Str = t.Items[i].Value, t.Items[i].Name
	return nil
}

// numericAlphabet is the alphabet of NumericString in canonical order.
const numericAlphabet = " 0123456789"

func (r *reader) str(t *Type) (string, error) {
	n, err := r.sizeOf(t)
	if err != nil {
		return "", err
	}
	per := 7
	switch t.Charset {
	case Numeric:
		per = 4
	case Other:
		per = 8
	}
	if n*per > r.left() {
		return "", ErrShort
	}
	b := make([]byte, n)
	for i := range b {
		c, _ := r.bits(per)
		if t.Charset == Numeric {
			if int(c) >= len(numericAlphabet) {
				return "", fmt.Errorf("per: NumericString index %d", c)
			}
			c = uint64(numericAlphabet[c])
		}
		b[i] = byte(c)
	}
	return string(b), nil
}

func (r *reader) seq(t *Type, v *Value, depth int) error {
	ext := false
	var err error
	if t.Extensible {
		if ext, err = r.bit(); err != nil {
			return err
		}
	}
	present := make([]bool, len(t.Fields))
	for i, f := range t.Fields {
		present[i] = true
		if f.Optional {
			if present[i], err = r.bit(); err != nil {
				return err
			}
		}
	}
	for i, f := range t.Fields {
		if !present[i] {
			continue
		}
		k, err := r.value(f.T, f.Name, depth+1)
		if k != nil {
			v.Kids = append(v.Kids, k)
		}
		if err != nil {
			return err
		}
	}
	if !ext {
		return nil
	}
	n, err := r.smallNumber()
	if err != nil {
		return err
	}
	n++
	if n > r.left() {
		return ErrShort
	}
	adds := make([]bool, n)
	for i := range adds {
		if adds[i], err = r.bit(); err != nil {
			return err
		}
	}
	for i, has := range adds {
		if !has {
			continue
		}
		var f *Field
		if i < len(t.ExtFields) {
			f = &t.ExtFields[i]
		}
		k, err := r.openAs(f, i, depth)
		if k != nil {
			v.Kids = append(v.Kids, k)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// openAs reads an open type: the value of f inside it when f is known, its octets otherwise.
func (r *reader) openAs(f *Field, i int, depth int) (*Value, error) {
	n, err := r.length()
	if err != nil {
		return nil, err
	}
	raw, err := r.take(8 * n)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return &Value{Name: fmt.Sprintf("extension-%d", i), Bits: raw, NBits: 8 * n, Unknown: true}, nil
	}
	sub := &reader{b: raw, values: r.values}
	k, err := sub.value(f.T, f.Name, depth+1)
	r.values = sub.values
	return k, err
}

func (r *reader) choice(t *Type, v *Value, depth int) error {
	ext := false
	var err error
	if t.Extensible {
		if ext, err = r.bit(); err != nil {
			return err
		}
	}
	if ext {
		i, err := r.smallNumber()
		if err != nil {
			return err
		}
		var f *Field
		if i < len(t.ExtFields) {
			f = &t.ExtFields[i]
		}
		k, err := r.openAs(f, i, depth)
		if k != nil {
			v.Int, v.Str, v.Kids = int64(len(t.Fields)+i), k.Name, []*Value{k}
		}
		return err
	}
	if len(t.Fields) == 0 {
		return errors.New("per: CHOICE without alternatives")
	}
	i, err := r.bits(width(uint64(len(t.Fields))))
	if err != nil {
		return err
	}
	if int(i) >= len(t.Fields) {
		return fmt.Errorf("per: alternative %d of %d", i, len(t.Fields))
	}
	f := t.Fields[i]
	v.Int, v.Str = int64(i), f.Name
	k, err := r.value(f.T, f.Name, depth+1)
	if k != nil {
		v.Kids = []*Value{k}
	}
	return err
}
