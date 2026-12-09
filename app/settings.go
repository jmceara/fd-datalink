package app

import (
	"slices"
	"strconv"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/driver/airspyhf"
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
	if d.Driver == "airspyhf" {
		g = hfPlusGain(d.HFPlus)
	}
	if s := d.Soapy; s != nil && len(s.Gains) > 0 {
		g = driver.GainSpec{Mode: driver.GainStages, Stages: s.Gains}
	}
	report("gain", dev.SetGain(g))
	if s := d.Soapy; s != nil {
		applySoapy(dev, s, report)
	}
	if d.PPM != 0 {
		report("ppm", dev.SetPPM(d.PPM))
	}
	// A dongle on this machine opens with the feed off; an rtl_tcp server keeps whatever it had, so it is told.
	if d.BiasTee || d.Driver == "rtltcp" {
		report("bias-tee", dev.SetBiasTee(d.BiasTee))
	}
}

// soapyDevice is what a SoapySDR device offers beyond the driver interface.
type soapyDevice interface {
	SetAntenna(name string) error
	WriteSetting(key, value string) error
}

// applySoapy writes the module settings (in key order) and then the antenna of a SoapySDR device.
func applySoapy(dev driver.Device, s *config.Soapy, report func(string, error)) {
	sd, ok := dev.(soapyDevice)
	if !ok {
		return
	}
	keys := make([]string, 0, len(s.Settings))
	for k := range s.Settings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		report("setting "+k, sd.WriteSetting(k, s.Settings[k]))
	}
	if s.Antenna != "" {
		report("antenna", sd.SetAntenna(s.Antenna))
	}
}

// hfPlusGain is the whole front end of an Airspy HF+ in one GainSpec, so a reconnection restores all of it.
func hfPlusGain(h *config.HFPlus) driver.GainSpec {
	var c config.HFPlus
	if h != nil {
		c = *h
	}
	flag := func(on bool, v float64) float64 {
		if on {
			return v
		}
		return 0
	}
	s := map[string]float64{
		airspyhf.StageAGC:       flag(!c.AGCOff, 1),
		airspyhf.StageThreshold: flag(c.AGCThresholdHigh, 1),
		airspyhf.StageLNA:       flag(c.LNA, 6),
	}
	if c.AGCOff {
		s[airspyhf.StageATT] = float64(c.AttenuationDB)
	}
	return driver.GainSpec{Mode: driver.GainStages, Stages: s}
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
