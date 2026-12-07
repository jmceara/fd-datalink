package channels_test

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/jmceara/fd-datalink/channels"
	"github.com/jmceara/fd-datalink/internal/siggen"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
	"github.com/jmceara/fd-sdr/dsp"
)

var vdl2Wide = channels.Wide{PassHz: 10000, StopHz: 16500, AttenuationDB: 50}

// toCU8 turns baseband into a dongle's bytes.
func toCU8(x []complex64) []byte {
	out := make([]byte, 2*len(x))
	for i, v := range x {
		out[2*i] = byte(min(max(real(v)*127.5+127.5, 0), 255))
		out[2*i+1] = byte(min(max(imag(v)*127.5+127.5, 0), 255))
	}
	return out
}

// mixAt moves a baseband signal offsetHz away from the center of a rate samples/s input.
func mixAt(t *testing.T, x []complex64, rate int, offsetHz float64) []complex64 {
	nco, err := dsp.NewNCO(float64(rate), offsetHz)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]complex64, len(x))
	nco.Process(out, x)
	return out
}

// A VDL mode 2 burst comes out of the wide bank intact, next to a stronger burst on the adjacent channel, from a
// dongle's bytes and from converted samples, at the rates the planner uses, and at the band edge (its own filter).
func TestSplitterWideChannelDecodes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	data := make([]byte, 120)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	other := make([]byte, 60)
	for _, rate := range []int{1_050_000, 1_200_000, 2_400_000} {
		for _, off := range []float64{-100_000, 75_000, float64(rate)/2 - 13_000} {
			for _, cu8 := range []bool{false, true} {
				x := siggen.VDL2(data, siggen.VDL2Params{Rate: float64(rate), Amp: 0.1, SNRdB: 25, Lead: rate / 50, Tail: rate / 50, Seed: 3})
				y := siggen.VDL2(other, siggen.VDL2Params{Rate: float64(rate), Amp: 0.4, SNRdB: 300, Lead: rate / 60, Tail: rate / 20})
				sum := mixAt(t, x, rate, off)
				adj := mixAt(t, y[:len(sum)], rate, off-25000)
				for i := range sum {
					sum[i] += adj[i]
				}
				var got [][]byte
				dem := vdl2phy.New(func(b vdl2phy.Burst) { got = append(got, b.Data) })
				s, err := channels.NewSplitter(rate)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.AddWide(off, vdl2phy.Rate, vdl2Wide, dem.Push); err != nil {
					t.Fatal(err)
				}
				sum = append(sum, make([]complex64, rate/10)...) // the filters' delay
				edge := off > float64(rate)/2-20_000
				if cu8 {
					raw := toCU8(sum)
					if ok := s.PushCU8(raw); ok == edge {
						t.Fatalf("rate %d offset %.0f: PushCU8 %v", rate, off, ok)
					} else if !ok {
						s.Push(sum)
					}
					s.Flush()
				} else {
					for i := 0; i < len(sum); i += 16384 {
						s.Push(sum[i:min(i+16384, len(sum))])
					}
				}
				if len(got) != 1 || !bytes.Equal(got[0], data) {
					t.Errorf("rate %d offset %.0f cu8 %v: %d bursts", rate, off, cu8, len(got))
				}
			}
		}
	}
}

// BenchmarkSplitterVDL2 is a dongle at 1.2 MS/s carrying four VDL mode 2 channels: the wide bank, the resamplers
// and the demodulators on noise, per second of input.
func BenchmarkSplitterVDL2(b *testing.B) {
	const rate = 1_200_000
	r := rand.New(rand.NewPCG(5, 6))
	raw := make([]byte, 2*rate/10)
	for i := range raw {
		raw[i] = byte(127 + r.NormFloat64()*8)
	}
	s, err := channels.NewSplitter(rate)
	if err != nil {
		b.Fatal(err)
	}
	for _, off := range []float64{-125_000, -75_000, 25_000, 125_000} {
		dem := vdl2phy.New(func(vdl2phy.Burst) {})
		if err := s.AddWide(off, vdl2phy.Rate, vdl2Wide, dem.Push); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 10; j++ {
			s.PushCU8(raw)
		}
	}
}
