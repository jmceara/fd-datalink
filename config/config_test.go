package config

import (
	"context"
	"errors"
	"fmt"
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultIsValidAndHasNoNullLists(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if !c.Web.Auth.Enabled || c.Web.Listen != DefaultListen || c.Retention.MessagesDays != 30 || c.Retention.AlertsDays != 120 {
		t.Fatalf("%+v", c)
	}
	b, err := Encode(c)
	if err != nil || strings.Contains(string(b), "null") || strings.Contains(string(b), `"display"`) {
		t.Fatalf("%v\n%s", err, b)
	}
}

func full() *Config {
	c := Default()
	lat, lon := -23.4, -46.5
	c.Station = Station{ID: "XX-TEST", Region: "sa", Lat: &lat, Lon: &lon}
	c.Devices = []Device{{ID: "d1", Driver: "rtlsdr", Enabled: true}}
	c.Channels = []Channel{{ID: "a", FreqHz: 131_550_000, Enabled: true, Device: "d1", Advanced: &ChannelAdvanced{BandwidthHz: 8000}}}
	c.Outputs = []Output{
		{ID: "af", Type: "airframes", Enabled: true},
		{ID: "u", Type: "udp", Address: "192.0.2.10:5550"},
		{ID: "m", Type: "mqtt", Address: "tcp://broker.example:1883", Topic: "datalink/station", Password: "s3cret"},
		{ID: "f", Type: "file", Dir: "data/messages"},
		{ID: "p", Type: "program", Command: "tool --stdin"},
	}
	c.Remotes = []Remote{{ID: "r", Type: "openwebrx", URL: "https://receiver.example:8073/", Mode: "acars", FreqHz: 131_725_000}}
	c.Alerts.Watched, c.Alerts.Words = []string{"PR-XAA"}, []string{"MAYDAY"}
	c.ApplyDefaults()
	return c
}

func TestSaveLoadRoundTripIsAtomic(t *testing.T) {
	dir := testtmp.Dir(t)
	path := filepath.Join(dir, "datalink.json")
	if err := Save(path, full()); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Outputs[0].Address != DefaultAirframes || c.Outputs[3].KeepDays != 30 || c.Remotes[0].Decode != "ours" || c.Devices[0].Gain != "auto" {
		t.Fatalf("defaults: %+v", c)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("temporary files left: %v %v", left, err)
	}
	if fmt.Sprint(c.Outputs[2].Password) != "***" || strings.Contains(fmt.Sprintf("%#v", c.Outputs[2]), "s3cret") {
		t.Error("a secret prints itself")
	}
}

func TestValidationNamesEveryField(t *testing.T) {
	c := full()
	lat := 100.0
	c.Station = Station{ID: "bad id", Region: "xx", Lat: &lat}
	c.Devices = append(c.Devices, Device{ID: "d1", Driver: "magic", Gain: "loud"})
	c.Channels = append(c.Channels, Channel{ID: "b", FreqHz: 88_000_000, Device: "none"})
	c.Outputs[1].Address = "nowhere"
	c.Outputs[2].Topic = "a/#"
	c.Remotes[0].Mode = "morse"
	c.Retention.MessagesDays = -1
	c.Alerts.Words = []string{" "}
	c.Display.Levels = "loud"
	c.Web.Listen = "8091"
	var ve *ValidationError
	if err := c.Validate(); !errors.As(err, &ve) {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range ve.Errors {
		got[e.Path] = true
	}
	for _, want := range []string{"station.id", "station.region", "station.lat", "devices[1].id", "devices[1].driver", "devices[1].gain",
		"channels[1].freq_hz", "channels[1].device", "outputs[1].address", "outputs[2].topic", "remotes[0].mode",
		"retention.messages_days", "alerts.words[0]", "display.levels", "web.listen"} {
		if !got[want] {
			t.Errorf("no error at %s (got %v)", want, ve)
		}
	}
}

func TestAirframesNeedsAStationID(t *testing.T) {
	c := full()
	c.Station.ID = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "station.id") {
		t.Fatalf("%v", err)
	}
}

func TestDecodeRefusesUnknownKeysAndNewerFiles(t *testing.T) {
	if _, err := Decode([]byte(`{"version":1,"chanels":[]}`)); err == nil {
		t.Error("a misspelt key was accepted")
	}
	if _, err := Decode([]byte(`{"version":2}`)); !errors.Is(err, ErrFutureVersion) {
		t.Errorf("newer file: %v", err)
	}
	if _, err := Decode([]byte(`{}{}`)); err == nil {
		t.Error("trailing data was accepted")
	}
}

// Version 1 is the first schema: there is nothing to migrate and its bytes stay as they are.
func TestMigrationIsEmpty(t *testing.T) {
	if len(steps) != 0 {
		t.Fatal("a migration was added: give it a test")
	}
	in := []byte(`{"version":1}`)
	out, err := Migrate(in)
	if err != nil || string(out) != string(in) {
		t.Fatalf("%s %v", out, err)
	}
	if c, err := Decode([]byte(`{}`)); err != nil || c.Version != 1 {
		t.Fatalf("a file without a version: %v", err)
	}
}

func TestPublicAndKeepSecrets(t *testing.T) {
	stored := full()
	stored.Web.Auth.PasswordHash = "hash"
	p := stored.Public()
	if p.Web.Auth.PasswordHash != "" || p.Outputs[2].Password != "" || stored.Outputs[2].Password != "s3cret" {
		t.Fatalf("public: %#v", p)
	}
	p.Web.Auth.PasswordHash = "forged"
	p.KeepSecrets(stored)
	if p.Web.Auth.PasswordHash != "hash" || p.Outputs[2].Password != "s3cret" {
		t.Fatal("the stored secrets were not kept")
	}
}

func TestManagerUpdateIsAllOrNothing(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening must not write")
	}
	if _, err := m.Update(func(c *Config) error { c.Retention.MessagesDays = -5; return nil }); err == nil {
		t.Fatal("an invalid change was accepted")
	}
	if m.Current().Retention.MessagesDays != 30 {
		t.Fatal("the refused change stayed")
	}
	if _, err := m.Update(func(c *Config) error { c.Retention.MessagesDays = 7; return nil }); err != nil {
		t.Fatal(err)
	}
	m.Current().Retention.MessagesDays = 99 // a copy
	again, err := Open(path)
	if err != nil || again.Current().Retention.MessagesDays != 7 || m.Current().Retention.MessagesDays != 7 {
		t.Fatal(err)
	}
}

