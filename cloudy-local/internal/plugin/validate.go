package plugin

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// AuditIssue describes a single validation error or warning found during static plugin auditing.
type AuditIssue struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// AuditReport summarizes static validation results for a plugin directory without executing JS.
type AuditReport struct {
	Dir         string           `json:"dir"`
	HostVersion string           `json:"hostVersion"`
	Manifest    *Manifest        `json:"manifest,omitempty"`
	Errors      []AuditIssue     `json:"errors,omitempty"`
	Warnings    []AuditIssue     `json:"warnings,omitempty"`
	Permissions []PermissionInfo `json:"permissions,omitempty"`
	FileCount   int              `json:"fileCount"`
	TotalBytes  int64            `json:"totalBytes"`
}

// Valid reports whether the audited plugin directory has zero blocking errors.
func (r AuditReport) Valid() bool {
	return len(r.Errors) == 0
}

// PackResult describes a reproducibly packaged plugin ZIP archive.
type PackResult struct {
	OutputPath string   `json:"outputPath"`
	SHA256     string   `json:"sha256"`
	Size       int64    `json:"size"`
	FileCount  int      `json:"fileCount"`
	Manifest   Manifest `json:"manifest"`
}

var validConfigFieldTypes = map[string]bool{
	"boolean": true,
	"string":  true,
	"number":  true,
	"select":  true,
	"secret":  true,
}

func isReservedSourceID(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "netease", "qq", "local":
		return true
	default:
		return false
	}
}

func shouldSkipPluginPackagePath(relSlash string) bool {
	if relSlash == "" || relSlash == "." {
		return true
	}
	parts := strings.Split(relSlash, "/")
	for _, p := range parts {
		switch p {
		case ".git", ".hg", ".svn", "node_modules", "__MACOSX", ".DS_Store", provenanceFileName:
			return true
		}
	}
	return false
}

