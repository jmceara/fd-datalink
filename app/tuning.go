package app

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/autogain"
	"github.com/jmceara/fd-sdr/calib"
	"github.com/jmceara/fd-sdr/driver"
)

const (
	// driftMaxOffset bounds what drift tracking adds to the configured correction: beyond it the configured value
	// is wrong, which a calibration fixes.
	driftMaxOffset = 20
	// decodedSNRDB is the weight a decoded transmission has in the drift tracking: what decodes is strong enough.
	decodedSNRDB = 20.0
	// gainStatsEvery: the smart gain reads one block in this many.
	gainStatsEvery = 4
)

// tuning is the smart gain and the drift tracking of one open device. Its methods run on the feeding goroutine; the
// driver is written from another one (a control transfer must not wait inside the driver's own callback).
type tuning struct {
	r    *Receiver
	d    config.Device
	dev  driver.Device
	gain *autogain.Controller
	// stream is the time of the samples seen, the clock of the smart gain.
	stream time.Duration
	blocks int
	drift  *calib.Drift
	offset int

	gainDB  atomic.Uint64 // math.Float64bits of the smart gain set now
	applied atomic.Int64  // ppm in force

	set  chan func()
	stop chan struct{}
	done chan struct{}
}

// newTuning starts what the device's switches ask for. Close it before the device is opened again.
func (r *Receiver) newTuning(dev driver.Device, d config.Device) *tuning {
	t := &tuning{r: r, d: d, dev: dev, set: make(chan func(), 4), stop: make(chan struct{}), done: make(chan struct{})}
	t.applied.Store(int64(d.PPM))
	caps := dev.Capabilities()
	if d.SmartGainOn() && (d.Gain == "" || d.Gain == "auto") {
		if t.gain = autogain.New(caps.GainsDB, autogain.StartDB); t.gain != nil {
			t.setGain(t.gain.Gain())
		}
	}
	if d.PPMTrackingOn() && caps.PPM {
		t.drift = calib.NewDrift(calib.DriftConfig{})
	}
	go func() {
		defer close(t.done)
		for {
			select {
			case f := <-t.set:
				f()
			case <-t.stop:
				return
			}
		}
	}()
	return t
}

func (t *tuning) close() {
	close(t.stop)
	<-t.done
}

// write queues a driver call; when the queue is full the call is dropped, the next decision replaces it.
func (t *tuning) write(what string, f func() error) {
	select {
	case t.set <- func() {
		if err := f(); err != nil {
			t.r.o.Logf("device %s: %s: %v", t.d.ID, what, err)
		}
	}:
	default:
	}
}

// setGain applies a step of the smart gain.
func (t *tuning) setGain(db float64) {
	t.gainDB.Store(math.Float64bits(db))
	g := driver.GainSpec{Mode: driver.GainDB, DB: db}
	select {
	case t.set <- func() {
		if err := t.dev.SetGain(g); err != nil {
			t.r.o.Logf("device %s: gain: %v", t.d.ID, err)
		}
	}:
	default:
	}
}

// raw feeds the smart gain with one block.
func (t *tuning) raw(b *driver.Block) {
	if t.gain == nil || b.Format != driver.FormatCU8 || b.Rate <= 0 {
		return
	}
	n := b.Len()
	t.stream += time.Duration(float64(n) / float64(b.Rate) * float64(time.Second))
	if t.blocks++; t.blocks%gainStatsEvery == 0 {
		raw := b.Samples[:2*n]
		clipped, power := autogain.Stats(raw)
		t.gain.Observe(clipped, len(raw), power)
	}
	if db, step := t.gain.Decide(t.stream); step {
		t.r.o.Logf("device %s: smart gain %.1f dB", t.d.ID, db)
		t.setGain(db)
	}
}

// carrier feeds the drift tracking and moves the correction when the estimate reaches a whole ppm.
func (t *tuning) carrier(errPPM float64, dur time.Duration) {
	if t.drift == nil {
		return
	}
	now := t.r.o.Now()
	t.drift.Observe(now, errPPM, dur, decodedSNRDB)
	est := t.drift.Estimate(now)
	if math.Abs(est) < 1 {
		return
	}
	step := -int(math.Round(est))
	if next := t.offset + step; next < -driftMaxOffset || next > driftMaxOffset {
		return
	}
	t.offset += step
	t.drift.Shift(float64(step))
	ppm := t.d.PPM + t.offset
	t.applied.Store(int64(ppm))
	t.r.o.Logf("device %s: follows its drift: correction %d ppm (configured %d)", t.d.ID, ppm, t.d.PPM)
	t.write("ppm", func() error { return t.dev.SetPPM(ppm) })
}

// live is what the device runs with now: the smart gain's dB (ok false when off) and the correction in force.
func (t *tuning) live() (gainDB float64, smart bool, ppm int) {
	if t.gain != nil {
		gainDB, smart = math.Float64frombits(t.gainDB.Load()), true
	}
	return gainDB, smart, int(t.applied.Load())
}
