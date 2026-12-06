package phy

import "testing"

// feed runs the characters of a block (SOH first, DEL last) through a locked
// slicer, as the bit reader does; weak is the position (character*8+bit) of the
// one bit that looks unreliable, or -1.
func feed(d *Demod, chars []byte, weak int) {
	sl := &d.sl[0]
	sl.state, sl.nlog, sl.endChar, sl.badPar = slBody, 0, -1, 0
	for i, c := range chars {
		for j := 0; j < 8; j++ {
			sl.data[sl.nlog] = c>>j&1 == 1
			sl.logC[sl.nlog] = 1
			if i*8+j == weak {
				sl.logC[sl.nlog] = 0.1
			}
			sl.nlog++
		}
		d.n = uint64(sl.nlog) * 5
		d.charDone(sl, i)
		if sl.state != slBody {
			break
		}
	}
	d.arbitrate()
}

func sent(text string) []byte {
	body, _ := goodBlock(text)
	return append(append([]byte{withParity(chSOH)}, body...), chDEL)
}

// A single bit error in ETX used to lose the whole block: the slicer never saw
// the end and read on into the noise (found on real recordings).
func TestDamagedTerminator_RegressionLostBlock(t *testing.T) {
	for _, text := range []string{"", "M01AXY1234/REPORT"} {
		for bit := 0; bit < 8; bit++ {
			var got []string
			var corrected int
			d, _ := New(Config{SampleRate: 12000, OnFrame: func(f *Frame) {
				got = append(got, string(f.Text))
				corrected = f.Corrected
				if f.Terminator != chETX {
					t.Errorf("terminator %#x", f.Terminator)
				}
			}})
			chars := sent(text)
			end := len(chars) - 4
			chars[end] ^= 1 << bit
			feed(d, chars, end*8+bit)
			want := text
			if len(want) >= 10 { // message number and flight id are split off
				want = want[10:]
			}
			if len(got) != 1 || got[0] != want || corrected != 1 {
				t.Errorf("text %q, bit %d: got %q corrected %d", text, bit, got, corrected)
			}
		}
	}
}

// A DEL three characters after something that looks like a damaged ETX, with no
// valid check sequence, must neither deliver nor drop the lock.
func TestDamagedTerminator_FalseDELKeepsTheLock(t *testing.T) {
	d, _ := New(Config{SampleRate: 12000, OnFrame: func(*Frame) { t.Error("invented a block") }})
	chars := sent("M01AXY1234/REPORT")
	chars[20] = withParity(chETX) ^ 0x40
	chars[23] = chDEL
	sl := &d.sl[0]
	sl.state, sl.endChar = slBody, -1
	for i := 0; i <= 23; i++ {
		for j := 0; j < 8; j++ {
			sl.data[sl.nlog], sl.logC[sl.nlog] = chars[i]>>j&1 == 1, 1
			sl.nlog++
		}
		d.charDone(sl, i)
	}
	if sl.state != slBody || sl.endChar != -1 {
		t.Fatalf("lock dropped: state %d end %d", sl.state, sl.endChar)
	}
}

// The two filters of the receiver fold their symmetric taps: the design must stay so.
func TestFiltersAreSymmetric(t *testing.T) {
	for _, rate := range []float64{12000, 24000} {
		d, _ := New(Config{SampleRate: rate, OnFrame: func(*Frame) {}})
		for name, taps := range map[string][]float64{"low-pass": d.taps, "matched": d.pw} {
			for i := range taps {
				if diff := taps[i] - taps[len(taps)-1-i]; diff > 1e-7 || diff < -1e-7 {
					t.Fatalf("%v %s: tap %d breaks the symmetry", rate, name, i)
				}
			}
		}
	}
}
