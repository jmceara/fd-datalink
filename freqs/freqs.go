// Package freqs suggests VHF ACARS frequencies for the part of the world a station is in. The table is a starting
// point: what is really on the air depends on the place, so every line says where it comes from.
package freqs

import "slices"

// Region is a part of the world with its usual channels.
type Region string

// Regions.
const (
	SouthAmerica Region = "sa"
	NorthAmerica Region = "na"
	Europe       Region = "eu" // with Africa and the Middle East
	AsiaPacific  Region = "ap"
)

// Public pages the table was taken from (read in December 2026).
const (
	SourceSigid     = "https://www.sigidwiki.com/wiki/Aircraft_Communications_Addressing_and_Reporting_System_(ACARS)"
	SourceAirframes = "https://docs.airframes.io/docs/technology/acars/intro"
)

// Frequency is one suggested channel.
type Frequency struct {
	Hz       int64  `json:"freq_hz"`
	Network  string `json:"network,omitempty"` // operator, when the source names it
	Selected bool   `json:"selected"`          // proposed as on by the first-use guide
	Source   string `json:"source"`            // the public page that documents the channel
	Note     string `json:"note"`              // what the page says about it
}

var table = map[Region][]Frequency{
	// Neither source has a South American list: these are the worldwide channel and channels documented for other
	// regions, to be confirmed by what is actually received.
	SouthAmerica: {
		{131_550_000, "SITA", true, SourceAirframes, "worldwide channel"},
		{130_025_000, "ARINC", true, SourceAirframes, "listed for the USA and Canada; no South American list"},
		{131_125_000, "ARINC", true, SourceAirframes, "listed for the USA; no South American list"},
		{131_725_000, "SITA", false, SourceAirframes, "listed for Europe; no South American list"},
		{129_125_000, "ARINC", false, SourceAirframes, "listed as global; no South American list"},
	},
	NorthAmerica: {
		{131_550_000, "SITA", true, SourceAirframes, "worldwide channel"},
		{130_025_000, "ARINC", true, SourceAirframes, "USA and Canada, secondary"},
		{129_125_000, "ARINC", true, SourceSigid, "USA and Canada, additional"},
		{131_125_000, "ARINC", false, SourceAirframes, "USA"},
		{130_450_000, "ARINC", false, SourceAirframes, "USA and Canada"},
		{130_425_000, "ARINC", false, SourceAirframes, "USA"},
		{136_850_000, "SITA", false, SourceSigid, "North America"},
	},
	Europe: {
		{131_725_000, "SITA", true, SourceSigid, "Europe, primary"},
		{131_525_000, "SITA", true, SourceSigid, "Europe, secondary"},
		{131_550_000, "SITA", false, SourceAirframes, "worldwide channel"},
		{131_850_000, "", false, SourceSigid, "new European channel"},
	},
	AsiaPacific: {
		{131_550_000, "SITA", true, SourceSigid, "worldwide; SITA in Australia and New Zealand"},
		{131_450_000, "ARINC", true, SourceSigid, "Japan, primary; ARINC in Australia and New Zealand"},
	},
}

// Regions lists the regions in a fixed order.
func Regions() []Region { return []Region{SouthAmerica, NorthAmerica, Europe, AsiaPacific} }

// Table returns the channels of a region (nil for an unknown one).
func Table(r Region) []Frequency { return slices.Clone(table[r]) }

// RegionOf is the region of a position, by coarse boxes: the Americas are west of 30°W (from 13°N up is North
// America), Europe, Africa and the Middle East reach 60°E, the rest is Asia and the Pacific.
func RegionOf(lat, lon float64) Region {
	switch {
	case lon >= -170 && lon < -30:
		if lat >= 13 {
			return NorthAmerica
		}
		return SouthAmerica
	case lon >= -30 && lon < 60:
		return Europe
	default:
		return AsiaPacific
	}
}

// Suggest returns the region of a position and its channels.
func Suggest(lat, lon float64) (Region, []Frequency) {
	r := RegionOf(lat, lon)
	return r, Table(r)
}
