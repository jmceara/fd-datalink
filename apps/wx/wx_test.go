package wx

import (
	"reflect"
	"strings"
	"testing"
)

func ip(v int) *int { return &v }

func TestMETARBrazil(t *testing.T) {
	r := Decode(KindMETAR, "METAR SBGR 051200Z 12005KT 140V220 9999 FEW030 SCT100 24/18 Q1015 RERA NOSIG=")
	if r.Station != "SBGR" || r.Day != 5 || r.Hour != 12 || r.Minute != 0 {
		t.Fatalf("header %+v", r)
	}
	if r.Wind == nil || *r.Wind != (Wind{120, 5, 0, "kt"}) || r.WindVarFrom != 140 || r.WindVarTo != 220 {
		t.Errorf("wind %+v", r.Wind)
	}
	if r.Visibility == nil || r.Visibility.Value != 9999 || r.Visibility.Unit != "m" {
		t.Errorf("vis %+v", r.Visibility)
	}
	if len(r.Clouds) != 2 || r.Clouds[0] != (Cloud{"FEW", 3000, ""}) || r.Clouds[1].HeightFt != 10000 {
		t.Errorf("clouds %+v", r.Clouds)
	}
	if r.TempC == nil || *r.TempC != 24 || *r.DewPointC != 18 || r.QNH == nil || *r.QNH != (Pressure{1015, "hpa"}) {
		t.Errorf("temp/qnh %+v %+v", r.TempC, r.QNH)
	}
	if !reflect.DeepEqual(r.Recent, []string{"RA"}) || len(r.Trends) != 1 || r.Trends[0].Type != "NOSIG" || len(r.Unparsed) != 0 {
		t.Errorf("recent/trend %+v %+v %v", r.Recent, r.Trends, r.Unparsed)
	}
}

func TestMETARUS(t *testing.T) {
	r := Decode(KindMETAR, "KJFK 051251Z 28016G24KT 1 1/2SM -RA BR OVC008 M05/M17 A3012 RMK AO2 SLP201")
	if r.Kind != KindMETAR || r.Wind == nil || r.Wind.Gust != 24 || r.Wind.Direction != 280 {
		t.Fatalf("%+v", r)
	}
	if r.Visibility == nil || r.Visibility.Unit != "sm" || r.Visibility.Value != 1.5 {
		t.Errorf("vis %+v", r.Visibility)
	}
	if len(r.Weather) != 2 || r.Weather[0].Intensity != "-" || r.Weather[0].Phenomena[0] != "RA" || r.Weather[1].Phenomena[0] != "BR" {
		t.Errorf("wx %+v", r.Weather)
	}
	if *r.TempC != -5 || *r.DewPointC != -17 || r.QNH.Unit != "inhg" || r.QNH.Value != 3012 || r.Remarks != "AO2 SLP201" {
		t.Errorf("%+v %+v %q", r.TempC, r.QNH, r.Remarks)
	}
}

func TestMETARSpeciCavokTrendRVR(t *testing.T) {
	r := Decode(KindMETAR, "SPECI SBSP 051215Z AUTO VRB03KT CAVOK R17L/0800V1200U TSRA 25/17 Q1014 TEMPO 4000 +TSRA BKN020CB")
	if r.Kind != KindSPECI || !r.Auto || !r.CAVOK || r.Wind.Direction != -1 {
		t.Fatalf("%+v", r)
	}
	if len(r.RVR) != 1 || r.RVR[0].Runway != "17L" || r.RVR[0].Value != 800 || r.RVR[0].Max != 1200 || r.RVR[0].Trend != "U" {
		t.Errorf("rvr %+v", r.RVR)
	}
	if len(r.Trends) != 1 || r.Trends[0].Type != "TEMPO" || r.Trends[0].Visibility.Value != 4000 ||
		r.Trends[0].Weather[0].Intensity != "+" || r.Trends[0].Weather[0].Descriptor != "TS" || r.Trends[0].Clouds[0].Type != "CB" {
		t.Errorf("trend %+v", r.Trends)
	}
}

