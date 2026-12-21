package plugin

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LocalInstallOptions configures safe installation of a local manifest.json plugin
// from either a directory or a ZIP archive.
type LocalInstallOptions struct {
	TargetRoot  string
	DataDir     string
	HostVersion string
}

const (
	// Allow local companion codec packs (e.g. trimmed LGPL ffmpeg.exe) while keeping strict bounds.
	maxLocalArchiveDownloadBytes   = 32 << 20 // 32 MiB zip
	maxLocalArchiveSingleFileBytes = 24 << 20 // 24 MiB single file
)

func fileExistsRegular(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// DetectLocalManifest reports whether sourcePath is a local directory or ZIP archive
// containing a standard Cloudy Multi `manifest.json` package (either at root or inside
// a single top-level directory). Directories/archives with a root `plugin.json` are
// treated as upstream sourceplugin packages and return false.
func DetectLocalManifest(sourcePath string) (bool, error) {
	clean := filepath.Clean(strings.TrimSpace(sourcePath))
	if clean == "" {
		return false, errors.New("plugin detect: empty path")
	}
	st, err := os.Stat(clean)
	if err != nil {
		return false, err
	}
	if st.IsDir() {
		if fileExistsRegular(filepath.Join(clean, "plugin.json")) && !fileExistsRegular(filepath.Join(clean, "manifest.json")) {
			return false, nil
		}
		if fileExistsRegular(filepath.Join(clean, "manifest.json")) {
			return true, nil
		}
		entries, err := os.ReadDir(clean)
		if err != nil {
			return false, err
		}
		var subDirs []string
		for _, ent := range entries {
			if ent.Name() == ".git" {
				continue
			}
			if ent.IsDir() {
				subDirs = append(subDirs, filepath.Join(clean, ent.Name()))
			}
		}
		if len(subDirs) == 1 && fileExistsRegular(filepath.Join(subDirs[0], "manifest.json")) && !fileExistsRegular(filepath.Join(subDirs[0], "plugin.json")) {
			return true, nil
		}
		return false, nil
	}
	if !st.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(clean), ".zip") {
		return false, nil
	}
	zr, err := zip.OpenReader(clean)
	if err != nil {
		return false, err
	}
	defer zr.Close()
	if len(zr.File) > maxArchiveFiles {
		return false, fmt.Errorf("plugin detect: archive exceeds %d file limit", maxArchiveFiles)
	}
	var (
		hasRootManifest bool
		hasRootPlugin   bool
		topDirs         = make(map[string]bool)
		nestedManifests = make(map[string]bool)
		nestedPlugins   = make(map[string]bool)
		hasRootFile     bool
	)
	for _, f := range zr.File {
		norm := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(f.Name)), "./")
		if norm == "" || strings.HasSuffix(norm, "/") {
			if parts := strings.Split(strings.TrimSuffix(norm, "/"), "/"); len(parts) >= 1 && parts[0] != "" {
				topDirs[parts[0]] = true
			}
			continue
		}
		parts := strings.Split(norm, "/")
		switch len(parts) {
		case 1:
			hasRootFile = true
			switch strings.ToLower(parts[0]) {
			case "manifest.json":
				hasRootManifest = true
			case "plugin.json":
				hasRootPlugin = true
			}
		case 2:
			topDirs[parts[0]] = true
			switch strings.ToLower(parts[1]) {
			case "manifest.json":
				nestedManifests[parts[0]] = true
			case "plugin.json":
				nestedPlugins[parts[0]] = true
			}
		default:
			topDirs[parts[0]] = true
		}
	}
	if hasRootManifest {
		return true, nil
	}
	if hasRootPlugin {
		return false, nil
	}
	if !hasRootFile && len(topDirs) == 1 {
		for dir := range topDirs {
			if nestedManifests[dir] && !nestedPlugins[dir] {
				return true, nil
			}
		}
	}
	return false, nil
}

