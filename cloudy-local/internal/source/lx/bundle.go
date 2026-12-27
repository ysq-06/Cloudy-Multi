package lx

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// SourceNetease and SourceQQ identify the two built-in official sources
	// inside the unified priority order.
	SourceNetease = "netease"
	SourceQQ      = "qq"
)

// Entry describes one imported or manually configured LX custom source.
type Entry struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	BaseURL         string   `json:"baseURL,omitempty"`
	APIKey          string   `json:"apiKey,omitempty"`
	Script          string   `json:"script,omitempty"`
	Platforms       []string `json:"platforms,omitempty"`
	Enabled         bool     `json:"enabled"`
	LastHealthOK    *bool    `json:"lastHealthOK,omitempty"`
	LastHealthLabel string   `json:"lastHealthLabel,omitempty"`
	UpdateURL       string   `json:"updateURL,omitempty"`
	Homepage        string   `json:"homepage,omitempty"`
	Version         string   `json:"version,omitempty"`
	UpdatedAt       string   `json:"updatedAt,omitempty"`
}

// NormalizePlatforms keeps recognized providers in a stable order.
func NormalizePlatforms(platforms []string) []string {
	var out []string
	for _, p := range platformCodes {
		for _, value := range platforms {
			if code, ok := mapSource(value); ok && code == p.code {
				out = append(out, p.id)
				break
			}
		}
	}
	return out
}

// SupportsPlatform reports whether a source with platforms classification
// supports source ("netease" or "qq"). Empty platforms means unchecked/unknown
// and remains eligible for backward compatibility.
func SupportsPlatform(platforms []string, source string) bool {
	norm := NormalizePlatforms(platforms)
	if len(norm) == 0 {
		return true
	}
	return slices.Contains(norm, source)
}

// ExportBundle is the portable JSON format used when batch exporting or
// re-importing LX sources together with the unified source priority order.
type ExportBundle struct {
	SourceQuality map[string]string `json:"sourceQuality,omitempty"`
	Version       int               `json:"version"`
	ExportedAt    string            `json:"exportedAt,omitempty"`
	SourceOrder   []string          `json:"sourceOrder"`
	LXSources     []Entry           `json:"lxSources"`
}

// NormalizeSourceOrder ensures order always contains "netease", "qq", and
// every non-empty Entry ID without duplicates, preserving existing order.
func NormalizeSourceOrder(order []string, entries []Entry) []string {
	return NormalizeSourceOrderWithExtras(order, entries, nil)
}

// NormalizeSourceOrderWithExtras behaves like NormalizeSourceOrder while also
// keeping and appending valid mounted plugin source IDs in extraIDs.
func NormalizeSourceOrderWithExtras(order []string, entries []Entry, extraIDs []string) []string {
	valid := map[string]bool{
		SourceNetease: true,
		SourceQQ:      true,
	}
	for _, e := range entries {
		if id := strings.TrimSpace(e.ID); id != "" {
			valid[id] = true
		}
	}
	for _, id := range extraIDs {
		if id = strings.TrimSpace(id); id != "" {
			valid[id] = true
		}
	}

	out := make([]string, 0, len(valid))
	seen := make(map[string]bool, len(valid))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || !valid[id] || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}

	for _, id := range order {
		add(id)
	}
	add(SourceNetease)
	add(SourceQQ)
	for _, e := range entries {
		add(e.ID)
	}
	for _, id := range extraIDs {
		add(id)
	}
	return out
}

// MarshalBundle encodes the unified source order and imported LX entries as
// formatted JSON.
func MarshalBundle(order []string, entries []Entry) ([]byte, error) {
	return MarshalBundleWithQuality(order, entries, nil)
}

// MarshalBundleWithQuality keeps custom defaults in the optional v1 extension.
func MarshalBundleWithQuality(order []string, entries []Entry, quality map[string]string) ([]byte, error) {
	cleaned := make([]Entry, 0, len(entries))
	for _, e := range entries {
		e.ID = strings.TrimSpace(e.ID)
		e.Name = strings.TrimSpace(e.Name)
		e.BaseURL = strings.TrimSpace(e.BaseURL)
		e.APIKey = strings.TrimSpace(e.APIKey)
		e.UpdateURL = strings.TrimSpace(e.UpdateURL)
		e.Homepage = strings.TrimSpace(e.Homepage)
		e.Version = strings.TrimSpace(e.Version)
		e.UpdatedAt = strings.TrimSpace(e.UpdatedAt)
		e.Platforms = NormalizePlatforms(e.Platforms)
		if e.ID == "" || (e.BaseURL == "" && strings.TrimSpace(e.Script) == "") {
			continue
		}
		cleaned = append(cleaned, e)
	}
	bundle := ExportBundle{
		SourceQuality: quality,
		Version:       1,
		ExportedAt:    time.Now().Format(time.RFC3339),
		SourceOrder:   NormalizeSourceOrder(order, cleaned),
		LXSources:     cleaned,
	}
	return json.MarshalIndent(bundle, "", "  ")
}

// ParseBundle decodes a batch-exported LX configuration JSON bundle.
func ParseBundle(data []byte) (ExportBundle, error) {
	var b ExportBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return ExportBundle{}, fmt.Errorf("解析批量导出配置失败：%w", err)
	}
	if len(b.LXSources) == 0 {
		return ExportBundle{}, errors.New("配置文件中没有有效的洛雪音源")
	}
	valid := make([]Entry, 0, len(b.LXSources))
	for i, e := range b.LXSources {
		e.ID = strings.TrimSpace(e.ID)
		e.Name = strings.TrimSpace(e.Name)
		e.BaseURL = strings.TrimSpace(e.BaseURL)
		e.APIKey = strings.TrimSpace(e.APIKey)
		e.UpdateURL = strings.TrimSpace(e.UpdateURL)
		e.Homepage = strings.TrimSpace(e.Homepage)
		e.Version = strings.TrimSpace(e.Version)
		e.UpdatedAt = strings.TrimSpace(e.UpdatedAt)
		e.Platforms = NormalizePlatforms(e.Platforms)
		hasHTTP := strings.HasPrefix(e.BaseURL, "http://") || strings.HasPrefix(e.BaseURL, "https://")
		if !hasHTTP && strings.TrimSpace(e.Script) == "" {
			continue
		}
		if e.ID == "" {
			e.ID = fmt.Sprintf("lx-import-%d", i+1)
		}
		if e.Name == "" {
			e.Name = e.ID
		}
		valid = append(valid, e)
	}
	if len(valid) == 0 {
		return ExportBundle{}, errors.New("配置文件中没有有效的 HTTP(S) 洛雪音源")
	}
	b.LXSources = valid
	b.SourceOrder = NormalizeSourceOrder(b.SourceOrder, valid)
	return b, nil
}
