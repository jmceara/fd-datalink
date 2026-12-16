package config

import "slices"

// Defaults of a new document.
const (
	DefaultListen       = "127.0.0.1:8091"
	DefaultMessagesDays = 30
	DefaultAlertsDays   = 120
	DefaultKeepDays     = 30
	DefaultAirframes    = "feed.airframes.io:5550"
	// DefaultFlushSec is 15 minutes: the SD card of a small computer is written at most this often.
	DefaultFlushSec      = 900
	DefaultMaxBuffered   = 20000
	DefaultMinFreeDiskMB = 200
	DefaultSQLiteFile    = "datalink.db"
)

// Default is the document of a first run: nothing configured, login on.
func Default() *Config {
	c := &Config{
		Version: CurrentVersion,
		Alerts:  Alerts{Notify: true},
		Web:     Web{Auth: WebAuth{Enabled: true}},
	}
	c.ApplyDefaults()
	return c
}

// ApplyDefaults fills what is absent. It never changes a value that was set.
func (c *Config) ApplyDefaults() {
	if c.Version == 0 {
		c.Version = CurrentVersion
	}
	if c.Web.Listen == "" {
		c.Web.Listen = DefaultListen
	}
	if c.Storage.Backend == "" {
		c.Storage.Backend = "sqlite"
	}
	if c.Storage.Path == "" {
		c.Storage.Path = DefaultSQLiteFile
	}
	if c.Storage.FlushIntervalSec == nil {
		v := DefaultFlushSec
		c.Storage.FlushIntervalSec = &v
	}
	if c.Storage.MaxBuffered == 0 {
		c.Storage.MaxBuffered = DefaultMaxBuffered
	}
	if c.Storage.MinFreeDiskMB == nil {
		v := DefaultMinFreeDiskMB
		c.Storage.MinFreeDiskMB = &v
	}
	if c.Storage.Database.TimeoutSec == 0 {
		c.Storage.Database.TimeoutSec = 10
	}
	if c.Storage.Database.MaxConns == 0 {
		c.Storage.Database.MaxConns = 4
	}
	if c.Retention.MessagesDays == 0 {
		c.Retention.MessagesDays = DefaultMessagesDays
	}
	if c.Retention.AlertsDays == 0 {
		c.Retention.AlertsDays = DefaultAlertsDays
	}
	// lists are written as [] so that a reader of the file or of the API never meets null
	if c.Devices == nil {
		c.Devices = []Device{}
	}
	if c.Channels == nil {
		c.Channels = []Channel{}
	}
	if c.Outputs == nil {
		c.Outputs = []Output{}
	}
	if c.Remotes == nil {
		c.Remotes = []Remote{}
	}
	if c.Alerts.Watched == nil {
		c.Alerts.Watched = []string{}
	}
	if c.Alerts.Words == nil {
		c.Alerts.Words = []string{}
	}
	for i := range c.Devices {
		if c.Devices[i].Gain == "" {
			c.Devices[i].Gain = "auto"
		}
	}
	for i := range c.Outputs {
		o := &c.Outputs[i]
		if o.Type == "airframes" && o.Address == "" {
			o.Address = DefaultAirframes
		}
		if o.Type == "file" && o.KeepDays == 0 {
			o.KeepDays = DefaultKeepDays
		}
	}
	for i := range c.Remotes {
		if c.Remotes[i].Decode == "" {
			c.Remotes[i].Decode = "ours"
		}
	}
}

// Clone returns a deep copy.
func (c *Config) Clone() *Config {
	n := *c
	n.Station.Lat, n.Station.Lon = clonePtr(c.Station.Lat), clonePtr(c.Station.Lon)
	n.Devices = slices.Clone(c.Devices)
	for i := range n.Devices {
		d := &c.Devices[i]
		n.Devices[i].IQCorrection, n.Devices[i].SmartGain, n.Devices[i].PPMTracking = clonePtr(d.IQCorrection), clonePtr(d.SmartGain), clonePtr(d.PPMTracking)
	}
	n.Channels = slices.Clone(c.Channels)
	for i := range n.Channels {
		n.Channels[i].Advanced = clonePtr(c.Channels[i].Advanced)
	}
	n.Outputs = slices.Clone(c.Outputs)
	n.Remotes = slices.Clone(c.Remotes)
	n.Alerts.Watched = slices.Clone(c.Alerts.Watched)
	n.Alerts.Words = slices.Clone(c.Alerts.Words)
	n.Diagnostics = c.Diagnostics.clone()
	d := &n.Display
	d.SpectrumTopDB, d.SpectrumRangeDB = clonePtr(d.SpectrumTopDB), clonePtr(d.SpectrumRangeDB)
	d.WaterfallMinDB, d.WaterfallMaxDB = clonePtr(d.WaterfallMinDB), clonePtr(d.WaterfallMaxDB)
	d.WaterfallHeightPx = clonePtr(d.WaterfallHeightPx)
	return &n
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
