package phy

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

const fsT = 48000.0

func bitsRand(seed int64, n int) []byte {
	r := rand.New(rand.NewSource(seed))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Intn(2))
	}
	return b
}

func addImpair(iq []complex64, fo, ph, sigma float64, seed int64) {
	r := rand.New(rand.NewSource(seed))
	for i := range iq {
		s, c := math.Sincos(2*math.Pi*fo*float64(i)/fsT + ph)
		v := complex128(iq[i]) * complex(c, s)
		v += complex(r.NormFloat64()*sigma, r.NormFloat64()*sigma)
		iq[i] = complex64(v)
	}
}

func modBPSK(bits []byte, sps int) []complex64 {
	out := make([]complex64, 0, len(bits)*sps)
	for _, b := range bits {
		v := complex64(complex(float64(2*int(b)-1), 0))
		for k := 0; k < sps; k++ {
			out = append(out, v)
		}
	}
	return out
}

// agreement of soft bits with the sent ones, after the first skip symbols, both polarities, any lag.
func agreement(soft, sent []byte, skip int) float64 {
	best := 0.0
	for lag := -3; lag <= 3; lag++ {
		agree, tot := 0, 0
		for i := skip; i < len(soft)-4; i++ {
			j := i + lag
			if j < 0 || j >= len(sent) {
				continue
			}
			tot++
			if (soft[i] >= 128) == (sent[j] == 1) {
				agree++
			}
		}
		if tot == 0 {
			continue
		}
		f := float64(agree) / float64(tot)
		if f < 0.5 {
			f = 1 - f
		}
		if f > best {
			best = f
		}
	}
	return best
}

func TestBPSK_TracksFrequencyOffsetAndNoise(t *testing.T) {
	const rate = 1200.0
	sent := bitsRand(1, 3000)
	iq := modBPSK(sent, 40)
	addImpair(iq, 25, 1.0, 0.15, 2)
	var soft []byte
	d, err := NewBPSK(fsT, rate, func(s byte) { soft = append(soft, s) })
	if err != nil {
		t.Fatal(err)
	}
	d.Process(iq)
	if got := agreement(soft, sent, 400); got < 0.99 {
		t.Fatalf("agreement %.3f", got)
	}
	if f := d.Freq(fsT); math.Abs(f-25) > 3 {
		t.Fatalf("tracked offset %.2f Hz, want about 25", f)
	}
}

func TestBPSK_RejectsBadArguments(t *testing.T) {
	if _, err := NewBPSK(1000, 600, func(byte) {}); err == nil {
		t.Fatal("2 samples per symbol accepted")
	}
}

func modOQPSK(bits []byte, sps int) []complex64 {
	// bits alternate I, Q; each lasts one bit; the Q stream is offset by one bit.
	n := len(bits)
	out := make([]complex64, (n+2)*sps)
	for k, b := range bits {
		v := float64(2*int(b) - 1)
		start := k * sps
		if k%2 == 0 { // I symbol spans 2 bits centred on its decision time
			for i := 0; i < 2*sps && start+i < len(out); i++ {
				out[start+i] += complex64(complex(v, 0))
			}
		} else {
			for i := 0; i < 2*sps && start+i < len(out); i++ {
				out[start+i] += complex64(complex(0, v))
			}
		}
	}
	return out
}

func TestOQPSK_FindsPhaseAndDemodulates(t *testing.T) {
	const rate = 4800.0 // 10 samples per bit
	sent := bitsRand(7, 2000)
	iq := modOQPSK(sent, 10)
	addImpair(iq, 15, 0.7, 0.12, 8)
	off, score := SearchOffset(iq[:4000], fsT, rate, sent[150:190])
	if score < 0.95 {
		t.Fatalf("search score %.2f at offset %d", score, off)
	}
	var soft []byte
	d, _ := NewOQPSK(fsT, rate, off, func(s byte) { soft = append(soft, s) })
	d.Process(iq)
	if got := agreement(soft, sent, 300); got < 0.97 {
		t.Fatalf("agreement %.3f (offset %d)", got, off)
	}
}

func TestMSK_RemovesCarrierOffset(t *testing.T) {
	const rate = 1200.0
	sps := 40
	sent := bitsRand(3, 2000)
	// differential-free MSK: frequency +-rate/4 per bit value
	iq := make([]complex64, 0, len(sent)*sps)
	ph := 0.0
	for _, b := range sent {
		f := rate / 4
		if b == 0 {
			f = -f
		}
		for k := 0; k < sps; k++ {
			ph += 2 * math.Pi * f / fsT
			iq = append(iq, complex64(cmplx.Rect(1, ph)))
		}
	}
	addImpair(iq, 30, 0.2, 0.05, 4)
	var soft []byte
	d, err := NewMSK(fsT, rate, func(s byte) { soft = append(soft, s) })
	if err != nil {
		t.Fatal(err)
	}
	d.Process(iq)
	if got := agreement(soft, sent, 600); got < 0.97 {
		t.Fatalf("agreement %.3f", got)
	}
}
