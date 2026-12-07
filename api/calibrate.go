package api

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/jmceara/fd-sdr/calib"
)

// calibrateTimeout bounds one measurement (about one second of stream).
const calibrateTimeout = 10 * time.Second

// calibrate measures the frequency error of a device on a carrier whose frequency the operator knows and answers
// the correction to configure. It changes nothing by itself.
func (h *handler) calibrate(w http.ResponseWriter, r *http.Request) {
	var b struct {
		NominalHz int64 `json:"nominal_hz"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if b.NominalHz < 24_000_000 || b.NominalHz > 1_800_000_000 {
		writeError(w, http.StatusBadRequest, "bad_frequency", "nominal_hz: the carrier's known frequency in Hz")
		return
	}
	id, current, found := r.PathValue("id"), 0, false
	for _, d := range h.o.Config.Current().Devices {
		if d.ID == id {
			current, found = d.PPM, true
		}
	}
	if !found || h.o.MeasureCarrier == nil {
		writeError(w, http.StatusNotFound, "unknown_device", "no such receiver")
		return
	}
	if h.o.Devices != nil {
		for _, s := range h.o.Devices() {
			if s.ID == id && s.PPMApplied != nil {
				current = *s.PPMApplied // configured plus drift tracking: what was in force while measuring
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), calibrateTimeout)
	defer cancel()
	hz, snr, err := h.o.MeasureCarrier(ctx, id, b.NominalHz)
	if err != nil {
		writeError(w, http.StatusConflict, "not_measured", err.Error())
		return
	}
	errPPM := calib.ErrorPPM(hz, float64(b.NominalHz))
	writeJSON(w, http.StatusOK, map[string]any{
		"measured_hz": math.Round(hz*10) / 10,
		"error_ppm":   math.Round(errPPM*100) / 100,
		"snr_db":      math.Round(snr*10) / 10,
		"ppm":         int(math.Round(calib.Correction(float64(current), errPPM))),
	})
}
