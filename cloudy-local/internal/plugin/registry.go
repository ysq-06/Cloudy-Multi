package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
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
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Version             string   `json:"version"`
	APIVersion          string   `json:"apiVersion,omitempty"`
	Description         string   `json:"description,omitempty"`
	Author              string   `json:"author,omitempty"`
	License             string   `json:"license,omitempty"`
	Homepage            string   `json:"homepage,omitempty"`
	Repository          string   `json:"repository,omitempty"`
	Repo                string   `json:"repo,omitempty"`
	PublishedAt         string   `json:"publishedAt,omitempty"`
	Engines             Engines  `json:"engines,omitempty"`
	DownloadURL         string   `json:"downloadUrl"`
	SHA256              string   `json:"sha256"`
	UnverifiedSignature string   `json:"signature,omitempty"`
	Deprecated          bool     `json:"deprecated,omitempty"`
	DeprecatedReason    string   `json:"deprecatedReason,omitempty"`
	Revoked             bool     `json:"revoked,omitempty"`
	RevokedReason       string   `json:"revokedReason,omitempty"`
	Permissions         []string `json:"permissions,omitempty"`
	ContributedBy       []string `json:"sources,omitempty"`
}

// RegistryInstallOptions configures host-validated installation from a RegistryEntry.
type RegistryInstallOptions struct {
	RegistryURL       string
	TargetRoot        string
	DataDir           string
	HostVersion       string
	TrustedPublicKeys map[string]ed25519.PublicKey
	RequireSignature  bool
}

const (
	maxRegistryJSONBytes      = 2 << 20  // 2 MiB
	maxArchiveDownloadBytes   = 16 << 20 // 16 MiB
	maxArchiveSingleFileBytes = 8 << 20  // 8 MiB per extracted file
	maxArchiveFiles           = 256
	maxArchiveTotalBytes      = 32 << 20 // 32 MiB extracted total
)

// ErrPluginRevoked indicates a registry entry was marked revoked and cannot be installed.
var ErrPluginRevoked = errors.New("plugin install: package has been revoked by its registry")

var registryHTTPClient = &http.Client{
	Transport: pluginHTTPTransport,
	Timeout:   15 * time.Second,
}

func readAllStrictLimit(r io.Reader, limit int64, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d byte limit", label, limit)
	}
	return data, nil
}

type registryHTTPError int

func (e registryHTTPError) Error() string { return fmt.Sprintf("registry: HTTP %d", int(e)) }

// FetchRegistry downloads and parses a remote RegistryIndex JSON document.
func FetchRegistry(ctx context.Context, registryURL string) (*RegistryIndex, error) {
	body, err := registryDocument(ctx, registryURL, maxRegistryJSONBytes)
	if err != nil {
		return nil, err
	}
	return parseRegistryIndex(body)
}

// FetchGiteeMirrorIndex reads the same catalog from the official repository
// when the release download gateways are unavailable.
func FetchGiteeMirrorIndex(ctx context.Context) (*RegistryIndex, error) {
	b, err := registryDocument(ctx, "https://gitee.com/api/v5/repos/shuoqi628/cloudy-plugins/contents/index.json", 2*maxRegistryJSONBytes)
	if err != nil {
		return nil, err
	}
	var file struct{ Encoding, Content string }
	if json.Unmarshal(b, &file) != nil || file.Encoding != "base64" {
		return nil, errors.New("invalid catalog response")
	}
	body, err := base64.StdEncoding.DecodeString(file.Content)
	if err != nil || len(body) > maxRegistryJSONBytes {
		return nil, errors.New("invalid catalog content")
	}
	return parseRegistryIndex(body)
}

func registryDocument(ctx context.Context, u string, limit int64) ([]byte, error) {
	body, err := registryGet(ctx, u, limit)
	switch err {
	case registryHTTPError(502), registryHTTPError(503), registryHTTPError(504):
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(350 * time.Millisecond):
			return registryGet(ctx, u, limit)
		}
	}
	return body, err
}

func registryGet(ctx context.Context, registryURL string, limit int64) ([]byte, error) {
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
		return nil, registryHTTPError(resp.StatusCode)
	}
	return readAllStrictLimit(resp.Body, limit, "registry: index")
}
func parseRegistryIndex(body []byte) (*RegistryIndex, error) {
	var idx RegistryIndex
	trimmed := bytes.TrimSpace(body)
	if bytes.HasPrefix(trimmed, []byte("[")) {
		var entries []RegistryEntry
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, err
		}
		idx = RegistryIndex{
			SchemaVersion: 1,
			Name:          "Cloudy Plugins",
			Plugins:       entries,
		}
	} else {
		if err := json.Unmarshal(trimmed, &idx); err != nil {
			return nil, err
		}
	}
	if len(idx.Plugins) == 0 {
		return nil, errors.New("registry: empty plugin list")
	}
	return &idx, nil
}