func copyLocalDirSafe(src, dst string) error {
	var fileCount int
	var totalBytes int64
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		base := filepath.Base(path)
		if info.IsDir() && base == ".git" {
			return filepath.SkipDir
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("plugin install: forbidden symlink %q", rel)
		}
		cleanRel, err := validateArchiveEntryPath(rel)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, cleanRel)
		if r, err := filepath.Rel(dst, target); err != nil || strings.HasPrefix(r, "..") || filepath.IsAbs(r) {
			return fmt.Errorf("plugin install: unsafe path %q", rel)
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("plugin install: forbidden non-regular file %q", rel)
		}
		fileCount++
		if fileCount > maxArchiveFiles {
			return fmt.Errorf("plugin install: directory exceeds %d file limit", maxArchiveFiles)
		}
		if info.Size() > maxLocalArchiveSingleFileBytes {
			return fmt.Errorf("plugin install: file %q exceeds %d MiB limit", rel, maxLocalArchiveSingleFileBytes>>20)
		}
		totalBytes += info.Size()
		if totalBytes > maxArchiveTotalBytes {
			return fmt.Errorf("plugin install: total content exceeds %d MiB limit", maxArchiveTotalBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func extractLocalZipSafe(zipPath, dstDir string) error {
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := readAllStrictLimit(f, maxLocalArchiveDownloadBytes, "plugin install: archive")
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fmt.Errorf("plugin install: invalid zip archive: %w", err)
	}
	if len(zr.File) > maxArchiveFiles {
		return fmt.Errorf("plugin install: archive exceeds %d file limit", maxArchiveFiles)
	}
	seenPaths := make(map[string]bool, len(zr.File))
	var extractedTotal int64
	for _, zf := range zr.File {
		clean, err := validateArchiveEntryPath(zf.Name)
		if err != nil {
			return err
		}
		normKey := strings.ToLower(filepath.ToSlash(clean))
		if seenPaths[normKey] {
			return fmt.Errorf("plugin install: duplicate archive path %q", zf.Name)
		}
		seenPaths[normKey] = true
		dst := filepath.Join(dstDir, clean)
		if rel, err := filepath.Rel(dstDir, dst); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("plugin install: unsafe archive path %q", zf.Name)
		}
		mode := zf.Mode()
		isDir := zf.FileInfo().IsDir() || strings.HasSuffix(zf.Name, "/")
		if isDir {
			if mode&os.ModeType != 0 && !mode.IsDir() {
				return fmt.Errorf("plugin install: unsupported special file type %q", zf.Name)
			}
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if mode&os.ModeType != 0 && !mode.IsRegular() {
			return fmt.Errorf("plugin install: forbidden non-regular file %q", zf.Name)
		}
		if zf.UncompressedSize64 > uint64(maxLocalArchiveSingleFileBytes) {
			return fmt.Errorf("plugin install: file %q exceeds %d MiB limit", zf.Name, maxLocalArchiveSingleFileBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		data, rerr := readAllStrictLimit(rc, maxLocalArchiveSingleFileBytes, "plugin install: file "+zf.Name)
		rc.Close()
		if rerr != nil {
			return rerr
		}
		if uint64(len(data)) != zf.UncompressedSize64 {
			return fmt.Errorf("plugin install: file %q size %d does not match zip metadata %d", zf.Name, len(data), zf.UncompressedSize64)
		}
		extractedTotal += int64(len(data))
		if extractedTotal > maxArchiveTotalBytes {
			return fmt.Errorf("plugin install: extracted content exceeds %d MiB limit", maxArchiveTotalBytes>>20)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// InstallLocalPackage validates and atomically installs a local manifest.json plugin
// (directory or ZIP archive, supporting a single nested top-level folder) into TargetRoot.
func InstallLocalPackage(sourcePath string, opts LocalInstallOptions) (Manifest, error) {
	if strings.TrimSpace(opts.TargetRoot) == "" {
		return Manifest{}, errors.New("plugin install: targetRoot is required")
	}
	hostVer := strings.TrimSpace(opts.HostVersion)
	if hostVer == "" {
		hostVer = CurrentHostVersion
	}
	cleanSrc := filepath.Clean(strings.TrimSpace(sourcePath))
	st, err := os.Stat(cleanSrc)
	if err != nil {
		return Manifest{}, err
	}

	stageDir, err := os.MkdirTemp("", "cloudy-local-plugin-*")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(stageDir)

	if st.IsDir() {
		if err := copyLocalDirSafe(cleanSrc, stageDir); err != nil {
			return Manifest{}, err
		}
	} else if st.Mode().IsRegular() && strings.EqualFold(filepath.Ext(cleanSrc), ".zip") {
		if err := extractLocalZipSafe(cleanSrc, stageDir); err != nil {
			return Manifest{}, err
		}
	} else {
		return Manifest{}, fmt.Errorf("plugin install: unsupported local package %q", sourcePath)
	}

	srcRoot := stageDir
	if !fileExistsRegular(filepath.Join(srcRoot, "manifest.json")) {
		entries, err := os.ReadDir(stageDir)
		if err == nil && len(entries) == 1 && entries[0].IsDir() {
			cand := filepath.Join(stageDir, entries[0].Name())
			if fileExistsRegular(filepath.Join(cand, "manifest.json")) {
				srcRoot = cand
			}
		}
	}

	m, err := ParseManifest(filepath.Join(srcRoot, "manifest.json"))
	if err != nil {
		return Manifest{}, err
	}
	entryAbs := filepath.Clean(filepath.Join(srcRoot, filepath.FromSlash(strings.TrimSpace(m.Main))))
	if rel, err := filepath.Rel(srcRoot, entryAbs); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return Manifest{}, fmt.Errorf("plugin install: entry %q escapes plugin directory", m.Main)
	}
	if est, err := os.Stat(entryAbs); err != nil || !est.Mode().IsRegular() {
		return Manifest{}, fmt.Errorf("plugin install: missing or invalid main entry %q", m.Main)
	}
	if err := CheckHostCompatibility(m, hostVer); err != nil {
		return Manifest{}, err
	}

	if err := os.MkdirAll(opts.TargetRoot, 0o755); err != nil {
		return Manifest{}, err
	}
	stageTarget, err := os.MkdirTemp(opts.TargetRoot, ".staging-"+m.ID+"-*")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(stageTarget)
	if err := copyDir(srcRoot, stageTarget); err != nil {
		return Manifest{}, err
	}

	finalDir := filepath.Join(opts.TargetRoot, m.ID)
	backupDir := filepath.Join(opts.TargetRoot, fmt.Sprintf(".backup-%s-%d", m.ID, time.Now().UnixNano()))
	hasBackup := false
	if _, statErr := os.Stat(finalDir); statErr == nil {
		if err := os.Rename(finalDir, backupDir); err != nil {
			return Manifest{}, fmt.Errorf("plugin install: stage existing install failed: %w", err)
		}
		hasBackup = true
	}

	if err := os.Rename(stageTarget, finalDir); err != nil {
		_ = os.RemoveAll(finalDir)
		if hasBackup {
			_ = os.Rename(backupDir, finalDir)
		}
		return Manifest{}, fmt.Errorf("plugin install: promote staged install failed: %w", err)
	}

	if hasBackup {
		_ = os.RemoveAll(backupDir)
	}
	if strings.TrimSpace(opts.DataDir) != "" {
		_ = removeHostProvenance(opts.DataDir, m.ID)
	}
	return m, nil
}
