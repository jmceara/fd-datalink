// Package atnvec builds test transmissions of the ATN over VDL mode 2: application units encoded with the type
// descriptions of vdl2/atn, wrapped in the session, presentation and ACSE layers, then in transport class 4 (ITU-T
// X.224), CLNP (X.233), ISO 8208 packets (X.25) and AVLC frames, ready for the signal generator. Each layer is built
// field by field from its public description, not taken from another decoder.
package atnvec

import (
	"fmt"

	"github.com/jmceara/fd-datalink/vdl2/atn"
	"github.com/jmceara/fd-datalink/vdl2/atn/per"
)

// Addresses of the test aircraft and ground station.
const (
	Aircraft = 0xE48C21
	Ground   = 0x10A2C4
)

// Encode writes v as a value of the named type of the module group ("ulcs", "cm", "cpdlc", "cpdlc2", "adsc").
func Encode(module, typ string, v *per.Value) ([]byte, int, error) {
	r := atn.Registry(module)
	if r == nil || r.Get(typ) == nil {
		return nil, 0, fmt.Errorf("atnvec: no type %s in %s", typ, module)
	}
	v.T = r.Get(typ)
	return per.Encode(v)
}

func oid(s string) []byte {
	b, _ := per.OIDBytes(s, true)
	return b
}

// AARQ wraps an application unit in an association request naming the application (qualifier), inside a Short
// Connect SPDU and a SHORT-CP PPDU.
func AARQ(qual int64, data []byte, nbits int) ([]byte, error) {
	ext := per.V("", per.I("indirect-reference", 3), per.V("encoding", per.B("arbitrary", data, nbits)))
	v := per.V("", per.V("aarq",
		per.B("application-context-name", oid(contextName(qual)), 0),
		per.V("calling-AP-title", per.B("ap-title-form2", oid("1.3.27.0.0.3.1"), 0)),
		per.V("calling-AE-qualifier", per.I("ae-qualifier-form2", qual)),
		per.V("user-information", ext),
	))
	b, _, err := Encode("ulcs", "ACSE-apdu", v)
	return append([]byte{0xE8, 0x02}, b...), err
}

// contextName is the application context name the vectors use for an application: one per application, as on the
// air (the values only need to differ).
func contextName(qual int64) string {
	if qual == atn.QualCM {
		return "1.3.27.3.1"
	}
	return "1.3.27.3.2"
}

// AARE wraps an application unit of the application qual in an accepted association response, inside SAC and
// SHORT-CPA.
func AARE(qual int64, data []byte, nbits int) ([]byte, error) {
	ext := per.V("", per.I("indirect-reference", 3), per.V("encoding", per.B("arbitrary", data, nbits)))
	v := per.V("", per.V("aare",
		per.B("application-context-name", oid(contextName(qual)), 0),
		per.I("result", 0),
		per.V("result-source-diagnostic", per.I("acse-service-user", 0)),
		per.V("user-information", ext),
	))
	b, _, err := Encode("ulcs", "ACSE-apdu", v)
	return append([]byte{0xF0, 0x02}, b...), err
}

// Data wraps an application unit as fully encoded presentation data of the application context (the data
// transfer phase: the session adds nothing).
func Data(data []byte, nbits int) ([]byte, error) {
	v := per.V("", per.V("", per.I("presentation-context-identifier", 3), per.V("presentation-data-values", per.B("arbitrary", data, nbits))))
	b, _, err := Encode("ulcs", "Fully-encoded-data", v)
	return b, err
}

// TPDU is a class 4 data unit in normal format to the reference dst, end of TSDU.
func TPDU(dst uint16, nr int, tsdu []byte) []byte {
	return append([]byte{4, 0xF0, byte(dst >> 8), byte(dst), 0x80 | byte(nr&0x7F)}, tsdu...)
}

var (
	nsapGround   = []byte{0x47, 0x00, 0x27, 0x81, 0x42, 0x52, 0x41, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x10, 0xA2, 0xC4, 0x00, 0x00, 0x01}
	nsapAircraft = []byte{0x47, 0x00, 0x27, 0x41, 0x42, 0x52, 0x41, 0x00, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0xE4, 0x8C, 0x21, 0x00, 0x00, 0x02}
)

