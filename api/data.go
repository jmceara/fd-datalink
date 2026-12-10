package api

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/jmceara/fd-datalink/aircraft"
	"github.com/jmceara/fd-datalink/apps"
	"github.com/jmceara/fd-datalink/config"
	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/freqs"
	"github.com/jmceara/fd-datalink/message"
	"github.com/jmceara/fd-datalink/store"
)

// list is the envelope of every paginated answer.
type list[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Count  int `json:"count"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

func envelope[T any](items []T, total, offset, limit int) list[T] {
	if items == nil {
		items = []T{}
	}
	return list[T]{Items: items, Total: total, Count: len(items), Limit: limit, Offset: offset}
}

// paging reads limit and offset; the store clamps them, in-memory lists use clamp.
func paging(r *http.Request) (offset, limit int) {
	q := r.URL.Query()
	offset, _ = strconv.Atoi(q.Get("offset"))
	limit, _ = strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = store.DefaultLimit
	}
	if limit > store.MaxLimit {
		limit = store.MaxLimit
	}
	return
}

// pageOf cuts one page out of an in-memory list.
func pageOf[T any](all []T, offset, limit int) list[T] {
	var items []T
	if offset < len(all) {
		end := min(offset+limit, len(all))
		items = all[offset:end]
	}
	return envelope(items, len(all), offset, limit)
}

func wantDesc(r *http.Request, def bool) *bool {
	switch r.URL.Query().Get("dir") {
	case "asc":
		v := false
		return &v
	case "desc":
		v := true
		return &v
	}
	return &def
}

func lang(r *http.Request) string {
	switch l := r.URL.Query().Get("lang"); l {
	case "pt", "es", "en":
		return l
	}
	return "en"
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMilli(ms)
	}
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

type countryJSON struct {
	ISO  string `json:"iso"`
	Name string `json:"name"`
}

type positionJSON struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	AltFt    *int    `json:"alt_ft,omitempty"`
	Waypoint string  `json:"waypoint,omitempty"`
	Next     string  `json:"next,omitempty"`
	Time     string  `json:"time,omitempty"`
	Format   string  `json:"format,omitempty"`
}

type weatherJSON struct {
	Kind    string `json:"kind"`
	Station string `json:"station,omitempty"`
	Raw     string `json:"raw"`
	// Decoded is the structured reading; the raw text is always present beside it.
	Decoded any `json:"decoded"`
}

type messageJSON struct {
	ID           int64     `json:"id"`
	Time         time.Time `json:"time"`
	Mode         string    `json:"mode"`
	Direction    string    `json:"direction"`
	Registration string    `json:"registration"`
	Flight       string    `json:"flight"`
	ICAO         string    `json:"icao,omitempty"`
	App          string    `json:"app,omitempty"`
	Label        string    `json:"label"`
	Sublabel     string    `json:"sublabel,omitempty"`
	Description  string    `json:"description,omitempty"`
	MsgNo        string    `json:"msgno,omitempty"`
	Text         string    `json:"text"`
	FreqMHz      float64   `json:"freq_mhz"`
	Channel      int       `json:"channel"`
	LevelDB      float64   `json:"level_db"`
	Corrected    int       `json:"corrected"`
	Blocks       int       `json:"blocks"`
	Incomplete   bool      `json:"incomplete"`
	Copies       int       `json:"copies"`
	Station      string    `json:"station,omitempty"`
	Category     string    `json:"category"`
	// Thread is the conversation the message belongs to (GET /api/threads/{id}); FlightKey names its flight
	// (GET /api/flights/{key}/timeline).
	Thread    string          `json:"thread,omitempty"`
	FlightKey string          `json:"flight_key,omitempty"`
	Country   *countryJSON    `json:"country,omitempty"`
	Position  *positionJSON   `json:"position,omitempty"`
	Weather   []weatherJSON   `json:"weather,omitempty"`
	ARINC622  json.RawMessage `json:"arinc622,omitempty"`
	MIAM      json.RawMessage `json:"miam,omitempty"`
	Media     json.RawMessage `json:"media,omitempty"`
	OHMA      json.RawMessage `json:"ohma,omitempty"`
	// Pretty is the text with an embedded XML document or JSON value laid out for reading, when it has one.
	Pretty string `json:"pretty,omitempty"`
	// Aircraft is what the aircraft data says of the address (type, operator, owner...), when known.
	Aircraft *aircraft.Info `json:"aircraft,omitempty"`
}

// rawJSON marshals v, or returns nil when it cannot be represented (a NaN in a decoded float): one odd
// message must never fail a whole page.
func rawJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func (h *handler) toMessage(rec store.Record, lg string) messageJSON {
	m := rec.Msg
	an := apps.Analyze(m, lg)
	out := messageJSON{
		ID: rec.ID, Time: m.Time.UTC(), Mode: m.Mode.String(), Direction: m.Direction.String(),
		Registration: m.Registration, Flight: m.Flight, ICAO: m.ICAO, App: m.App, Label: m.Label, Sublabel: m.Sublabel, Description: an.Description,
		MsgNo: m.MsgNo, Text: m.Text, FreqMHz: m.FreqHz / 1e6, Channel: m.Channel, LevelDB: m.LevelDB, Corrected: m.Corrected,
		Blocks: m.Blocks, Incomplete: m.Incomplete, Copies: m.Copies, Station: m.Station, Category: string(an.Category),
		Thread: rec.Thread, FlightKey: apps.FlightKey(m),
	}
	if an.Country != nil {
		out.Country = &countryJSON{ISO: an.Country.ISO, Name: an.Country.Name}
	}
	if p := an.Position; p != nil {
		pj := &positionJSON{Lat: p.Lat, Lon: p.Lon, Waypoint: p.Waypoint, Next: p.Next, Time: p.Time, Format: p.Format}
		if p.HasAlt {
			alt := p.AltFt
			pj.AltFt = &alt
		}
		out.Position = pj
	}
	for _, w := range an.Weather {
		out.Weather = append(out.Weather, weatherJSON{Kind: w.Kind, Station: w.Station, Raw: w.Raw, Decoded: w.Decode()})
	}
	if an.ARINC622 != nil {
		out.ARINC622 = rawJSON(an.ARINC622)
	}
	if an.MIAM != nil {
		out.MIAM = rawJSON(an.MIAM)
	}
	if an.Media != nil {
		out.Media = rawJSON(an.Media)
	}
	if an.OHMA != nil {
		out.OHMA = rawJSON(an.OHMA)
	}
	if p, ok := message.Pretty(m.Text); ok {
		out.Pretty = p
	}
	if h.o.Aircraft != nil && m.ICAO != "" {
		if i, ok := h.o.Aircraft(m.ICAO); ok {
			out.Aircraft = &i
		}
	}
	return out
}

func (h *handler) needStore(w http.ResponseWriter) bool {
	if h.o.Store == nil {
		writeError(w, http.StatusNotFound, "no_store", "this instance keeps no messages")
		return false
	}
	return true
}

func (h *handler) messageQuery(r *http.Request) (store.Query, bool) {
	v := r.URL.Query()
	q := store.Query{
		Search: v.Get("filter_text"), Registration: v.Get("filter_registration"), Flight: v.Get("filter_flight"),
		Label: v.Get("filter_label"), Category: v.Get("filter_category"), NotCategory: v.Get("filter_not_category"),
		Since: parseTime(v.Get("since")), Until: parseTime(v.Get("until")),
		Sort: v.Get("sort"), Desc: wantDesc(r, true),
	}
	switch v.Get("filter_mode") {
	case "acars":
		q.Mode = message.ModeACARS
	case "vdl2":
		q.Mode = message.ModeVDL2
	case "hfdl":
		q.Mode = message.ModeHFDL
	case "satcom":
		q.Mode = message.ModeSatellite
	}
	switch v.Get("filter_direction") {
	case "uplink":
		q.Direction = message.DirUplink
	case "downlink":
		q.Direction = message.DirDownlink
	}
	f, err := store.ParseFilter(v.Get("filter"))
	if err != nil {
		return q, false
	}
	q.Filter = f
	q.Offset, q.Limit = paging(r)
	return q, true
}

func (h *handler) messages(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	q, ok := h.messageQuery(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_filter", "the filter cannot be read")
		return
	}
	pg, err := h.o.Store.Query(q)
	if err != nil {
		h.storeError(w, err)
		return
	}
	lg := lang(r)
	items := make([]messageJSON, 0, len(pg.Items))
	for _, rec := range pg.Items {
		items = append(items, h.toMessage(rec, lg))
	}
	writeJSON(w, http.StatusOK, envelope(items, pg.Total, pg.Offset, pg.Limit))
}

func (h *handler) storeError(w http.ResponseWriter, err error) {
	if err == store.ErrBadSort {
		writeError(w, http.StatusBadRequest, "bad_sort", "unknown sort column")
		return
	}
	h.o.Logf("store: %v", err)
	writeError(w, http.StatusInternalServerError, "store_failed", "the database could not answer")
}

type eventJSON struct {
	MessageID int64     `json:"message_id"`
	Time      time.Time `json:"time"`
	Clock     string    `json:"clock,omitempty"`
	Kind      string    `json:"kind"`
	Value     string    `json:"value,omitempty"`
	Origin    string    `json:"origin,omitempty"`
	Dest      string    `json:"dest,omitempty"`
}

// validID reports whether s is a non-empty identifier of at most max letters, digits, "-" and "_".
func validID(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// timeline answers GET /api/flights/{key}/timeline: the events of one flight, oldest first, paged.
func (h *handler) timeline(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	key := r.PathValue("key")
	if !validID(key, 40) || strings.Count(key, "_") != 1 {
		writeError(w, http.StatusBadRequest, "bad_key", "the flight key is not valid")
		return
	}
	v := r.URL.Query()
	q := store.TimelineQuery{Key: key, Since: parseTime(v.Get("since")), Until: parseTime(v.Get("until"))}
	q.Offset, q.Limit = paging(r)
	pg, err := h.o.Store.Timeline(q)
	if err != nil {
		h.storeError(w, err)
		return
	}
	items := make([]eventJSON, 0, len(pg.Items))
	for _, e := range pg.Items {
		items = append(items, eventJSON{e.MessageID, e.At.UTC(), e.Clock, e.Kind, e.Value, e.Origin, e.Dest})
	}
	writeJSON(w, http.StatusOK, envelope(items, pg.Total, pg.Offset, pg.Limit))
}

// thread answers GET /api/threads/{id}: the messages of one conversation, oldest first, paged.
func (h *handler) thread(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	id := r.PathValue("id")
	if !validID(id, 64) || strings.Contains(id, "_") {
		writeError(w, http.StatusBadRequest, "bad_thread", "the thread id is not valid")
		return
	}
	q := store.Query{Thread: id, Sort: "time", Desc: new(bool)}
	if mid, ok := apps.ThreadMessageID(id); ok {
		q.ThreadMessage = mid
	}
	q.Offset, q.Limit = paging(r)
	pg, err := h.o.Store.Query(q)
	if err != nil {
		h.storeError(w, err)
		return
	}
	lg := lang(r)
	items := make([]messageJSON, 0, len(pg.Items))
	for _, rec := range pg.Items {
		items = append(items, h.toMessage(rec, lg))
	}
	writeJSON(w, http.StatusOK, envelope(items, pg.Total, pg.Offset, pg.Limit))
}

type aircraftJSON struct {
	Registration string    `json:"registration"`
	Country      string    `json:"country,omitempty"`
	Messages     int       `json:"messages"`
	First        time.Time `json:"first"`
	Last         time.Time `json:"last"`
	Flight       string    `json:"flight,omitempty"`
	FreqMHz      float64   `json:"freq_mhz"`
	Label        string    `json:"label,omitempty"`
}

func (h *handler) aircraft(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	q := store.AircraftQuery{Search: r.URL.Query().Get("filter_text"), Sort: r.URL.Query().Get("sort"), Desc: wantDesc(r, true)}
	q.Offset, q.Limit = paging(r)
	pg, err := h.o.Store.Aircraft(q)
	if err != nil {
		h.storeError(w, err)
		return
	}
	items := make([]aircraftJSON, 0, len(pg.Items))
	for _, a := range pg.Items {
		items = append(items, aircraftJSON{a.Registration, a.Country, a.Messages, a.First.UTC(), a.Last.UTC(), a.Flight, a.FreqHz / 1e6, a.Label})
	}
	writeJSON(w, http.StatusOK, envelope(items, pg.Total, pg.Offset, pg.Limit))
}

type alertJSON struct {
	ID        int64     `json:"id"`
	Time      time.Time `json:"time"`
	MessageID int64     `json:"message_id"`
	Rule      string    `json:"rule"`
	Match     string    `json:"match"`
	Seen      bool      `json:"seen"`
}

func (h *handler) alerts(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	off, lim := paging(r)
	pg, err := h.o.Store.Alerts(off, lim, r.URL.Query().Get("filter_seen") == "false")
	if err != nil {
		h.storeError(w, err)
		return
	}
	items := make([]alertJSON, 0, len(pg.Items))
	for _, a := range pg.Items {
		items = append(items, alertJSON{a.ID, a.Time.UTC(), a.MessageID, a.Rule, a.Match, a.Seen})
	}
	writeJSON(w, http.StatusOK, envelope(items, pg.Total, pg.Offset, pg.Limit))
}

func (h *handler) alertsSeen(w http.ResponseWriter, _ *http.Request) {
	if !h.needStore(w) {
		return
	}
	if err := h.o.Store.MarkAlertsSeen(); err != nil {
		h.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type stationJSON struct {
	Address  string    `json:"address"`
	IATA     string    `json:"iata,omitempty"`
	ICAO     string    `json:"icao,omitempty"`
	Lat      *float64  `json:"lat,omitempty"`
	Lon      *float64  `json:"lon,omitempty"`
	FreqsMHz []float64 `json:"freqs_mhz"`
	LastSeen time.Time `json:"last_seen"`
	Count    int       `json:"count"`
}

func (h *handler) stations(w http.ResponseWriter, r *http.Request) {
	off, lim := paging(r)
	var all []stationJSON
	if h.o.Engine != nil {
		needle := strings.ToLower(r.URL.Query().Get("filter_text"))
		for _, g := range h.o.Engine.GroundStations() {
			if needle != "" && !strings.Contains(strings.ToLower(g.Address+" "+g.IATA+" "+g.ICAO), needle) {
				continue
			}
			s := stationJSON{Address: g.Address, IATA: g.IATA, ICAO: g.ICAO, FreqsMHz: append([]float64{}, g.FreqsMHz...), LastSeen: g.LastSeen.UTC(), Count: g.Count}
			if g.HasPos {
				lat, lon := g.Lat, g.Lon
				s.Lat, s.Lon = &lat, &lon
			}
			all = append(all, s)
		}
	}
	desc := *wantDesc(r, true)
	key := r.URL.Query().Get("sort")
	if key != "" && key != "last_seen" && key != "address" && key != "count" && key != "icao" {
		writeError(w, http.StatusBadRequest, "bad_sort", "unknown sort column")
		return
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		var c int
		switch key {
		case "address":
			c = strings.Compare(a.Address, b.Address)
		case "icao":
			c = strings.Compare(a.ICAO, b.ICAO)
		case "count":
			c = a.Count - b.Count
		default:
			c = a.LastSeen.Compare(b.LastSeen)
		}
		if c == 0 {
			c = strings.Compare(a.Address, b.Address)
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
	writeJSON(w, http.StatusOK, pageOf(all, off, lim))
}

type receiverJSON struct {
	ID      string `json:"id"`
	Driver  string `json:"driver"`
	Enabled bool   `json:"enabled"`
	URL     string `json:"url,omitempty"`
	Serial  string `json:"serial,omitempty"`
}

func (h *handler) receivers(w http.ResponseWriter, r *http.Request) {
	off, lim := paging(r)
	var all []receiverJSON
	for _, d := range h.o.Config.Current().Devices {
		all = append(all, receiverJSON{d.ID, d.Driver, d.Enabled, d.URL, d.Serial})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	writeJSON(w, http.StatusOK, pageOf(all, off, lim))
}

type statsJSON struct {
	Messages int       `json:"messages"`
	Aircraft int       `json:"aircraft"`
	Alerts   int       `json:"alerts"`
	Oldest   time.Time `json:"oldest"`
	Newest   time.Time `json:"newest"`
	Buffered int       `json:"buffered"`
	Dropped  uint64    `json:"dropped"`
	Frames   uint64    `json:"frames"`
	Received uint64    `json:"received"`
	// Channels are the physical-layer counters of every channel.
	Channels []channelStatsJSON `json:"channels"`
}

type channelStatsJSON struct {
	ID        string  `json:"id"`
	FreqMHz   float64 `json:"freq_mhz"`
	Blocks    uint64  `json:"blocks"`
	Corrected uint64  `json:"corrected"`
	CRCFail   uint64  `json:"crc_fail"`
	Samples   uint64  `json:"samples"`
	// Mode is the link of the channel (acars, vdl2, hfdl); VDL2 and HFDL count the channel's frames by content.
	Mode string         `json:"mode"`
	VDL2 *vdl2StatsJSON `json:"vdl2,omitempty"`
	HFDL *hfdlStatsJSON `json:"hfdl,omitempty"`
}

type hfdlStatsJSON struct {
	Squitters uint64  `json:"squitters"`
	MPDUs     uint64  `json:"mpdus"`
	Units     uint64  `json:"units"`
	ACARS     uint64  `json:"acars"`
	Reports   uint64  `json:"reports"`
	Bad       uint64  `json:"bad"`
	NoiseDB   float64 `json:"noise_db"`
}

type vdl2StatsJSON struct {
	ACARS      uint64 `json:"acars"`
	XID        uint64 `json:"xid"`
	ATN        uint64 `json:"atn"`
	Link       uint64 `json:"link"`
	Unreadable uint64 `json:"unreadable"`
}

// statsCache keeps the statistics for a second: the interface polls them, and the totals come from memory.
type statsCache struct {
	mu   sync.Mutex
	at   time.Time
	data statsJSON
}

func (h *handler) stats(w http.ResponseWriter, _ *http.Request) {
	if !h.needStore(w) {
		return
	}
	c := &h.statsC
	c.mu.Lock()
	defer c.mu.Unlock()
	now := h.o.Now()
	if now.Sub(c.at) >= time.Second || c.at.IsZero() {
		st, err := h.o.Store.Stats()
		if err != nil {
			h.storeError(w, err)
			return
		}
		d := statsJSON{Messages: st.Messages, Aircraft: st.Aircraft, Alerts: st.Alerts, Oldest: st.Oldest.UTC(), Newest: st.Newest.UTC(),
			Buffered: st.Buffered, Dropped: st.Dropped, Channels: []channelStatsJSON{}}
		if h.o.Engine != nil {
			es := h.o.Engine.Status()
			d.Frames, d.Received = es.Frames, es.Messages
			for _, ch := range es.Channels {
				cs := channelStatsJSON{ID: ch.ID, FreqMHz: float64(ch.FreqHz) / 1e6, Blocks: ch.Phy.Blocks, Corrected: ch.Phy.Corrected, CRCFail: ch.Phy.CRCFail, Samples: ch.Samples, Mode: "acars"}
				switch ch.Mode {
				case message.ModeVDL2:
					v := ch.VDL2
					cs.Mode, cs.VDL2 = "vdl2", &vdl2StatsJSON{v.ACARS, v.XID, v.ATN, v.Link, v.Unreadable}
				case message.ModeHFDL:
					v := ch.HFDL
					cs.Mode, cs.HFDL = "hfdl", &hfdlStatsJSON{v.Squitters, v.MPDUs, v.Units, v.ACARS, v.Reports, v.Bad, v.NoiseDB}
				}
				d.Channels = append(d.Channels, cs)
			}
		}
		c.at, c.data = now, d
	}
	writeJSON(w, http.StatusOK, c.data)
}

// wsMessages pushes every finished message as one JSON text frame.
func (h *handler) wsMessages(w http.ResponseWriter, r *http.Request) {
	if h.o.Engine == nil {
		writeError(w, http.StatusNotFound, "no_engine", "this instance receives nothing")
		return
	}
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	c.SetReadLimit(1024)
	lg := lang(r)
	events, cancel := h.o.Engine.Subscribe(256)
	defer cancel()
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer func() { _ = recover() }()
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-gone:
			return
		case <-r.Context().Done():
			return
		case <-ping.C:
			_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case ev, ok := <-events:
			if !ok {
				return
			}
			b, err := json.Marshal(struct {
				Message messageJSON `json:"message"`
				Alerts  []alertJSON `json:"alerts,omitempty"`
			}{h.toMessage(ev.Record, lg), alertsOf(ev)})
			if err != nil {
				continue
			}
			_ = c.SetWriteDeadline(time.Now().Add(writeTimeout))
			if err := c.WriteMessage(websocket.TextMessage, b); err != nil {
				return
			}
		}
	}
}

func alertsOf(ev engine.Event) []alertJSON {
	var out []alertJSON
	for _, a := range ev.Alerts {
		out = append(out, alertJSON{a.ID, a.Time.UTC(), a.MessageID, a.Rule, a.Match, a.Seen})
	}
	return out
}

type outputJSON struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"`
	Enabled   bool       `json:"enabled"`
	Sent      uint64     `json:"sent"`
	Dropped   uint64     `json:"dropped"`
	Errors    uint64     `json:"errors"`
	LastError string     `json:"last_error,omitempty"`
	LastSent  *time.Time `json:"last_sent,omitempty"`
}

