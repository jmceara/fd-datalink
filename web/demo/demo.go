// Package demo holds the fictitious data the interface is shown with before there is a receiver: example
// messages, channels and statistics (data.json) and a generator of synthetic spectrum frames in the format of
// the real stream. Nothing here was received by radio.
package demo

import (
	_ "embed"
	"math"

	"github.com/jmceara/fd-sdr/dsp/spectrum"
	"github.com/jmceara/fd-sdr/plotkit"
)

//go:embed data.json
var data []byte

// Data is the demonstration document served to the interface.
func Data() []byte { return data }

// TicksPerSecond is the rate of the generator: tick n is the spectrum n/TicksPerSecond seconds after zero.
const TicksPerSecond = 10

// Bins is the size of a generated spectrum before it is reduced to the width a client asks.
const Bins = 4096

// Device is one pretended dongle.
type Device struct {
	ID         string
	CentreHz   float64
	SampleRate int
}

// Channel is one pretended channel. Voice channels belong to the other program sharing the dongle: they are
// drawn in the spectrum but are not channels of this application.
type Channel struct {
	ID     string
	Label  string
	FreqHz int64
	Device string
	Voice  bool
}

// Devices are the dongles of the demonstration.
func Devices() []Device {
	return []Device{
		{ID: "dongle1", CentreHz: 131_050_000, SampleRate: 2_400_000},
		{ID: "dongle2", CentreHz: 131_300_000, SampleRate: 3_000_000},
	}
}

// Channels are the channels of the demonstration.
func Channels() []Channel {
	return []Channel{
		{ID: "acars-131550", Label: "131.550", FreqHz: 131_550_000, Device: "dongle1"},
		{ID: "acars-130025", Label: "130.025", FreqHz: 130_025_000, Device: "dongle1"},
		{ID: "acars-131125", Label: "131.125", FreqHz: 131_125_000, Device: "dongle1"},
		{ID: "acars-131725", Label: "131.725", FreqHz: 131_725_000, Device: "dongle1"},
		{ID: "voice-130300", Label: "Voice 130.300", FreqHz: 130_300_000, Device: "dongle1", Voice: true},
		{ID: "voice-131900", Label: "Voice 131.900", FreqHz: 131_900_000, Device: "dongle1", Voice: true},
	}
}

// hash is a fixed mixing function (splitmix64): the same inputs give the same noise in every run.
func hash(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// unit is a value in [0,1) drawn from the inputs.
func unit(a, b, c uint64) float64 { return float64(hash(a^hash(b^hash(c)))>>11) / (1 << 53) }

// slotTicks is the length of the slots the traffic is drawn in: 1.2 s.
const slotTicks = 12

// Open reports whether the channel is transmitting at tick. Data channels send short bursts, voice channels
// talk for longer stretches.
func Open(freqHz int64, voice bool, tick uint64) bool {
	if voice {
		return unit(uint64(freqHz), tick/(4*slotTicks), 1) < 0.25
	}
	slot := tick / slotTicks
	if unit(uint64(freqHz), slot, 2) >= 0.22 {
		return false
	}
	length := 3 + uint64(unit(uint64(freqHz), slot, 3)*8) // 0.3 .. 1.0 s
	return tick%slotTicks < length
}

const (
	noiseDB = -96.0
	dataDB  = -48.0
	voiceDB = -62.0
)

// Spectrum is the frame of one device at tick: a noise floor near noiseDB and a hump at every channel of that
// part of the band that is transmitting.
func Spectrum(d Device, tick uint64) plotkit.Frame {
	span := float64(d.SampleRate)
	f := plotkit.Frame{Seq: uint32(tick), CentreHz: d.CentreHz, SpanHz: span, NoiseDB: noiseDB, Bins: make([]byte, Bins)}
	start, step := d.CentreHz-span/2, span/Bins
	level := make([]float64, Bins)
	for i := range level {
		level[i] = noiseDB + 6*(unit(uint64(i), tick, uint64(d.CentreHz))-0.5)
	}
	for _, c := range Channels() {
		if !Open(c.FreqHz, c.Voice, tick) {
			continue
		}
		peak, half := dataDB, 6000.0
		if c.Voice {
			peak, half = voiceDB, 3500
		}
		lo := max(int((float64(c.FreqHz)-half-start)/step), 0)
		hi := min(int((float64(c.FreqHz)+half-start)/step)+1, Bins-1)
		for i := lo; i <= hi; i++ {
			off := math.Abs(start+(float64(i)+0.5)*step-float64(c.FreqHz)) / half
			if off >= 1 {
				continue
			}
			v := peak - 30*off*off + 4*(unit(uint64(i), tick, 7)-0.5)
			if off*half < step { // the carrier
				v = peak + 8
			}
			level[i] = max(level[i], v)
		}
	}
	for i, v := range level {
		f.Bins[i] = spectrum.QuantizeDB(float32(v))
	}
	return f
}
