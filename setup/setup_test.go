package setup

import (
	"context"
	"io"
	"testing"
)

func TestRunInstallsOnlyWhatIsMissing(t *testing.T) {
	var wrote, ran []string
	s := System{OS: "linux", Root: true,
		Library: func() bool { return true },
		Exists:  func(p string) bool { return p == blacklistPath },
		Write:   func(p, _ string) error { wrote = append(wrote, p); return nil },
		Run:     func(_ context.Context, n string, _ ...string) error { ran = append(ran, n); return nil },
	}
	if ok, err := Run(context.Background(), s, true, io.Discard); ok || err != nil || len(wrote) != 0 {
		t.Fatalf("check changed something: %v %v %v", ok, err, wrote)
	}
	if ok, err := Run(context.Background(), s, false, io.Discard); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if len(wrote) != 1 || wrote[0] != rulePath || len(ran) != 1 || ran[0] != "udevadm" {
		t.Fatalf("wrote %v ran %v", wrote, ran)
	}
	s.Root = false
	if ok, _ := Run(context.Background(), s, false, io.Discard); ok {
		t.Fatal("installed without root")
	}
}

func TestRun_AirspyHFOnlyWhenAsked(t *testing.T) {
	var wrote, ran []string
	s := System{OS: "linux", Root: true,
		Library: func() bool { return true },
		Exists:  func(p string) bool { return p == rulePath || p == blacklistPath },
		Write:   func(p, _ string) error { wrote = append(wrote, p); return nil },
		Run: func(_ context.Context, n string, a ...string) error {
			ran = append(ran, n+" "+a[len(a)-1])
			return nil
		},
	}
	if ok, err := Run(context.Background(), s, false, io.Discard); !ok || err != nil || len(ran) != 0 {
		t.Fatalf("not asked: %v %v %v", ok, err, ran)
	}
	s.HFPlus = func() bool { return false }
	if ok, err := Run(context.Background(), s, false, io.Discard); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if len(wrote) != 1 || wrote[0] != hfRulePath || len(ran) != 2 || ran[0] != "apt-get libairspyhf1" {
		t.Fatalf("wrote %v ran %v", wrote, ran)
	}
}
