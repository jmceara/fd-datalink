package config

import "slices"

// Diagnostics are aids for finding out why a station misses messages. Nothing here changes what is decoded.
type Diagnostics struct {
	// FailedIQ keeps the samples of the transmissions that failed their check.
	FailedIQ FailedIQ `json:"failed_iq,omitzero"`
}

// FailedIQ writes the samples of every transmission that synchronised and then failed its check (ACARS block check,
// VDL mode 2 Reed-Solomon or frame check, HFDL frame check) to disk, one IQ file with its sidecar each, in the folder
// DefaultFailedIQDir next to the configuration file. Off by default.
type FailedIQ struct {
	Enabled bool `json:"enabled,omitempty"`
	// MaxMB is the disk the captures may take, oldest removed first (0 = DefaultFailedIQMaxMB).
	MaxMB int `json:"max_mb,omitempty"`
	// MaxAgeDays removes the captures older than this (0 = DefaultFailedIQMaxAgeDays).
	MaxAgeDays int `json:"max_age_days,omitempty"`
	// Modes are the links captured: "acars", "vdl2", "hfdl"; empty = all three.
	Modes []string `json:"modes,omitempty"`
}

// Defaults and limits of the failed-frame capture.
const (
	DefaultFailedIQDir        = "failed-iq"
	DefaultFailedIQMaxMB      = 256
	DefaultFailedIQMaxAgeDays = 14
	maxFailedIQMB             = 100_000
	maxFailedIQDays           = 365
)

// MaxBytes is the disk budget in bytes, default applied.
func (f FailedIQ) MaxBytes() int64 {
	if f.MaxMB <= 0 {
		return DefaultFailedIQMaxMB << 20
	}
	return int64(f.MaxMB) << 20
}

// AgeDays is the age limit in days, default applied.
func (f FailedIQ) AgeDays() int {
	if f.MaxAgeDays <= 0 {
		return DefaultFailedIQMaxAgeDays
	}
	return f.MaxAgeDays
}

func (c *Config) validateDiagnostics(add adder) {
	f := c.Diagnostics.FailedIQ
	if f.MaxMB < 0 || f.MaxMB > maxFailedIQMB {
		add("diagnostics.failed_iq.max_mb", "must be within 0..%d (0 = %d)", maxFailedIQMB, DefaultFailedIQMaxMB)
	}
	if f.MaxAgeDays < 0 || f.MaxAgeDays > maxFailedIQDays {
		add("diagnostics.failed_iq.max_age_days", "must be within 0..%d (0 = %d)", maxFailedIQDays, DefaultFailedIQMaxAgeDays)
	}
	seen := map[string]bool{}
	for _, m := range f.Modes {
		if m != ModeACARS && m != ModeVDL2 && m != ModeHFDL || seen[m] {
			add("diagnostics.failed_iq.modes", "acars, vdl2 or hfdl, each at most once")
			break
		}
		seen[m] = true
	}
}

func (d Diagnostics) clone() Diagnostics {
	d.FailedIQ.Modes = slices.Clone(d.FailedIQ.Modes)
	return d
}
