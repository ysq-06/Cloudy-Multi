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
	maxSecretEntries    = 128
	maxSecretValueBytes = 16 << 10 // 16 KiB per credential
)

// SecretStore persists per-plugin sensitive credentials (cookies, tokens, API keys)
// encrypted on disk under `<dataDir>/<pluginID>.secrets.bin`.
type SecretStore struct {
	mu       sync.Mutex
	path     string
	pluginID string
	loaded   bool
	data     map[string]string
}

func newSecretStore(dataDir, pluginID string) *SecretStore {
	var path string
	if dataDir != "" && pluginID != "" {
		path = filepath.Join(dataDir, pluginID+".secrets.bin")
	}
	return &SecretStore{
		path:     path,
		pluginID: pluginID,
		data:     make(map[string]string),
	}
}

func (s *SecretStore) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.path == "" {
		return
	}
	cipherBytes, err := os.ReadFile(s.path)
	if err != nil || len(cipherBytes) == 0 {
		return
	}
	plain, err := unprotectSecretBytes(s.pluginID, cipherBytes)
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(plain, &m) == nil && m != nil {
		s.data = m
	}
}

// Keys returns only the sorted names of the stored secrets.
func (s *SecretStore) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if len(s.data) == 0 {
		return []string{}
	}
	return slices.Sorted(maps.Keys(s.data))
}

func (s *SecretStore) Get(key string) string {
	if key == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return s.data[key]
}

func (s *SecretStore) Has(key string) bool {
	if key == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	v, ok := s.data[key]
	return ok && v != ""
}

func (s *SecretStore) Set(key, val string) error {
	if key == "" {
		return nil
	}
	if len(val) > maxSecretValueBytes {
		return ErrValueTooLarge
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	if val == "" {
		delete(s.data, key)
	} else {
		if _, exists := s.data[key]; !exists && len(s.data) >= maxSecretEntries {
			for k := range s.data {
				delete(s.data, k)
				break
			}
		}
		s.data[key] = val
	}
	return s.flushLocked()
}

func (s *SecretStore) Delete(key string) error {
	return s.Set(key, "")
}

// Clear deletes all stored credentials and removes the backing file.
func (s *SecretStore) Clear() error {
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

func (s *SecretStore) flushLocked() error {
	if s.path == "" {
		return nil
	}
	if len(s.data) == 0 {
		_ = os.Remove(s.path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	plain, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	cipherBytes, err := protectSecretBytes(s.pluginID, plain)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".plugin-sec-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(cipherBytes); err != nil {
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