func TestMemoryManagerTouchesNoFile(t *testing.T) {
	t.Chdir(testtmp.Dir(t))
	m, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(c *Config) error { c.Retention.MessagesDays = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := m.Watch(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if left, err := os.ReadDir("."); err != nil || len(left) != 0 {
		t.Fatalf("%v %v", left, err)
	}
}

func TestWatchSeesAnOutsideEdit(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ready, changed := make(chan struct{}), make(chan *Config, 4)
	done := make(chan error, 1)
	go func() {
		done <- Watch(ctx, path, WatchOptions{
			Debounce: 10 * time.Millisecond,
			OnReady:  func() { close(ready) },
			OnChange: func(c *Config) { changed <- c },
		})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	c := Default()
	c.Retention.MessagesDays = 3
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-changed:
		if got.Retention.MessagesDays != 3 {
			t.Fatalf("%+v", got.Retention)
		}
	case <-ctx.Done():
		t.Fatal("the edit was not seen")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestStorageDefaultsAndValidation(t *testing.T) {
	c := Default()
	s := c.Storage
	if s.Backend != "sqlite" || *s.FlushIntervalSec != 900 || s.MaxBuffered != 20000 || *s.MinFreeDiskMB != 200 || s.Path != "datalink.db" {
		t.Fatalf("%+v", s)
	}
	zero := 0
	c.Storage.FlushIntervalSec = &zero // 0 means "at once" and must survive the defaults
	c.ApplyDefaults()
	if *c.Storage.FlushIntervalSec != 0 {
		t.Fatal("an explicit 0 was replaced by the default")
	}
	c.Storage.Backend = "mariadb"
	err := c.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("a database without host/name/user must be refused: %v", err)
	}
	c.Storage.Database.Host, c.Storage.Database.Name, c.Storage.Database.User = "db.local", "datalink", "dl"
	c.Storage.Database.Password = "secret"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Public().Storage.Database.Password != "" {
		t.Fatal("the database password must not leave through Public")
	}
	in := c.Public()
	in.KeepSecrets(c)
	if in.Storage.Database.Password != "secret" {
		t.Fatal("an empty password from outside means unchanged")
	}
	c.Storage.Backend = "oracle"
	if c.Validate() == nil {
		t.Fatal("unknown backend accepted")
	}
}

func TestMapSourceIsValidated(t *testing.T) {
	for _, c := range []struct {
		m  Map
		ok bool
	}{
		{Map{}, true}, {Map{Source: "osm"}, true}, {Map{Source: "dark"}, true}, {Map{Source: "host"}, true},
		{Map{Source: "url", URL: "https://t.example/{z}/{x}/{y}.png"}, true},
		{Map{Source: "url"}, false}, {Map{Source: "url", URL: "https://t.example/tile.png"}, false},
		{Map{Source: "url", URL: "file:///{z}/{x}/{y}"}, false}, {Map{Source: "google"}, false},
	} {
		d := Default()
		d.Map = c.m
		if err := d.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.m, err)
		}
	}
}

// ACARS channels of the 136.7-136.9 MHz band stay ACARS unless they say vdl2 (the earlier rule took every channel from
// 136.650 MHz up as VDL mode 2).
func TestChannelModeOf_RegressionModeByFrequency(t *testing.T) {
	for _, c := range []struct {
		hz   int64
		mode string
		want string
	}{
		{136975000, "", ModeVDL2}, {136725000, "", ModeVDL2}, {136875000, "", ModeVDL2},
		{136700000, "", ModeACARS}, {136850000, "", ModeACARS}, {136900000, "", ModeACARS}, {131550000, "", ModeACARS},
		{136850000, ModeVDL2, ModeVDL2}, {136975000, ModeACARS, ModeACARS},
		{8927000, "", ModeHFDL}, {21997000, "", ModeHFDL},
	} {
		if got := ChannelModeOf(Channel{FreqHz: c.hz, Mode: c.mode}); got != c.want {
			t.Errorf("%d %q: %s, want %s", c.hz, c.mode, got, c.want)
		}
	}
	cfg := Default()
	// HFDL is an HF mode: refused in VHF, and VHF modes refused in HF
	cfg.Channels = []Channel{{ID: "x", FreqHz: 136975000, Enabled: true, Mode: "hfdl"}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "2..30 MHz") {
		t.Errorf("mode hfdl accepted in VHF: %v", err)
	}
	cfg.Channels = []Channel{{ID: "x", FreqHz: 8927000, Enabled: true, Mode: "acars"}}
	if err := cfg.Validate(); err == nil {
		t.Error("ACARS accepted in HF")
	}
	cfg.Channels = []Channel{{ID: "x", FreqHz: 8927000, Enabled: true}, {ID: "y", FreqHz: 13270000, Enabled: true, Mode: "hfdl"}}
	if err := cfg.Validate(); err != nil {
		t.Errorf("HFDL channels refused: %v", err)
	}
	cfg.Channels = []Channel{{ID: "x", FreqHz: 136975000, Enabled: true, Mode: "satcom"}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Errorf("unknown mode accepted: %v", err)
	}
}

func TestValidate_HFDLSectionAndKiwi(t *testing.T) {
	cfg := Default()
	cfg.HFDL = HFDL{CacheTTLMin: -1, Schedule: HFDLSchedule{DwellMin: 1000}}
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "hfdl.cache_ttl_min") || !strings.Contains(err.Error(), "hfdl.schedule.dwell_min") {
		t.Errorf("%v", err)
	}
	for _, c := range []struct {
		r  Remote
		ok bool
	}{
		{Remote{ID: "k", Type: "kiwisdr", URL: "kiwi.example:8073", Mode: "hfdl", FreqHz: 8927000, Decode: "ours"}, true},
		{Remote{ID: "k", Type: "kiwisdr", URL: "http://kiwi.example:8073/", Mode: "hfdl", FreqHz: 8927000, Decode: "ours"}, true},
		{Remote{ID: "k", Type: "kiwisdr", URL: "kiwi.example:8073", Mode: "acars", FreqHz: 131550000, Decode: "ours"}, false},
		{Remote{ID: "k", Type: "kiwisdr", URL: "kiwi.example:8073", Mode: "hfdl", FreqHz: 8927000, Decode: "site"}, false},
		{Remote{ID: "s", Type: "spyserver", URL: "spy.example:5555", Mode: "vdl2", FreqHz: 136975000, Decode: "ours"}, true},
		{Remote{ID: "o", Type: "openwebrx", URL: "http://owrx.example/", Mode: "hfdl", FreqHz: 8927000, Decode: "ours"}, false},
	} {
		cfg := Default()
		cfg.Remotes = []Remote{c.r}
		if err := cfg.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.r, err)
		}
	}
}

