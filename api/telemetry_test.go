package api

import (
	"math"
	"net/http"
	"testing"

	"github.com/jmceara/fd-datalink/engine"
	"github.com/jmceara/fd-datalink/internal/siggen"
	"github.com/jmceara/fd-datalink/message"
	vdl2phy "github.com/jmceara/fd-datalink/vdl2/phy"
)

type lostList struct {
	Running bool         `json:"running"`
	Lost    []lostAnswer `json:"lost"`
}

func TestChannelTelemetry_OnWhileAsked(t *testing.T) {
	h, e, ck := live(t, 0, nil)
	if a, code := get[eyeAnswer](t, h, "/api/channels/nope/eye"); code != http.StatusOK || a.Running || a.Traces == nil {
		t.Fatalf("%d %+v", code, a)
	}
	in, err := e.Input(engine.ChannelInfo{ID: "ch-131550", FreqHz: 131550000, SampleRate: 12000})
	if err != nil {
		t.Fatal(err)
	}
	block := siggen.Block{Mode: '2', Addr: ".N123AB", Ack: 0x15, Label: "H1", BlockID: '3', Text: "M01AXYZ123/HELLO"}
	send := func(snr float64, seed uint64) {
		iq := siggen.Baseband(block, siggen.Params{Rate: 12000, SNRdB: snr, Lead: 3000, Tail: 3000, Seed: seed})
		for i := range iq { // a carrier 100 Hz above the channel
			a := 2 * math.Pi * 100 * float64(i) / 12000
			iq[i] *= complex(float32(math.Cos(a)), float32(math.Sin(a)))
		}
		in.IQ(iq, ck.now())
	}
	send(35, 1) // nobody asked yet: nothing is recorded
	if a, _ := get[eyeAnswer](t, h, "/api/channels/ch-131550/eye"); !a.Running || len(a.Traces) != 0 {
		t.Fatalf("recorded without a watcher: %d traces", len(a.Traces))
	}
	send(35, 2)
	a, _ := get[eyeAnswer](t, h, "/api/channels/ch-131550/eye")
	if len(a.Traces) == 0 || len(a.Traces[0]) != 11 || a.Hz == nil || math.Abs(*a.Hz-100) > 5 || a.PPM == nil || *a.PPM <= 0 {
		t.Fatalf("%+v", a)
	}
	var l lostList
	for seed := uint64(3); seed < 300 && len(l.Lost) == 0; seed++ {
		send(8, seed)
		l, _ = get[lostList](t, h, "/api/channels/ch-131550/lost")
	}
	if len(l.Lost) == 0 || l.Lost[0].Seconds <= 0 {
		t.Fatalf("%+v", l)
	}
	rec := call(t, h, "GET", "/api/channels/ch-131550/lost/1", "")
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 || rec.Body.Len()%8 != 0 || rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("%d %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := call(t, h, "GET", "/api/channels/ch-131550/lost/999", ""); rec.Code != http.StatusNotFound {
		t.Fatal(rec.Code)
	}
	// the lease ends: the demodulator stops recording
	last, _ := get[eyeAnswer](t, h, "/api/channels/ch-131550/eye")
	ck.t = ck.t.Add(engine.TelemetryLease * 2)
	send(35, 301)
	if now, _ := get[eyeAnswer](t, h, "/api/channels/ch-131550/eye"); now.Time == nil || !now.Time.Equal(*last.Time) {
		t.Fatalf("recorded after the lease ended: %v then %v", last.Time, now.Time)
	}
}

func TestChannelFramesAndVDL2Stats(t *testing.T) {
	h, e, ck := live(t, 0, nil)
	if a, code := get[frameList](t, h, "/api/channels/nope/frames"); code != http.StatusOK || a.Running || a.Frames == nil {
		t.Fatalf("%d %+v", code, a)
	}
	in, err := e.Input(engine.ChannelInfo{ID: "ch-136975", FreqHz: 136975000, SampleRate: vdl2phy.Rate, Mode: message.ModeVDL2})
	if err != nil {
		t.Fatal(err)
	}
	in.IQ(make([]complex64, 1000), ck.now())
	if a, _ := get[frameList](t, h, "/api/channels/ch-136975/frames"); !a.Running || a.Frames == nil {
		t.Fatalf("%+v", a)
	}
	s, code := get[statsJSON](t, h, "/api/stats")
	if code != http.StatusOK || len(s.Channels) != 1 || s.Channels[0].Mode != "vdl2" || s.Channels[0].VDL2 == nil {
		t.Fatalf("%d %+v", code, s)
	}
}

type frameList struct {
	Running bool          `json:"running"`
	Frames  []frameAnswer `json:"frames"`
}

func TestChannelQuality_FromMemory(t *testing.T) {
	h, e, ck := live(t, 0, nil)
	if a, code := get[qualityAnswer](t, h, "/api/channels/nope/quality"); code != http.StatusOK || a.Running || a.Hist == nil || a.WindowSeconds != 3600 {
		t.Fatalf("%d %+v", code, a)
	}
	in, err := e.Input(engine.ChannelInfo{ID: "ch-131550", FreqHz: 131550000, SampleRate: 12000})
	if err != nil {
		t.Fatal(err)
	}
	block := siggen.Block{Mode: '2', Addr: ".N123AB", Ack: 0x15, Label: "H1", BlockID: '3', Text: "M01AXYZ123/HELLO"}
	in.IQ(siggen.Baseband(block, siggen.Params{Rate: 12000, SNRdB: 35, Lead: 3000, Tail: 3000, Seed: 1}), ck.now())
	a, _ := get[qualityAnswer](t, h, "/api/channels/ch-131550/quality")
	if !a.Running || a.Decoded != 1 || a.Failed != 0 || a.Kind != "level" || len(a.Hist) != 11 {
		t.Fatalf("%+v", a)
	}
	// asking for the quality does not turn the eye diagram on
	in.IQ(siggen.Baseband(block, siggen.Params{Rate: 12000, SNRdB: 35, Lead: 3000, Tail: 3000, Seed: 2}), ck.now())
	if tel, _ := e.Telemetry("ch-131550"); tel.Eye != nil || tel.Quality.Decoded != 2 {
		t.Fatalf("eye %v, quality %+v", tel.Eye, tel.Quality)
	}
}
