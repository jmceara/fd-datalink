package per

import (
	"errors"
	"fmt"
	"strings"
)

// writer collects bits, most significant first.
type writer struct {
	b []byte
	n int
}

func (w *writer) put(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>uint(i)&1 != 0 {
			w.b[w.n/8] |= 0x80 >> uint(w.n%8)
		}
		w.n++
	}
}

func (w *writer) flag(b bool) {
	if b {
		w.put(1, 1)
	} else {
		w.put(0, 1)
	}
}

// putBits appends the first n bits of p.
func (w *writer) putBits(p []byte, n int) {
	for i := 0; i < n; i++ {
		w.put(uint64(p[i>>3]>>(7-uint(i&7))&1), 1)
	}
}

func (w *writer) length(n int) error {
	switch {
	case n < 0:
		return errors.New("per: negative length")
	case n < 128:
		w.put(uint64(n), 8)
	case n < 16384:
		w.put(0x8000|uint64(n), 16)
	default:
		return errors.New("per: fragmented length not supported")
	}
	return nil
}

func (w *writer) smallNumber(n int) error {
	if n < 64 {
		w.put(uint64(n), 7)
		return nil
	}
	w.put(1, 1)
	octets := 1
	for v := n >> 8; v > 0; v >>= 8 {
		octets++
	}
	if err := w.length(octets); err != nil {
		return err
	}
	w.put(uint64(n), 8*octets)
	return nil
}

func (w *writer) size(t *Type, n int) error {
	inRoot := (!t.HasLb || int64(n) >= t.Lb) && (!t.HasUb || int64(n) <= t.Ub)
	if t.Ext {
		w.flag(!inRoot)
		if !inRoot {
			return w.length(n)
		}
	} else if !inRoot {
		return fmt.Errorf("per: size %d outside %d..%d", n, t.Lb, t.Ub)
	}
	if t.HasUb && t.Ub < 65536 {
		lb := t.Lb
		if !t.HasLb {
			lb = 0
		}
		w.put(uint64(int64(n)-lb), width(uint64(t.Ub-lb)+1))
		return nil
	}
	return w.length(n)
}

// Encode writes v as unaligned PER and returns the octets (the last one padded with zeros) and the number of bits.
func Encode(v *Value) ([]byte, int, error) {
	w := &writer{}
	err := w.value(v, 0)
	return w.b, w.n, err
}

func (w *writer) value(v *Value, depth int) error {
	if depth > MaxDepth {
		return errors.New("per: values nested too deep")
	}
	t := resolve(v.T)
	if t == nil {
		return fmt.Errorf("per: value %q has no linked type", v.Name)
	}
	var err error
	switch t.Kind {
	case KBool:
		w.flag(v.Int != 0)
	case KNull:
	case KInt:
		err = w.integer(t, v.Int)
	case KEnum:
		err = w.enum(t, v)
	case KBits:
		if err = w.size(t, v.NBits); err == nil {
			w.putBits(v.Bits, v.NBits)
		}
	case KOctets:
		if err = w.size(t, len(v.Bits)); err == nil {
			w.putBits(v.Bits, 8*len(v.Bits))
		}
	case KString:
		err = w.str(t, v.Str)
	case KOID, KRelOID, KOpen:
		if err = w.length(len(v.Bits)); err == nil {
			w.putBits(v.Bits, 8*len(v.Bits))
		}
	case KSeq:
		err = w.seq(t, v, depth)
	case KSeqOf:
		if err = w.size(t, len(v.Kids)); err == nil {
			for _, k := range v.Kids {
				k.T = t.Elem
				if err = w.value(k, depth+1); err != nil {
					break
				}
			}
		}
	case KChoice:
		err = w.choice(t, v, depth)
	default:
		err = fmt.Errorf("per: kind %d not supported", t.Kind)
	}
	if err != nil && v.Name != "" {
		err = fmt.Errorf("%s: %w", v.Name, err)
	}
	return err
}

func (w *writer) integer(t *Type, x int64) error {
	inRoot := (!t.HasLb || x >= t.Lb) && (!t.HasUb || x <= t.Ub)
	if t.Ext {
		w.flag(!inRoot)
		if !inRoot {
			return w.twos(x)
		}
	} else if !inRoot {
		return fmt.Errorf("per: %d outside %d..%d", x, t.Lb, t.Ub)
	}
	switch {
	case t.HasLb && t.HasUb:
		w.put(uint64(x-t.Lb), width(uint64(t.Ub-t.Lb)+1))
	case t.HasLb:
		u := uint64(x - t.Lb)
		n := 1
		for v := u >> 8; v > 0; v >>= 8 {
			n++
		}
		if err := w.length(n); err != nil {
			return err
		}
		w.put(u, 8*n)
	default:
		return w.twos(x)
	}
	return nil
}

