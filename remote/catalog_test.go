package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDirectorySuggestsReceiversThatCoverTheFrequency(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"servers":[
			{"online":true,"maxClients":4,"currentClientCount":1,"streamingHost":"far.example","streamingPort":5555,"minimumFrequency":24000000,"maximumFrequency":1700000000,"fullControlAllowed":true,"deviceType":"RTLSDR","antennaLocation":{"lat":50,"long":10}},
			{"online":true,"maxClients":2,"currentClientCount":0,"streamingHost":"near.example","streamingPort":5556,"minimumFrequency":24000000,"maximumFrequency":1700000000,"fullControlAllowed":true,"antennaLocation":{"lat":-23,"long":-46}},
			{"online":true,"maxClients":1,"currentClientCount":1,"streamingHost":"full.example","streamingPort":5555,"minimumFrequency":0,"maximumFrequency":1700000000,"fullControlAllowed":true},
			{"online":true,"maxClients":1,"streamingHost":"hf.example","streamingPort":5555,"minimumFrequency":0,"maximumFrequency":31000000,"fullControlAllowed":true},
			{"online":true,"maxClients":1,"streamingHost":"fixed.example","streamingPort":5555,"minimumFrequency":0,"maximumFrequency":1700000000,"currentCenterFrequency":100000000,"maximumStreamedBandwidth":2000000},
			{"online":false,"maxClients":1,"streamingHost":"off.example","streamingPort":5555,"minimumFrequency":0,"maximumFrequency":1700000000,"fullControlAllowed":true}]}`))
	}))
	defer srv.Close()
	now := time.Unix(0, 1)
	d := &Directory{URL: srv.URL, Now: func() time.Time { return now }}
	got, err := d.Suggest(context.Background(), 131_550_000, &[2]float64{-23.5, -46.6})
	if err != nil || len(got) != 2 || got[0].Address != "near.example:5556" || got[1].Address != "far.example:5555" || got[0].DistanceKm > 100 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := d.Suggest(context.Background(), 131_550_000, nil); err != nil || hits != 1 {
		t.Fatalf("the list is kept: %d requests, %v", hits, err)
	}
	now = now.Add(time.Hour)
	if _, err := d.Suggest(context.Background(), 131_550_000, nil); err != nil || hits != 2 {
		t.Fatalf("and read again later: %d requests, %v", hits, err)
	}
}
