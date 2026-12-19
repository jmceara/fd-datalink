package config

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// FieldError is one validation failure at a JSON path such as "outputs[1].address".
type FieldError struct {
	Path string `json:"path"`
	Msg  string `json:"msg"`
}

func (e FieldError) Error() string { return e.Path + ": " + e.Msg }

// ValidationError lists every problem found; it is never empty when returned.
type ValidationError struct{ Errors []FieldError }

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Errors))
	for i, fe := range e.Errors {
		parts[i] = fe.Error()
	}
	return "invalid datalink config: " + strings.Join(parts, "; ")
}

// Limits.
const (
	MinFreqHz   = 117_975_000 // the VHF aeronautical band
	MaxFreqHz   = 137_000_000
	MinHFHz     = 2_000_000
	MaxHFHz     = 30_000_000
	MaxDays     = 3650
	maxEntries  = 100
	maxEntryLen = 40
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	stationPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,23}$`)
	drivers        = set("rtlsdr", "airspy", "airspyhf", "soapy", "rtltcp", "spyserver", "sdrpp", "iqfile", "shared")
	directModes    = set("", "off", "i", "q")
	remoteDrivers  = set("rtltcp", "spyserver", "sdrpp", "iqfile")
	regions        = set("", "sa", "na", "eu", "ap")
	outputTypes    = set("airframes", "udp", "tcp", "mqtt", "file", "program")
	outputFormats  = set("", "acarsdec", "json", "text", "basestation")
	remoteTypes    = set("openwebrx", "spyserver", "rtltcp", "kiwisdr")
	remoteModes    = set("acars", "vdl2", "hfdl")
	decoders       = set("ours", "site")
)

func set(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

type adder func(path, format string, args ...any)

// Validate reports every problem of the document; the error is a *ValidationError.
func (c *Config) Validate() error {
	var errs []FieldError
	add := func(path, format string, args ...any) {
		errs = append(errs, FieldError{path, fmt.Sprintf(format, args...)})
	}
	if c.Version != CurrentVersion {
		add("version", "must be %d", CurrentVersion)
	}
	c.validateStation(add)
	devices := c.validateDevices(add)
	c.validateChannels(add, devices)
	c.validateOutputs(add)
	c.validateRemotes(add)
	c.validateHFDL(add)
	c.validateDiagnostics(add)
	c.validateStorage(add)
	validateDays(add, "retention.messages_days", c.Retention.MessagesDays)
	validateDays(add, "retention.alerts_days", c.Retention.AlertsDays)
	validateEntries(add, "alerts.watched", c.Alerts.Watched)
	validateEntries(add, "alerts.words", c.Alerts.Words)
	c.validateMap(add)
	c.validateServe(add)
	c.Display.Validate(func(field, message string) { add("display."+field, "%s", message) })
	if !hostPort(c.Web.Listen, true) {
		add("web.listen", "must be host:port")
	}
	if len(errs) > 0 {
		return &ValidationError{errs}
	}
	return nil
}

func validateDays(add adder, path string, v int) {
	if v < 1 || v > MaxDays {
		add(path, "must be within 1..%d", MaxDays)
	}
}

func validateEntries(add adder, path string, list []string) {
	if len(list) > maxEntries {
		add(path, "at most %d entries", maxEntries)
	}
	for i, s := range list {
		if strings.TrimSpace(s) == "" || len(s) > maxEntryLen {
			add(fmt.Sprintf("%s[%d]", path, i), "must have 1..%d characters", maxEntryLen)
		}
	}
}

func (c *Config) validateStation(add adder) {
	s := c.Station
	if s.ID != "" && !stationPattern.MatchString(s.ID) {
		add("station.id", "letters, digits and hyphens, up to 24")
	}
	if !regions[s.Region] {
		add("station.region", "must be sa, na, eu, ap or empty")
	}
	if (s.Lat == nil) != (s.Lon == nil) {
		add("station.lat", "latitude and longitude go together")
	}
	if s.Lat != nil && !(*s.Lat >= -90 && *s.Lat <= 90) {
		add("station.lat", "must be within -90..90")
	}
	if s.Lon != nil && !(*s.Lon >= -180 && *s.Lon <= 180) {
		add("station.lon", "must be within -180..180")
	}
}

// checkID reports a malformed or repeated identifier.
func checkID(add adder, path, id string, seen map[string]bool) {
	switch {
	case !idPattern.MatchString(id):
		add(path+".id", "lowercase letters, digits, _ and -, up to 32")
	case seen[id]:
		add(path+".id", "already used")
	}
	seen[id] = true
}

func (c *Config) validateDevices(add adder) map[string]bool {
	seen := map[string]bool{}
	for i, d := range c.Devices {
		p := fmt.Sprintf("devices[%d]", i)
		checkID(add, p, d.ID, seen)
		if !drivers[d.Driver] {
			add(p+".driver", "unknown driver")
		}
		if remoteDrivers[d.Driver] && d.URL == "" {
			add(p+".url", "this driver needs an address")
		}
		if d.Gain != "auto" {
			if v, err := strconv.ParseFloat(d.Gain, 64); err != nil || !(v >= 0 && v <= 100) {
				add(p+".gain", `must be "auto" or 0..100 dB`)
			}
		}
		if h := d.HFPlus; h != nil {
			if d.Driver != "airspyhf" {
				add(p+".hfplus", "only an Airspy HF+ has these settings")
			}
			if h.AttenuationDB < 0 || h.AttenuationDB > 48 || h.AttenuationDB%6 != 0 {
				add(p+".hfplus.attenuation_db", "0 to 48 in steps of 6")
			}
		}
		if s := d.Soapy; s != nil {
			if d.Driver != "soapy" {
				add(p+".soapy", "only a SoapySDR device has these settings")
			}
			for k, v := range s.Gains {
				if strings.TrimSpace(k) == "" || !(v >= -100 && v <= 100) {
					add(p+".soapy.gains", "a stage name and -100..100 dB")
				}
			}
			for k := range s.Settings {
				if strings.TrimSpace(k) == "" {
					add(p+".soapy.settings", "a setting needs a key")
				}
			}
		}
		if d.Driver == "airspyhf" && d.Gain != "auto" {
			add(p+".gain", `must be "auto": the Airspy HF+ is set with hfplus`)
		}
		if !directModes[d.DirectSampling] {
			add(p+".direct_sampling", `must be empty (automatic), "off", "i" or "q"`)
		} else if d.DirectSampling != "" && d.Driver != "rtlsdr" && d.Driver != "rtltcp" {
			add(p+".direct_sampling", "only an RTL-SDR or an rtl_tcp server has it")
		}
		if d.SampleRate < 0 || d.SampleRate > 20_000_000 {
			add(p+".sample_rate", "must be within 0..20000000")
		}
		if d.PPM < -1000 || d.PPM > 1000 {
			add(p+".ppm", "must be within -1000..1000")
		}
	}
	return seen
}

func (c *Config) validateChannels(add adder, devices map[string]bool) {
	seen := map[string]bool{}
	for i, ch := range c.Channels {
		p := fmt.Sprintf("channels[%d]", i)
		checkID(add, p, ch.ID, seen)
		switch mode := ChannelModeOf(ch); {
		case ch.Mode != "" && ch.Mode != ModeACARS && ch.Mode != ModeVDL2 && ch.Mode != ModeHFDL:
			add(p+".mode", "must be acars, vdl2, hfdl or empty")
		case mode == ModeHFDL && !IsHF(ch.FreqHz):
			add(p+".freq_hz", "an HFDL channel must be within 2..30 MHz")
		case mode != ModeHFDL && (ch.FreqHz < MinFreqHz || ch.FreqHz > MaxFreqHz):
			add(p+".freq_hz", "must be within the VHF aeronautical band (117.975..137 MHz)")
		}
		if ch.Device != "" && !devices[ch.Device] {
			add(p+".device", "no such device")
		}
		if a := ch.Advanced; a != nil && a.BandwidthHz != 0 && (a.BandwidthHz < 2000 || a.BandwidthHz > 25000) {
			add(p+".advanced.bandwidth_hz", "must be within 2000..25000")
		}
	}
}

func (c *Config) validateOutputs(add adder) {
	seen := map[string]bool{}
	for i, o := range c.Outputs {
		p := fmt.Sprintf("outputs[%d]", i)
		checkID(add, p, o.ID, seen)
		if !outputTypes[o.Type] {
			add(p+".type", "unknown output type")
		}
		if !outputFormats[o.Format] {
			add(p+".format", "acarsdec, json, text or basestation")
		}
		if o.Type == "airframes" && o.Format != "" && o.Format != "acarsdec" {
			add(p+".format", "airframes.io takes only the acarsdec format")
		}
		if o.Rotate != "" && (o.Type != "file" || o.Rotate != "daily" && o.Rotate != "hourly") {
			add(p+".rotate", "daily or hourly, for a file")
		}
		if o.IncludeFrames && o.Format != "json" && o.Format != "text" {
			add(p+".include_frames", "only the json and text formats carry frames")
		}
		if o.IncludeCorrupted && !o.IncludeFrames {
			add(p+".include_corrupted", "needs include_frames")
		}
		if o.FreqAsSquawk && o.Format != "basestation" {
			add(p+".freq_as_squawk", "only the basestation format has a squawk")
		}
		switch o.Type {
		case "airframes", "udp", "tcp":
			if !hostPort(o.Address, false) {
				add(p+".address", "must be host:port")
			}
			if o.Type == "airframes" && o.Enabled && c.Station.ID == "" {
				add("station.id", "airframes.io needs a station identifier")
			}
		case "mqtt":
			if !urlWith(o.Address, "tcp", "ssl", "tls", "ws", "wss", "mqtt", "mqtts") {
				add(p+".address", "must be a broker address such as tcp://host:1883")
			}
			if o.Topic == "" || strings.ContainsAny(o.Topic, "+#") {
				add(p+".topic", "a topic without wildcards")
			}
		case "file":
			if o.Dir == "" {
				add(p+".dir", "a folder")
			}
			validateDays(add, p+".keep_days", o.KeepDays)
		case "program":
			if strings.TrimSpace(o.Command) == "" {
				add(p+".command", "the program to run")
			}
		}
	}
}

func (c *Config) validateRemotes(add adder) {
	seen := map[string]bool{}
	for i, r := range c.Remotes {
		p := fmt.Sprintf("remotes[%d]", i)
		checkID(add, p, r.ID, seen)
		switch {
		case !remoteTypes[r.Type]:
			add(p+".type", "unknown receiver type")
		case r.Type == "openwebrx" && !urlWith(r.URL, "http", "https"):
			add(p+".url", "must be a web address")
		case r.Type == "kiwisdr" && !hostPort(r.URL, false) && !urlWith(r.URL, "http", "https"):
			add(p+".url", "must be host:port or the web address of the KiwiSDR")
		case r.Type != "openwebrx" && r.Type != "kiwisdr" && !hostPort(r.URL, false):
			add(p+".url", "must be host:port")
		}
		if r.Type == "kiwisdr" && r.Mode != "hfdl" {
			add(p+".mode", "a KiwiSDR receives HF only: hfdl")
		}
		if !remoteModes[r.Mode] {
			add(p+".mode", "must be acars, vdl2 or hfdl")
		}
		low, high := int64(MinFreqHz), int64(MaxFreqHz)
		if r.Mode == "hfdl" {
			low, high = MinHFHz, MaxHFHz
		}
		if r.FreqHz < low || r.FreqHz > high {
			add(p+".freq_hz", "outside the band of this mode")
		}
		switch {
		case !decoders[r.Decode]:
			add(p+".decode", "must be ours or site")
		case r.Decode == "ours" && r.Mode != "acars" && r.Type == "openwebrx":
			add(p+".decode", "the audio of a site carries ACARS only: use what the site decodes")
		case r.Decode == "site" && r.Type != "openwebrx":
			add(p+".decode", "an IQ server decodes nothing")
		}
	}
}

// hostPort reports whether s is host:port with a usable port; when listening, an empty host and port 0 are
// accepted too.
func hostPort(s string, listen bool) bool {
	host, port, err := net.SplitHostPort(s)
	if err != nil || (host == "" && !listen) {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 0 && n <= 65535 && (listen || n > 0)
}

func urlWith(s string, schemes ...string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Host != "" && set(schemes...)[u.Scheme]
}

var backends = set("sqlite", "mariadb", "postgres")

func (c *Config) validateStorage(add adder) {
	s := c.Storage
	if !backends[s.Backend] {
		add("storage.backend", "must be sqlite, mariadb or postgres")
	}
	if s.FlushIntervalSec != nil && (*s.FlushIntervalSec < 0 || *s.FlushIntervalSec > 86400) {
		add("storage.flush_interval_sec", "must be within 0..86400")
	}
	if s.MaxBuffered < 100 || s.MaxBuffered > 1_000_000 {
		add("storage.max_buffered", "must be within 100..1000000")
	}
	if s.MinFreeDiskMB != nil && (*s.MinFreeDiskMB < 0 || *s.MinFreeDiskMB > 1_000_000) {
		add("storage.min_free_disk_mb", "must be within 0..1000000")
	}
	if len(s.Path) > 512 || strings.ContainsRune(s.Path, 0) {
		add("storage.path", "is not a valid path")
	}
	if s.Backend == "mariadb" || s.Backend == "postgres" {
		d := s.Database
		if d.Host == "" || strings.ContainsAny(d.Host, " /\\@?#") {
			add("storage.database.host", "must be a host name or address")
		}
		if d.Port < 0 || d.Port > 65535 {
			add("storage.database.port", "must be within 0..65535")
		}
		if d.Name == "" || len(d.Name) > 64 {
			add("storage.database.name", "must have 1..64 characters")
		}
		if d.User == "" || len(d.User) > 64 {
			add("storage.database.user", "must have 1..64 characters")
		}
		if d.TLS != "" && d.TLS != "required" && d.TLS != "skip-verify" {
			add("storage.database.tls", "must be empty, required or skip-verify")
		}
		if d.TimeoutSec < 1 || d.TimeoutSec > 300 {
			add("storage.database.timeout_sec", "must be within 1..300")
		}
		if d.MaxConns < 1 || d.MaxConns > 64 {
			add("storage.database.max_conns", "must be within 1..64")
		}
	}
}

var mapSources = set("", "osm", "dark", "url", "host", "pmtiles")

// TileTemplateOK reports whether s is an http(s) tile address with the three placeholders.
func TileTemplateOK(s string) bool {
	return urlWith(strings.NewReplacer("{z}", "0", "{x}", "0", "{y}", "0").Replace(s), "http", "https") &&
		strings.Contains(s, "{z}") && strings.Contains(s, "{x}") && strings.Contains(s, "{y}") && len(s) <= 512
}

func (c *Config) validateMap(add adder) {
	if !mapSources[c.Map.Source] {
		add("map.source", "must be osm, dark, url, pmtiles, host or empty")
	}
	if c.Map.Source == "pmtiles" && c.Map.File == "" {
		add("map.file", "needs the path of a .pmtiles file")
	}
	if c.Map.Source == "url" && !TileTemplateOK(c.Map.URL) {
		add("map.url", "must be an http(s) address with {z}, {x} and {y}")
	}
}
