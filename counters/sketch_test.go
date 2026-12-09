package counters

import (
	"fmt"
	"math"
	"testing"
)

func TestSketchEstimatesDistinctValues(t *testing.T) {
	for _, n := range []int{0, 1, 7, 100, 1000, 20000} {
		k := new(sketch)
		for i := 0; i < n; i++ {
			k.add(fmt.Sprintf("PR-%05d", i))
			k.add(fmt.Sprintf("PR-%05d", i)) // a repeat counts once
		}
		got := float64(k.estimate())
		tol := math.Max(1, 0.03*float64(n))
		if n <= 100 {
			tol = 2 // linear counting: close to exact
		}
		if math.Abs(got-float64(n)) > tol {
			t.Errorf("%d distinct: estimated %.0f", n, got)
		}
	}
}

func TestSketchEncodingRoundTrips(t *testing.T) {
	for _, n := range []int{1, 50, 12000} { // sparse, sparse, dense
		k := new(sketch)
		for i := 0; i < n; i++ {
			k.add(fmt.Sprint(i))
		}
		enc := k.encode()
		want := byte('s')
		if n == 12000 {
			want = 'd'
		}
		if enc[0] != want {
			t.Errorf("%d values: encoding %c", n, enc[0])
		}
		if *decodeSketch(enc) != *k {
			t.Errorf("%d values: the decoded sketch differs", n)
		}
	}
	if new(sketch).encode() != "" {
		t.Error("an empty sketch is the empty text")
	}
	for _, bad := range []string{"", "x", "s!!", "sAAA", "dAAAA"} {
		if decodeSketch(bad).estimate() != 0 {
			t.Errorf("damaged %q reads as a non-empty sketch", bad)
		}
	}
}

func TestMergeIsTheUnion(t *testing.T) {
	a, b := new(sketch), new(sketch)
	for i := 0; i < 300; i++ {
		a.add(fmt.Sprint("A", i))
		b.add(fmt.Sprint("A", i+200)) // 100 in common
	}
	got := decodeSketch(MergeSketches(a.encode(), b.encode())).estimate()
	if math.Abs(float64(got)-500) > 10 {
		t.Errorf("union of 300 and 300 with 100 shared = %d", got)
	}
	if MergeSketches("", a.encode()) != a.encode() || MergeSketches(a.encode(), "") != a.encode() {
		t.Error("merging with nothing changes the sketch")
	}
}
