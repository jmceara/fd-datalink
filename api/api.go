// Package api is the HTTP API of the interface, mounted at /api/. Until there is a receiver it answers in one of
// two ways: with the configuration and no dongle or, in demonstration mode, with the fictitious data of web/demo.
//
//	GET  api/auth, POST api/auth/{setup,login,logout}, PUT api/auth/password   the standalone login
//
//	GET  api/status                    receiver state, polled by the page
//	GET  api/demo                      the demonstration document (404 outside demonstration mode)
//	GET  api/channels                  channels drawn over the plots
//	PUT  api/channels/{id}             filter width of a channel
//	GET  api/config, PUT api/config    datalink.json without its secrets; PUT replaces the sections it carries
//	                                   (?persist=0: in force without writing the file, the settings page's Apply)
//	GET  api/config/state              {"unsaved": true} while an applied change is not saved
//	POST api/config/revert             back to the saved document (Cancel after Apply)
//	GET  api/ws/spectrum?device&width&fps   binary spectrum frames
//	GET  api/remotes, POST api/remotes/{id}/restart   the remote receivers
//	GET  api/remotes/directory?freq_hz=   public receivers to suggest (only when public_list is on)
//	GET  api/counters?from&to[&series], POST api/counters/reset   the statistics counters (see counters.go)
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/counters"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/hfdl/systable"
	"github.com/jmceara/fd-datalink/internal/pmtiles"
	"github.com/jmceara/fd-datalink/output"
	"github.com/jmceara/fd-datalink/remote"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-datalink/web/demo"
	"github.com/jmceara/fd-sdr/eeprom"
	"github.com/jmceara/fd-sdr/plotkit"
)

const (
	maxBody      = 64 << 10
	writeTimeout = 10 * time.Second
	minWidthHz   = 2000
	maxWidthHz   = 25000
)

// Options configure the handler.
type Options struct {
	Demo    bool
	Version string
	// Config holds datalink.json; nil keeps a default document in memory.
	Config *config.Manager
	// Standalone turns on the built-in login (while web.auth.enabled and outside demonstration mode). A host
	// application that authenticates before this handler leaves it false.
	Standalone bool
	// SessionTTL is how long an unused session lasts; 0 means DefaultSessionTTL.
	SessionTTL time.Duration
	// BcryptCost of new passwords; 0 means the library's default.
	BcryptCost int
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Logf reports events; nil discards them.
	Logf func(format string, args ...any)
	// Store and Engine are the live data; nil (the demonstration, or an instance that receives nothing)
	// answers the data routes with 404.
	Store  *store.Buffered
	Engine *engine.Engine
	// Counters are the statistics counters; nil answers their routes with 404.
	Counters *counters.Counter
	// Managed lists the configuration sections the host application controls ("storage", "map"): the status
	// reports them so the interface can hide the forms, and a change of one is refused. "map" also makes the host's
	// map the background whatever the section says.
	Managed []string
	// HostStation, when set, is the station of the host application: its identifier and position replace the
	// configuration's everywhere (the frequency region stays this receiver's), the status reports "station" among the
	// managed sections and a saved document takes them, so a change of them from the page is ignored.
	HostStation *HostStation
	// Outputs returns the state of the configured outputs; nil lists none.
	Outputs func() []output.Status
	// Aircraft gives what is known of an aircraft by its address (messages carry it); nil for none.
	Aircraft aircraft.Lookup
	// HFDLBands returns what the HFDL band planner learnt; nil for nothing.
	HFDLBands func() []HFDLBand
	// SetHFDLTable puts an uploaded HFDL system table in force and keeps it; nil refuses uploads.
	SetHFDLTable func(*systable.Table) error
	// TestStorage tries a storage configuration (connect, authenticate, one statement) without changing
	// anything; nil leaves the route without an answer.
	TestStorage func(ctx context.Context, s config.Storage) error
	// Devices reports the state of the running receivers; nil lists none.
	Devices func() []DeviceState
	// Detected lists the local receivers found on this computer and Rescan looks for them again; nil leaves the
	// routes without an answer.
	Detected func() []DetectedDevice
	Rescan   func()
	// Identity renames a dongle (its serial in the EEPROM) behind devices/identity/*; nil leaves the routes without an answer.
	Identity *eeprom.Service
	// MeasureCarrier measures a known carrier as a running device sees it (frequency in Hz, SNR in dB); nil
	// leaves the calibration without an answer.
	MeasureCarrier func(ctx context.Context, device string, nearHz int64) (measuredHz, snrDB float64, err error)
	// Remotes reports the sessions with remote receivers and RestartRemote opens a new one for an entry that
	// ended; Suggest asks the public list (only while the configuration turns it on). nil leaves them unanswered.
	Remotes       func() []RemoteState
	RestartRemote func(id string) bool
	Suggest       func(ctx context.Context, freqHz int64, station *[2]float64) ([]remote.Suggestion, error)
	// HostMapURL is the tile address (with {z}, {x}, {y}) of the map the host application shows; it is the default
	// background when the instance is hosted.
	HostMapURL string
	// SharedAvailable says the host application can share a dongle with another receiver: only then does the
	// "shared" driver exist (the interface offers it and shows the notice).
	SharedAvailable bool
	// HTTPClient fetches map tiles; nil means http.DefaultClient (tests pass their own).
	HTTPClient *http.Client
}

