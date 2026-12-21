package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// legacyProvenanceFileName inside a plugin directory is ignored for trust decisions
// and explicitly rejected inside archives/packages so untrusted zips cannot forge provenance.
const provenanceFileName = ".cloudy-provenance.json"

// PluginOrigin classifies where an installed plugin came from.
type PluginOrigin string

const (
	OriginBundled PluginOrigin = "bundled"
	OriginLocal   PluginOrigin = "local"
	OriginRemote  PluginOrigin = "remote"
)

// ProvenanceBasis explains the evidence source behind PluginProvenance.Origin.
type ProvenanceBasis string

const (
	ProvenanceBasisBundled        ProvenanceBasis = "host_bundled"
	ProvenanceBasisRegistryRecord ProvenanceBasis = "registry_record"
	ProvenanceBasisPathInferred   ProvenanceBasis = "path_inferred"
)

// SignatureStatus explicitly states whether any publisher signature has been verified.
type SignatureStatus string

const (
	SignatureNone       SignatureStatus = "none"
	SignatureUnverified SignatureStatus = "unverified"
	SignatureVerified   SignatureStatus = "verified"
	SignatureInvalid    SignatureStatus = "invalid"
)

// PluginProvenance tracks host-controlled provenance metadata for an installed plugin.
// NOTE:
// - Provenance is NEVER trusted from inside a plugin archive or manifest.kind alone.
// - SHA256 only confirms archive bytes matched a registry index at install time.
// - SignatureVerified confirms the archive matched a host-trusted Ed25519 public key at install time.
type PluginProvenance struct {
	Origin              PluginOrigin    `json:"origin"`
	Basis               ProvenanceBasis `json:"basis"`
	RegistryURL         string          `json:"registryUrl,omitempty"`
	Repo                string          `json:"repo,omitempty"`
	DownloadURL         string          `json:"downloadUrl,omitempty"`
	SHA256              string          `json:"sha256,omitempty"`
	InstalledAt         string          `json:"installedAt,omitempty"`
	Version             string          `json:"version,omitempty"`
	UnverifiedSignature string          `json:"unverifiedSignature,omitempty"`
	SignatureStatus     SignatureStatus `json:"signatureStatus"`
	SignerID            string          `json:"signerId,omitempty"`
}

var ErrInvalidProvenancePath = errors.New("plugin: host provenance data directory is required")

func hostProvenancePath(dataDir, pluginID string) (string, error) {
	if strings.TrimSpace(dataDir) == "" || !mygoIDRegexp.MatchString(pluginID) || strings.Contains(pluginID, "..") {
		return "", ErrInvalidProvenancePath
	}
	return filepath.Join(dataDir, "provenance", pluginID+".json"), nil
}

func resolveHostProvenance(dataDir string, bundledIDs []string, m Manifest) PluginProvenance {
	if slices.Contains(bundledIDs, m.ID) {
		return PluginProvenance{
			Origin:          OriginBundled,
			Basis:           ProvenanceBasisBundled,
			Version:         m.Version,
			SignatureStatus: SignatureNone,
		}
	}
	if p, ok := readHostProvenance(dataDir, m.ID); ok && (p.Version == "" || p.Version == m.Version) {
		p.Origin = OriginRemote
		p.Basis = ProvenanceBasisRegistryRecord
		if p.SignatureStatus == SignatureVerified && strings.TrimSpace(p.SignerID) != "" {
			p.SignatureStatus = SignatureVerified
		} else if strings.TrimSpace(p.UnverifiedSignature) != "" {
			p.SignatureStatus = SignatureUnverified
		} else {
			p.SignatureStatus = SignatureNone
		}
		return p
	}
	// Do NOT trust manifest.kind == "official" or any provenance file inside the plugin directory.
	return PluginProvenance{
		Origin:          OriginLocal,
		Basis:           ProvenanceBasisPathInferred,
		Version:         m.Version,
		SignatureStatus: SignatureNone,
	}
}

func readHostProvenance(dataDir, pluginID string) (PluginProvenance, bool) {
	path, err := hostProvenancePath(dataDir, pluginID)
	if err != nil {
		return PluginProvenance{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return PluginProvenance{}, false
	}
	var p PluginProvenance
	if json.Unmarshal(b, &p) != nil {
		return PluginProvenance{}, false
	}
	if p.Origin != OriginRemote {
		return PluginProvenance{}, false
	}
	return p, true
}

func writeHostProvenance(dataDir, pluginID string, p PluginProvenance) error {
	target, err := hostProvenancePath(dataDir, pluginID)
	if err != nil {
		return err
	}
	p.Origin = OriginRemote
	p.Basis = ProvenanceBasisRegistryRecord
	if p.SignatureStatus == SignatureVerified && strings.TrimSpace(p.SignerID) != "" {
		p.SignatureStatus = SignatureVerified
	} else if strings.TrimSpace(p.UnverifiedSignature) != "" {
		p.SignatureStatus = SignatureUnverified
	} else {
		p.SignatureStatus = SignatureNone
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("create provenance dir: %w", err)
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".plugin-prov-*")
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
	_ = os.Remove(target)
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func removeHostProvenance(dataDir, pluginID string) error {
	target, err := hostProvenancePath(dataDir, pluginID)
	if err != nil {
		return nil
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
