// Package app assembles the datalink receiver: configuration, the store, the engine, the outputs, the receivers
// and the HTTP API with its embedded interface, wired once so that the standalone binary (cmd/datalink) and a
// host application run the same receiver.
//
// A Receiver owns every goroutine it starts; Close stops them all and writes what is still in RAM to the
// database.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/api"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/counters"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/output"
	"github.com/jmceara/fd-datalink/remote"
	"github.com/jmceara/fd-datalink/store"
	"github.com/jmceara/fd-datalink/web"
	"github.com/jmceara/fd-sdr/device"
	"github.com/jmceara/fd-sdr/driver"
	"github.com/jmceara/fd-sdr/share"
)

// StoragePolicy is what a host application imposes on storage. When set it replaces the "storage" section of the
// configuration: the settings are not shown and a change of the section is refused.
type StoragePolicy struct {
	// Backend is a ready database, owned by the Receiver from now on (closed by Close). Required.
	Backend store.Backend
	// FlushEvery, MaxBuffered and MinFreeDiskMB follow config.Storage; zero values select its defaults.
	FlushEvery    time.Duration
	MaxBuffered   int
	MinFreeDiskMB int
	// GuardPath is the file whose volume MinFreeDiskMB watches ("" = no guard).
	GuardPath string
}

// StationPolicy is the station of a host application. When set, its identifier and position replace the
// configuration's (the outputs send that identifier, the map and the suggestions use that position) and the page does
// not show the station settings. An empty ID or a nil position keeps the configuration's own.
type StationPolicy struct {
	ID       string
	Lat, Lon *float64
}

// Options configures New.
type Options struct {
	// ConfigPath is datalink.json ("" keeps the document in memory); Config, when set, is used instead.
	ConfigPath string
	Config     *config.Manager
	// Standalone turns on the built-in login. A host that authenticates before the handler leaves it false.
	Standalone bool
	// HostMapURL is the tile address ({z}/{x}/{y}) of the map of the host application. Hosted (Standalone false), the
	// host's map is the background and the page does not offer a choice.
	HostMapURL string
	// Station, when non-nil, is the host's station.
	Station *StationPolicy
	Demo    bool
	Version string
	// Storage, when non-nil, is the host's policy.
	Storage *StoragePolicy
	// OpenRemote opens the IQ server of a remote receiver and returns its sample rate; nil connects over the
	// network. RemoteDelays are the waits between attempts on a remote receiver (nil: remote.DefaultDelays).
	OpenRemote   func(ctx context.Context, e config.Remote) (driver.Device, int, error)
	RemoteDelays []time.Duration
	// DirectoryURL replaces the public list of receivers (tests).
	DirectoryURL string
	// Opener opens a configured device; nil means the device manager with the native dongle drivers.
	Opener Opener
	// Sources are the device manager's sources; nil means the native drivers.
	Sources []device.Source
	// Shared lets a device of driver "shared" use a dongle the host application's other receiver holds. nil (the
	// standalone program) means the option does not exist: separate programs cannot share a dongle.
	Shared share.Provider
	// External are dongles another program of the host holds (by serial): the receiver never opens them.
	External []device.ExternalClaim
	// Feeds are additional sources of baseband that run for the life of the receiver (a host's shared dongle).
	Feeds []engine.Feed
	// Aircraft is the host's aircraft data (type, operator, owner by address); nil reads the BaseStation file the
	// configuration names, if any.
	Aircraft aircraft.Lookup
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Logf reports events; nil discards them.
	Logf func(string, ...any)
}

// Receiver is the assembled application.
type Receiver struct {
	o     Options
	cfg   *config.Manager
	store *store.Buffered
	eng   *engine.Engine
	out   *output.Router
	mgr   *device.Manager
	h     http.Handler
	hf    *hfdlParts
	air   *aircraftData
	cnt   *counters.Counter
	// fail writes the samples of the failed transmissions (nil when the configuration lives only in memory).
	fail *engine.FailCap
	cov  *engine.Coverage
	// hub fans the raw IQ of every open dongle out to the rtl_tcp and SpyServer servers of the serve block.
	hub *share.Hub
	// cntDB is the database of the counters when the message database cannot hold them (closed by Close).
	cntDB store.Backend

	devMu sync.Mutex
	devSt map[string]api.DeviceState
	// tunings are the smart gain and drift tracking of the open devices (under devMu).
	tunings map[string]*tuning
	// leases and periods belong to the devices of driver "shared" (under devMu).
	leases  map[string]share.Lease
	periods map[string][]api.SharePeriod
	// remoteSt and again belong to the remote receivers (under devMu).
	remoteSt map[string]*remoteStatus
	again    map[string]int

	cancel context.CancelFunc
	wg     sync.WaitGroup
	closed sync.Once
}