// AuditPluginDir statically inspects manifest.json, permissions, allowedHosts,
// configSchema, activation events, entry point existence, and archive size bounds.
// It never evaluates or runs plugin JavaScript.
func AuditPluginDir(dir, hostVersion string) AuditReport {
	if strings.TrimSpace(hostVersion) == "" {
		hostVersion = CurrentHostVersion
	}
	report := AuditReport{
		Dir:         dir,
		HostVersion: hostVersion,
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		report.Errors = append(report.Errors, AuditIssue{Code: "INVALID_DIR", Message: err.Error()})
		return report
	}
	report.Dir = absDir
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		report.Errors = append(report.Errors, AuditIssue{Code: "MISSING_DIR", Message: fmt.Sprintf("plugin directory not accessible: %s", absDir)})
		return report
	}

	manifestPath := filepath.Join(absDir, "manifest.json")
	m, err := ParseManifest(manifestPath)
	if err != nil {
		report.Errors = append(report.Errors, AuditIssue{Code: "INVALID_MANIFEST", Field: "manifest.json", Message: err.Error()})
		return report
	}
	report.Manifest = &m
	report.Permissions = ManifestPermissions(m)

	if err := CheckHostCompatibility(m, hostVersion); err != nil {
		report.Errors = append(report.Errors, AuditIssue{Code: "INCOMPATIBLE_HOST", Field: "engines.cloudy", Message: err.Error()})
	}

	if strings.TrimSpace(m.Engines.Cloudy) == "" {
		report.Warnings = append(report.Warnings, AuditIssue{
			Code:    "MISSING_ENGINES_RANGE",
			Field:   "engines.cloudy",
			Message: "建议在 engines.cloudy 中明确兼容的宿主 SemVer 范围（例如 >=1.11.0 <2.0.0）",
		})
	}

	// Entry file bounds & existence.
	entryRel := filepath.FromSlash(strings.TrimSpace(m.Main))
	entryAbs := filepath.Clean(filepath.Join(absDir, entryRel))
	if rel, err := filepath.Rel(absDir, entryAbs); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		report.Errors = append(report.Errors, AuditIssue{Code: "ENTRY_OUT_OF_BOUNDS", Field: "main", Message: "入口文件超出插件目录边界"})
	} else if st, err := os.Stat(entryAbs); err != nil || st.IsDir() {
		report.Errors = append(report.Errors, AuditIssue{Code: "MISSING_ENTRY", Field: "main", Message: fmt.Sprintf("入口文件不存在: %s", m.Main)})
	}

	// Duplicate permissions and permission-specific checks.
	seenPerms := make(map[string]bool, len(m.Permissions))
	for _, perm := range m.Permissions {
		if seenPerms[perm] {
			report.Warnings = append(report.Warnings, AuditIssue{Code: "DUPLICATE_PERMISSION", Field: "permissions", Message: fmt.Sprintf("重复声明权限 %q", perm)})
		}
		seenPerms[perm] = true
	}

	if m.HasPermission(PermNetworkHTTP) {
		if len(m.AllowedHosts) == 0 {
			report.Errors = append(report.Errors, AuditIssue{
				Code:    "EMPTY_ALLOWED_HOSTS",
				Field:   "allowedHosts",
				Message: "声明 network:http 时必须在 allowedHosts 中列出允许访问的域名",
			})
		}
		for _, host := range m.AllowedHosts {
			h := strings.TrimSpace(host)
			if h == "" {
				report.Errors = append(report.Errors, AuditIssue{Code: "BLANK_ALLOWED_HOST", Field: "allowedHosts", Message: "allowedHosts 存在空条目"})
			} else if h == "*" {
				report.Warnings = append(report.Warnings, AuditIssue{
					Code:    "WILDCARD_ALL_HOSTS",
					Field:   "allowedHosts",
					Message: "allowedHosts 包含通配符 \"*\"，社区分发时建议收敛为精确域名或 *.domain.tld",
				})
			}
		}
	} else if len(m.AllowedHosts) > 0 {
		report.Warnings = append(report.Warnings, AuditIssue{
			Code:    "UNUSED_ALLOWED_HOSTS",
			Field:   "allowedHosts",
			Message: "声明了 allowedHosts 但未声明 network:http 权限",
		})
	}

	for _, src := range m.Contributes.Sources {
		if isReservedSourceID(src.ID) {
			report.Errors = append(report.Errors, AuditIssue{
				Code:    "RESERVED_SOURCE_ID",
				Field:   "contributes.sources",
				Message: fmt.Sprintf("音源 ID %q 为宿主保留标识", src.ID),
			})
		}
	}
	if len(m.Contributes.Sources) > 0 && !m.HasPermission(PermSourceRegister) {
		report.Warnings = append(report.Warnings, AuditIssue{
			Code:    "MISSING_SOURCE_PERMISSION",
			Field:   "permissions",
			Message: "contributes.sources 声明了音源，但 permissions 未包含 source:register",
		})
	}
	if len(m.Contributes.Lyrics) > 0 && !m.HasPermission(PermLyricsRegister) {
		report.Warnings = append(report.Warnings, AuditIssue{
			Code:    "MISSING_LYRICS_PERMISSION",
			Field:   "permissions",
			Message: "contributes.lyrics 声明了歌词源，但 permissions 未包含 lyrics:register",
		})
	}
	if len(m.Contributes.Importers) > 0 && !m.HasPermission(PermImporterRegister) {
		report.Warnings = append(report.Warnings, AuditIssue{
			Code:    "MISSING_IMPORTER_PERMISSION",
			Field:   "permissions",
			Message: "contributes.importers 声明了导入器，但 permissions 未包含 importer:register",
		})
	}

	for _, ev := range m.ActivationEvents {
		trimmed := strings.TrimSpace(ev)
		switch {
		case trimmed == "*", trimmed == "onStartup", trimmed == "onSearch", strings.HasPrefix(trimmed, "onSource:"):
		default:
			report.Warnings = append(report.Warnings, AuditIssue{
				Code:    "UNKNOWN_ACTIVATION_EVENT",
				Field:   "activationEvents",
				Message: fmt.Sprintf("未识别的激活事件 %q", ev),
			})
		}
	}

	seenCfg := make(map[string]bool, len(m.ConfigSchema))
	for _, field := range m.ConfigSchema {
		key := strings.TrimSpace(field.Key)
		if key == "" {
			report.Errors = append(report.Errors, AuditIssue{Code: "CONFIG_KEY_EMPTY", Field: "configSchema", Message: "configSchema 字段 key 不能为空"})
			continue
		}
		if seenCfg[key] {
			report.Errors = append(report.Errors, AuditIssue{Code: "CONFIG_KEY_DUPLICATE", Field: "configSchema", Message: fmt.Sprintf("configSchema 存在重复 key %q", key)})
		}
		seenCfg[key] = true
		if strings.TrimSpace(field.Label) == "" {
			report.Errors = append(report.Errors, AuditIssue{Code: "CONFIG_LABEL_EMPTY", Field: "configSchema." + key, Message: fmt.Sprintf("配置项 %q 缺少 label", key)})
		}
		if !validConfigFieldTypes[field.Type] {
			report.Errors = append(report.Errors, AuditIssue{Code: "CONFIG_TYPE_INVALID", Field: "configSchema." + key, Message: fmt.Sprintf("配置项 %q 的 type %q 不受支持", key, field.Type)})
		}
		if field.Type == "select" && len(field.Options) == 0 {
			report.Errors = append(report.Errors, AuditIssue{Code: "CONFIG_SELECT_EMPTY", Field: "configSchema." + key, Message: fmt.Sprintf("select 配置项 %q 缺少 options", key)})
		}
	}

	var fileCount int
	var totalBytes int64
	_ = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			report.Errors = append(report.Errors, AuditIssue{Code: "WALK_ERROR", Message: walkErr.Error()})
			return nil
		}
		if path == absDir {
			return nil
		}
		rel, err := filepath.Rel(absDir, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if shouldSkipPluginPackagePath(relSlash) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			report.Errors = append(report.Errors, AuditIssue{Code: "SYMLINK_FORBIDDEN", Field: relSlash, Message: fmt.Sprintf("禁止包含符号链接: %s", relSlash)})
			return nil
		}
		if d.IsDir() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		fileCount++
		totalBytes += st.Size()
		return nil
	})
	report.FileCount = fileCount
	report.TotalBytes = totalBytes
	if fileCount > maxArchiveFiles {
		report.Errors = append(report.Errors, AuditIssue{
			Code:    "TOO_MANY_FILES",
			Message: fmt.Sprintf("插件文件数量 (%d) 超过单包上限 %d", fileCount, maxArchiveFiles),
		})
	}
	if totalBytes > maxArchiveTotalBytes {
		report.Errors = append(report.Errors, AuditIssue{
			Code:    "PACKAGE_TOO_LARGE",
			Message: fmt.Sprintf("插件未压缩总大小 (%d bytes) 超过上限 %d MiB", totalBytes, maxArchiveTotalBytes>>20),
		})
	}
	return report
}

