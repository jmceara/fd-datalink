package web

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"testing"

	"github.com/jmceara/fd-datalink/config"
)

// Every ready made receiver must be accepted by the configuration, and there is at least one of each mode.
func TestExamplesAreValidReceivers(t *testing.T) {
	b, err := fs.ReadFile(own, "examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		config.Remote
		Place string `json:"place"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	c := config.Default()
	modes := map[string]int{}
	for i, x := range list {
		if x.Place == "" {
			t.Errorf("example %d has no place", i)
		}
		r := x.Remote
		r.ID, r.Enabled = fmt.Sprintf("example-%d", i), true
		c.Remotes = append(c.Remotes, r)
		modes[r.Mode]++
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"acars", "vdl2", "hfdl"} {
		if modes[m] == 0 {
			t.Errorf("no %s example", m)
		}
	}
}
