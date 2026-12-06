package config

import (
	"context"
	"errors"
	"os"
	"sync"
)

// Manager holds the current document and is the only writer of the file.
type Manager struct {
	path string

	mu  sync.RWMutex
	cur *Config
}

// Open loads the file at path, or starts from the defaults when there is none (nothing is written until the first
// Update). An empty path keeps the document in memory only: nothing is ever read or written.
func Open(path string) (*Manager, error) {
	if path == "" {
		return &Manager{cur: Default()}, nil
	}
	c, err := LoadOrDefault(path)
	if err != nil {
		return nil, err
	}
	return &Manager{path: path, cur: c}, nil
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
	if m.path != "" {
		if err := Save(m.path, n); err != nil {
			return nil, err
		}
	}
	m.cur = n
	return n.Clone(), nil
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
// A missing file leaves the current document alone.
func (m *Manager) reload(onError func(error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, err := Load(m.path)
	switch {
	case err == nil:
		m.cur = c
	case !errors.Is(err, os.ErrNotExist) && onError != nil:
		onError(err)
	}
}