// CLNP is a data PDU without segmentation from the aircraft to the ground or the other way.
func CLNP(fromAir bool, data []byte) []byte {
	src, dst := nsapGround, nsapAircraft
	if fromAir {
		src, dst = nsapAircraft, nsapGround
	}
	h := []byte{0x81, 0, 0x01, 20, 0x1C, 0, 0, 0, 0, byte(len(dst))}
	h = append(h, dst...)
	h = append(h, byte(len(src)))
	h = append(h, src...)
	h[1] = byte(len(h))
	n := len(h) + len(data)
	h[5], h[6] = byte(n>>8), byte(n)
	return append(h, data...)
}

// X25 is a modulo 8 data packet on logical channel 1.
func X25(ps, pr int, data []byte) []byte {
	return append([]byte{0x10, 0x01, byte(pr&7)<<5 | byte(ps&7)<<1}, data...)
}

// address encodes a four-octet AVLC address (ETSI EN 301 841-2 table 5.1a); last marks the end of the address field.
func address(typ, addr uint32, status, last bool) []byte {
	v := typ<<24 | addr&0xFFFFFF
	if status {
		v |= 1 << 27
	}
	var raw uint32
	for i := 0; i < 28; i++ {
		raw |= (v >> i & 1) << (27 - i)
	}
	out := make([]byte, 4)
	for i := range out {
		out[i] = byte(raw>>(7*i)&0x7F) << 1
	}
	if last {
		out[3] |= 1
	}
	return out
}

// Frame is an AVLC information frame between the test aircraft and ground station, without its check sequence.
func Frame(fromAir bool, ns, nr int, info []byte) []byte {
	var f []byte
	if fromAir {
		f = append(address(4, Ground, false, false), address(1, Aircraft, false, true)...)
	} else {
		f = append(address(1, Aircraft, false, false), address(4, Ground, false, true)...)
	}
	f = append(f, byte(nr&7)<<5|byte(ns&7)<<1)
	return append(f, info...)
}

// Burst is the bit stream of a transmission carrying the frames: each between flags, check sequence added, zeros
// stuffed after five ones; the first bit in the most significant bit of the first octet.
func Burst(frames ...[]byte) []byte {
	var data []byte
	n := 0
	put := func(b byte) {
		if n%8 == 0 {
			data = append(data, 0)
		}
		data[n/8] |= b << (7 - n%8)
		n++
	}
	flag := func() {
		for _, b := range []byte{0, 1, 1, 1, 1, 1, 1, 0} {
			put(b)
		}
	}
	for _, p := range frames {
		crc := uint16(0xFFFF)
		for _, b := range p {
			crc ^= uint16(b)
			for i := 0; i < 8; i++ {
				crc = crc>>1 ^ 0x8408*(crc&1)
			}
		}
		p = append(append([]byte(nil), p...), byte(^crc), byte(^crc>>8))
		flag()
		ones := 0
		for _, o := range p {
			for i := 0; i < 8; i++ {
				b := o >> i & 1
				put(b)
				if b == 0 {
					ones = 0
				} else if ones++; ones == 5 {
					put(0)
					ones = 0
				}
			}
		}
	}
	flag()
	return data
}

// Wrap puts one TSDU in a whole frame: COTP DT, CLNP, X.25 and AVLC.
func Wrap(fromAir bool, ref uint16, seq int, tsdu []byte) []byte {
	return Frame(fromAir, seq, seq, X25(seq, seq, CLNP(fromAir, TPDU(ref, seq, tsdu))))
}

// LREF is a CLNP data unit with the compressed header of the ATN mobile SNDCF: type 1 (segmenting permitted, not a
// segment), priority 0, lifetime 10 s, no flags, the local reference (two octets when it is over 127) and the data
// unit identifier id.
func LREF(lref, id uint16, data []byte) []byte {
	h := []byte{0x10, 20, 0}
	if lref > 0x7F {
		h = append(h, 0x80|byte(lref>>8), byte(lref))
	} else {
		h = append(h, byte(lref))
	}
	h = append(h, byte(id>>8), byte(id))
	return append(h, data...)
}

// WrapLREF puts one TSDU in a whole frame like Wrap, with a compressed CLNP header instead of the full one.
func WrapLREF(fromAir bool, ref uint16, seq int, lref uint16, tsdu []byte) []byte {
	return Frame(fromAir, seq, seq, X25(seq, seq, LREF(lref, uint16(seq), TPDU(ref, seq, tsdu))))
}
