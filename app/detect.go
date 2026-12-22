package app

import "github.com/jmceara/fd-datalink/api"

// detected lists the local receivers the device manager knows, for the interface.
func (r *Receiver) detected() []api.DetectedDevice {
	var out []api.DetectedDevice
	for _, e := range r.mgr.Snapshot() {
		out = append(out, api.DetectedDevice{Key: e.Key, Driver: e.Info.Driver, ID: e.Info.ID, Serial: e.Info.Serial,
			Name: e.Info.Name, Tuner: e.Info.Tuner, Index: e.Index, State: e.State.String(), Owner: e.Owner, External: e.External,
			Duplicate: e.Duplicate})
	}
	return out
}
