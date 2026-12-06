package apps

import "testing"

func TestExtractWeather(t *testing.T) {
	r := ExtractWeather("METAR SBGR 051200Z 12005KT 9999 FEW030 24/18 Q1015=\r\nSPECI SBSP 051215Z 18008KT CAVOK 25/17 Q1014=")
	if len(r) != 2 || r[0].Kind != WxMETAR || r[0].Station != "SBGR" || r[1].Kind != WxSPECI || r[1].Station != "SBSP" {
		t.Fatalf("got %+v", r)
	}
	if r[0].Raw != "METAR SBGR 051200Z 12005KT 9999 FEW030 24/18 Q1015" {
		t.Errorf("raw %q", r[0].Raw)
	}
	r = ExtractWeather("TAF SBGR 051100Z 0512/0612 12006KT 9999 SCT030 TX28/0518Z TN17/0609Z BECMG 0515/0517 18010KT=")
	if len(r) != 1 || r[0].Kind != WxTAF || r[0].Station != "SBGR" {
		t.Fatalf("taf %+v", r)
	}
	r = ExtractWeather("SBBR 051200Z 09010KT 9999 SCT025 27/15 Q1016")
	if len(r) != 1 || r[0].Kind != WxMETAR || r[0].Station != "SBBR" {
		t.Fatalf("bare %+v", r)
	}
}

func TestExtractATIS(t *testing.T) {
	r := ExtractWeather("/XXXXXXX.TI2/SBGR ARR ATIS I\r\n0741Z ATIS I\r\nEXP ILS Q CAT I RWY 10R/\r\nLDG 10R DEP 10L IN USE")
	if len(r) != 1 || r[0].Kind != WxATIS || r[0].Station != "SBGR" || r[0].Info != "I" {
		t.Fatalf("atis %+v", r)
	}
	r = ExtractWeather("RA IV2 XX\r\nSBBS SIGMET 20 VALID 051130/051530 SBBS\r\nBRASILIA FIR SEV TURB")
	if len(r) != 1 || r[0].Kind != WxSIGMET || r[0].Station != "SBBS" {
		t.Fatalf("sigmet %+v", r)
	}
}

func TestExtractWeatherNothing(t *testing.T) {
	for _, s := range []string{"", "ETARPT\r\nETA 0627", "GATE", "SBGR SBPJ SBSN-SA", "POS S19448W047305"} {
		if r := ExtractWeather(s); len(r) != 0 {
			t.Errorf("%q: %+v", s, r)
		}
	}
}

func FuzzExtractWeather(f *testing.F) {
	f.Add("METAR SBGR 051200Z 12005KT 9999=")
	f.Add("SBGR ARR ATIS I\r\n0741Z")
	f.Fuzz(func(t *testing.T, s string) {
		for _, r := range ExtractWeather(s) {
			if r.Raw == "" || len(r.Raw) > maxWxRaw {
				t.Fatalf("bad raw %q", r.Raw)
			}
		}
	})
}

func TestWeatherReportDecode(t *testing.T) {
	r := ExtractWeather("METAR SBGR 051200Z 12005KT 9999 FEW030 24/18 Q1015=")[0].Decode()
	if r.Station != "SBGR" || r.Wind == nil || r.Wind.Speed != 5 || r.QNH == nil {
		t.Fatalf("%+v", r)
	}
	r = ExtractWeather("RA IV2 XX\r\nSBBS SIGMET 20 VALID 051130/051530 SBBS\r\nBRASILIA FIR SEV TURB")[0].Decode()
	if r.Kind != WxSIGMET || r.Raw == "" || r.Wind != nil {
		t.Fatalf("%+v", r)
	}
}