// New builds the receiver; Start runs it. In demonstration mode nothing is opened or stored.
func New(o Options) (*Receiver, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	r := &Receiver{o: o, cfg: o.Config, hub: share.NewHub()}
	if r.cfg == nil {
		var err error
		if r.cfg, err = config.Open(o.ConfigPath); err != nil {
			return nil, fmt.Errorf("app: configuration: %w", err)
		}
	}
	ao := api.Options{Demo: o.Demo, Version: o.Version, Config: r.cfg, Standalone: o.Standalone, Now: o.Now, Logf: o.Logf}
	if !o.Standalone {
		ao.Managed = []string{"map"} // hosted: the host's map
	}
	if s := o.Station; s != nil {
		ao.HostStation = &api.HostStation{ID: s.ID, Lat: s.Lat, Lon: s.Lon}
	}
	if o.Demo {
		r.h = r.mount(ao)
		return r, nil
	}
	be, flush, err := r.openStore()
	if err != nil {
		return nil, err
	}
	st, err := store.NewBuffered(be, flush)
	if err != nil {
		be.Close()
		return nil, fmt.Errorf("app: store: %w", err)
	}
	r.store = st
	if err := r.openCounters(be); err != nil {
		st.Close()
		return nil, err
	}
	cur := func() *config.Config { return r.cfg.Current() }
	r.hf = newHFDLParts(cur(), r.cfg.Path(), o.Logf)
	r.fail = newFailCap(r.cfg.Path(), o)
	r.cov = engine.NewCoverage(beside(r.cfg.Path(), coverageFile), o.Now)
	r.cov.SetStation(r.stationPos)
	r.eng, err = engine.New(engine.Config{Store: st, Now: o.Now, Logf: o.Logf, HFDLTable: r.hf.table, HFDLCache: r.hf.cache,
		Alerts:    func() config.Alerts { return cur().Alerts },
		Retention: func() config.Retention { return cur().Retention },
		Counters:  r.cnt, FailCap: r.fail, Coverage: r.cov})
	if err != nil {
		st.Close()
		r.closeCounters()
		return nil, err
	}
	r.air = newAircraftData(o.Aircraft, o.Logf)
	r.out = output.NewRouter(output.Options{Station: func() string { return r.stationID() }, Logf: o.Logf, Aircraft: r.air.lookup})
	sources := o.Sources
	probe := (func() string)(nil)
	if sources == nil {
		sources, probe = nativeSources(), device.USBProbe
	}
	r.mgr = device.New(device.Options{Sources: sources, Probe: probe})
	r.mgr.SetExternal(o.External)
	if r.o.Opener == nil {
		r.o.Opener = managerOpener(r.mgr)
	}
	ao.Store, ao.Engine, ao.Counters = st, r.eng, r.cnt
	ao.Outputs = r.out.Status
	ao.Aircraft = r.air.lookup
	ao.HFDLBands, ao.SetHFDLTable = r.hf.bandsJSON, r.hf.setTable(r.eng)
	ao.Devices = r.deviceStates
	ao.Detected, ao.Rescan = r.detected, r.mgr.Rescan
	ao.Identity = r.newIdentity()
	ao.MeasureCarrier = func(ctx context.Context, id string, hz int64) (float64, float64, error) {
		m, err := r.eng.MeasureCarrier(ctx, id, hz)
		return m.MeasuredHz, m.SNRDB, err
	}
	ao.Remotes, ao.RestartRemote = r.remoteStates, r.restartRemote
	dir := &remote.Directory{URL: o.DirectoryURL, UserAgent: r.userAgent(), Now: o.Now}
	ao.Suggest = dir.Suggest
	ao.HostMapURL = o.HostMapURL
	ao.SharedAvailable = o.Shared != nil
	ao.TestStorage = func(ctx context.Context, st config.Storage) error {
		return store.TestConn(ctx, st.Backend, connOf(st.Database))
	}
	if o.Storage != nil {
		ao.Managed = append(ao.Managed, "storage")
	}
	r.h = r.mount(ao)
	return r, nil
}

// stationID is the identifier the outputs send: the host's when it gives one.
func (r *Receiver) stationID() string {
	if s := r.o.Station; s != nil && s.ID != "" {
		return s.ID
	}
	return r.cfg.Current().Station.ID
}