func (h *handler) outputs(w http.ResponseWriter, r *http.Request) {
	off, lim := paging(r)
	var all []outputJSON
	if h.o.Outputs != nil {
		for _, s := range h.o.Outputs() {
			o := outputJSON{ID: s.ID, Type: s.Type, Enabled: s.Enabled, Sent: s.Sent, Dropped: s.Dropped, Errors: s.Errors, LastError: s.LastError}
			if !s.LastSent.IsZero() {
				t := s.LastSent.UTC()
				o.LastSent = &t
			}
			all = append(all, o)
		}
	}
	writeJSON(w, http.StatusOK, pageOf(all, off, lim))
}

// storageTest tries the posted storage section (an empty database password means the stored one) and answers
// {"ok":true} or {"ok":false,"error":"..."}; the password never appears in the answer.
func (h *handler) storageTest(w http.ResponseWriter, r *http.Request) {
	if h.o.TestStorage == nil {
		writeError(w, http.StatusNotFound, "no_storage_test", "this instance cannot test a storage connection")
		return
	}
	var in config.Storage
	if !readJSON(w, r, &in) {
		return
	}
	if in.Database.Password == "" {
		in.Database.Password = h.o.Config.Current().Storage.Database.Password
	}
	if in.Backend != "mariadb" && in.Backend != "postgres" {
		writeError(w, http.StatusBadRequest, "bad_backend", "only mariadb and postgres have a connection to test")
		return
	}
	if in.Database.TimeoutSec == 0 {
		in.Database.TimeoutSec = 10
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(in.Database.TimeoutSec+2)*time.Second)
	defer cancel()
	if err := h.o.TestStorage(ctx, in); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type heatRow struct {
	FreqMHz float64 `json:"freq_mhz"`
	// Hours[23] is the current hour, Hours[0] the one 23 hours before it; each is a share of the busiest cell, 0..100.
	Hours  []int `json:"hours"`
	Counts []int `json:"counts"`
}

type countItem struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type weatherRow struct {
	Aerodrome string    `json:"aerodrome"`
	Kind      string    `json:"kind"`
	Raw       string    `json:"raw"`
	Decoded   any       `json:"decoded"`
	Time      time.Time `json:"time"`
	From      string    `json:"from"`
}

type statsDetailJSON struct {
	Since     time.Time    `json:"since"`
	Messages  int          `json:"messages"`
	Heat      []heatRow    `json:"heat"`
	Labels    []countItem  `json:"labels"`
	Countries []countItem  `json:"countries"`
	Weather   []weatherRow `json:"weather"`
	// The counters of the Messages page: since local midnight and in the last hour, aircraft heard today, the share of
	// messages saved by error correction, the messages merged from several copies or blocks, the enabled remote
	// receivers, and what each channel carried (last message, mean level) in the window.
	Today    int           `json:"today"`
	Hour     int           `json:"hour"`
	Aircraft int           `json:"aircraft_today"`
	FixedPct float64       `json:"fixed_pct"`
	Dups     int           `json:"duplicates"`
	Multi    int           `json:"multi_block"`
	Remote   int           `json:"remote"`
	Channels []channelLast `json:"channels"`
}

type channelLast struct {
	FreqMHz  float64   `json:"freq_mhz"`
	Messages int       `json:"messages"`
	Last     time.Time `json:"last"`
	LevelDB  float64   `json:"level_db"`
}

const (
	detailWindow  = 24 * time.Hour
	detailMaxRows = 20000
	detailTTL     = time.Minute
)

type detailCache struct {
	mu   sync.Mutex
	at   time.Time
	data statsDetailJSON
}

// statsDetail summarises the last 24 hours: messages per hour and channel, the most frequent labels and countries and
// the latest weather bulletins. It reads at most detailMaxRows messages and is kept for a minute.
func (h *handler) statsDetail(w http.ResponseWriter, r *http.Request) {
	if !h.needStore(w) {
		return
	}
	c := &h.detailC
	c.mu.Lock()
	defer c.mu.Unlock()
	now := h.o.Now()
	if c.at.IsZero() || now.Sub(c.at) >= detailTTL {
		d, err := h.buildDetail(now, lang(r))
		if err != nil {
			h.storeError(w, err)
			return
		}
		c.at, c.data = now, d
	}
	writeJSON(w, http.StatusOK, c.data)
}

func (h *handler) buildDetail(now time.Time, lg string) (statsDetailJSON, error) {
	since := now.Add(-detailWindow)
	d := statsDetailJSON{Since: since.UTC(), Heat: []heatRow{}, Labels: []countItem{}, Countries: []countItem{}, Weather: []weatherRow{}}
	grid := map[float64]*heatRow{}
	labels, countries := map[string]int{}, map[string]int{}
	local := now.Local()
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	regs := map[string]bool{}
	chans := map[float64]*channelLast{}
	levels := map[float64]float64{}
	fixed := 0
	d.Channels = []channelLast{}
	for off := 0; off < detailMaxRows; off += store.MaxLimit {
		pg, err := h.o.Store.Query(store.Query{Since: since, Offset: off, Limit: store.MaxLimit})
		if err != nil {
			return d, err
		}
		for _, rec := range pg.Items {
			m := rec.Msg
			d.Messages++
			f := math.Round(m.FreqHz/1e3) / 1e3
			row := grid[f]
			if row == nil {
				row = &heatRow{FreqMHz: f, Hours: make([]int, 24), Counts: make([]int, 24)}
				grid[f] = row
			}
			if ago := int(now.Sub(m.Time) / time.Hour); ago >= 0 && ago < 24 {
				row.Counts[23-ago]++
			}
			labels[m.Label]++
			if !m.Time.Before(midnight) {
				d.Today++
				if m.Registration != "" {
					regs[m.Registration] = true
				}
			}
			if now.Sub(m.Time) < time.Hour {
				d.Hour++
			}
			if m.Corrected > 0 {
				fixed++
			}
			if m.Copies > 1 {
				d.Dups++
			}
			if m.Blocks > 1 {
				d.Multi++
			}
			cl := chans[f]
			if cl == nil {
				cl = &channelLast{FreqMHz: f}
				chans[f] = cl
			}
			cl.Messages++
			levels[f] += m.LevelDB
			if m.Time.After(cl.Last) {
				cl.Last = m.Time.UTC()
			}
			if rec.Country != "" {
				name := rec.Country
				if c, ok := apps.CountryOf(m.Registration); ok {
					name = c.Name
				}
				countries[name]++
			}
			if len(d.Weather) < 12 {
				for _, wx := range apps.Analyze(m, lg).Weather {
					d.Weather = append(d.Weather, weatherRow{Aerodrome: wx.Station, Kind: wx.Kind, Raw: wx.Raw, Decoded: wx.Decode(), Time: m.Time.UTC(), From: m.Registration})
				}
			}
		}
		if len(pg.Items) < store.MaxLimit {
			break
		}
	}
	peak := 1
	for _, row := range grid {
		for _, n := range row.Counts {
			peak = max(peak, n)
		}
	}
	for _, row := range grid {
		for i, n := range row.Counts {
			row.Hours[i] = n * 100 / peak
		}
		d.Heat = append(d.Heat, *row)
	}
	sort.Slice(d.Heat, func(i, j int) bool { return d.Heat[i].FreqMHz < d.Heat[j].FreqMHz })
	d.Labels, d.Countries = top(labels, 8), top(countries, 8)
	d.Aircraft = len(regs)
	if d.Messages > 0 {
		d.FixedPct = math.Round(1000*float64(fixed)/float64(d.Messages)) / 10
	}
	for f, cl := range chans {
		cl.LevelDB = math.Round(10*levels[f]/float64(cl.Messages)) / 10
		d.Channels = append(d.Channels, *cl)
	}
	sort.Slice(d.Channels, func(i, j int) bool { return d.Channels[i].FreqMHz < d.Channels[j].FreqMHz })
	for _, r := range h.o.Config.Current().Remotes {
		if r.Enabled {
			d.Remote++
		}
	}
	return d, nil
}

// top returns the n largest counts, largest first (ties by name, so the answer is stable).
func top(m map[string]int, n int) []countItem {
	out := make([]countItem, 0, len(m))
	for k, v := range m {
		out = append(out, countItem{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// frequencies suggests the VHF ACARS channels of a region: ?region= (sa, na, eu, ap), else the region chosen in the
// station settings, else the one the station position falls in, else South America.
func (h *handler) frequencies(w http.ResponseWriter, r *http.Request) {
	reg := freqs.Region(r.URL.Query().Get("region"))
	st := h.station()
	switch {
	case reg == "" && st.Region != "":
		reg = freqs.Region(st.Region)
	case reg == "" && st.Lat != nil && st.Lon != nil:
		reg = freqs.RegionOf(*st.Lat, *st.Lon)
	case reg == "":
		reg = freqs.SouthAmerica
	}
	items := freqs.Table(reg)
	if items == nil {
		writeError(w, http.StatusBadRequest, "bad_region", "region must be sa, na, eu or ap")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"region": reg, "items": items})
}