// HostStation is what a host application says about the station. An empty ID or a nil position keeps the
// configuration's own.
type HostStation struct {
	ID       string
	Lat, Lon *float64
}

// station is the station in force: the configuration's, with what the host provides over it.
func (h *handler) station() config.Station {
	st := h.o.Config.Current().Station
	h.overStation(&st)
	return st
}

// overStation writes the host's station over st.
func (h *handler) overStation(st *config.Station) {
	hs := h.o.HostStation
	if hs == nil {
		return
	}
	if hs.ID != "" {
		st.ID = hs.ID
	}
	if hs.Lat != nil && hs.Lon != nil {
		lat, lon := *hs.Lat, *hs.Lon
		st.Lat, st.Lon = &lat, &lon
	}
}

// managed are the sections the host controls, as the status reports them.
func (h *handler) managed() []string {
	m := append([]string{}, h.o.Managed...)
	if h.o.HostStation != nil {
		m = append(m, "station")
	}
	return m
}

func (h *handler) isManaged(section string) bool {
	for _, m := range h.o.Managed {
		if m == section {
			return true
		}
	}
	return false
}

type handler struct {
	o    Options
	mux  *http.ServeMux
	auth *auth

	mu      sync.Mutex
	widths  map[string]int // filter widths of the demonstration channels
	statsC  statsCache
	tiles   tileCache
	detailC detailCache
	cntC    countersCache
	maps    *pmtiles.Archive
}

// New returns the API handler.
func New(o Options) http.Handler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.SessionTTL <= 0 {
		o.SessionTTL = DefaultSessionTTL
	}
	if o.Config == nil {
		o.Config, _ = config.Open("") // a memory-only document cannot fail
	}
	h := &handler{o: o, mux: http.NewServeMux(), widths: map[string]int{}}
	h.auth = newAuth(&h.o)
	h.auth.routes(h.mux)
	h.mux.HandleFunc("GET /api/status", h.status)
	h.mux.HandleFunc("GET /api/demo", h.demo)
	h.mapRoutes()
	h.mux.HandleFunc("GET /api/channels", h.channels)
	h.mux.HandleFunc("PUT /api/channels/{id}", h.putChannel)
	h.telemetryRoutes()
	h.failCapRoutes()
	h.mux.HandleFunc("GET /api/config", h.getConfig)
	h.mux.HandleFunc("PUT /api/config", h.putConfig)
	h.mux.HandleFunc("GET /api/config/state", h.getConfigState)
	h.mux.HandleFunc("POST /api/config/revert", h.postConfigRevert)
	h.mux.HandleFunc("POST /api/devices/{id}/calibrate", h.calibrate)
	h.deviceRoutes()
	h.mux.HandleFunc("GET /api/ws/spectrum", h.wsSpectrum)
	h.mux.HandleFunc("GET /api/messages", h.messages)
	h.mux.HandleFunc("GET /api/aircraft", h.aircraft)
	h.mux.HandleFunc("GET /api/flights/{key}/timeline", h.timeline)
	h.mux.HandleFunc("GET /api/threads/{id}", h.thread)
	h.mux.HandleFunc("GET /api/stations", h.stations)
	h.mux.HandleFunc("GET /api/receivers", h.receivers)
	h.mux.HandleFunc("GET /api/alerts", h.alerts)
	h.mux.HandleFunc("POST /api/alerts/seen", h.alertsSeen)
	h.mux.HandleFunc("GET /api/stats", h.stats)
	h.mux.HandleFunc("GET /api/stats/detail", h.statsDetail)
	h.mux.HandleFunc("GET /api/outputs", h.outputs)
	h.mux.HandleFunc("GET /api/frequencies", h.frequencies)
	h.mux.HandleFunc("POST /api/storage/test", h.storageTest)
	h.mux.HandleFunc("POST /api/data/clear", h.clearData)
	h.mux.HandleFunc("GET /api/ws/messages", h.wsMessages)
	h.mux.HandleFunc("GET /api/remotes", h.remotes)
	h.mux.HandleFunc("POST /api/remotes/{id}/restart", h.restartRemote)
	h.mux.HandleFunc("GET /api/remotes/directory", h.directory)
	h.hfdlRoutes()
	h.countersRoutes()
	h.coverageRoutes()
	return h
}

