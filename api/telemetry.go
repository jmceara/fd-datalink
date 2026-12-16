package api

import (
	"encoding/binary"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jmceara/fd-datalink/engine"
)

// The channel telemetry of the advanced mode: eye diagram, carrier offset and lost blocks. Asking for it turns it on
// in the demodulator for a few seconds; nobody asking costs nothing.

func (h *handler) telemetryRoutes() {
	h.mux.HandleFunc("GET /api/channels/{id}/eye", h.channelEye)
	h.mux.HandleFunc("GET /api/channels/{id}/lost", h.channelLost)
	h.mux.HandleFunc("GET /api/channels/{id}/lost/{n}", h.channelLostIQ)
	h.mux.HandleFunc("GET /api/channels/{id}/frames", h.channelFrames)
	h.mux.HandleFunc("GET /api/channels/{id}/quality", h.channelQuality)
}

type qualityBin struct {
	FromDB float64 `json:"from_db"`
	Count  uint64  `json:"count"`
}

type qualityAnswer struct {
	Running       bool         `json:"running"`
	WindowSeconds int          `json:"window_s"`
	Decoded       uint64       `json:"decoded"`
	Failed        uint64       `json:"failed"`
	Corrected     uint64       `json:"corrected"`
	FailRatio     float64      `json:"fail_ratio"`
	Kind          string       `json:"kind"` // snr or level
	Hist          []qualityBin `json:"hist"`
}

// channelQuality reports how well a channel decoded over the last hour: transmissions decoded, failed and corrected,
// and the decoded ones by SNR (VDL mode 2, HFDL) or level (ACARS). From memory; it does not turn the telemetry on.
func (h *handler) channelQuality(w http.ResponseWriter, r *http.Request) {
	out := qualityAnswer{WindowSeconds: int(engine.QualityWindow / time.Second), Hist: []qualityBin{}}
	if h.o.Engine != nil {
		if q, ok := h.o.Engine.Quality(r.PathValue("id")); ok {
			out.Running = true
			out.Decoded, out.Failed, out.Corrected, out.Kind = q.Decoded, q.Failed, q.Corrected, q.Kind
			out.FailRatio = round(q.FailRatio, 4)
			for _, b := range q.Hist {
				out.Hist = append(out.Hist, qualityBin{FromDB: b.FromDB, Count: b.Count})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type eyeAnswer struct {
	Running bool        `json:"running"` // the channel is being received
	Time    *time.Time  `json:"time,omitempty"`
	Traces  [][]float64 `json:"traces"`
	Hz      *float64    `json:"freq_error_hz,omitempty"`
	PPM     *float64    `json:"freq_error_ppm,omitempty"`
}

type lostAnswer struct {
	N       uint64    `json:"n"`
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"` // crc or parity
	Seconds float64   `json:"seconds"`
	Text    string    `json:"text"`
	Hz      *float64  `json:"freq_error_hz,omitempty"`
}

func round(v float64, digits int) float64 {
	k := math.Pow(10, float64(digits))
	return math.Round(v*k) / k
}

func (h *handler) channelEye(w http.ResponseWriter, r *http.Request) {
	out := eyeAnswer{Traces: [][]float64{}}
	if h.o.Engine != nil {
		if t, ok := h.o.Engine.Telemetry(r.PathValue("id")); ok {
			out.Running = true
			if e := t.Eye; e != nil {
				out.Time = &e.Time
				for i := 0; e.Points > 0 && i+e.Points <= len(e.Traces); i += e.Points {
					tr := make([]float64, e.Points)
					for j, v := range e.Traces[i : i+e.Points] {
						tr[j] = round(float64(v), 2)
					}
					out.Traces = append(out.Traces, tr)
				}
				if e.HasFreq && t.FreqHz > 0 {
					hz, ppm := round(e.FreqErrorHz, 1), round(e.FreqErrorHz/float64(t.FreqHz)*1e6, 2)
					out.Hz, out.PPM = &hz, &ppm
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) channelLost(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Running bool         `json:"running"`
		Lost    []lostAnswer `json:"lost"`
	}{Lost: []lostAnswer{}}
	if h.o.Engine != nil {
		if t, ok := h.o.Engine.Telemetry(r.PathValue("id")); ok {
			out.Running = true
			for _, l := range t.Lost {
				a := lostAnswer{N: l.N, Time: l.Time, Kind: "crc", Text: l.Text, Seconds: round(float64(l.EndSample-l.StartSample)/t.SampleRate, 2)}
				if l.Parity {
					a.Kind = "parity"
				}
				if l.HasFreq {
					hz := round(l.FreqErrorHz, 1)
					a.Hz = &hz
				}
				out.Lost = append(out.Lost, a)
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// channelLostIQ sends the samples of a lost block: interleaved little-endian float32 I and Q (cf32).
func (h *handler) channelLostIQ(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseUint(r.PathValue("n"), 10, 64)
	if err != nil || h.o.Engine == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such snippet")
		return
	}
	iq, rate, ok := h.o.Engine.LostIQ(r.PathValue("id"), n)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no such snippet")
		return
	}
	b := make([]byte, 0, 8*len(iq))
	for _, x := range iq {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(real(x)))
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(imag(x)))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="lost-%d-%dsps.cf32"`, n, int(rate)))
	_, _ = w.Write(b)
}

type frameAnswer struct {
	Time    time.Time `json:"time"`
	LevelDB float64   `json:"level_db"`
	Summary string    `json:"summary"`
	Text    string    `json:"text"`
}

// channelFrames lists the latest AVLC frames of a VDL mode 2 channel, newest first (none for an ACARS channel).
func (h *handler) channelFrames(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Running bool          `json:"running"`
		Frames  []frameAnswer `json:"frames"`
	}{Frames: []frameAnswer{}}
	if h.o.Engine != nil {
		if t, ok := h.o.Engine.Telemetry(r.PathValue("id")); ok {
			out.Running = true
			for _, f := range t.Frames {
				out.Frames = append(out.Frames, frameAnswer{Time: f.Time.UTC(), LevelDB: round(f.LevelDB, 1), Summary: f.Summary, Text: f.Text})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
