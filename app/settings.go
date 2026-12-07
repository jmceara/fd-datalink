package app

import (
	"strconv"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
)

// applySettings sends the configured gain, frequency correction and antenna feed to a receiver just opened. A
// refused setting is reported and the receiver runs without it.
func (r *Receiver) applySettings(dev driver.Device, d config.Device) {
	report := func(what string, err error) {
		if err != nil {
			r.o.Logf("device %s: %s: %v", d.ID, what, err)
		}
	}
	g := driver.GainSpec{Mode: driver.GainAuto}
	if v, err := strconv.ParseFloat(d.Gain, 64); err == nil {
		g = driver.GainSpec{Mode: driver.GainDB, DB: v}
	}
	report("gain", dev.SetGain(g))
	if d.PPM != 0 {
		report("ppm", dev.SetPPM(d.PPM))
	}
	// A dongle on this machine opens with the feed off; an rtl_tcp server keeps whatever it had, so it is told.
	if d.BiasTee || d.Driver == "rtltcp" {
		report("bias-tee", dev.SetBiasTee(d.BiasTee))
	}
}

// applyDirectSampling selects the input of an RTL-SDR before anything else is set: the configured one, or the
// automatic one for the center the device will be tuned to. A local dongle opens on its tuner, so it is only told
// when it has to leave it; an rtl_tcp server keeps whatever it had, so it is always told.
func (r *Receiver) applyDirectSampling(dev driver.Device, d config.Device, center int64) {
	s, ok := dev.(driver.DirectSampler)
	if !ok || !dev.Capabilities().DirectSample {
		return
	}
	var mode int
	switch d.DirectSampling {
	case "off":
		mode = driver.DirectOff
	case "i":
		mode = driver.DirectI
	case "q":
		mode = driver.DirectQ
	default:
		if center == 0 {
			return
		}
		mode = s.DirectSamplingFor(center)
	}
	if mode == driver.DirectOff && d.Driver != "rtltcp" {
		return
	}
	if err := s.SetDirectSampling(mode); err != nil {
		r.o.Logf("device %s: direct sampling: %v", d.ID, err)
		return
	}
	if mode != driver.DirectOff {
		r.o.Logf("device %s: direct sampling on the %s input", d.ID, map[int]string{driver.DirectI: "I", driver.DirectQ: "Q"}[mode])
	}
}
