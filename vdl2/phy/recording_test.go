package phy_test

import (
	"io"
	"os"
	"strconv"
	"testing"

	"github.com/jmceara/fd-datalink/vdl2/avlc"
	"github.com/jmceara/fd-datalink/vdl2/phy"
	"github.com/jmceara/fd-sdr/dsp"
)

// TestRecording decodes a CU8 recording named by VDL2_IQ (1.05 MS/s, centre 136.85 MHz).
func TestRecording(t *testing.T) {
	f, err := os.Open(os.Getenv("VDL2_IQ"))
	if err != nil {
		t.Skip("VDL2_IQ not set")
	}
	defer f.Close()
	const rate, centre = 1050000, 136.85e6
	taps, err := dsp.Lowpass(dsp.LowpassSpec{SampleRate: rate, PassbandHz: 8500, TransitionHz: 8000, AttenuationDB: 50})
	if err != nil {
		t.Fatal(err)
	}
	var ncos []*dsp.NCO
	var firs []*dsp.FIRDecimator
	var demods []*phy.Demod
	total := map[float64][3]int{}
	shown := 0
	freqs := []float64{136.725e6, 136.775e6, 136.825e6, 136.875e6, 136.925e6, 136.975e6, 136.65e6}
	for _, hz := range freqs {
		hz := hz
		nco, _ := dsp.NewNCO(rate, -(hz - centre))
		fir, _ := dsp.NewFIRDecimator(taps, 10)
		ncos, firs = append(ncos, nco), append(firs, fir)
		demods = append(demods, phy.New(func(b phy.Burst) {
			fr, bad := avlc.Frames(b.Data, b.Bits)
			c := total[hz]
			total[hz] = [3]int{c[0] + 1, c[1] + len(fr), c[2] + bad}
			for _, x := range fr {
				if shown < 30 {
					shown++
					t.Logf("%.3f %s %d:%06X -> %d:%06X off=%.0f fix=%d lvl=%.0f % X", hz/1e6, x.Kind(), x.Src.Type, x.Src.Addr, x.Dst.Type, x.Dst.Addr, b.OffsetHz, b.Corrected, b.LevelDB, x.Info[:min(len(x.Info), 24)])
				}
			}
		}))
	}
	limit, _ := strconv.Atoi(os.Getenv("VDL2_SECONDS"))
	if limit == 0 {
		limit = 120
	}
	raw := make([]byte, 2*rate/10)
	x := make([]complex64, rate/10)
	mix := make([]complex64, rate/10)
	out := make([]complex64, rate/100+2)
	for s := 0; s < limit*10; s++ {
		if _, err := io.ReadFull(f, raw); err != nil {
			break
		}
		for i := range x {
			x[i] = complex(float32(raw[2*i])/127.5-1, float32(raw[2*i+1])/127.5-1)
		}
		for i := range demods {
			ncos[i].Process(mix, x)
			n, _ := firs[i].Process(out, mix)
			demods[i].Push(out[:n])
		}
	}
	t.Log("per channel: bursts, frames, bad", total)
}