// InstallFromURL downloads a plugin ZIP archive from archiveURL, verifies SHA-256
// when expectedSHA256 is non-empty, safely extracts and validates everything in staging
// before swapping into targetRoot/<manifest.ID>.
func InstallFromURL(ctx context.Context, archiveURL, expectedSHA256, targetRoot string) (Manifest, error) {
	m, _, err := installFromArchiveURL(ctx, archiveURL, expectedSHA256, installPackageOptions{
		TargetRoot:  targetRoot,
		HostVersion: CurrentHostVersion,
	})
	return m, err
}

// InstallRegistryEntry blocks revoked entries, downloads and validates everything in an
// isolated staging directory (archive safety, manifest, ID, version, apiVersion, host range)
// BEFORE touching any existing plugin installation, then atomically swaps and records provenance.
func InstallRegistryEntry(ctx context.Context, opts RegistryInstallOptions, entry RegistryEntry) (Manifest, error) {
	if entry.Revoked {
		if msg := strings.TrimSpace(entry.RevokedReason); msg != "" {
			return Manifest{}, fmt.Errorf("%w: %s", ErrPluginRevoked, msg)
		}
		return Manifest{}, ErrPluginRevoked
	}
	hostVer := strings.TrimSpace(opts.HostVersion)
	if hostVer == "" {
		hostVer = CurrentHostVersion
	}
	downloadURL := strings.TrimSpace(entry.DownloadURL)
	sigText := strings.TrimSpace(entry.UnverifiedSignature)
	trusted := opts.TrustedPublicKeys
	repoSlug := strings.TrimSpace(entry.Repo)
	if repoSlug == "" {
		repoSlug = strings.TrimSpace(entry.Repository)
	}
	var resolvedRepo string
	if downloadURL == "" && repoSlug != "" {
		var (
			rel *GitHubReleaseInfo
			err error
		)
		if owner, repo, ok := ParseGiteeRepo(repoSlug); ok {
			rel, err = ResolveGiteeLatestRelease(ctx, owner, repo)
			if err != nil {
				return Manifest{}, err
			}
			resolvedRepo = "gitee.com/" + owner + "/" + repo
		} else {
			owner, repo, ok := ParseGitHubRepo(repoSlug)
			if !ok {
				return Manifest{}, fmt.Errorf("plugin install: invalid repository %q", repoSlug)
			}
			rel, err = ResolveGitHubLatestRelease(ctx, owner, repo)
			if err != nil {
				return Manifest{}, err
			}
			resolvedRepo = owner + "/" + repo
		}
		downloadURL = rel.AssetURL
		if sigText == "" {
			sigText = rel.SigText
		}
		if trusted == nil {
			trusted = DefaultTrustedPublicKeys()
		}
	}
	if downloadURL == "" {
		return Manifest{}, errors.New("plugin install: downloadUrl or repo is required")
	}
	var prov *PluginProvenance
	if strings.TrimSpace(opts.DataDir) != "" {
		prov = &PluginProvenance{
			Origin:              OriginRemote,
			Basis:               ProvenanceBasisRegistryRecord,
			RegistryURL:         strings.TrimSpace(opts.RegistryURL),
			Repo:                resolvedRepo,
			DownloadURL:         downloadURL,
			InstalledAt:         time.Now().UTC().Format(time.RFC3339),
			UnverifiedSignature: sigText,
		}
	}
	m, _, err := installFromArchiveURL(ctx, downloadURL, entry.SHA256, installPackageOptions{
		TargetRoot:        opts.TargetRoot,
		DataDir:           opts.DataDir,
		HostVersion:       hostVer,
		ExpectedID:        strings.TrimSpace(entry.ID),
		ExpectedVersion:   strings.TrimSpace(entry.Version),
		ExpectedAPIVer:    strings.TrimSpace(entry.APIVersion),
		HostProvenanceIn:  prov,
		TrustedPublicKeys: trusted,
		RequireSignature:  opts.RequireSignature,
		SignatureText:     sigText,
	})
	return m, err
}

type installPackageOptions struct {
	TargetRoot        string
	DataDir           string
	HostVersion       string
	ExpectedID        string
	ExpectedVersion   string
	ExpectedAPIVer    string
	HostProvenanceIn  *PluginProvenance
	TrustedPublicKeys map[string]ed25519.PublicKey
	RequireSignature  bool
	SignatureText     string
}

