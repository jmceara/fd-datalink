package per

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Formatter renders some values in a way of its own (a latitude in degrees and minutes, a time of day). It
// returns false to leave the value to the generic rendering.
type Formatter func(v *Value) (string, bool)

// Text renders the value as indented lines "name: value", one component per line. f may be nil.
func (v *Value) Text(f Formatter) string {
	var b strings.Builder
	v.write(&b, f, 0)
	return strings.TrimRight(b.String(), "\n")
}

func (v *Value) write(b *strings.Builder, f Formatter, indent int) {
	if v == nil {
		return
	}
	pad := strings.Repeat(" ", indent)
	label := v.Name
	if label == "" {
		label = v.T.TypeName()
	}
	if f != nil {
		if s, ok := f(v); ok {
			fmt.Fprintf(b, "%s%s: %s\n", pad, label, s)
			return
		}
	}
	t := resolve(v.T)
	if v.Unknown || t == nil {
		fmt.Fprintf(b, "%s%s: %s (%d octets, not decoded)\n", pad, label, hex.EncodeToString(v.Bits), len(v.Bits))
		return
	}
	switch t.Kind {
	case KSeq:
		if len(v.Kids) == 0 {
			fmt.Fprintf(b, "%s%s: (none)\n", pad, label)
			return
		}
		fmt.Fprintf(b, "%s%s:\n", pad, label)
		for _, k := range v.Kids {
			k.write(b, f, indent+1)
		}
	case KSeqOf:
		fmt.Fprintf(b, "%s%s:\n", pad, label)
		for _, k := range v.Kids {
			k.write(b, f, indent+1)
		}
	case KChoice:
		if len(v.Kids) != 1 {
			fmt.Fprintf(b, "%s%s: ?\n", pad, label)
			return
		}
		k := v.Kids[0]
		if kt := resolve(k.T); kt != nil && kt.Kind == KNull && !k.Unknown {
			fmt.Fprintf(b, "%s%s: %s%s\n", pad, label, k.Name, doc(t, k.Name))
			return
		}
		if v.Name == "" {
			if d := doc(t, k.Name); d != "" {
				fmt.Fprintf(b, "%s%s\n", pad, strings.TrimPrefix(d, " - "))
			}
			k.write(b, f, indent)
			return
		}
		fmt.Fprintf(b, "%s%s:%s\n", pad, label, doc(t, k.Name))
		k.write(b, f, indent+1)
	default:
		fmt.Fprintf(b, "%s%s: %s\n", pad, label, v.Scalar())
	}
}

// doc is " - text" for an alternative that carries a text, "" otherwise.
func doc(t *Type, alt string) string {
	for _, fs := range [][]Field{t.Fields, t.ExtFields} {
		for _, f := range fs {
			if f.Name == alt && f.Doc != "" {
				return " - " + f.Doc
			}
		}
	}
	return ""
}

// Scalar renders a value that has no components.
func (v *Value) Scalar() string {
	t := resolve(v.T)
	if t == nil || v.Unknown {
		return hex.EncodeToString(v.Bits)
	}
	switch t.Kind {
	case KBool:
		if v.Int != 0 {
			return "true"
		}
		return "false"
	case KNull:
		return "null"
	case KInt:
		for _, it := range t.Items {
			if it.Value == v.Int {
				return it.Name
			}
		}
		return Physical(t, v.Int)
	case KEnum:
		return v.Str
	case KBits:
		if len(t.Items) > 0 {
			var set []string
			for _, it := range t.Items {
				if int(it.Value) < v.NBits && v.Bits[it.Value/8]>>(7-uint(it.Value%8))&1 != 0 {
					set = append(set, it.Name)
				}
			}
			if len(set) > 0 {
				return strings.Join(set, ", ")
			}
		}
		return fmt.Sprintf("%s (%d bits)", hex.EncodeToString(v.Bits), v.NBits)
	case KOctets:
		return hex.EncodeToString(v.Bits)
	case KString:
		return v.Str
	case KOID:
		return OIDString(v.Bits, true)
	case KRelOID:
		return OIDString(v.Bits, false)
	}
	return hex.EncodeToString(v.Bits)
}

// Physical is an INTEGER of t in the unit of t: the value times the scale, with as many decimals as the scale has,
// and the unit after it.
func Physical(t *Type, x int64) string {
	s := strconv.FormatInt(x, 10)
	if t.Scale != 0 && t.Scale != 1 {
		dec := 0
		for sc := t.Scale; sc < 1 && dec < 6; sc *= 10 {
			dec++
		}
		s = strconv.FormatFloat(math.Round(float64(x)*t.Scale*math.Pow10(dec))/math.Pow10(dec), 'f', dec, 64)
	}
	if t.Unit != "" {
		s += " " + t.Unit
	}
	return s
}

// OIDString renders the contents octets of an OBJECT IDENTIFIER (first two arcs joined in the first number, X.690
// 8.19) or of a RELATIVE-OID as dotted numbers.
func OIDString(p []byte, absolute bool) string {
	var arcs []uint64
	var cur uint64
	for _, c := range p {
		if cur > math.MaxUint64>>7 {
			return hex.EncodeToString(p)
		}
		cur = cur<<7 | uint64(c&0x7F)
		if c&0x80 == 0 {
			arcs = append(arcs, cur)
			cur = 0
		}
	}
	var s []string
	for i, a := range arcs {
		if i == 0 && absolute {
			x := min(a/40, 2)
			s = append(s, strconv.FormatUint(x, 10), strconv.FormatUint(a-40*x, 10))
			continue
		}
		s = append(s, strconv.FormatUint(a, 10))
	}
	return strings.Join(s, ".")
}

// OIDBytes is the contents octets of the dotted OBJECT IDENTIFIER (absolute) or RELATIVE-OID.
func OIDBytes(dotted string, absolute bool) ([]byte, error) {
	parts := strings.Split(dotted, ".")
	var arcs []uint64
	for _, p := range parts {
		a, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil, err
		}
		arcs = append(arcs, a)
	}
	if absolute {
		if len(arcs) < 2 {
			return nil, fmt.Errorf("per: OBJECT IDENTIFIER %q needs two arcs", dotted)
		}
		arcs = append([]uint64{arcs[0]*40 + arcs[1]}, arcs[2:]...)
	}
	var out []byte
	for _, a := range arcs {
		var tmp []byte
		tmp = append(tmp, byte(a&0x7F))
		for a >>= 7; a > 0; a >>= 7 {
			tmp = append(tmp, byte(a&0x7F)|0x80)
		}
		for i := len(tmp) - 1; i >= 0; i-- {
			out = append(out, tmp[i])
		}
	}
	return out, nil
}
