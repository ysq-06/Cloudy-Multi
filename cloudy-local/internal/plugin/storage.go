package plugin

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

const (
	maxStorageEntries    = 512
	maxStorageValueBytes = 64 << 10 // 64 KiB per key
)

// Storage provides per-plugin isolated key-value persistence under `<dataDir>/<pluginID>.json`.
type Storage struct {
	mu     sync.RWMutex
	path   string
	loaded bool
	data   map[string]any
}

func newStorage(dataDir, pluginID string) *Storage {
	var path string
	if dataDir != "" && pluginID != "" {
		path = filepath.Join(dataDir, pluginID+".json")
	}
	return &Storage{
		path: path,
		data: make(map[string]any),
	}
}

func (s *Storage) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.path == "" {
		return
	}
	b, err := os.ReadFile(s.path)
	if err != nil || len(b) == 0 {
		return
	}
	var m map[string]any
	if json.Unmarshal(b, &m) == nil && m != nil {
		s.data = m
	}
}

// Get returns the persisted value for key (nil if missing).
func (s *Storage) Get(key string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return s.data[key]
}

// Set stores key=val and flushes atomically to disk when a dataDir was configured.
func (s *Storage) Set(key string, val any) error {
	if key == "" {
		return nil
	}
	if val != nil {
		encoded, err := json.Marshal(val)
		if err != nil {
			return err
		}
		if len(encoded) > maxStorageValueBytes {
			return ErrValueTooLarge
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if val == nil {
		delete(s.data, key)
	} else {
		if _, exists := s.data[key]; !exists && len(s.data) >= maxStorageEntries {
			for k := range s.data {
				delete(s.data, k)
				break
			}
		}
		s.data[key] = val
	}
	return s.flushLocked()
}

// Delete removes key and flushes atomically.
func (s *Storage) Delete(key string) error {
	return s.Set(key, nil)
}

// Keys returns a sorted snapshot of stored names.
func (s *Storage) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if len(s.data) == 0 {
		return []string{}
	}
	return slices.Sorted(maps.Keys(s.data))
}

// Clear removes the backing file before discarding the in-memory values.
func (s *Storage) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	clear(s.data)
	s.loaded = true
	return nil
}

func (s *Storage) flushLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".plugin-kv-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Remove(s.path)
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