// stationPos is the antenna position: the host's when it gives one, else the configuration's.
func (r *Receiver) stationPos() (lat, lon float64, ok bool) {
	st := r.cfg.Current().Station
	if s := r.o.Station; s != nil && s.Lat != nil && s.Lon != nil {
		return *s.Lat, *s.Lon, true
	}
	if st.Lat == nil || st.Lon == nil {
		return 0, 0, false
	}
	return *st.Lat, *st.Lon, true
}

func (r *Receiver) mount(ao api.Options) http.Handler {
	mux := http.NewServeMux()
	a := api.New(ao)
	mux.Handle("/api/", a)
	mux.Handle("/", web.Protect(web.Handler(), func(r *http.Request) web.Access {
		switch api.AccessOf(a, r) {
		case api.AccessSetup:
			return web.AccessSetup
		case api.AccessLogin:
			return web.AccessLogin
		}
		return web.AccessOpen
	}))
	return mux
}

// openCounters keeps the statistics counters in the message database when it can hold them, else in an SQLite of
// their own in memory.
func (r *Receiver) openCounters(be store.Backend) error {
	cs, ok := be.(counters.Store)
	if !ok {
		mem, err := store.OpenSQLite("")
		if err != nil {
			return fmt.Errorf("app: counters: %w", err)
		}
		r.cntDB, cs = mem, mem
	}
	c, err := counters.New(counters.Options{Store: cs, Now: r.o.Now, Logf: r.o.Logf})
	if err != nil {
		r.closeCounters()
		return err
	}
	r.cnt = c
	return nil
}

func (r *Receiver) closeCounters() {
	if r.cntDB != nil {
		_ = r.cntDB.Close()
		r.cntDB = nil
	}
}

// openStore opens the database the policy or the configuration names.
func (r *Receiver) openStore() (store.Backend, store.BufferedConfig, error) {
	cfg := r.cfg.Current().Storage
	bc := store.BufferedConfig{Now: r.o.Now}
	if p := r.o.Storage; p != nil {
		if p.Backend == nil {
			return nil, bc, errors.New("app: the storage policy has no backend")
		}
		bc.FlushEvery, bc.MaxBuffered = p.FlushEvery, p.MaxBuffered
		if p.MinFreeDiskMB > 0 && p.GuardPath != "" {
			bc.Guard = diskGuard(p.GuardPath, p.MinFreeDiskMB)
		}
		return p.Backend, bc, nil
	}
	if cfg.FlushIntervalSec != nil {
		bc.FlushEvery = time.Duration(*cfg.FlushIntervalSec) * time.Second
		if *cfg.FlushIntervalSec == 0 {
			bc.FlushEvery, bc.FlushAt = time.Nanosecond, 1
		}
	}
	bc.MaxBuffered = cfg.MaxBuffered
	be, err := openBackend(cfg, r.cfg.Path())
	if err != nil {
		return nil, bc, fmt.Errorf("app: database: %w", err)
	}
	if cfg.Backend == "sqlite" && cfg.MinFreeDiskMB != nil && *cfg.MinFreeDiskMB > 0 {
		bc.Guard = diskGuard(sqlitePath(cfg, r.cfg.Path()), *cfg.MinFreeDiskMB)
	}
	return be, bc, nil
}

// sqlitePath resolves storage.path against the folder of the configuration file.
func sqlitePath(s config.Storage, cfgPath string) string {
	if filepath.IsAbs(s.Path) || cfgPath == "" {
		return s.Path
	}
	return filepath.Join(filepath.Dir(cfgPath), s.Path)
}

func diskGuard(path string, minMB int) func() error {
	return func() error {
		free, err := store.FreeDiskMB(path)
		if err != nil {
			return nil // a volume that cannot be measured is not a reason to lose messages
		}
		if free < int64(minMB) {
			return fmt.Errorf("only %d MiB free on the disk (minimum %d): not writing", free, minMB)
		}
		return nil
	}
}

// openBackend opens the SQLite file or the external database.
func openBackend(s config.Storage, cfgPath string) (store.Backend, error) {
	switch s.Backend {
	case "", "sqlite":
		if cfgPath == "" && s.Path == config.DefaultSQLiteFile {
			return store.OpenSQLite("") // a memory-only configuration keeps a memory-only database
		}
		return store.OpenSQLite(sqlitePath(s, cfgPath))
	}
	return openExternal(s)
}

// Handler is the HTTP interface: the API under /api/ and the web interface elsewhere.
func (r *Receiver) Handler() http.Handler { return r.h }

// Config returns the configuration manager.
func (r *Receiver) Config() *config.Manager { return r.cfg }

// Engine returns the receive pipeline (nil in demonstration mode).
func (r *Receiver) Engine() *engine.Engine { return r.eng }

// Store returns the message store (nil in demonstration mode).
func (r *Receiver) Store() *store.Buffered { return r.store }

