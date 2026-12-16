package phy_test

import (
	"bytes"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/jmceara/fd-datalink/hfdl/phy"
	"github.com/jmceara/fd-datalink/internal/siggen"
)

// lead is the silence before a synthetic burst, in samples at phy.InputRate.
const lead = 4000

func payload(m phy.Mode, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, 7))
	d := make([]byte, m.Bits()/8)
	for i := range d {
		d[i] = byte(r.Uint32())
	}
	// the last octets stay zero, as the flush of the code leaves them
	return d[:len(d)-1]
}

// run pushes x in uneven blocks, then 6 s of silence (a burst found at the end still completes), and returns the
// bursts.
func run(t *testing.T, x []complex64) ([]phy.Burst, phy.Counters) {
	t.Helper()
	var got []phy.Burst
	d := phy.New(func(b phy.Burst) { got = append(got, b) })
	for i, n := 0, 0; i < len(x); i += n {
		n = 100 + (i/7)%1500
		d.Push(x[i:min(i+n, len(x))])
	}
	d.Push(make([]complex64, 6*phy.InputRate))
	return got, d.Counters()
}

func burst(t *testing.T, data []byte, m phy.Mode, p siggen.HFDLParams) []complex64 {
	t.Helper()
	p.Rate = phy.InputRate
	if p.Lead == 0 {
		p.Lead = lead
	}
	p.Tail = 2000
	x, err := siggen.HFDL(data, m, p)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func sameData(b phy.Burst, data []byte) bool {
	return len(b.Data) >= len(data) && bytes.Equal(b.Data[:len(data)], data)
}

func TestLoopbackEveryMode(t *testing.T) {
	for i, m := range phy.Modes() {
		for _, off := range []float64{-45, 0, 38.5} {
			data := payload(m, uint64(i))
			x := burst(t, data, m, siggen.HFDLParams{SNRdB: 30, OffsetHz: off, Seed: uint64(i)})
			got, _ := run(t, x)
			if len(got) != 1 {
				t.Fatalf("%v offset %.1f: %d bursts", m, off, len(got))
			}
			b := got[0]
			if b.Mode != m || !sameData(b, data) || b.Errors != 0 || b.Bits != m.Bits() {
				t.Fatalf("%v offset %.1f: mode %v, %d errors, %d bits, data ok %v", m, off, b.Mode, b.Errors, b.Bits, sameData(b, data))
			}
			if math.Abs(b.OffsetHz-off) > 1 {
				t.Errorf("%v: offset %.1f measured %.2f", m, off, b.OffsetHz)
			}
			// the preamble starts after the filter span of the generator and the prekey
			want := float64(lead) + (12+448)*float64(phy.InputRate)/phy.SymbolRate
			if math.Abs(float64(b.Start)-want) > 2 {
				t.Errorf("%v: start %d, want %.0f", m, b.Start, want)
			}
		}
	}
}

// Thresholds measured in 3 kHz on a fixed path, with margin: the slow modes decode well below 0 dB.
func TestLoopbackInNoise(t *testing.T) {
	cases := []struct {
		m     phy.Mode
		snrDB float64
	}{
		{phy.Mode{BitRate: 300}, 2},
		{phy.Mode{BitRate: 600}, 5},
		{phy.Mode{BitRate: 1200}, 9},
		{phy.Mode{BitRate: 1800, Long: true}, 15},
	}
	for _, c := range cases {
		for seed := uint64(1); seed <= 3; seed++ {
			data := payload(c.m, seed)
			got, _ := run(t, burst(t, data, c.m, siggen.HFDLParams{SNRdB: c.snrDB, OffsetHz: 12, Seed: seed}))
			if len(got) != 1 || !sameData(got[0], data) {
				t.Fatalf("%v at %.0f dB, seed %d: %d bursts", c.m, c.snrDB, seed, len(got))
			}
		}
	}
}

// Two fading paths 2 ms apart (the ITU-R F.1487 "moderate" channel: 1 Hz spread), a clock error and a carrier error.
func TestLoopbackFadingMultipath(t *testing.T) {
	paths := []siggen.HFDLPath{{DopplerHz: 1}, {DelayS: 0.002, DopplerHz: 1}}
	ok := 0
	for seed := uint64(1); seed <= 6; seed++ {
		m := phy.Mode{BitRate: 600}
		data := payload(m, seed)
		got, _ := run(t, burst(t, data, m, siggen.HFDLParams{SNRdB: 18, OffsetHz: -20, ClockPPM: 30, Paths: paths, Seed: seed}))
		if len(got) == 1 && sameData(got[0], data) {
			ok++
		}
	}
	// a fade can take a whole burst away; most must come through
	if ok < 5 {
		t.Fatalf("%d of 6 bursts decoded", ok)
	}
}

// An echo as strong as the direct path, 2 ms late: the correlation crosses the gate well before its peak, which the
// search must still find.
func TestLoopbackStaticEcho_RegressionEarlyTrigger(t *testing.T) {
	paths := []siggen.HFDLPath{{}, {DelayS: 0.002}}
	for _, m := range []phy.Mode{{BitRate: 300}, {BitRate: 1800}} {
		data := payload(m, 3)
		got, _ := run(t, burst(t, data, m, siggen.HFDLParams{SNRdB: 30, OffsetHz: 12, Paths: paths, Seed: 3}))
		if len(got) != 1 || !sameData(got[0], data) {
			t.Fatalf("%v: %d bursts", m, len(got))
		}
	}
}

// Noise that stops (a gap in the input): the edge of the gap once passed as a preamble.
func TestNoiseMakesNoBursts_RegressionGapEdge(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	x := make([]complex64, 60*phy.InputRate)
	for i := range x {
		x[i] = complex(float32(r.NormFloat64()*0.05), float32(r.NormFloat64()*0.05))
	}
	got, c := run(t, x)
	if len(got) != 0 || c.Preambles != 0 {
		t.Fatalf("%d bursts, counters %+v", len(got), c)
	}
	d := phy.New(func(phy.Burst) {})
	d.Push(x[:5*phy.InputRate])
	if n := d.NoiseDB(); math.Abs(n-10*math.Log10(2*0.05*0.05*2800.0/phy.InputRate)) > 3 {
		t.Errorf("noise floor %.1f dB", n)
	}
}

func TestBurstsBackToBack(t *testing.T) {
	m := phy.Mode{BitRate: 1200}
	var x []complex64
	var want [][]byte
	for seed := uint64(1); seed <= 3; seed++ {
		data := payload(m, seed+10)
		want = append(want, data)
		x = append(x, burst(t, data, m, siggen.HFDLParams{SNRdB: 25, Lead: 200, Seed: seed})...)
	}
	got, _ := run(t, x)
	if len(got) != len(want) {
		t.Fatalf("%d bursts, want %d", len(got), len(want))
	}
	for i := range want {
		if !sameData(got[i], want[i]) {
			t.Fatalf("burst %d differs", i)
		}
	}
}

func TestReceiverSeparatesChannels(t *testing.T) {
	// three channels 3 kHz apart in a 96 kHz stream, each with its own burst
	const rate = 96000
	centre := 13300e3
	freqs := []float64{13270e3, 13273e3, 13276e3}
	modes := []phy.Mode{{BitRate: 300}, {BitRate: 1800}, {BitRate: 600, Long: true}}
	var x []complex64
	var want [][]byte
	for i, f := range freqs {
		data := payload(modes[i], uint64(20+i))
		want = append(want, data)
		b, err := siggen.HFDL(data, modes[i], siggen.HFDLParams{Rate: rate, SNRdB: 30, Lead: 10000, Tail: 20000, Seed: uint64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		shift := 2 * math.Pi * (f + phy.CarrierHz - centre) / rate
		for len(x) < len(b) {
			x = append(x, 0)
		}
		for n, v := range b {
			s, c := math.Sincos(shift * float64(n))
			x[n] += v * complex(float32(c), float32(s))
		}
	}
	got := make([][]phy.Burst, len(freqs))
	rx, err := phy.NewReceiver(rate, centre, freqs, func(ch int, b phy.Burst) { got[ch] = append(got[ch], b) })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(x); i += 9600 {
		rx.Push(x[i:min(i+9600, len(x))])
	}
	rx.Push(make([]complex64, rate))
	rx.Flush()
	for i := range freqs {
		if len(got[i]) != 1 || got[i][0].Mode != modes[i] || !sameData(got[i][0], want[i]) {
			t.Fatalf("channel %d: %d bursts", i, len(got[i]))
		}
	}
	if _, err := phy.NewReceiver(rate, centre, []float64{centre + 60e3}, func(int, phy.Burst) {}); err == nil {
		t.Fatal("no error for a channel outside the stream")
	}
}

func FuzzPush(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3}, uint16(17))
	f.Fuzz(func(t *testing.T, raw []byte, block uint16) {
		x := make([]complex64, len(raw)/2)
		for i := range x {
			x[i] = complex(float32(int8(raw[2*i]))/64, float32(int8(raw[2*i+1]))/64)
		}
		d := phy.New(func(phy.Burst) {})
		n := int(block)%500 + 1
		for i := 0; i < len(x); i += n {
			d.Push(x[i:min(i+n, len(x))])
		}
	})
}

func BenchmarkDemodIdle(b *testing.B) {
	r := rand.New(rand.NewPCG(8, 9))
	x := make([]complex64, phy.InputRate)
	for i := range x {
		x[i] = complex(float32(r.NormFloat64()*0.05), float32(r.NormFloat64()*0.05))
	}
	d := phy.New(func(phy.Burst) {})
	b.SetBytes(int64(len(x)) * 8)
	b.ResetTimer()
	for range b.N {
		d.Push(x)
	}
}

func BenchmarkDemodBurst(b *testing.B) {
	m := phy.Mode{BitRate: 1800}
	x, _ := siggen.HFDL(make([]byte, m.Bits()/8), m, siggen.HFDLParams{Rate: phy.InputRate, SNRdB: 12, Lead: 1000, Tail: 1000})
	d := phy.New(func(phy.Burst) {})
	b.ResetTimer()
	for range b.N {
		d.Push(x)
	}
}

// Start and End of a burst bound its samples at the input rate.
func TestBurstEnd(t *testing.T) {
	m := phy.Mode{BitRate: 1800}
	x, err := siggen.HFDL(payload(m, 5), m, siggen.HFDLParams{Rate: phy.InputRate, SNRdB: 30, Lead: lead, Tail: 6000, Seed: 4})
	if err != nil {
		t.Fatal(err)
	}
	var got []phy.Burst
	d := phy.New(func(b phy.Burst) { got = append(got, b) })
	d.Push(x)
	d.Push(make([]complex64, 8000))
	if len(got) != 1 {
		t.Fatalf("%d bursts", len(got))
	}
	b := got[0]
	// the burst ends where the tail of silence begins; it starts after the lead and the pre-key
	if end := int64(len(x) - 6000); b.Start <= lead || math.Abs(float64(b.End-end)) > 400 {
		t.Fatalf("start %d end %d, signal from %d to %d", b.Start, b.End, lead, end)
	}
}
