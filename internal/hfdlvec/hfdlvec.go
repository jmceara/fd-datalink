// Package hfdlvec builds HFDL test transmissions: link units, network units and system tables wrapped in MPDUs and
// squitters, padded to the data segment of a mode and, when asked, rendered as complex baseband for a reference
// decoder run as an external program. Every unit is built field by field from its public description (see the
// packages under hfdl/), never taken from another decoder.
package hfdlvec

import (
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"

	"github.com/jmceara/fd-datalink/hfdl/frame"
	"github.com/jmceara/fd-datalink/hfdl/hfnpdu"
	"github.com/jmceara/fd-datalink/hfdl/lpdu"
	"github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/internal/siggen"
)

// Test identities: an aircraft address, its flight and the ground station used by the vectors.
const (
	ICAO     = 0xE48C21
	Flight   = "TST123"
	Station  = 13
	Aircraft = 42
)

// Pad returns data followed by the flush octet and zero fill up to the data segment of m.
func Pad(data []byte, m phy.Mode) []byte {
	n := m.Bits() / 8
	if len(data) >= n {
		return data
	}
	return append(append([]byte(nil), data...), make([]byte, n-len(data))...)
}

// Downlink wraps LPDUs in a downlink MPDU from aircraft ac to station gs.
func Downlink(gs, ac uint8, lpdus ...[]byte) []byte {
	b, err := frame.AppendMPDU(nil, &frame.MPDU{GS: gs, Aircraft: ac, UDR: 1}, lpdus)
	if err != nil {
		panic(err)
	}
	return b
}

// Uplink wraps LPDUs in an uplink MPDU from station gs, all for aircraft ac.
func Uplink(gs, ac uint8, lpdus ...[]byte) []byte {
	b, err := frame.AppendMPDU(nil, &frame.MPDU{Uplink: true, GS: gs, UTCSync: true,
		Destinations: []frame.Destination{{Aircraft: ac, DDR: 1, LPDUs: len(lpdus)}}}, lpdus)
	if err != nil {
		panic(err)
	}
	return b
}

// Unnumbered wraps an HFNPDU in an unnumbered data LPDU.
func Unnumbered(h []byte) []byte {
	return (&lpdu.LPDU{Type: lpdu.UnnumberedData, Payload: h}).Append(nil)
}

// Enveloped is an enveloped data HFNPDU around an ACARS block (SOH to the end).
func Enveloped(block []byte) []byte { return append([]byte{0xFF, hfnpdu.EnvelopedData}, block...) }

func appendPosition(dst []byte, typ uint8, flight string, lat, lon float64, secs int) []byte {
	dst = append(dst, 0xFF, typ)
	for i := 0; i < 6; i++ {
		c := byte(' ')
		if i < len(flight) {
			c = flight[i]
		}
		dst = append(dst, c&0x7F)
	}
	var p [5]byte
	frame.SetField(p[:], 0, 20, hfnpdu.CoordBits(lat))
	frame.SetField(p[:], 20, 20, hfnpdu.CoordBits(lon))
	dst = append(dst, p[:]...)
	return binary.LittleEndian.AppendUint16(dst, uint16(secs/2))
}

// Performance is a performance data HFNPDU with the given fields; the counts by rate are 300, 600, 1200 and
// 1800 bit/s.
func Performance(q hfnpdu.Performance) []byte {
	b := appendPosition(nil, hfnpdu.PerformanceData, q.FlightID, q.Lat, q.Lon, q.Seconds)
	b = append(b, q.Version, q.FlightLeg, q.GS, q.FreqID)
	for _, v := range []uint16{q.SearchPrev, q.SearchCur, q.DisabledPrev, q.DisabledCur} {
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	for i := 3; i >= 0; i-- {
		b = append(b, q.RxOK[i])
	}
	for i := 3; i >= 0; i-- {
		b = append(b, q.RxErr[i])
	}
	b = binary.LittleEndian.AppendUint16(b, q.SPDUOK)
	b = append(b, q.SPDUMissed)
	for i := 3; i >= 0; i-- {
		b = append(b, q.Tx[i])
	}
	for i := 3; i >= 0; i-- {
		b = append(b, q.Delivered[i])
	}
	return append(b, q.ChangeCode)
}

// Frequency is a frequency data HFNPDU.
func Frequency(f hfnpdu.Frequency) []byte {
	b := appendPosition(nil, hfnpdu.FrequencyData, f.FlightID, f.Lat, f.Lon, f.Seconds)
	for _, s := range f.Stations {
		var e [6]byte
		e[0] = s.GS & 0x7F
		if s.Reserved {
			e[0] |= 0x80
		}
		frame.SetField(e[:], 8, 20, s.Heard)
		frame.SetField(e[:], 28, 20, s.Tuned)
		b = append(b, e[:]...)
	}
	return b
}

// SystableParts cuts a table into n system table HFNPDUs of nearly equal size (n from 1 to 16).
func SystableParts(t *systable.Table, n int) [][]byte {
	data := t.Encode()
	var out [][]byte
	per := (len(data) + n - 1) / n
	for i := 0; i < n; i++ {
		lo, hi := min(i*per, len(data)), min((i+1)*per, len(data))
		h := []byte{0xFF, hfnpdu.SystemTable, byte(n-1)<<4 | byte(i), 0, 0}
		frame.SetField(h, 3*8+4, 12, uint32(t.Version))
		out = append(out, append(h, data[lo:hi]...))
	}
	return out
}

// SystableRequest is a system table request HFNPDU for the parts set in mask.
func SystableRequest(mask uint16) []byte {
	return binary.LittleEndian.AppendUint16([]byte{0xFF, hfnpdu.SystemTableRequest}, mask)
}

// Echo is a delayed echo HFNPDU.
func Echo(payload []byte) []byte { return append([]byte{0xFF, hfnpdu.DelayedEcho}, payload...) }

// Render turns the vectors into one stream of complex baseband at rate, each burst in its mode (padded) put
// carrierHz above the stream's centre (1440 Hz plus the channel's offset from the centre) with gap samples of
// silence around it. The noise is the one of SNRdB in 3 kHz.
func Render(vs []Vector, rate, carrierHz, snrDB float64, gap int) ([]complex64, error) {
	var out []complex64
	for i, v := range vs {
		x, err := siggen.HFDL(Pad(v.Data, v.Mode), v.Mode, siggen.HFDLParams{Rate: rate, SNRdB: snrDB, Lead: gap, Tail: gap, Seed: uint64(i + 1)})
		if err != nil {
			return nil, err
		}
		n0 := len(out)
		for k, v := range x {
			ph := 2 * math.Pi * carrierHz * float64(n0+k) / rate
			out = append(out, v*complex64(cmplx.Exp(complex(0, ph))))
		}
	}
	return out, nil
}

// WriteCF32 writes samples as interleaved little-endian float32 I and Q.
func WriteCF32(w io.Writer, x []complex64) error {
	b := make([]byte, 8*len(x))
	for i, v := range x {
		binary.LittleEndian.PutUint32(b[8*i:], math.Float32bits(real(v)))
		binary.LittleEndian.PutUint32(b[8*i+4:], math.Float32bits(imag(v)))
	}
	_, err := w.Write(b)
	return err
}
