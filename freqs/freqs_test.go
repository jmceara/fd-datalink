package freqs

import (
	"slices"
	"strings"
	"testing"

	"git.jonis.com.br/jmaurin/fd-datalink/config"
)

func TestSuggestByPosition(t *testing.T) {
	for _, c := range []struct {
		name     string
		lat, lon float64
		want     Region
		first    int64
	}{
		{"São Paulo", -23.4, -46.5, SouthAmerica, 131_550_000},
		{"Chicago", 41.9, -87.6, NorthAmerica, 131_550_000},
		{"Paris", 49.0, 2.5, Europe, 131_725_000},
		{"Johannesburg", -26.1, 28.2, Europe, 131_725_000},
		{"Tokyo", 35.5, 139.8, AsiaPacific, 131_550_000},
		{"Fiji, past the date line", -18.0, -178.5, AsiaPacific, 131_550_000},
	} {
		r, list := Suggest(c.lat, c.lon)
		if r != c.want || len(list) == 0 || list[0].Hz != c.first {
			t.Errorf("%s: %s %v", c.name, r, list)
		}
	}
}

func TestSouthAmericaList(t *testing.T) {
	var got []int64
	for _, f := range Table(SouthAmerica) {
		got = append(got, f.Hz)
	}
	want := []int64{131_550_000, 130_025_000, 131_125_000, 131_725_000, 129_125_000}
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestEveryLineIsInTheBandAndCited(t *testing.T) {
	for _, r := range Regions() {
		seen, selected := map[int64]bool{}, 0
		for _, f := range Table(r) {
			if f.Hz < config.MinFreqHz || f.Hz > config.MaxFreqHz || f.Hz%25_000 != 0 || seen[f.Hz] {
				t.Errorf("%s: bad or repeated %d", r, f.Hz)
			}
			if !strings.HasPrefix(f.Source, "https://") || f.Note == "" {
				t.Errorf("%s %d: no source", r, f.Hz)
			}
			seen[f.Hz] = true
			if f.Selected {
				selected++
			}
		}
		if selected == 0 {
			t.Errorf("%s proposes nothing", r)
		}
	}
	Table(Europe)[0].Hz = 0
	if Table(Europe)[0].Hz == 0 || Table("zz") != nil {
		t.Error("the table must be copied")
	}
}