// ServeHTTP implements http.Handler.
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// a page of another origin must not be able to change anything
	if r.Method != http.MethodGet && r.Header.Get("Content-Type") != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content_type", "send application/json")
		return
	}
	if !h.auth.allow(w, r) {
		return
	}
	h.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the client went away: nothing to do
}

func writeError(w http.ResponseWriter, code int, id, message string) {
	writeJSON(w, code, map[string]string{"error": id, "message": message})
}

// readJSON decodes the body into v, refusing unknown keys; on failure the answer is already written.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return false
	}
	return true
}

var (
	errAlreadySet     = errors.New("the admin password is already set")
	errUnknownChannel = errors.New("no such channel")
)

// writeUpdateError answers for a change of the configuration that did not happen.
func writeUpdateError(w http.ResponseWriter, err error) {
	var invalid *config.ValidationError
	switch {
	case errors.As(err, &invalid):
		fields := map[string]string{}
		for _, e := range invalid.Errors {
			fields[e.Path] = e.Msg
		}
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid", "fields": fields})
	case errors.Is(err, errAlreadySet):
		writeError(w, http.StatusConflict, "already_set", err.Error())
	case errors.Is(err, errUnknownChannel):
		writeError(w, http.StatusNotFound, "unknown_channel", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "save_failed", err.Error())
	}
}

type statusDevice struct {
	ID         string  `json:"id"`
	State      string  `json:"state"`
	Mode       string  `json:"mode"`
	CentreHz   float64 `json:"centre_hz"`
	SampleRate int     `json:"sample_rate"`
	// Shared is "simultaneous" or "time-shared" for a device that shares a dongle with the host's other receiver.
	Shared     string `json:"shared,omitempty"`
	SharedWith string `json:"shared_with,omitempty"`
	// Reason says why a share is time-shared or limited; Fraction is the share of the time it was really received.
	Reason   string        `json:"shared_reason,omitempty"`
	Fraction float64       `json:"shared_fraction,omitempty"`
	Periods  []SharePeriod `json:"shared_periods,omitempty"`
	// Caps is what the open receiver can do; Skipped counts the channels that do not fit its sample rate;
	Turns int `json:"turns,omitempty"`
	// SmartGainDB and PPMApplied are what it runs with now.
	Caps        *DeviceCaps `json:"caps,omitempty"`
	Skipped     int         `json:"skipped,omitempty"`
	SmartGainDB *float64    `json:"smart_gain_db,omitempty"`
	PPMApplied  *int        `json:"ppm_applied,omitempty"`
}

// DeviceCaps is what the interface needs to know of an open receiver.
type DeviceCaps struct {
	GainsDB       []float64 `json:"gains_db,omitempty"`
	SampleRates   []int     `json:"sample_rates,omitempty"`
	BiasTee       bool      `json:"bias_tee"`
	BiasTeeLocked bool      `json:"bias_tee_locked,omitempty"`
	PPM           bool      `json:"ppm"`
	// DirectSample: the tuner can be bypassed (HF on the converter inputs).
	DirectSample bool `json:"direct_sample,omitempty"`
}

