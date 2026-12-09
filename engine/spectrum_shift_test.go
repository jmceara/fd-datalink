package engine

import "testing"

func TestQuantShift_QuietSourceIsBroughtIntoRange(t *testing.T) {
	if quantShift(-80) != 0 {
		t.Fatal("a usual floor must not be shifted")
	}
	s := quantShift(-130)
	if s >= 0 || -130-s < -90 || -130-s > -80 {
		t.Fatalf("shift %v must put a -130 dB floor near -85", s)
	}
}
