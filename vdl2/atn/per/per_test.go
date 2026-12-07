package per

import (
	"bytes"
	"math/rand"
	"testing"
)

// Encodings worked out by hand from ITU-T X.691 (unaligned variant).

func link(t *testing.T, ts ...*Type) *Registry {
	t.Helper()
	r := NewRegistry()
	r.Add(ts...)
	if err := r.Link(); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConstrainedInteger(t *testing.T) {
	ty := &Type{Name: "T", Kind: KInt, Lb: -60, Ub: 7000, HasLb: true, HasUb: true}
	link(t, ty)
	// range 7061 needs 13 bits; 350 - (-60) = 410 = 0b0000110011010.
	b, n, err := Encode(&Value{T: ty, Int: 350})
	if err != nil || n != 13 || !bytes.Equal(b, []byte{0x0C, 0xD0}) {
		t.Fatalf("encode: %x %d %v", b, n, err)
	}
	v, used, err := Decode(ty, b)
	if err != nil || used != 13 || v.Int != 350 {
		t.Fatalf("decode: %+v %d %v", v, used, err)
	}
}

func TestExtensibleIntegerOutsideRoot(t *testing.T) {
	ty := &Type{Name: "T", Kind: KInt, Lb: 1, Ub: 127, HasLb: true, HasUb: true, Ext: true}
	link(t, ty)
	// Outside the root: extension bit 1, a length of one octet, then the two's complement 200 needs two octets.
	b, n, err := Encode(&Value{T: ty, Int: 200})
	if err != nil || n != 1+8+16 {
		t.Fatalf("encode: %x %d %v", b, n, err)
	}
	v, _, err := Decode(ty, b)
	if err != nil || v.Int != 200 {
		t.Fatalf("decode: %+v %v", v, err)
	}
}

func TestFullyEncodedDataVector(t *testing.T) {
	pdv := Seq(
		Opt("transfer-syntax-name", OID()),
		F("presentation-context-identifier", &Type{Kind: KInt, Lb: 1, Ub: 127, HasLb: true, HasUb: true, Ext: true}),
		F("presentation-data-values", Choice(Field{Name: "single-ASN1-type", T: Open(), Tag: 0}, Field{Name: "octet-aligned", T: Octets(0, -1), Tag: 1}, Field{Name: "arbitrary", T: Bits(0, -1), Tag: 2})),
	)
	pdv.Name = "PDV-list"
	fed := &Type{Name: "Fully-encoded-data", Kind: KSeqOf, Lb: 1, Ub: 1, HasLb: true, HasUb: true, Ext: true, Elem: Ref("PDV-list")}
	link(t, pdv, fed)
	v := V("", V("", I("presentation-context-identifier", 3), V("presentation-data-values", B("arbitrary", []byte{0xAB}, 8))))
	v.T = fed
	// 0 (size in root) 0 (no syntax name) 0 (context in root) 0000010 (3-1) 10 (arbitrary) 00001000 (8 bits) 10101011
	b, n, err := Encode(v)
	if err != nil || n != 28 || !bytes.Equal(b, []byte{0x00, 0xA0, 0x8A, 0xB0}) {
		t.Fatalf("encode: %x %d %v", b, n, err)
	}
	got, err := DecodeAll(fed, b)
	if err != nil {
		t.Fatal(err)
	}
	a := got.Kids[0].Path("presentation-data-values", "arbitrary")
	if a == nil || a.NBits != 8 || a.Bits[0] != 0xAB {
		t.Fatalf("decoded %s", got.Text(nil))
	}
}

func TestStringsAndOID(t *testing.T) {
	ia5 := String(IA5, 2, 8)
	ia5.Name = "Flight"
	num := String(Numeric, 12, 12)
	num.Name = "Num"
	oid := OID()
	oid.Name = "O"
	link(t, ia5, num, oid)
	for _, c := range []struct {
		v    *Value
		bits int
	}{
		{&Value{T: ia5, Str: "BAW123"}, 3 + 6*7},
		{&Value{T: num, Str: "121500 13500"}, 12 * 4},
	} {
		b, n, err := Encode(c.v)
		if err != nil || n != c.bits {
			t.Fatalf("%q: %d bits, %v", c.v.Str, n, err)
		}
		v, _, err := Decode(c.v.T, b)
		if err != nil || v.Str != c.v.Str {
			t.Fatalf("%q: read %q %v", c.v.Str, v.Str, err)
		}
	}
	ob, err := OIDBytes("1.3.27.3.1", true)
	if err != nil || !bytes.Equal(ob, []byte{0x2B, 0x1B, 0x03, 0x01}) {
		t.Fatalf("oid %x %v", ob, err)
	}
	if s := OIDString(ob, true); s != "1.3.27.3.1" {
		t.Fatal(s)
	}
}

func TestUnknownExtensionsAreSkipped(t *testing.T) {
	// A newer writer added an alternative and a component; an older reader steps over both.
	newer := &Type{Name: "C", Kind: KChoice, Extensible: true, Fields: []Field{F("a", Null()), F("b", Int(0, 3))},
		ExtFields: []Field{F("c", Int(0, 1000))}}
	older := &Type{Name: "C", Kind: KChoice, Extensible: true, Fields: []Field{F("a", Null()), F("b", Int(0, 3))}}
	link(t, newer)
	link(t, older)
	b, _, err := Encode(&Value{T: newer, Kids: []*Value{I("c", 999)}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := DecodeAll(older, b)
	if err != nil || len(v.Kids) != 1 || !v.Kids[0].Unknown {
		t.Fatalf("%+v %v", v, err)
	}
	sNew := &Type{Name: "S", Kind: KSeq, Extensible: true, Fields: []Field{F("x", Int(0, 7))}, ExtFields: []Field{Opt("y", Int(0, 255))}}
	sOld := &Type{Name: "S", Kind: KSeq, Extensible: true, Fields: []Field{F("x", Int(0, 7))}}
	link(t, sNew)
	link(t, sOld)
	b, _, err = Encode(&Value{T: sNew, Kids: []*Value{I("x", 5), I("y", 200)}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = DecodeAll(sOld, b)
	if err != nil || v.Kid("x").Int != 5 || len(v.Kids) != 2 || !v.Kids[1].Unknown {
		t.Fatalf("%s %v", v.Text(nil), err)
	}
	v, err = DecodeAll(sNew, b)
	if err != nil || v.Kid("y") == nil || v.Kid("y").Int != 200 {
		t.Fatalf("%s %v", v.Text(nil), err)
	}
}

func TestPhysicalUnits(t *testing.T) {
	ty := &Type{Kind: KInt, Scale: 0.005, Unit: "Megahertz"}
	if s := Physical(ty, 27390); s != "136.950 Megahertz" {
		t.Fatal(s)
	}
	ty = &Type{Kind: KInt, Scale: 10, Unit: "Feet"}
	if s := Physical(ty, 350); s != "3500 Feet" {
		t.Fatal(s)
	}
}

func TestHostileInputNeverPanics(t *testing.T) {
	inner := &Type{Name: "L", Kind: KSeqOf, Elem: Ref("N")}
	n := Seq(Opt("next", Ref("L")), F("x", Int(0, 1)), F("s", String(IA5, 0, -1)), F("o", Open()))
	n.Name = "N"
	n.Extensible = true
	link(t, inner, n)
	rng := rand.New(rand.NewSource(3))
	for i := 0; i < 20000; i++ {
		p := make([]byte, rng.Intn(64))
		rng.Read(p)
		Decode(n, p)
		Decode(inner, p)
	}
}
