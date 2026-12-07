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