// DeviceState is what the receiver supervisor knows about one device.
type DeviceState struct {
	ID         string
	State      string // starting, running, retrying, stopped
	CentreHz   float64
	SampleRate int
	Error      string
	// Shared is "simultaneous" or "time-shared" when the device is a share of a dongle the host's other
	// receiver holds ("" for a dongle of its own); SharedWith names that dongle.
	Shared     string
	SharedWith string
	Reason     string
	// Fraction is the measured share of the time of a time-shared device.
	Fraction float64
	// Periods are the stretches this run spent time-shared, so the statistics can mark them.
	Periods []SharePeriod
	// See statusDevice.
	Caps    *DeviceCaps
	Skipped int
	// Turns is how many frequency windows the receiver takes turns between (0 or 1: it hears all the time
	// what it carries).
	Turns       int
	SmartGainDB *float64
	PPMApplied  *int
}

// SharePeriod is a stretch of time a device was time-shared (End zero: still is).
type SharePeriod struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end,omitempty"`
}

type statusChannel struct {
	ID     string `json:"id"`
	Device string `json:"device"`
	Open   bool   `json:"open"`
	// Mode is the link the channel carries: "acars", "vdl2" or "hfdl".
	Mode string `json:"mode"`
}

type status struct {
	Demo bool `json:"demo"`
	// Live is true when the instance keeps messages (the data routes answer); the interface then reads them.
	Live    bool   `json:"live"`
	Version string `json:"version"`
	CPU     *int   `json:"cpu_percent,omitempty"`
	// Managed are the configuration sections the host application controls.
	Managed []string `json:"managed"`
	// SharedAvailable: the host application can share a dongle with another receiver (the "shared" driver exists).
	SharedAvailable bool      `json:"shared_available"`
	Map             mapStatus `json:"map"`
	// Station is the antenna position, when set.
	Station *stationPos `json:"station,omitempty"`
	Engine  struct {
		Devices  []statusDevice  `json:"devices"`
		Channels []statusChannel `json:"channels"`
	} `json:"engine"`
}

func (h *handler) tick() uint64 {
	return uint64(h.o.Now().UnixMilli()) / (1000 / demo.TicksPerSecond)
}