func validateArchiveEntryPath(rawName string) (string, error) {
	if rawName == "" || strings.ContainsRune(rawName, 0) {
		return "", fmt.Errorf("plugin install: unsafe archive path %q", rawName)
	}
	if strings.HasPrefix(rawName, "/") || strings.HasPrefix(rawName, "\\") {
		return "", fmt.Errorf("plugin install: unsafe archive path %q", rawName)
	}
	if vol := filepath.VolumeName(rawName); vol != "" {
		return "", fmt.Errorf("plugin install: unsafe archive path %q", rawName)
	}
	slash := strings.ReplaceAll(rawName, "\\", "/")
	clean := filepath.Clean(filepath.FromSlash(slash))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("plugin install: unsafe archive path %q", rawName)
	}
	for _, seg := range strings.Split(filepath.ToSlash(clean), "/") {
		if seg == ".." || seg == "." || seg == "" {
			continue
		}
		if seg == provenanceFileName {
			return "", fmt.Errorf("plugin install: forbidden archive entry %q", rawName)
		}
	}
	return clean, nil
}

func installFromArchiveURL(ctx context.Context, archiveURL, expectedSHA256 string, opts installPackageOptions) (Manifest, string, error) {
	if strings.TrimSpace(opts.TargetRoot) == "" {
		return Manifest{}, "", errors.New("plugin install: targetRoot is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, archiveURL, nil)
	if err != nil {
		return Manifest{}, "", err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
	resp, err := registryHTTPClient.Do(req)
	if err != nil {
		return Manifest{}, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Manifest{}, "", fmt.Errorf("plugin install: HTTP %d", resp.StatusCode)
	}
	raw, err := readAllStrictLimit(resp.Body, maxArchiveDownloadBytes, "plugin install: archive")
	if err != nil {
		return Manifest{}, "", err
	}
	sum := sha256.Sum256(raw)
	actualSHA := hex.EncodeToString(sum[:])
	if expectedSHA256 != "" && !strings.EqualFold(actualSHA, strings.TrimSpace(expectedSHA256)) {
		return Manifest{}, "", errors.New("plugin install: sha256 verification failed")
	}
	sigText := strings.TrimSpace(opts.SignatureText)
	if opts.RequireSignature && sigText == "" {
		return Manifest{}, "", ErrSignatureRequired
	}
	if sigText != "" {
		sigStatus, signerID, sigErr := VerifyEd25519Signature(raw, sigText, opts.TrustedPublicKeys)
		if sigErr != nil || sigStatus == SignatureInvalid {
			if sigErr != nil {
				return Manifest{}, "", sigErr
			}
			return Manifest{}, "", ErrInvalidSignature
		}
		if opts.RequireSignature && sigStatus != SignatureVerified {
			return Manifest{}, "", ErrSignatureRequired
		}
		if opts.HostProvenanceIn != nil {
			opts.HostProvenanceIn.SignatureStatus = sigStatus
			opts.HostProvenanceIn.SignerID = signerID
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Manifest{}, "", fmt.Errorf("plugin install: invalid zip archive: %w", err)
	}
	if len(zr.File) > maxArchiveFiles {
		return Manifest{}, "", fmt.Errorf("plugin install: archive exceeds %d file limit", maxArchiveFiles)
	}

	stageDir, err := os.MkdirTemp("", "cloudy-plugin-install-*")
	if err != nil {
		return Manifest{}, "", err
	}
	defer os.RemoveAll(stageDir)

	seenPaths := make(map[string]bool, len(zr.File))
	var extractedTotal int64
	for _, f := range zr.File {
		clean, err := validateArchiveEntryPath(f.Name)
		if err != nil {
			return Manifest{}, "", err
		}
		normKey := strings.ToLower(filepath.ToSlash(clean))
		if seenPaths[normKey] {
			return Manifest{}, "", fmt.Errorf("plugin install: duplicate archive path %q", f.Name)
		}
		seenPaths[normKey] = true

		dst := filepath.Join(stageDir, clean)
		if rel, err := filepath.Rel(stageDir, dst); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return Manifest{}, "", fmt.Errorf("plugin install: unsafe archive path %q", f.Name)
		}

		mode := f.Mode()
		isDir := f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/")
		if isDir {
			if mode&os.ModeType != 0 && !mode.IsDir() {
				return Manifest{}, "", fmt.Errorf("plugin install: unsupported special file type %q", f.Name)
			}
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return Manifest{}, "", err
			}
			continue
		}
		// Reject symlinks, FIFOs, devices, sockets, and any non-regular file mode.
		if mode&os.ModeType != 0 && !mode.IsRegular() {
			return Manifest{}, "", fmt.Errorf("plugin install: forbidden non-regular file %q", f.Name)
		}
		if f.UncompressedSize64 > uint64(maxArchiveSingleFileBytes) {
			return Manifest{}, "", fmt.Errorf("plugin install: file %q exceeds %d MiB limit", f.Name, maxArchiveSingleFileBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return Manifest{}, "", err
		}
		rc, err := f.Open()
		if err != nil {
			return Manifest{}, "", err
		}
		data, rerr := readAllStrictLimit(rc, maxArchiveSingleFileBytes, "plugin install: file "+f.Name)
		rc.Close()
		if rerr != nil {
			return Manifest{}, "", rerr
		}
		if uint64(len(data)) != f.UncompressedSize64 {
			return Manifest{}, "", fmt.Errorf("plugin install: file %q size %d does not match zip metadata %d", f.Name, len(data), f.UncompressedSize64)
		}
		extractedTotal += int64(len(data))
		if extractedTotal > maxArchiveTotalBytes {
			return Manifest{}, "", fmt.Errorf("plugin install: extracted content exceeds %d MiB limit", maxArchiveTotalBytes>>20)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return Manifest{}, "", err
		}
	}

	hasDescriptor := func(root string) bool {
		if _, err := os.Stat(filepath.Join(root, "manifest.json")); err == nil {
			return true
		}
		_, err := os.Stat(filepath.Join(root, "plugin.json"))
		return err == nil
	}

	srcRoot := stageDir
	if !hasDescriptor(srcRoot) {
		// Handle single top-level directory inside zip.
		entries, err := os.ReadDir(stageDir)
		if err == nil && len(entries) == 1 && entries[0].IsDir() {
			cand := filepath.Join(stageDir, entries[0].Name())
			if hasDescriptor(cand) {
				srcRoot = cand
			}
		}
	}

	m, err := parseDirManifest(srcRoot)
	if err != nil {
		return Manifest{}, "", err
	}
	entryAbs := filepath.Clean(filepath.Join(srcRoot, filepath.FromSlash(strings.TrimSpace(m.Main))))
	if rel, err := filepath.Rel(srcRoot, entryAbs); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return Manifest{}, "", fmt.Errorf("plugin install: entry %q escapes plugin directory", m.Main)
	}
	if st, err := os.Stat(entryAbs); err != nil || !st.Mode().IsRegular() {
		return Manifest{}, "", fmt.Errorf("plugin install: missing or invalid main entry %q", m.Main)
	}
	if opts.HostVersion != "" {
		if err := CheckHostCompatibility(m, opts.HostVersion); err != nil {
			return Manifest{}, "", err
		}
	}
	if opts.ExpectedID != "" && opts.ExpectedID != m.ID {
		return Manifest{}, "", fmt.Errorf("plugin install: manifest id %q does not match registry id %q", m.ID, opts.ExpectedID)
	}
	if opts.ExpectedVersion != "" && opts.ExpectedVersion != m.Version {
		return Manifest{}, "", fmt.Errorf("plugin install: manifest version %q does not match registry version %q", m.Version, opts.ExpectedVersion)
	}
	if opts.ExpectedAPIVer != "" && opts.ExpectedAPIVer != m.APIVersion {
		return Manifest{}, "", fmt.Errorf("plugin install: manifest apiVersion %q does not match registry apiVersion %q", m.APIVersion, opts.ExpectedAPIVer)
	}

	if err := os.MkdirAll(opts.TargetRoot, 0o755); err != nil {
		return Manifest{}, "", err
	}
	stageTarget, err := os.MkdirTemp(opts.TargetRoot, ".staging-"+m.ID+"-*")
	if err != nil {
		return Manifest{}, "", err
	}
	defer os.RemoveAll(stageTarget)
	if err := copyDir(srcRoot, stageTarget); err != nil {
		return Manifest{}, "", err
	}

	finalDir := filepath.Join(opts.TargetRoot, m.ID)
	backupDir := filepath.Join(opts.TargetRoot, fmt.Sprintf(".backup-%s-%d", m.ID, time.Now().UnixNano()))
	hasBackup := false
	if _, statErr := os.Stat(finalDir); statErr == nil {
		if err := os.Rename(finalDir, backupDir); err != nil {
			return Manifest{}, "", fmt.Errorf("plugin install: stage existing install failed: %w", err)
		}
		hasBackup = true
	}

	rollback := func() {
		_ = os.RemoveAll(finalDir)
		if hasBackup {
			_ = os.Rename(backupDir, finalDir)
		}
	}

	if err := os.Rename(stageTarget, finalDir); err != nil {
		rollback()
		return Manifest{}, "", fmt.Errorf("plugin install: promote staged install failed: %w", err)
	}

	if opts.HostProvenanceIn != nil {
		prov := *opts.HostProvenanceIn
		prov.SHA256 = actualSHA
		prov.Version = m.Version
		if err := writeHostProvenance(opts.DataDir, m.ID, prov); err != nil {
			rollback()
			return Manifest{}, "", fmt.Errorf("plugin install: failed to persist provenance: %w", err)
		}
	}

	if hasBackup {
		_ = os.RemoveAll(backupDir)
	}
	return m, actualSHA, nil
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
