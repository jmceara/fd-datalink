package demo

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Everything shown without a receiver must say it is invented.
func TestDemoDataIsMarkedFictional(t *testing.T) {
	var doc struct {
		Fictional bool   `json:"fictional"`
		Notice    string `json:"notice"`
		Messages  []struct {
			Reg      string `json:"reg"`
			Operator string `json:"operator"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(Data(), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Fictional || doc.Notice == "" || len(doc.Messages) == 0 {
		t.Fatalf("fictional=%v notice=%q messages=%d", doc.Fictional, doc.Notice, len(doc.Messages))
	}
	invented := map[string]bool{"": true, "Demo Air": true, "Sample Linhas": true, "Teste Cargo": true}
	for _, m := range doc.Messages {
		if !invented[m.Operator] {
			t.Errorf("operator %q is not one of the invented ones", m.Operator)
		}
	}
}

func TestSpectrumIsDeterministicAndShowsTheBursts(t *testing.T) {
	d := Devices()[0]
	var quiet, burst uint64
	found := 0
	const freq = 131_550_000
	for tick := uint64(0); tick < 2000 && found != 3; tick++ {
		if Open(freq, false, tick) {
			burst, found = tick, found|1
		} else {
			quiet, found = tick, found|2
		}
	}
	if found != 3 {
		t.Fatal("the channel never opens or never closes")
	}
	a, b := Spectrum(d, burst), Spectrum(d, burst)
	if !bytes.Equal(a.Bins, b.Bins) || len(a.Bins) != Bins {
		t.Fatal("the same tick gave two different frames")
	}
	bin := int((freq - (d.CentreHz - float64(d.SampleRate)/2)) / (float64(d.SampleRate) / Bins))
	on, off := int(a.Bins[bin]), int(Spectrum(d, quiet).Bins[bin])
	if on-off < 50 { // 25 dB
		t.Fatalf("burst %d against floor %d", on, off)
	}
}