func (h *handler) status(w http.ResponseWriter, _ *http.Request) {
	s := status{Demo: h.o.Demo, Live: h.o.Store != nil, Version: h.o.Version, Managed: h.managed(), SharedAvailable: h.o.SharedAvailable}
	s.Engine.Devices, s.Engine.Channels = []statusDevice{}, []statusChannel{}
	s.Map = h.mapStatus()
	if st := h.station(); st.Lat != nil && st.Lon != nil {
		s.Station = &stationPos{*st.Lat, *st.Lon}
	}
	if h.o.Demo {
		cpu, tick := 2, h.tick()
		s.CPU = &cpu
		for _, d := range demo.Devices() {
			s.Engine.Devices = append(s.Engine.Devices, statusDevice{ID: d.ID, State: "running", CentreHz: d.CentreHz, SampleRate: d.SampleRate})
		}
		for _, c := range demo.Channels() {
			if !c.Voice {
				s.Engine.Channels = append(s.Engine.Channels, statusChannel{ID: c.ID, Device: c.Device, Open: demo.Open(c.FreqHz, false, tick), Mode: config.ModeACARS})
			}
		}
	}
	if !h.o.Demo && h.o.Devices != nil {
		running := map[string]bool{}
		for _, d := range h.o.Devices() {
			s.Engine.Devices = append(s.Engine.Devices, statusDevice{ID: d.ID, State: d.State, CentreHz: d.CentreHz, SampleRate: d.SampleRate, Shared: d.Shared, SharedWith: d.SharedWith, Reason: d.Reason, Fraction: d.Fraction, Periods: d.Periods,
				Caps: d.Caps, Skipped: d.Skipped, Turns: d.Turns, SmartGainDB: d.SmartGainDB, PPMApplied: d.PPMApplied})
			running[d.ID] = d.State == "running"
		}
		for _, c := range h.o.Config.Current().Channels {
			if c.Enabled && (running[c.Device] || (c.Device == "" && len(s.Engine.Devices) == 1 && running[s.Engine.Devices[0].ID])) {
				id := c.Device
				if id == "" {
					id = s.Engine.Devices[0].ID
				}
				s.Engine.Channels = append(s.Engine.Channels, statusChannel{ID: c.ID, Device: id, Mode: config.ChannelModeOf(c)})
			}
		}
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *handler) demo(w http.ResponseWriter, _ *http.Request) {
	if !h.o.Demo {
		writeError(w, http.StatusNotFound, "not_demo", "not running in demonstration mode")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(demo.Data())
}

type channelAdvanced struct {
	BandwidthHz int `json:"bandwidth_hz,omitempty"`
}

type channelLive struct {
	Device string `json:"device"`
}

type channel struct {
	ID       string          `json:"id"`
	Label    string          `json:"label"`
	FreqHz   int64           `json:"freq_hz"`
	Advanced channelAdvanced `json:"advanced"`
	Live     *channelLive    `json:"live,omitempty"`
}

func (h *handler) channels(w http.ResponseWriter, _ *http.Request) {
	items := []channel{}
	if h.o.Demo {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, c := range demo.Channels() {
			if !c.Voice {
				items = append(items, channel{ID: c.ID, Label: c.Label, FreqHz: c.FreqHz,
					Advanced: channelAdvanced{h.widths[c.ID]}, Live: &channelLive{c.Device}})
			}
		}
	} else {
		for _, c := range h.o.Config.Current().Channels {
			it := channel{ID: c.ID, Label: c.Label, FreqHz: c.FreqHz}
			if c.Advanced != nil {
				it.Advanced.BandwidthHz = c.Advanced.BandwidthHz
			}
			items = append(items, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// putChannel keeps the filter width of a channel; the page sends the channel back as it read it, and only the width
// is taken.
func (h *handler) putChannel(w http.ResponseWriter, r *http.Request) {
	var c channel
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	hz := c.Advanced.BandwidthHz
	if hz != 0 && (hz < minWidthHz || hz > maxWidthHz) {
		writeError(w, http.StatusUnprocessableEntity, "bandwidth", "bandwidth_hz out of range")
		return
	}
	id := r.PathValue("id")
	if h.o.Demo {
		for _, d := range demo.Channels() {
			if !d.Voice && d.ID == id {
				h.mu.Lock()
				h.widths[id] = hz
				h.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeUpdateError(w, errUnknownChannel)
		return
	}
	_, err := h.o.Config.Update(func(doc *config.Config) error {
		for i := range doc.Channels {
			if doc.Channels[i].ID == id {
				doc.Channels[i].Advanced = nil
				if hz != 0 {
					doc.Channels[i].Advanced = &config.ChannelAdvanced{BandwidthHz: hz}
				}
				return nil
			}
		}
		return errUnknownChannel
	})
	if err != nil {
		writeUpdateError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) getConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.public(h.o.Config.Current()))
}

// public is a document as the page sees it: without its secrets, with the host's station.
func (h *handler) public(c *config.Config) *config.Config {
	p := c.Public()
	h.overStation(&p.Station)
	return p
}

// putConfig replaces the sections (top-level keys) the body carries and keeps the others, so that a page that
// changes one section cannot empty the rest. Secrets are never taken from a blank field.
func (h *handler) putConfig(w http.ResponseWriter, r *http.Request) {
	var sections map[string]json.RawMessage
	if !readJSON(w, r, &sections) {
		return
	}
	for _, m := range h.o.Managed {
		if _, ok := sections[m]; ok {
			writeError(w, http.StatusConflict, "managed_by_host", "the section "+m+" is controlled by the host application")
			return
		}
	}
	var badBody error
	change := h.o.Config.Update
	if r.URL.Query().Get("persist") == "0" {
		change = h.o.Config.Apply
	}
	saved, err := change(func(c *config.Config) error {
		merged, err := merge(c, sections)
		if err != nil {
			badBody = err
			return err
		}
		merged.KeepSecrets(c)
		h.overStation(&merged.Station) // the host's station is kept, whatever the page sent
		*c = *merged
		return nil
	})
	switch {
	case badBody != nil:
		writeError(w, http.StatusBadRequest, "bad_json", badBody.Error())
	case err != nil:
		writeUpdateError(w, err)
	default:
		writeJSON(w, http.StatusOK, h.public(saved))
	}
}

// configState says whether the document in force was applied without being saved.
type configState struct {
	Unsaved bool `json:"unsaved"`
}

func (h *handler) getConfigState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, configState{Unsaved: h.o.Config.Unsaved()})
}

// postConfigRevert goes back to the saved document and answers it (without its secrets).
func (h *handler) postConfigRevert(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.public(h.o.Config.Revert()))
}

// merge returns c with the given sections replaced.
func merge(c *config.Config, sections map[string]json.RawMessage) (*config.Config, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	for k, v := range sections {
		doc[k] = v
	}
	if b, err = json.Marshal(doc); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var out config.Config
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

var upgrader = websocket.Upgrader{ReadBufferSize: 1024, WriteBufferSize: 16 << 10} // same origin only

func (h *handler) wsSpectrum(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	idx := -1
	var dev demo.Device
	var watch *engine.SpectrumWatch
	if h.o.Demo {
		for i, d := range demo.Devices() {
			if d.ID == q.Get("device") {
				idx, dev = i, d
			}
		}
	} else if h.o.Engine != nil {
		devs := h.o.Config.Current().Devices
		id := q.Get("device")
		if id == "" && len(devs) == 1 {
			id = devs[0].ID
		}
		for i, d := range devs {
			if d.ID == id {
				idx = i
			}
		}
	}
	if idx < 0 {
		writeError(w, http.StatusNotFound, "unknown_device", "no device "+strconv.Quote(q.Get("device")))
		return
	}
	var p plotkit.Params
	p.Width, _ = strconv.Atoi(q.Get("width"))
	p.FPS, _ = strconv.Atoi(q.Get("fps"))
	maxFPS := demo.TicksPerSecond
	if !h.o.Demo {
		maxFPS = engine.MaxSpectrumFPS
	}
	p.Clamp(maxFPS)
	if !h.o.Demo {
		var err error
		if watch, err = h.o.Engine.WatchSpectrum(h.o.Config.Current().Devices[idx].ID, p.FPS); err != nil {
			writeError(w, http.StatusInternalServerError, "spectrum_failed", err.Error())
			return
		}
	}
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		if watch != nil {
			watch.Close()
		}
		return // the upgrader already answered
	}
	defer c.Close()
	defer func() {
		if watch != nil {
			watch.Close()
		}
	}()
	c.SetReadLimit(1024)

	// the reader ends with the connection; what it receives changes the width and the rate
	asked := make(chan plotkit.Params, 1)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer func() { _ = recover() }() // a broken client must not take the server down
		for {
			var n plotkit.Params
			if err := c.ReadJSON(&n); err != nil {
				return
			}
			n.Clamp(maxFPS)
			select {
			case <-asked: // only the newest request matters
			default:
			}
			asked <- n
		}
	}()

	// the demonstration paces itself with a ticker; a live device delivers frames through its lease
	ticker := time.NewTicker(time.Second / time.Duration(p.FPS))
	defer ticker.Stop()
	var live <-chan engine.SpectrumFrame
	if watch != nil {
		ticker.Stop()
		live = watch.C()
	}
	var (
		buf   []byte
		pacer plotkit.Pacer
	)
	send := func(f plotkit.Frame) bool {
		buf = plotkit.AppendFrame(buf[:0], f, uint16(idx), p.Width)
		start := time.Now()
		_ = c.SetWriteDeadline(start.Add(writeTimeout))
		if err := c.WriteMessage(websocket.BinaryMessage, buf); err != nil {
			return false
		}
		pacer.Sent(time.Since(start), p.FPS)
		return true
	}
	for {
		select {
		case <-gone:
			return
		case <-r.Context().Done():
			return
		case n := <-asked:
			if watch != nil && n.FPS != p.FPS {
				nw, err := h.o.Engine.WatchSpectrum(h.o.Config.Current().Devices[idx].ID, n.FPS)
				if err != nil {
					return
				}
				watch.Close()
				watch, live = nw, nw.C()
			}
			p = n
			pacer.Reset()
			if watch == nil {
				ticker.Reset(time.Second / time.Duration(p.FPS))
			}
		case f := <-live:
			if pacer.Take() && !send(plotkit.Frame{Seq: uint32(f.Seq), CentreHz: f.CentreHz, SpanHz: f.SpanHz, NoiseDB: f.NoiseDB, ShiftDB: f.ShiftDB, Bins: f.Bins}) {
				return
			}
		case <-ticker.C:
			if pacer.Take() && !send(demo.Spectrum(dev, h.tick())) {
				return
			}
		}
	}
}