func TestValidate_OutputFormatsAndOptions(t *testing.T) {
	file := Output{ID: "f", Type: "file", Dir: "out", KeepDays: 30}
	with := func(f func(*Output)) Output { o := file; f(&o); return o }
	for _, c := range []struct {
		o     Output
		field string // "" = valid
	}{
		{with(func(o *Output) { o.Format, o.Rotate, o.UTC, o.Milliseconds = "text", "hourly", true, true }), ""},
		{with(func(o *Output) { o.Format, o.IncludeFrames, o.IncludeCorrupted = "json", true, true }), ""},
		{Output{ID: "t", Type: "tcp", Address: "127.0.0.1:30003", Format: "basestation", FreqAsSquawk: true}, ""},
		{with(func(o *Output) { o.Format = "xml" }), ".format"},
		{Output{ID: "a", Type: "airframes", Address: "feed.example:5550", Format: "text"}, ".format"},
		{with(func(o *Output) { o.Rotate = "weekly" }), ".rotate"},
		{Output{ID: "u", Type: "udp", Address: "127.0.0.1:5550", Rotate: "hourly"}, ".rotate"},
		{with(func(o *Output) { o.IncludeFrames = true }), ".include_frames"},
		{with(func(o *Output) { o.Format, o.IncludeCorrupted = "json", true }), ".include_corrupted"},
		{with(func(o *Output) { o.Format, o.FreqAsSquawk = "text", true }), ".freq_as_squawk"},
		{Output{ID: "t", Type: "tcp", Address: "nowhere"}, ".address"},
	} {
		cfg := Default()
		cfg.Station.ID = "XX-TEST"
		cfg.Outputs = []Output{c.o}
		err := cfg.Validate()
		if c.field == "" && err != nil || c.field != "" && (err == nil || !strings.Contains(err.Error(), "outputs[0]"+c.field)) {
			t.Errorf("%+v: %v", c.o, err)
		}
	}
}

