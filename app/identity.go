package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-sdr/eeprom"
)

// newIdentity builds the service behind devices/identity: renaming the identity a dongle announces (its serial in the
// EEPROM). It sees the dongles the device manager lists, with whoever holds each, and when a renamed dongle shows its new
// serial it points the configuration at it. The backup of the EEPROM is kept beside the configuration file.
func (r *Receiver) newIdentity() *eeprom.Service {
	return &eeprom.Service{
		Dir:       beside(r.cfg.Path(), "eeprom-backup"),
		Units:     func() []eeprom.Unit { return eeprom.UnitsOf(r.mgr.Snapshot(), owner) },
		Rescan:    r.mgr.Discover,
		Release:   r.releaseUnit,
		OnRenamed: r.followRename,
		Logf:      r.o.Logf,
	}
}

// releaseUnit stops this receiver's use of a dongle: the configured device that names it is switched off (the engine
// closes it) and stays off until the operator switches it on.
func (r *Receiver) releaseUnit(_ context.Context, u eeprom.Unit) error {
	found := false
	_, err := r.cfg.Update(func(c *config.Config) error {
		for i := range c.Devices {
			d := &c.Devices[i]
			if d.Driver == "rtlsdr" && d.Serial != "" && d.Serial == u.Serial {
				d.Enabled, found = false, true
			}
		}
		if !found {
			return errors.New("no configured device uses this dongle")
		}
		return nil
	})
	return err
}

// followRename points the configured devices at the dongle's new serial.
func (r *Receiver) followRename(oldSerial, newSerial string) []string {
	var out []string
	_, err := r.cfg.Update(func(c *config.Config) error {
		for i := range c.Devices {
			d := &c.Devices[i]
			if d.Driver == "rtlsdr" && d.Serial == oldSerial {
				d.Serial = newSerial
				out = append(out, fmt.Sprintf("datalink device %q now names serial %s", d.ID, newSerial))
			}
		}
		if len(out) == 0 {
			return errors.New("nothing to change")
		}
		return nil
	})
	if err != nil {
		return nil
	}
	return out
}
