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
	Version  int       `json:"version"`
	Station  Station   `json:"station"`
	Devices  []Device  `json:"devices"`
	Channels []Channel `json:"channels"`
	Outputs  []Output  `json:"outputs"`
	Remotes  []Remote  `json:"remotes"`
	// PublicList lets the interface ask a public directory for receivers to suggest. Off by default: nothing is
	// asked of a third party unless the operator turns it on.
	PublicList bool `json:"public_list,omitempty"`
	// AircraftDB is a BaseStation.sqb file whose Aircraft table gives the type, operator and owner of an address
	// (standing alone; a host application gives its own aircraft data and this is not read).
	AircraftDB string    `json:"aircraft_db,omitempty"`
	Storage    Storage   `json:"storage"`
	Retention  Retention `json:"retention"`
	Alerts     Alerts    `json:"alerts"`
	HFDL       HFDL      `json:"hfdl,omitzero"`
	// Diagnostics are aids for finding out why messages are missed (off by default).
	Diagnostics Diagnostics `json:"diagnostics,omitzero"`
	Display     Display     `json:"display,omitzero"`
	Map         Map         `json:"map,omitzero"`
	Web         Web         `json:"web"`
	// Serve publishes the IQ of one dongle to other programs (rtl_tcp, SpyServer). Off when empty; read at start.
	Serve Serve `json:"serve,omitzero"`
}

// Map chooses the background of the map page. Source is "" (automatic: OpenStreetMap standalone, the host map when
// hosted), "osm", "dark" (no tiles, the drawn background), "url" (the operator's raster tiles), "pmtiles" (a local archive) or "host".
type Map struct {
	Source string `json:"source,omitempty"`
	// URL is a raster tile address with {z}, {x} and {y}, used when Source is "url".
	URL string `json:"url,omitempty"`
	// File is a PMTiles archive of raster tiles, used when Source is "pmtiles"; a relative path starts at the
	// directory of the configuration file.
	File string `json:"file,omitempty"`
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
	Driver string `json:"driver"` // rtlsdr, airspy, airspyhf, soapy, rtltcp, spyserver, sdrpp, iqfile, shared
	Serial string `json:"serial,omitempty"`
	// URL is the address of a remote receiver or the path of an IQ file.
	URL        string `json:"url,omitempty"`
	Enabled    bool   `json:"enabled"`
	SampleRate int    `json:"sample_rate"` // 0 = chosen by the planner
	Gain       string `json:"gain"`        // "auto" or dB as text ("38.6")
	PPM        int    `json:"ppm"`
	BiasTee    bool   `json:"bias_tee"`
	// HFPlus are the front-end settings of an Airspy HF+ (driver airspyhf, whose gain stays "auto"); absent = the
	// AGC with its low threshold, no preamplifier.
	HFPlus *HFPlus `json:"hfplus,omitempty"`
	// Soapy are the settings only a SoapySDR device takes (driver soapy): antenna, gain per stage, module settings.
	Soapy *Soapy `json:"soapy,omitempty"`
	// DirectSampling chooses the input of an RTL-SDR (local or rtl_tcp): empty = automatic (the ADC's Q input below
	// the tuner's range, on units with no converter), "off" (always the tuner), "i" or "q" (that ADC input).
	DirectSampling string `json:"direct_sampling,omitempty"`
	// AllowTimeShare, for a "shared" device, accepts taking turns with the other receiver when the channels do
	// not fit in the window it already uses. Off by default: the messages are heard only part of the time.
	AllowTimeShare bool `json:"allow_time_share,omitempty"`
	// IQCorrection removes the DC offset (the line at the center of the spectrum) and the I/Q mismatch before the
	// channels are cut. Absent = on; Airspy and Airspy HF+ correct in their own libraries.
	IQCorrection *bool `json:"iq_correction,omitempty"`
	// SmartGain: with gain "auto", the receiver steps the gain table itself instead of the tuner's AGC. Absent =
	// on; only 8-bit receivers with a gain table (RTL-SDR, rtl_tcp) use it.
	SmartGain *bool `json:"smart_gain,omitempty"`
	// PPMTracking follows the slow drift of the receiver's reference from the transmissions it decodes and adjusts
	// the correction (at most 2 ppm a day) on top of PPM. Absent = on.
	PPMTracking *bool `json:"ppm_tracking,omitempty"`
}

// HFPlus is the front end of an Airspy HF+.
type HFPlus struct {
	// AGCOff switches the HF AGC off; the attenuator then holds AttenuationDB.
	AGCOff bool `json:"agc_off,omitempty"`
	// AGCThresholdHigh makes the AGC start attenuating at a higher level.
	AGCThresholdHigh bool `json:"agc_threshold_high,omitempty"`
	// AttenuationDB is 0..48 in steps of 6, used while the AGC is off.
	AttenuationDB int `json:"attenuation_db,omitempty"`
	// LNA switches the 6 dB preamplifier on.
	LNA bool `json:"lna,omitempty"`
}

// Soapy holds what a SoapySDR module offers beyond one overall gain. Names and keys are the module's own, as
// `SoapySDRUtil --probe` lists them.
type Soapy struct {
	// Antenna selects the receive antenna or input ("RX", "LNAW", "Hi-Z"...); empty = the module's default.
	Antenna string `json:"antenna,omitempty"`
	// Gains sets each named gain stage in dB ("LNA": 20, "VGA": 10); when present it replaces the overall gain.
	Gains map[string]float64 `json:"gains,omitempty"`
	// Settings are written to the module at every open, in key order ("rfnotch_ctrl": "true").
	Settings map[string]string `json:"settings,omitempty"`
}