func TestValidate_DirectSampling(t *testing.T) {
	for _, c := range []struct {
		driver, mode string
		ok           bool
	}{{"rtlsdr", "q", true}, {"rtltcp", "off", true}, {"airspy", "", true}, {"rtlsdr", "z", false}, {"airspyhf", "q", false}} {
		cfg := Default()
		d := Device{ID: "a", Driver: c.driver, Gain: "auto", DirectSampling: c.mode}
		if c.driver == "rtltcp" {
			d.URL = "host:1234"
		}
		cfg.Devices = []Device{d}
		if err := cfg.Validate(); (err == nil) != c.ok {
			t.Errorf("%s %q: %v", c.driver, c.mode, err)
		}
	}
}

func TestValidate_Soapy(t *testing.T) {
	for _, c := range []struct {
		d  Device
		ok bool
	}{
		{Device{Driver: "soapy", Gain: "auto", Soapy: &Soapy{Antenna: "RX", Gains: map[string]float64{"LNA": 20}, Settings: map[string]string{"rfnotch_ctrl": "true"}}}, true},
		{Device{Driver: "soapy", Gain: "auto", Soapy: &Soapy{Gains: map[string]float64{"LNA": 200}}}, false},
		{Device{Driver: "soapy", Gain: "auto", Soapy: &Soapy{Settings: map[string]string{" ": "x"}}}, false},
		{Device{Driver: "rtlsdr", Gain: "auto", Soapy: &Soapy{Antenna: "RX"}}, false},
	} {
		cfg := Default()
		c.d.ID = "a"
		cfg.Devices = []Device{c.d}
		if err := cfg.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v %+v: %v", c.d, c.d.Soapy, err)
		}
	}
}

func TestValidate_HFPlus(t *testing.T) {
	for _, c := range []struct {
		d  Device
		ok bool
	}{
		{Device{Driver: "airspyhf", Gain: "auto"}, true},
		{Device{Driver: "airspyhf", Gain: "auto", HFPlus: &HFPlus{AGCOff: true, AttenuationDB: 48, LNA: true}}, true},
		{Device{Driver: "airspyhf", Gain: "auto", HFPlus: &HFPlus{AttenuationDB: 7}}, false},
		{Device{Driver: "airspyhf", Gain: "20"}, false},
		{Device{Driver: "rtlsdr", Gain: "auto", HFPlus: &HFPlus{}}, false},
	} {
		cfg := Default()
		c.d.ID = "a"
		cfg.Devices = []Device{c.d}
		if err := cfg.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v %+v: %v", c.d, c.d.HFPlus, err)
		}
	}
}

func TestServeBlockIsValidated(t *testing.T) {
	for _, c := range []struct {
		s  Serve
		ok bool
	}{
		{Serve{}, true},
		{Serve{RTLTCP: "127.0.0.1:1234", Allow: []string{"127.0.0.1"}, Device: "a"}, true},
		{Serve{SpyServer: ":5555", Allow: []string{"192.168.0.0/24"}, MaxClients: 4, Device: "a"}, true},
		{Serve{RTLTCP: "127.0.0.1:1234", Allow: []string{"127.0.0.1"}}, false},  // no device named: none is picked for you
		{Serve{RTLTCP: "127.0.0.1:1234", Device: "a"}, false},                   // nobody allowed
		{Serve{RTLTCP: "1234", Allow: []string{"127.0.0.1"}}, false},            // no host:port
		{Serve{RTLTCP: ":1234", Allow: []string{"not an address"}}, false},      // bad allow entry
		{Serve{RTLTCP: ":1234", Allow: []string{"::1"}, MaxClients: 17}, false}, // too many clients
		{Serve{RTLTCP: ":1234", Allow: []string{"::1"}, Device: "nope"}, false}, // unknown device
	} {
		d := Default()
		d.Devices = []Device{{ID: "a", Driver: "rtlsdr", Serial: "00000001", Gain: "auto"}}
		d.Serve = c.s
		if err := d.Validate(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
}
