package config

import (
	"github.com/jmceara/fd-datalink/internal/testtmp"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An applied change survives the watcher seeing our own save again, and goes away when the file is edited by hand.
func TestManagerApplyKeptUntilTheFileChanges(t *testing.T) {
	path := filepath.Join(testtmp.Dir(t), "datalink.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(func(c *Config) error { c.Alerts.Words = []string{"MAYDAY"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(func(c *Config) error { c.Alerts.Words = []string{"MAYDAY", "DIVERT"}; return nil }); err != nil || !m.Unsaved() {
		t.Fatalf("apply: %v unsaved %v", err, m.Unsaved())
	}
	m.reload(nil) // the file still holds our own save
	if len(m.Current().Alerts.Words) != 2 || !m.Unsaved() {
		t.Fatalf("our own save replaced the applied change: %+v", m.Current().Alerts)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), `"MAYDAY"`, `"PAN PAN"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	m.reload(nil)
	if w := m.Current().Alerts.Words; len(w) != 1 || w[0] != "PAN PAN" || m.Unsaved() {
		t.Fatalf("a hand edit must win: %+v unsaved %v", w, m.Unsaved())
	}
	if got := m.Revert(); len(got.Alerts.Words) != 1 {
		t.Fatalf("revert with nothing applied changed the document: %+v", got.Alerts)
	}
}