// IQCorrectionOn reports whether the receiver corrects this device's IQ.
func (d Device) IQCorrectionOn() bool {
	return d.Driver != "airspy" && d.Driver != "airspyhf" && (d.IQCorrection == nil || *d.IQCorrection)
}

// SmartGainOn reports whether the smart gain switch is on (absent = on).
func (d Device) SmartGainOn() bool {
	return (d.Driver == "rtlsdr" || d.Driver == "rtltcp") && (d.SmartGain == nil || *d.SmartGain)
}

// PPMTrackingOn reports whether drift tracking is on (absent = on).
func (d Device) PPMTrackingOn() bool {
	return d.Driver != "iqfile" && (d.PPMTracking == nil || *d.PPMTracking)
}

// Channel is one datalink frequency.
type Channel struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	FreqHz  int64  `json:"freq_hz"`
	Enabled bool   `json:"enabled"`
	// Mode is the link the channel carries: "acars", "vdl2", "hfdl" or empty for the usual one of the frequency
	// (HFDL in HF, VDL mode 2 on the channels Europe and South America use for it, ACARS elsewhere; see
	// ChannelModeOf). An HFDL frequency is the listed one (the SSB reference), not the carrier.
	Mode string `json:"mode,omitempty"`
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
	Type    string `json:"type"` // airframes, udp, tcp, mqtt, file, program
	Enabled bool   `json:"enabled"`
	// Format is how each message is written: acarsdec (default; ACARS only), json (every message, with what was
	// decoded), text (for reading) or basestation (SBS lines of the aircraft positions). airframes is always acarsdec.
	Format string `json:"format,omitempty"`
	// Rotate starts a new file every day (default) or every hour (file).
	Rotate string `json:"rotate,omitempty"`
	// UTC writes the times of text and basestation in UTC instead of local time; Milliseconds adds them to text.
	UTC          bool `json:"utc,omitempty"`
	Milliseconds bool `json:"milliseconds,omitempty"`
	// IncludeFrames also sends every decoded link frame (HFDL squitters and MPDUs, VDL2 AVLC frames: json, text);
	// IncludeCorrupted adds the frames whose check failed.
	IncludeFrames    bool `json:"include_frames,omitempty"`
	IncludeCorrupted bool `json:"include_corrupted,omitempty"`
	// FreqAsSquawk writes the frequency in kHz in the squawk field (basestation), to tell the channels apart.
	FreqAsSquawk bool `json:"freq_as_squawk,omitempty"`
	// Address is "host:port" (airframes, udp, tcp) or the broker address (mqtt).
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
	Type   string `json:"type"` // openwebrx, spyserver, rtltcp, kiwisdr
	URL    string `json:"url"`  // web address (openwebrx) or host:port (kiwisdr: also http://host:port)
	Mode   string `json:"mode"` // acars, vdl2, hfdl
	FreqHz int64  `json:"freq_hz"`
	// Decode is "ours" (their audio or IQ through this decoder) or "site" (the messages they already decoded).
	Decode  string `json:"decode"`
	Enabled bool   `json:"enabled"`
	// Profile is the band of an OpenWebRX site the operator chose ("" = chosen by the receiver).
	Profile string `json:"profile,omitempty"`
	// AllowProfile is the profile the operator confirmed switching the site to; no other switch is made.
	AllowProfile string `json:"allow_profile,omitempty"`
	// ExtraSession lets this entry open a second session on a site another entry already listens to.
	ExtraSession bool `json:"extra_session,omitempty"`
}

// Storage says where the messages are kept and how often RAM is written out (see the design: protecting the SD card).
type Storage struct {
	// Backend is "sqlite" (default), "mariadb" or "postgres".
	Backend string `json:"backend"`
	// Path is the SQLite file (default datalink.db next to the configuration file).
	Path string `json:"path,omitempty"`
	// FlushIntervalSec is how often RAM is written to the database; absent means 900, 0 means at once.
	FlushIntervalSec *int `json:"flush_interval_sec,omitempty"`
	// MaxBuffered is the most messages kept in RAM (default 20000); the RAM is written out earlier when it is reached.
	MaxBuffered int `json:"max_buffered,omitempty"`
	// MinFreeDiskMB stops writing the SQLite file when the disk has less free space (default 200, 0 = no guard).
	MinFreeDiskMB *int `json:"min_free_disk_mb,omitempty"`
	// Database is the connection of an external backend.
	Database Database `json:"database"`
}

// Database is the connection to MariaDB or PostgreSQL.
type Database struct {
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Name     string `json:"name,omitempty"`
	User     string `json:"user,omitempty"`
	Password Secret `json:"password,omitempty"`
	// TLS asks for an encrypted connection: "" (the server's default), "required" or "skip-verify".
	TLS string `json:"tls,omitempty"`
	// TimeoutSec bounds a connection attempt and each statement (default 10).
	TimeoutSec int `json:"timeout_sec,omitempty"`
	// MaxConns limits the pool (default 4).
	MaxConns int `json:"max_conns,omitempty"`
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
	p.Storage.Database.Password = ""
	for i := range p.Outputs {
		p.Outputs[i].Password = ""
	}
	return p
}

// KeepSecrets puts the stored secrets back into a document that came from outside: the password hash is never
// accepted from there, and an empty output password means "unchanged".
func (c *Config) KeepSecrets(stored *Config) {
	c.Web.Auth.PasswordHash = stored.Web.Auth.PasswordHash
	if c.Storage.Database.Password == "" {
		c.Storage.Database.Password = stored.Storage.Database.Password
	}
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
