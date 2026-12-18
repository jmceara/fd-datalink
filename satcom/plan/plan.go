// Package plan checks whether a satellite channel can be received with a given
// SDR, and says what is missing (antenna, amplifier, down-converter).
package plan

import "fmt"

// Band of a satellite channel.
type Band string

// Bands.
const (
	LBand Band = "L"
	CBand Band = "C"
)

// Receiver describes the SDR front end.
type Receiver struct {
	Name           string
	MinHz, MaxHz   float64
	SampleRateHz   float64
	ConverterLOHz  float64 // external down-converter / LNB local oscillator (0 = none)
	ConverterLowSd bool    // true: IF = RF - LO (low-side), false: IF = LO - RF
}

// Plan is the verdict for one channel.
type Plan struct {
	Band     Band
	TuneHz   float64 // frequency the SDR must be tuned to
	Feasible bool
	Warnings []string
}

// For judges the reception of a channel at rfHz with bandwidth bwHz.
func For(rfHz, bwHz float64, rx Receiver) Plan {
	p := Plan{Band: bandOf(rfHz), TuneHz: rfHz}
	if p.Band == "" {
		p.Warnings = append(p.Warnings, fmt.Sprintf("%.3f MHz is outside the L (1.5 to 1.7 GHz) and C (3.4 to 4.2 GHz) satellite bands", rfHz/1e6))
		return p
	}
	if rx.ConverterLOHz > 0 {
		if rx.ConverterLowSd {
			p.TuneHz = rfHz - rx.ConverterLOHz
		} else {
			p.TuneHz = rx.ConverterLOHz - rfHz
		}
	}
	if p.TuneHz < rx.MinHz || p.TuneHz > rx.MaxHz {
		p.Warnings = append(p.Warnings, fmt.Sprintf("the %s tunes %.0f to %.0f MHz; %.3f MHz is out of range", rx.Name, rx.MinHz/1e6, rx.MaxHz/1e6, p.TuneHz/1e6))
		if p.Band == CBand && rx.ConverterLOHz == 0 {
			p.Warnings = append(p.Warnings, "C band needs a down-converter (a C-band LNB with a known local oscillator)")
		}
		return p
	}
	if bwHz > rx.SampleRateHz*0.8 {
		p.Warnings = append(p.Warnings, "the channel is wider than the usable sample rate")
		return p
	}
	p.Feasible = true
	if p.Band == LBand {
		p.Warnings = append(p.Warnings, "L band: use a right-hand circular (RHCP) patch or helix antenna with a sky view and an LNA near it; a whip will not hear a geostationary satellite")
	} else {
		p.Warnings = append(p.Warnings, "C band: a dish of at least 1.2 m with a C-band LNB; a dongle bias-tee must power the LNB only if it is rated for it")
	}
	if p.Band == LBand && rx.MaxHz < 1.64e9 {
		p.Warnings = append(p.Warnings, "the top of the tuner range is close to the band edge: gain falls off")
	}
	return p
}

func bandOf(hz float64) Band {
	switch {
	case hz >= 1.5e9 && hz <= 1.7e9:
		return LBand
	case hz >= 3.4e9 && hz <= 4.2e9:
		return CBand
	}
	return ""
}
