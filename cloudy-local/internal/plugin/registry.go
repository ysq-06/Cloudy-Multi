package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RegistryIndex describes a remote JSON plugin market catalog (compatible with
// BetterNCM/Community Git-hosted index style).
type RegistryIndex struct {
	SchemaVersion int             `json:"schemaVersion"`
	Name          string          `json:"name"`
	UpdatedAt     string          `json:"updatedAt,omitempty"`
	Plugins       []RegistryEntry `json:"plugins"`
}

// RegistryEntry describes one downloadable plugin package inside a RegistryIndex.
type RegistryEntry struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	Description   string   `json:"description,omitempty"`
	Author        string   `json:"author,omitempty"`
	Engines       Engines  `json:"engines,omitempty"`
	DownloadURL   string   `json:"downloadUrl"`
	SHA256        string   `json:"sha256"`
	Permissions   []string `json:"permissions,omitempty"`
	ContributedBy []string `json:"sources,omitempty"`
}

var registryHTTPClient = &http.Client{
	Transport: pluginHTTPTransport,
	Timeout:   15 * time.Second,
}

// FetchRegistry downloads and parses a remote RegistryIndex JSON document.
func FetchRegistry(ctx context.Context, registryURL string) (*RegistryIndex, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, registryURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
	resp, err := registryHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("registry: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var idx RegistryIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, err
	}
	if len(idx.Plugins) == 0 {
		return nil, errors.New("registry: empty plugin list")
	}
	return &idx, nil
}

// InstallFromURL downloads a plugin ZIP archive from archiveURL, verifies SHA-256
// when expectedSHA256 is non-empty, safely extracts it (blocking zip-slip), validates
// its manifest.json, and installs it under targetRoot/<manifest.ID>.
func InstallFromURL(ctx context.Context, archiveURL, expectedSHA256, targetRoot string) (Manifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return Manifest{}, err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
	resp, err := registryHTTPClient.Do(req)
	if err != nil {
		return Manifest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Manifest{}, fmt.Errorf("plugin install: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return Manifest{}, err
	}
	if expectedSHA256 != "" {
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(expectedSHA256)) {
			return Manifest{}, errors.New("plugin install: sha256 verification failed")
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Manifest{}, fmt.Errorf("plugin install: invalid zip archive: %w", err)
	}

	stageDir, err := os.MkdirTemp("", "cloudy-plugin-install-*")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(stageDir)

	for _, f := range zr.File {
		clean := filepath.Clean(filepath.FromSlash(f.Name))
		if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return Manifest{}, fmt.Errorf("plugin install: unsafe archive path %q", f.Name)
		}
		dst := filepath.Join(stageDir, clean)
		if rel, err := filepath.Rel(stageDir, dst); err != nil || strings.HasPrefix(rel, "..") {
			return Manifest{}, fmt.Errorf("plugin install: unsafe archive path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return Manifest{}, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Manifest{}, err
		}
		rc, err := f.Open()
		if err != nil {
			return Manifest{}, err
		}
		data, rerr := io.ReadAll(io.LimitReader(rc, 8<<20))
		rc.Close()
		if rerr != nil {
			return Manifest{}, rerr
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return Manifest{}, err
		}
	}

	srcRoot := stageDir
	if _, err := os.Stat(filepath.Join(srcRoot, "manifest.json")); err != nil {
		// Handle single top-level directory inside zip.
		entries, err := os.ReadDir(stageDir)
		if err == nil && len(entries) == 1 && entries[0].IsDir() {
			srcRoot = filepath.Join(stageDir, entries[0].Name())
		}
	}
	m, err := ParseManifest(filepath.Join(srcRoot, "manifest.json"))
	if err != nil {
		return Manifest{}, err
	}

	finalDir := filepath.Join(targetRoot, m.ID)
	_ = os.RemoveAll(finalDir)
	if err := os.MkdirAll(finalDir, 0o755); err != nil {
		return Manifest{}, err
	}
	if err := copyDir(srcRoot, finalDir); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
