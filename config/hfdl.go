package config

// HFDL configures the HF data link: where the system table is kept, how long an aircraft identifier stays tied to
// its address, and whether a receiver hops between the HF bands by itself.
type HFDL struct {
	// SystemTable is the file of the ground stations and their frequencies: read at start and written again when a
	// newer table is heard on the air (names the operator gave are kept). A relative path starts at the directory
	// of the configuration file; empty = DefaultSystemTable there.
	SystemTable string `json:"system_table,omitempty"`
	// TableChannels makes every frequency of the system table an HFDL channel of the receivers that take HF
	// (see HFCapable), without listing them one by one in channels.
	TableChannels bool `json:"table_channels,omitempty"`
	// CacheTTLMin is how long, in minutes, a log-on keeps an aircraft identifier tied to its address after it was
	// last used (default 60).
	CacheTTLMin int `json:"cache_ttl_min,omitempty"`
	// Schedule says how a receiver whose HFDL channels do not fit in one window chooses between the bands.
	Schedule HFDLSchedule `json:"schedule,omitzero"`
}

// HFDLSchedule is the band planner of HF receivers. By default (Off false) a receiver whose HFDL channels span more
// than it receives at once listens to one band for DwellMin minutes, then picks the band that gave the most
// transmissions at this hour of the day on the days before, trying now and then the others (propagation moves
// with the sun, the season and the solar cycle). With several HF receivers each takes a different band.
type HFDLSchedule struct {
	// Off keeps a receiver on the window with the most channels, like the other modes.
	Off bool `json:"off,omitempty"`
	// DwellMin is how long a band is kept before the next choice (default 10).
	DwellMin int `json:"dwell_min,omitempty"`
}

// Defaults of the HFDL section.
const (
	DefaultSystemTable = "hfdl-systable.json"
	DefaultCacheTTLMin = 60
	DefaultDwellMin    = 10
	maxCacheTTLMin     = 24 * 60
	maxDwellMin        = 120
)

// HFCapable reports whether a receiver of the driver can take the HF bands: the Airspy HF+, an RTL-SDR (direct
// sampling), SoapySDR (depends on the unit), an rtl_tcp server and a recording. The Airspy R2/Mini starts at 24 MHz.
func HFCapable(driver string) bool {
	switch driver {
	case "airspyhf", "rtlsdr", "soapy", "rtltcp", "iqfile", "spyserver":
		return true
	}
	return false
}

// IsHF reports whether a frequency lies in the HF band (2..30 MHz).
func IsHF(hz int64) bool { return hz >= MinHFHz && hz <= MaxHFHz }

func (c *Config) validateHFDL(add adder) {
	h := c.HFDL
	if h.CacheTTLMin < 0 || h.CacheTTLMin > maxCacheTTLMin {
		add("hfdl.cache_ttl_min", "must be within 0..%d (0 = %d)", maxCacheTTLMin, DefaultCacheTTLMin)
	}
	if h.Schedule.DwellMin < 0 || h.Schedule.DwellMin > maxDwellMin {
		add("hfdl.schedule.dwell_min", "must be within 0..%d (0 = %d)", maxDwellMin, DefaultDwellMin)
	}
}