// PackPluginDir audits dir and creates a deterministic, reproducible ZIP archive at outZipPath,
// returning its SHA-256 digest and size for community RegistryIndex publishing.
func PackPluginDir(dir, outZipPath string) (PackResult, error) {
	report := AuditPluginDir(dir, CurrentHostVersion)
	if !report.Valid() {
		msgs := make([]string, 0, len(report.Errors))
		for _, e := range report.Errors {
			msgs = append(msgs, e.Message)
		}
		return PackResult{}, fmt.Errorf("plugin audit failed: %s", strings.Join(msgs, "; "))
	}
	absDir := report.Dir
	if strings.TrimSpace(outZipPath) == "" {
		outZipPath = filepath.Join(filepath.Dir(absDir), report.Manifest.ID+"-"+report.Manifest.Version+".zip")
	}
	absOut, err := filepath.Abs(outZipPath)
	if err != nil {
		return PackResult{}, err
	}

	var files []string
	err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == absDir {
			return nil
		}
		if path == absOut {
			return nil
		}
		rel, err := filepath.Rel(absDir, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if shouldSkipPluginPackagePath(relSlash) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			files = append(files, relSlash)
		}
		return nil
	})
	if err != nil {
		return PackResult{}, err
	}
	if len(files) == 0 {
		return PackResult{}, errors.New("plugin package has no files")
	}
	slices.Sort(files)

	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return PackResult{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(absOut), ".cloudy-pack-*.zip")
	if err != nil {
		return PackResult{}, err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, relSlash := range files {
		raw, err := os.ReadFile(filepath.Join(absDir, filepath.FromSlash(relSlash)))
		if err != nil {
			_ = zw.Close()
			_ = tmp.Close()
			return PackResult{}, err
		}
		hdr := &zip.FileHeader{
			Name:     relSlash,
			Method:   zip.Deflate,
			Modified: fixedTime,
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = tmp.Close()
			return PackResult{}, err
		}
		if _, err := w.Write(raw); err != nil {
			_ = zw.Close()
			_ = tmp.Close()
			return PackResult{}, err
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return PackResult{}, err
	}
	if err := tmp.Close(); err != nil {
		return PackResult{}, err
	}

	zipBytes, err := os.ReadFile(tmpPath)
	if err != nil {
		return PackResult{}, err
	}
	if int64(len(zipBytes)) > 16<<20 {
		return PackResult{}, errors.New("compressed plugin archive exceeds 16 MiB limit")
	}
	_ = os.Remove(absOut)
	if err := os.Rename(tmpPath, absOut); err != nil {
		return PackResult{}, err
	}
	cleanupTmp = false

	sum := sha256.Sum256(zipBytes)
	return PackResult{
		OutputPath: absOut,
		SHA256:     hex.EncodeToString(sum[:]),
		Size:       int64(len(zipBytes)),
		FileCount:  len(files),
		Manifest:   *report.Manifest,
	}, nil
}
