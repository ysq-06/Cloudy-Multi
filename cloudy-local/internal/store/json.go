// Package store keeps Cloudy's v2 data and migrates its 1.5 files.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns the v2 directory under the app data directory.
func Dir(appDataDir string) string { return filepath.Join(appDataDir, "v2") }

// ErrCorrupt identifies a file that could not be decoded as the requested data.
var ErrCorrupt = errors.New("corrupt JSON data")

// ReadJSON reads path into dst. A missing file satisfies errors.Is(err, os.ErrNotExist).
func ReadJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := decode(data, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func decode(data []byte, dst any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	return nil
}

// WriteJSON commits a JSON file and verifies the bytes at its final path.
func WriteJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := RenameRetrying(f.Name(), path); err != nil {
		return err
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(saved, data) {
		return fmt.Errorf("%s: read-back differs after write", path)
	}
	return nil
}
