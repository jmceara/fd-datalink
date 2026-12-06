package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// DirectoryURL is the public list of SpyServer receivers. It is asked only when the operator turns the list on:
// nothing here needs it to work.
const DirectoryURL = "https://airspy.com/directory/status.json"

const (
	directoryAge = 10 * time.Minute
	directoryMax = 4 << 20
	suggestions  = 30
)

// Suggestion is a public receiver that could hear a frequency now.
type Suggestion struct {
	Type    string  `json:"type"`    // "spyserver"
	Address string  `json:"address"` // host:port
	Device  string  `json:"device"`
	About   string  `json:"about"`
	Clients int     `json:"clients"`
	Slots   int     `json:"slots"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	// DistanceKm is from the station, -1 when either position is unknown.
	DistanceKm float64 `json:"distance_km"`
}

// Directory reads the public list and keeps it for a while.
type Directory struct {
	// URL and Client default to DirectoryURL and a client with a timeout.
	URL       string
	Client    *http.Client
	UserAgent string
	Now       func() time.Time

	mu      sync.Mutex
	at      time.Time
	servers []directoryServer
}

type directoryServer struct {
	Max      int     `json:"maxClients"`
	Current  int     `json:"currentClientCount"`
	Port     int     `json:"streamingPort"`
	Host     string  `json:"streamingHost"`
	Antenna  string  `json:"antennaType"`
	About    string  `json:"generalDescription"`
	Device   string  `json:"deviceType"`
	Control  bool    `json:"fullControlAllowed"`
	Center   float64 `json:"currentCenterFrequency"`
	MinFreq  float64 `json:"minimumFrequency"`
	MaxFreq  float64 `json:"maximumFrequency"`
	Streamed float64 `json:"maximumStreamedBandwidth"`
	Online   bool    `json:"online"`
	Location *struct {
		Lat float64 `json:"lat"`
		Lon float64 `json:"long"`
	} `json:"antennaLocation"`
}

func (d *Directory) load(ctx context.Context) ([]directoryServer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	if !d.at.IsZero() && now().Sub(d.at) < directoryAge {
		return d.servers, nil
	}
	url, client := d.URL, d.Client
	if url == "" {
		url = DirectoryURL
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if d.UserAgent != "" {
		req.Header.Set("User-Agent", d.UserAgent)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("directory: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("directory: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Servers []directoryServer `json:"servers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, directoryMax)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("directory: %w", err)
	}
	d.servers, d.at = doc.Servers, now()
	return d.servers, nil
}

// Suggest lists the receivers that cover freqHz and have room, the nearest to the station first. station is
// nil when the position is unknown.
func (d *Directory) Suggest(ctx context.Context, freqHz int64, station *[2]float64) ([]Suggestion, error) {
	servers, err := d.load(ctx)
	if err != nil {
		return nil, err
	}
	f := float64(freqHz)
	out := []Suggestion{}
	for _, s := range servers {
		if !s.Online || s.Host == "" || s.Port <= 0 || s.Port > 65535 || s.Current >= s.Max || f < s.MinFreq || f > s.MaxFreq {
			continue
		}
		// a receiver that cannot be tuned must already be listening around the frequency
		if !s.Control && math.Abs(f-s.Center) > s.Streamed/2 {
			continue
		}
		g := Suggestion{Type: "spyserver", Address: net.JoinHostPort(s.Host, strconv.Itoa(s.Port)), Device: s.Device,
			About: clip(s.About + " " + s.Antenna), Clients: s.Current, Slots: s.Max, DistanceKm: -1}
		if s.Location != nil {
			g.Lat, g.Lon = s.Location.Lat, s.Location.Lon
			if station != nil && (g.Lat != 0 || g.Lon != 0) {
				g.DistanceKm = math.Round(distanceKm(station[0], station[1], g.Lat, g.Lon))
			}
		}
		out = append(out, g)
	}
	slices.SortStableFunc(out, func(a, b Suggestion) int {
		key := func(s Suggestion) float64 {
			if s.DistanceKm < 0 {
				return math.MaxFloat64
			}
			return s.DistanceKm
		}
		switch x, y := key(a), key(b); {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})
	if len(out) > suggestions {
		out = out[:suggestions]
	}
	return out, nil
}

func distanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r, rad = 6371.0, math.Pi / 180
	a := math.Sin((lat2 - lat1) * rad / 2)
	b := math.Sin((lon2 - lon1) * rad / 2)
	h := a*a + math.Cos(lat1*rad)*math.Cos(lat2*rad)*b*b
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(h)))
}
