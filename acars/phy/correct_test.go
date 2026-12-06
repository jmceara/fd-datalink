package phy

import (
	"math/rand/v2"
	"testing"
)

// goodBlock returns the bytes the CRC covers (chars after SOH through ETX with
// parity, then the BCS) for a made-up block, and its parity-protected length.
func goodBlock(text string) (buf []byte, nPar int) {
	body := []byte{withParity('2')}
	for _, c := range []byte(".N123AB") {
		body = append(body, withParity(c))
	}
	body = append(body, withParity(0x15), withParity('H'), withParity('1'), withParity('4'), withParity(chSTX))
	for _, c := range []byte(text) {
		body = append(body, withParity(c))
	}
	body = append(body, withParity(chETX))
	c := CRC16(0, body)
	return append(body, byte(c), byte(c>>8)), len(body)
}

// toneError flips the single bit at position p (byte*8+bit).
func toneError(buf []byte, p int) { buf[p/8] ^= 1 << uint(p%8) }

func flat(n int, rng *rand.Rand) []float32 {
	c := make([]float32, 8*n)
	for i := range c {
		c[i] = 0.5 + 0.5*rng.Float32() // every bit looks reliable...
	}
	return c
}

func TestCorrector_CleanBlockNeedsNoFlip(t *testing.T) {
	buf, nPar := goodBlock("HELLO WORLD 12345")
	var c corrector
	n, ok := c.run(buf, nPar, flat(len(buf), rand.New(rand.NewPCG(1, 2))), 3, 20000, make([]int, 8))
	if !ok || n != 0 {
		t.Fatalf("n=%d ok=%v", n, ok)
	}
}

func TestCorrector_FlipsAtKnownPositionsAreRepaired(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	var c corrector
	refused := 0
	defer func() {
		t.Logf("refused %d of 900", refused)
		if refused > 45 {
			t.Errorf("%d of 900 repairable blocks refused", refused)
		}
	}()
	for trial := 0; trial < 300; trial++ {
		clean, nPar := goodBlock("POS N40123W073456 FL350 TAS450 OAT-45 WND 270/65")
		for w := 1; w <= 3; w++ {
			buf := append([]byte(nil), clean...)
			conf := flat(len(buf), rng)
			want := map[int]bool{}
			for len(want) < w { // errors where the soft decision is least sure
				p := rng.IntN(8 * len(buf))
				want[p] = true
			}
			for p := range want {
				toneError(buf, p)
				conf[p] = 0.01 * rng.Float32()
			}
			out := make([]int, 8)
			n, ok := c.run(buf, nPar, conf, 3, 20000, out)
			if !ok {
				refused++ // ambiguous or out of the pool: allowed, but never a wrong answer
				continue
			}
			if n != w {
				t.Fatalf("trial %d w=%d: n=%d", trial, w, n)
			}
			for _, p := range out[:n] {
				if !want[p] {
					t.Fatalf("trial %d: flipped %d, not an injected error", trial, p)
				}
				toneError(buf, p)
			}
			if string(buf) != string(clean) {
				t.Fatalf("trial %d w=%d: not restored", trial, w)
			}
		}
	}
}

// A damaged block must never be turned into a different "valid" one: when
// the errors are on bits the soft decision trusts, the answer is a refusal.
func TestCorrector_NeverInventsABlock(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	var c corrector
	clean, nPar := goodBlock("THE QUICK BROWN FOX JUMPS OVER THE LAZY DOG 0123456789")
	wrong := 0
	for trial := 0; trial < 3000; trial++ {
		buf := append([]byte(nil), clean...)
		conf := flat(len(buf), rng) // all bits look equally reliable
		for k := 0; k < 5+rng.IntN(20); k++ {
			toneError(buf, rng.IntN(8*len(buf)))
		}
		out := make([]int, 8)
		n, ok := c.run(buf, nPar, conf, 3, 20000, out)
		if !ok {
			continue
		}
		for _, p := range out[:n] {
			toneError(buf, p)
		}
		if CRC16(0, buf) != 0 {
			t.Fatalf("trial %d: accepted a block whose BCS does not close", trial)
		}
		for i := 0; i < nPar; i++ {
			if !parityOK(buf[i]) {
				t.Fatalf("trial %d: accepted a block with bad parity", trial)
			}
		}
		if string(buf) != string(clean) {
			wrong++
		}
	}
	t.Logf("damaged blocks accepted as a different block: %d of 3000", wrong)
	if wrong > 0 {
		t.Errorf("%d false blocks", wrong)
	}
}

func TestCorrector_BudgetBoundsTheWork(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	var c corrector
	clean, nPar := goodBlock("TEXT TEXT TEXT TEXT TEXT TEXT TEXT TEXT")
	buf := append([]byte(nil), clean...)
	for k := 0; k < 30; k++ {
		toneError(buf, rng.IntN(8*len(buf)))
	}
	c.run(buf, nPar, flat(len(buf), rng), 3, 500, make([]int, 8))
	if c.trials > 501 {
		t.Fatalf("%d trials with a budget of 500", c.trials)
	}
}

// FuzzFinish drives the assembler with arbitrary soft values: whatever the
// bits are, a block comes out only if its BCS closes and its parity is right.
func FuzzFinish(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5}, uint8(30))
	f.Add([]byte("AB"), uint8(200))
	f.Fuzz(func(t *testing.T, seed []byte, endAt uint8) {
		d, _ := New(Config{SampleRate: 12000, OnFrame: func(fr *Frame) {
			t.Helper()
			var all []byte
			all = append(all, withParity(fr.Mode))
			for _, c := range fr.Addr {
				all = append(all, withParity(c))
			}
			all = append(all, withParity(fr.Ack), withParity(fr.Label[0]), withParity(fr.Label[1]), withParity(fr.BlockID))
			if fr.HasSTX {
				all = append(all, withParity(chSTX))
			}
			for _, c := range fr.Text {
				all = append(all, withParity(c))
			}
			all = append(all, withParity(fr.Terminator), byte(fr.BCS), byte(fr.BCS>>8))
			if CRC16(0, all) != 0 {
				t.Errorf("delivered a block whose BCS does not close")
			}
		}})
		sl := &d.sl[0]
		sl.state = slBody
		sl.endChar = 13 + int(endAt)%40
		sl.nlog = (sl.endChar + 4) * 8
		for i := 0; i < sl.nlog; i++ {
			sl.logC[i] = 0.1 * float32(1+i%5)
			sl.data[i] = len(seed) > 0 && seed[(i/3)%len(seed)]>>(i%8)&1 == 1
		}
		d.n = 100
		d.finish(sl)
		d.arbitrate()
	})
}
