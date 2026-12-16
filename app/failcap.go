package app

import (
	"path/filepath"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/message"
)

// newFailCap prepares the failed-frame capture in the folder config.DefaultFailedIQDir next to the configuration
// file. A configuration kept only in memory has no folder: the capture is then never switched on.
func newFailCap(cfgPath string, o Options) *engine.FailCap {
	if cfgPath == "" {
		return nil
	}
	return engine.NewFailCap(engine.FailCapOptions{Dir: filepath.Join(filepath.Dir(cfgPath), config.DefaultFailedIQDir),
		Now: o.Now, Logf: o.Logf})
}

// configureFailCap applies the diagnostics.failed_iq section.
func configureFailCap(fc *engine.FailCap, f config.FailedIQ) {
	var modes []message.Mode
	for _, m := range f.Modes {
		switch m {
		case config.ModeACARS:
			modes = append(modes, message.ModeACARS)
		case config.ModeVDL2:
			modes = append(modes, message.ModeVDL2)
		case config.ModeHFDL:
			modes = append(modes, message.ModeHFDL)
		}
	}
	fc.Configure(f.Enabled, f.MaxBytes(), time.Duration(f.AgeDays())*24*time.Hour, modes...)
}
