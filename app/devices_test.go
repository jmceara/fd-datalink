package app

import (
	"testing"

	"github.com/jmceara/fd-sdr/driver"
)

func TestSoapyEntriesOfNativeDriversAreNotListedTwice(t *testing.T) {
	infos := []driver.Info{
		{ID: "soapy:driver=airspyhf,serial=1"},
		{ID: "soapy:driver=rtlsdr,serial=2"},
		{ID: "soapy:driver=sdrplay"},
	}
	got := withoutNativeUnits(infos, map[string]bool{"airspyhf": true, "rtlsdr": false})
	if len(got) != 2 || got[0].ID != infos[1].ID || got[1].ID != infos[2].ID {
		t.Fatalf("%+v", got)
	}
}