// twos writes a length and the shortest two's complement form of x.
func (w *writer) twos(x int64) error {
	n := 1
	for n < 8 && (x < -(1<<(8*uint(n)-1)) || x >= 1<<(8*uint(n)-1)) {
		n++
	}
	if err := w.length(n); err != nil {
		return err
	}
	w.put(uint64(x), 8*n)
	return nil
}

func (w *writer) enum(t *Type, v *Value) error {
	for i, it := range t.Items {
		if it.Name == v.Str {
			if t.Extensible {
				w.flag(false)
			}
			w.put(uint64(i), width(uint64(len(t.Items))))
			return nil
		}
	}
	for i, it := range t.ExtItems {
		if it.Name == v.Str {
			w.flag(true)
			return w.smallNumber(i)
		}
	}
	return fmt.Errorf("per: %q is not an item", v.Str)
}

func (w *writer) str(t *Type, s string) error {
	if err := w.size(t, len(s)); err != nil {
		return err
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch t.Charset {
		case Numeric:
			j := strings.IndexByte(numericAlphabet, c)
			if j < 0 {
				return fmt.Errorf("per: %q is not a NumericString character", c)
			}
			w.put(uint64(j), 4)
		case Other:
			w.put(uint64(c), 8)
		default:
			if c > 0x7F {
				return fmt.Errorf("per: %q is not a 7-bit character", c)
			}
			w.put(uint64(c), 7)
		}
	}
	return nil
}

func (w *writer) seq(t *Type, v *Value, depth int) error {
	var adds []int
	for i, f := range t.ExtFields {
		if v.Kid(f.Name) != nil {
			adds = append(adds, i)
		}
	}
	if t.Extensible {
		w.flag(len(adds) > 0)
	} else if len(adds) > 0 {
		return errors.New("per: extension addition in a type without extension marker")
	}
	for _, f := range t.Fields {
		if f.Optional {
			w.flag(v.Kid(f.Name) != nil)
		}
	}
	for _, f := range t.Fields {
		k := v.Kid(f.Name)
		if k == nil {
			if !f.Optional {
				return fmt.Errorf("per: component %q missing", f.Name)
			}
			continue
		}
		k.T = f.T
		if err := w.value(k, depth+1); err != nil {
			return err
		}
	}
	if len(adds) == 0 {
		return nil
	}
	n := adds[len(adds)-1] + 1
	if err := w.smallNumber(n - 1); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		w.flag(v.Kid(t.ExtFields[i].Name) != nil)
	}
	for _, i := range adds {
		k := v.Kid(t.ExtFields[i].Name)
		k.T = t.ExtFields[i].T
		if err := w.open(k, depth); err != nil {
			return err
		}
	}
	return nil
}

// open writes v as an open type: a length in octets and its padded encoding.
func (w *writer) open(v *Value, depth int) error {
	sub := &writer{}
	if err := sub.value(v, depth+1); err != nil {
		return err
	}
	if len(sub.b) == 0 {
		sub.b = []byte{0} // an empty encoding is one octet of zeros (X.691 11.2.1)
	}
	if err := w.length(len(sub.b)); err != nil {
		return err
	}
	w.putBits(sub.b, 8*len(sub.b))
	return nil
}

func (w *writer) choice(t *Type, v *Value, depth int) error {
	if len(v.Kids) != 1 {
		return errors.New("per: a CHOICE value needs exactly one alternative")
	}
	k := v.Kids[0]
	for i, f := range t.Fields {
		if f.Name == k.Name {
			if t.Extensible {
				w.flag(false)
			}
			w.put(uint64(i), width(uint64(len(t.Fields))))
			k.T = f.T
			return w.value(k, depth+1)
		}
	}
	for i, f := range t.ExtFields {
		if f.Name == k.Name {
			w.flag(true)
			if err := w.smallNumber(i); err != nil {
				return err
			}
			k.T = f.T
			return w.open(k, depth)
		}
	}
	return fmt.Errorf("per: %q is not an alternative", k.Name)
}

// Builders for values written by hand (test vectors, encoders). The writer takes the types from the description,
// so only the top value needs its T.

// V is a value with components: the present components of a SEQUENCE, the one alternative of a CHOICE, or the
// elements of a SEQUENCE OF.
func V(name string, kids ...*Value) *Value { return &Value{Name: name, Kids: kids} }

// I is an INTEGER (or a BOOLEAN, 1 or 0).
func I(name string, x int64) *Value { return &Value{Name: name, Int: x} }

// S is a character string or the name of an ENUMERATED item.
func S(name, s string) *Value { return &Value{Name: name, Str: s} }

// B is a BIT STRING of n bits, an OCTET STRING (n = 8 × len(p)), the contents of an OBJECT IDENTIFIER or the
// octets of an open type.
func B(name string, p []byte, n int) *Value { return &Value{Name: name, Bits: p, NBits: n} }
