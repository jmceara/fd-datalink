package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/remote"
)

// RemoteState is what the receiver knows about one remote receiver.
type RemoteState struct {
	ID string
	// State is one of the remote package's states, "other_session" (another entry already listens to that site)
	// or "" while nothing runs.
	State   string
	Detail  string
	RetryAt time.Time
	Ends    time.Time
	// Wanted is the profile waiting for the operator's confirmation.
	Wanted   remote.Profile
	Profiles []remote.Profile
	// Messages counts what this entry delivered today.
	Messages int
}

type remoteJSON struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	URL      string           `json:"url"`
	Host     string           `json:"host"`
	Mode     string           `json:"mode"`
	FreqHz   int64            `json:"freq_hz"`
	Decode   string           `json:"decode"`
	Enabled  bool             `json:"enabled"`
	State    string           `json:"state"`
	Detail   string           `json:"detail,omitempty"`
	RetryAt  *time.Time       `json:"retry_at,omitempty"`
	Ends     *time.Time       `json:"session_ends,omitempty"`
	Wanted   *remote.Profile  `json:"wanted_profile,omitempty"`
	Profiles []remote.Profile `json:"profiles,omitempty"`
	Messages int              `json:"messages_today"`
}

// RemoteHost is the name the messages of a remote receiver carry as their station.
func RemoteHost(e config.Remote) string {
	if e.Type == "openwebrx" {
		if l, err := remote.ParseLink(e.URL); err == nil {
			return l.Host
		}
	}
	return e.URL
}

func (h *handler) remotes(w http.ResponseWriter, _ *http.Request) {
	states := map[string]RemoteState{}
	if h.o.Remotes != nil {
		for _, s := range h.o.Remotes() {
			states[s.ID] = s
		}
	}
	c := h.o.Config.Current()
	items := []remoteJSON{}
	for _, e := range c.Remotes {
		s := states[e.ID]
		j := remoteJSON{ID: e.ID, Type: e.Type, URL: e.URL, Host: RemoteHost(e), Mode: e.Mode, FreqHz: e.FreqHz, Decode: e.Decode,
			Enabled: e.Enabled, State: s.State, Detail: s.Detail, Profiles: s.Profiles, Messages: s.Messages}
		if !e.Enabled {
			j.State = ""
		}
		if !s.RetryAt.IsZero() {
			j.RetryAt = &s.RetryAt
		}
		if !s.Ends.IsZero() {
			j.Ends = &s.Ends
		}
		if s.Wanted.ID != "" {
			j.Wanted = &s.Wanted
		}
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "public_list": c.PublicList})
}

func (h *handler) restartRemote(w http.ResponseWriter, r *http.Request) {
	if h.o.RestartRemote == nil || !h.o.RestartRemote(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "unknown_remote", "no such enabled remote receiver")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) directory(w http.ResponseWriter, r *http.Request) {
	c := h.o.Config.Current()
	if h.o.Suggest == nil || !c.PublicList {
		writeError(w, http.StatusNotFound, "list_off", "the public list is off")
		return
	}
	freq, err := strconv.ParseInt(r.URL.Query().Get("freq_hz"), 10, 64)
	if err != nil || freq < config.MinHFHz || freq > config.MaxFreqHz {
		writeError(w, http.StatusBadRequest, "bad_frequency", "freq_hz is required")
		return
	}
	var station *[2]float64
	if c.Station.Lat != nil && c.Station.Lon != nil {
		station = &[2]float64{*c.Station.Lat, *c.Station.Lon}
	}
	items, err := h.o.Suggest(r.Context(), freq, station)
	if err != nil {
		writeError(w, http.StatusBadGateway, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