func TestUnknownGroupsAreListed(t *testing.T) {
	r := Decode(KindMETAR, "SBGR 051200Z 12005KT 9999 XYZZY FEW030 24/18 Q1015 9//999")
	if !reflect.DeepEqual(r.Unparsed, []string{"XYZZY", "9//999"}) {
		t.Errorf("unparsed %v", r.Unparsed)
	}
	if r.Raw == "" {
		t.Error("raw lost")
	}
}

func TestTAF(t *testing.T) {
	r := Decode(KindTAF, "TAF AMD SBGR 051100Z 0512/0612 12006KT 9999 SCT030 TX28/0518Z TN17/0609Z BECMG 0515/0517 18010KT TEMPO 0518/0522 4000 TSRA BKN020CB PROB30 TEMPO 0600/0604 1500 FM060300 VRB03KT CAVOK")
	if r.Kind != KindTAF || !r.Amended || r.Station != "SBGR" || r.ValidFrom != "05/12" || r.ValidTo != "06/12" {
		t.Fatalf("%+v", r)
	}
	if r.Wind.Direction != 120 || r.TempMax == nil || r.TempMax.TempC != 28 || r.TempMax.Hour != 18 || r.TempMin.TempC != 17 || r.TempMin.Day != 6 {
		t.Errorf("base %+v %+v %+v", r.Wind, r.TempMax, r.TempMin)
	}
	if len(r.Trends) != 4 {
		t.Fatalf("periods %+v", r.Trends)
	}
	if p := r.Trends[0]; p.Type != "BECMG" || p.From != "05/15" || p.To != "05/17" || p.Wind.Direction != 180 {
		t.Errorf("becmg %+v", p)
	}
	if p := r.Trends[1]; p.Type != "TEMPO" || p.Visibility.Value != 4000 || p.Clouds[0].Type != "CB" {
		t.Errorf("tempo %+v", p)
	}
	if p := r.Trends[2]; p.Type != "PROB30 TEMPO" || p.Visibility.Value != 1500 {
		t.Errorf("prob %+v", p)
	}
	if p := r.Trends[3]; p.Type != "FM" || p.From != "06/0300" || !p.CAVOK || p.Wind.Direction != -1 {
		t.Errorf("fm %+v", p)
	}
	if len(r.Unparsed) != 0 {
		t.Errorf("unparsed %v", r.Unparsed)
	}
}

func TestATIS(t *testing.T) {
	r := Decode(KindATIS, "/XXXXXXX.TI2/SBGR ARR ATIS I\r\n0741Z ATIS I\r\nEXP ILS Q CAT I RWY 10R/\r\nLDG 10R DEP 10L IN USE\r\nWIND 120/05KT QNH 1015 TEMP 24 DEW POINT 18")
	if r.Info != "I" || r.Hour != 7 || r.Minute != 41 || r.Station != "SBGR" || r.Wind == nil || r.Wind.Direction != 120 || r.QNH == nil || r.QNH.Value != 1015 ||
		r.TempC == nil || *r.TempC != 24 || r.DewPointC == nil || *r.DewPointC != 18 || len(r.Runways) != 1 || r.Runways[0] != "10R" {
		t.Errorf("%+v", r)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add("metar", "SBGR 051200Z 12005KT 9999 FEW030 24/18 Q1015")
	f.Add("taf", "TAF SBGR 051100Z 0512/0612 12006KT 9999 BECMG 0515/0517 18010KT")
	f.Add("atis", "SBGR ARR ATIS I 0741Z RWY 10R QNH 1015")
	f.Fuzz(func(t *testing.T, kind, s string) {
		r := Decode(kind, s)
		if r.Raw != s {
			t.Fatal("raw changed")
		}
		for _, k := range []string{KindMETAR, KindTAF, KindATIS} {
			Decode(k, strings.Repeat(s, 3))
		}
	})
}
