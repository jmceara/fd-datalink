package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
)

// Manager holds the current document and is the only writer of the file.
//
// Apply makes a change current without writing the file (the settings page's Apply button): it lasts until a
// restart, a Revert, an edit of the file or the next Update, which saves everything in force. saved is the document
// of the file, kept so that Revert can go back to it and Unsaved can tell the page.
type Manager struct {
	path string

	mu    sync.RWMutex
	cur   *Config
	saved *Config
	dirty bool // cur differs from saved
}

// Open loads the file at path, or starts from the defaults when there is none (nothing is written until the first
// Update). An empty path keeps the document in memory only: nothing is ever read or written.
func Open(path string) (*Manager, error) {
	if path == "" {
		c := Default()
		return &Manager{cur: c, saved: c.Clone()}, nil
	}
	c, err := LoadOrDefault(path)
	if err != nil {
		return nil, err
	}
	return &Manager{path: path, cur: c, saved: c.Clone()}, nil
}

// Current returns a copy of the document.
// Path is the file the document is kept in ("" for a memory-only document).
func (m *Manager) Path() string { return m.path }

func (m *Manager) Current() *Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cur.Clone()
}

// Update lets fn change a copy of the document, then validates, saves and makes it current. When fn, the
// validation or the save fails, nothing changes.
func (m *Manager) Update(fn func(*Config) error) (*Config, error) {
	return m.change(fn, true)
}

// Apply is Update without writing the file: the change is in force until a restart, a Revert, an edit of the file
// or the next Update (which saves it with everything else).
func (m *Manager) Apply(fn func(*Config) error) (*Config, error) {
	return m.change(fn, false)
}

// Revert makes the document of the file current again (Cancel after Apply) and returns a copy of it. Without changes
// in force it changes nothing.
func (m *Manager) Revert() *Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dirty {
		m.cur = m.saved.Clone()
		m.dirty = false
	}
	return m.cur.Clone()
}

// Unsaved reports whether the document in force differs from the saved one (an Apply not followed by an Update).
func (m *Manager) Unsaved() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.dirty
}

func (m *Manager) change(fn func(*Config) error, persist bool) (*Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.cur.Clone()
	if err := fn(n); err != nil {
		return nil, err
	}
	n.ApplyDefaults()
	if err := n.Validate(); err != nil {
		return nil, err
	}
	if persist {
		if m.path != "" {
			if err := Save(m.path, n); err != nil {
				return nil, err
			}
		}
		m.saved = n.Clone()
		m.dirty = false
	} else {
		m.dirty = !same(n, m.saved)
	}
	m.cur = n
	return n.Clone(), nil
}

// same reports whether two documents are equal (as their JSON).
func same(a, b *Config) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// Watch follows edits made to the file by others until ctx ends; a document that does not load is reported through
// onError and the previous one stays. It returns at once for a memory-only manager.
func (m *Manager) Watch(ctx context.Context, onError func(error)) error {
	if m.path == "" {
		return nil
	}
	return Watch(ctx, m.path, WatchOptions{
		OnChange: func(*Config) { m.reload(onError) },
		OnReady:  func() { m.reload(onError) },
		OnError:  onError,
	})
}

// reload reads the file again under the lock, so that an older content never replaces what Update has just saved.
// A missing file, or the content Update itself wrote, leaves the current document alone.
func (m *Manager) reload(onError func(error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, err := Load(m.path)
	switch {
	case err == nil && same(c, m.saved):
		// our own save seen again: what is in force (an Apply made since) stays
	case err == nil:
		m.cur = c
		m.saved = c.Clone()
		m.dirty = false
	case !errors.Is(err, os.ErrNotExist) && onError != nil:
		onError(err)
	}
}