// Start runs the engine, the outputs, the configuration follower and the receivers until ctx ends or Close.
func (r *Receiver) Start(ctx context.Context) {
	if r.eng == nil {
		return
	}
	ctx, r.cancel = context.WithCancel(ctx)
	r.goroutine(func() { r.eng.Run(ctx) })
	r.fail.Start(ctx)
	r.goroutine(func() { r.out.Run(ctx, r.eng) })
	r.goroutine(func() { r.mgr.Run(ctx) })
	r.goroutine(func() { r.countRemotes(ctx) })
	for _, f := range r.o.Feeds {
		f := f
		r.goroutine(func() {
			if err := f.Run(ctx, r.eng); err != nil && ctx.Err() == nil {
				r.o.Logf("feed: %v", err)
			}
		})
	}
	r.goroutine(func() { r.follow(ctx) })
	r.startServe(ctx, r.cfg.Current())
}

// goroutine runs f under a panic boundary and tracks it for Close.
func (r *Receiver) goroutine(f func()) {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer func() {
			if p := recover(); p != nil {
				r.o.Logf("goroutine panic: %v", p)
			}
		}()
		f()
	}()
}

// follow applies the configuration to the outputs and to the receivers whenever it changes.
func (r *Receiver) follow(ctx context.Context) {
	runs, remotes := map[string]*deviceRun{}, map[string]*deviceRun{}
	defer func() {
		for _, d := range runs {
			d.stop()
		}
		for _, d := range remotes {
			d.stop()
		}
		if err := r.hf.bands.save(r.o.Now(), true); err != nil {
			r.o.Logf("hfdl: saving the band planner: %v", err)
		}
		if err := r.cov.Save(r.o.Now(), true); err != nil {
			r.o.Logf("coverage: saving: %v", err)
		}
		r.air.close()
	}()
	var lastOut [32]byte
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	devices, unsubDevices := r.mgr.Subscribe(64)
	defer unsubDevices()
	for {
		c := r.cfg.Current()
		if h := hashOf(c.Outputs, c.Station.ID); h != lastOut {
			lastOut = h
			r.out.Apply(c.Outputs)
		}
		r.hf.cache.SetTTL(cacheTTL(c))
		configureFailCap(r.fail, c.Diagnostics.FailedIQ)
		r.air.follow(aircraftPath(c, r.cfg.Path()))
		r.syncDevices(ctx, c, runs)
		r.syncRemotes(ctx, c, remotes)
		if err := r.hf.bands.save(r.o.Now(), false); err != nil {
			r.o.Logf("hfdl: saving the band planner: %v", err)
		}
		if err := r.cov.Save(r.o.Now(), false); err != nil {
			r.o.Logf("coverage: saving: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case ev, ok := <-devices:
			if !ok {
				devices = nil
			} else if ev.Kind == device.KindConflict {
				yieldDongle(r.cfg.Current(), runs, ev.Info.Serial)
			}
		}
	}
}

// yieldDongle stops the run of the device that names serial: the host application gave that dongle to another use.
// The next pass starts it again, and it waits, with back-off, until the dongle is free.
func yieldDongle(c *config.Config, runs map[string]*deviceRun, serial string) {
	for _, d := range c.Devices {
		if run := runs[d.ID]; run != nil && d.Serial != "" && strings.EqualFold(d.Serial, serial) {
			run.stop()
			delete(runs, d.ID)
		}
	}
}

func hashOf(v ...any) [32]byte {
	b, _ := json.Marshal(v)
	return sha256.Sum256(b)
}

// Close stops everything and writes what is in RAM to the database.
func (r *Receiver) Close() error {
	var err error
	r.closed.Do(func() {
		if r.cancel != nil {
			r.cancel()
		}
		r.wg.Wait()
		r.fail.Close()
		if r.out != nil {
			r.out.Close()
		}
		if r.store != nil {
			err = r.store.Close()
		}
		r.closeCounters()
	})
	return err
}

// SetExternal replaces the dongles another program of the host holds. Call it again whenever they change.
func (r *Receiver) SetExternal(claims []device.ExternalClaim) { r.mgr.SetExternal(claims) }

// ConfiguredDongles lists the local dongles (driver and serial) the configuration uses, so a host can keep another
// receiver from offering them.
func (r *Receiver) ConfiguredDongles() []device.ExternalClaim {
	var out []device.ExternalClaim
	for _, d := range r.cfg.Current().Devices {
		if d.Enabled && d.Serial != "" {
			out = append(out, device.ExternalClaim{Driver: d.Driver, Serial: d.Serial, Index: -1})
		}
	}
	return out
}
