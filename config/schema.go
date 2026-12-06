// Package config defines datalink.json: the schema (version 1), defaults, validation with per-field errors,
// atomic save, hot-reload watching, schema migration and the Manager that holds the current document.
package config

import "github.com/jmceara/fd-sdr/plotkit"

// CurrentVersion is the schema version written by this build.
const CurrentVersion = 1

// Secret is a string that never prints itself: fmt verbs and logging show a mask, while encoding/json stores the
// real value (the file is mode 0600). The API blanks secrets with Config.Public before sending a document out.
type Secret string

// String masks the value for fmt and logs.
func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "***"
}

// GoString masks the value for %#v.
func (s Secret) GoString() string { return `"` + s.String() + `"` }

// Config is the whole datalink.json document.
type Config struct {
	Version   int       `json:"version"`
	Station   Station   `json:"station"`
	Devices   []Device  `json:"devices"`
	Channels  []Channel `json:"channels"`
	Outputs   []Output  `json:"outputs"`
	Remotes   []Remote  `json:"remotes"`
	Retention Retention `json:"retention"`
	Alerts    Alerts    `json:"alerts"`
	Display   Display   `json:"display,omitzero"`
	Web       Web       `json:"web"`
}

// Station identifies the receiving station.
type Station struct {
	// ID is the identifier the outputs send ("XX-ICAO"); the mode is appended to it.
	ID string `json:"id,omitempty"`
	// Region of the frequency suggestions: "sa", "na", "eu", "ap"; empty = from the position.
	Region string `json:"region,omitempty"`
	// Lat and Lon are the antenna position in decimal degrees, both or neither.
	Lat *float64 `json:"lat,omitempty"`
	Lon *float64 `json:"lon,omitempty"`
}

// Device is one receiver (local dongle or remote IQ source).
type Device struct {
	ID     string `json:"id"`
	Driver string `json:"driver"` // rtlsdr, airspy, soapy, rtltcp, spyserver, sdrpp, iqfile
	Serial string `json:"serial,omitempty"`
	// URL is the address of a remote receiver or the path of an IQ file.
	URL        string `json:"url,omitempty"`
	Enabled    bool   `json:"enabled"`
	SampleRate int    `json:"sample_rate"` // 0 = chosen by the planner
	Gain       string `json:"gain"`        // "auto" or dB as text ("38.6")
	PPM        int    `json:"ppm"`
	BiasTee    bool   `json:"bias_tee"`
}

// Channel is one ACARS frequency.
type Channel struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	FreqHz  int64  `json:"freq_hz"`
	Enabled bool   `json:"enabled"`
	// Device pins the channel to a receiver; empty = the planner chooses.
	Device   string           `json:"device,omitempty"`
	Advanced *ChannelAdvanced `json:"advanced,omitempty"`
}

// ChannelAdvanced are the settings of the advanced mode.
type ChannelAdvanced struct {
	BandwidthHz int `json:"bandwidth_hz,omitempty"` // 0 = default
}

// Output is one destination of the decoded messages.
type Output struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // airframes, udp, mqtt, file, program
	Enabled bool   `json:"enabled"`
	// Address is "host:port" (airframes, udp) or the broker address (mqtt).
	Address  string `json:"address,omitempty"`
	Topic    string `json:"topic,omitempty"`    // mqtt
	Username string `json:"username,omitempty"` // mqtt
	Password Secret `json:"password,omitempty"` // mqtt
	Dir      string `json:"dir,omitempty"`      // file
	KeepDays int    `json:"keep_days,omitempty"`
	Command  string `json:"command,omitempty"` // program
	// Filter selects the messages sent; empty = all.
	Filter string `json:"filter,omitempty"`
}

// Remote is a receiver somewhere else.
type Remote struct {
	ID     string `json:"id"`
	Type   string `json:"type"` // openwebrx, spyserver, rtltcp
	URL    string `json:"url"`  // web address (openwebrx) or host:port
	Mode   string `json:"mode"` // acars, vdl2, hfdl
	FreqHz int64  `json:"freq_hz"`
	// Decode is "ours" (their audio or IQ through this decoder) or "site" (the messages they already decoded).
	Decode  string `json:"decode"`
	Enabled bool   `json:"enabled"`
}

// Retention is how long messages and alerts are kept.
type Retention struct {
	MessagesDays int `json:"messages_days"`
	AlertsDays   int `json:"alerts_days"`
}

// Alerts are what the operator wants to be told about.
type Alerts struct {
	Watched []string `json:"watched"` // registrations and flights
	Words   []string `json:"words"`   // words in the text
	Notify  bool     `json:"notify"`
	Sound   bool     `json:"sound"`
}

// Display holds how the web interface draws the spectrum and the waterfall (the plot kit's section), kept in the
// configuration so that every browser shows the same picture. Nothing in the receiver reads it.
type Display = plotkit.Display

// Web configures the standalone web server (ignored by a host application that serves the interface itself).
type Web struct {
	Listen string  `json:"listen"`
	Auth   WebAuth `json:"auth"`
}

// WebAuth is the standalone admin login.
type WebAuth struct {
	Enabled      bool   `json:"enabled"`
	PasswordHash Secret `json:"password_hash,omitempty"`
}

// Public returns a copy with every secret blanked, safe to send out.
func (c *Config) Public() *Config {
	p := c.Clone()
	p.Web.Auth.PasswordHash = ""
	for i := range p.Outputs {
		p.Outputs[i].Password = ""
	}
	return p
}

// KeepSecrets puts the stored secrets back into a document that came from outside: the password hash is never
// accepted from there, and an empty output password means "unchanged".
func (c *Config) KeepSecrets(stored *Config) {
	c.Web.Auth.PasswordHash = stored.Web.Auth.PasswordHash
	old := map[string]Secret{}
	for _, o := range stored.Outputs {
		old[o.ID] = o.Password
	}
	for i := range c.Outputs {
		if c.Outputs[i].Password == "" {
			c.Outputs[i].Password = old[c.Outputs[i].ID]
		}
	}
}
