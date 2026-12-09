package app

import (
	"sync"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/config"
)

// aircraftPath is the BaseStation file of the configuration; a relative name is beside the configuration file.
func aircraftPath(c *config.Config, cfgPath string) string {
	if c.AircraftDB == "" {
		return ""
	}
	if p := beside(cfgPath, c.AircraftDB); p != "" {
		return p
	}
	return c.AircraftDB
}

// aircraftData is the aircraft lookup of the receiver: the host application's, or, standing alone, the BaseStation
// file the configuration names (opened again when the name changes).
type aircraftData struct {
	host aircraft.Lookup
	logf func(string, ...any)

	mu     sync.Mutex
	path   string // the file asked for, opened or not
	db     *aircraft.BaseStation
	failed string // the path whose open failed (logged once)
}

func newAircraftData(host aircraft.Lookup, logf func(string, ...any)) *aircraftData {
	return &aircraftData{host: host, logf: logf}
}

// lookup finds an aircraft by its address.
func (a *aircraftData) lookup(icao string) (aircraft.Info, bool) {
	if a.host != nil {
		return a.host(icao)
	}
	a.mu.Lock()
	db := a.db
	a.mu.Unlock()
	if db == nil {
		return aircraft.Info{}, false
	}
	return db.Lookup(icao)
}

// follow opens the file the configuration names, closing the previous one; a host's lookup ignores it.
func (a *aircraftData) follow(path string) {
	if a.host != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if path == a.path {
		return
	}
	if a.db != nil {
		a.db.Close()
		a.db = nil
	}
	a.path = path
	if path == "" {
		return
	}
	db, err := aircraft.OpenBaseStation(path)
	if err != nil {
		if a.failed != path {
			a.failed = path
			a.logf("aircraft data: %v", err)
		}
		a.path = "" // try again on the next pass (the file may appear)
		return
	}
	a.db = db
}

func (a *aircraftData) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.db != nil {
		a.db.Close()
		a.db = nil
	}
	a.path = ""
}
