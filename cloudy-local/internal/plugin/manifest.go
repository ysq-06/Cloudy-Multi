// Package plugin implements Cloudy Multi's extensible plugin runtime,
// declarative manifest/permission validation, isolated goja workers,
// disposable lifecycle management, and music provider adapters.
package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	// CurrentAPIVersion is the version of the host `cloudy` JS contract.
	CurrentAPIVersion = "1.3"
	// CurrentHostVersion is the host SemVer used when evaluating `engines.cloudy`.
	CurrentHostVersion = "1.16.2"
)

// Permission identifiers declared in manifest.json.
const (
	PermNetworkHTTP      = "network:http"
	PermSourceRegister   = "source:register"
	PermStorageLocal     = "storage:local"
	PermSecretsLocal     = "secrets:local"
	PermEventsSub        = "events:subscribe"
	PermPlayerRead       = "player:read"
	PermPlayerControl    = "player:control"
	PermLibraryRead      = "library:read"
	PermLibraryWrite     = "library:write"
	PermUINotify         = "ui:notify"
	PermUINavigate       = "ui:navigate"
	PermUICommands       = "ui:commands"
	PermCatalogRead      = "catalog:read"
	PermSettingsRead     = "settings:read"
	PermLyricsRegister   = "lyrics:register"
	PermImporterRegister = "importer:register"
	PermAuthRegister     = "auth:register"
	PermUIBackdrop       = "ui:backdrop"
	PermFSMediaRead      = "fs:media.read"
)

var validPermissions = map[string]bool{
	PermNetworkHTTP:      true,
	PermSourceRegister:   true,
	PermStorageLocal:     true,
	PermSecretsLocal:     true,
	PermEventsSub:        true,
	PermPlayerRead:       true,
	PermPlayerControl:    true,
	PermLibraryRead:      true,
	PermLibraryWrite:     true,
	PermUINotify:         true,
	PermUINavigate:       true,
	PermUICommands:       true,
	PermCatalogRead:      true,
	PermSettingsRead:     true,
	PermLyricsRegister:   true,
	PermImporterRegister: true,
	PermAuthRegister:     true,
	PermUIBackdrop:       true,
	PermFSMediaRead:      true,
}

func isSupportedAPIVersion(v string) bool {
	switch strings.TrimSpace(v) {
	case "1.0", "1.1", "1.2", "1.3":
		return true
	default:
		return false
	}
}

var idRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}[a-z0-9]$`)

// Engines specifies host compatibility requirements.
type Engines struct {
	Cloudy string `json:"cloudy,omitempty"`
}

// ConfigOption describes one dropdown option for a "select" ConfigField.
type ConfigOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ConfigField describes a user-editable configuration item declared by a plugin.
type ConfigField struct {
	Key         string         `json:"key"`
	Type        string         `json:"type"` // "boolean" | "string" | "number" | "select" | "secret" | "action" | "file"
	Label       string         `json:"label"`
	Description string         `json:"description,omitempty"`
	Placeholder string         `json:"placeholder,omitempty"`
	Button      string         `json:"button,omitempty"`
	Accept      []string       `json:"accept,omitempty"`
	Default     any            `json:"default,omitempty"`
	Options     []ConfigOption `json:"options,omitempty"`
}

// SourceContribution declares a music source contributed by the plugin.
type SourceContribution struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Detail       string   `json:"detail,omitempty"`
	Qualities    []string `json:"qualities,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// LyricContribution declares an external lyric provider contributed by the plugin.
type LyricContribution struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ImporterContribution declares a playlist/track URL importer contributed by the plugin.
type ImporterContribution struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Patterns []string `json:"patterns,omitempty"`
}

// BackdropContribution declares a custom home/now-playing backdrop scene contributed by the plugin.
type BackdropContribution struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Targets     []string `json:"targets,omitempty"` // "home" | "nowplaying"
}

// Contributions groups declarative extension points.
type Contributions struct {
	Sources   []SourceContribution   `json:"sources,omitempty"`
	Lyrics    []LyricContribution    `json:"lyrics,omitempty"`
	Importers []ImporterContribution `json:"importers,omitempty"`
	Backdrops []BackdropContribution `json:"backdrops,omitempty"`
}

// Manifest is the declarative descriptor (`manifest.json`) of a Cloudy plugin.
type Manifest struct {
	SchemaVersion    int           `json:"schemaVersion"`
	APIVersion       string        `json:"apiVersion"`
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Version          string        `json:"version"`
	Description      string        `json:"description,omitempty"`
	Author           string        `json:"author,omitempty"`
	License          string        `json:"license,omitempty"`
	Homepage         string        `json:"homepage,omitempty"`
	Kind             string        `json:"kind,omitempty"` // "official" | "community"
	Color            string        `json:"color,omitempty"`
	Engines          Engines       `json:"engines,omitempty"`
	Dependencies     []string      `json:"dependencies,omitempty"`
	Main             string        `json:"main"`
	CompatFormat     string        `json:"-"` // "" for native manifest.json, "mygo" for upstream plugin.json
	ActivationEvents []string      `json:"activationEvents,omitempty"`
	Permissions      []string      `json:"permissions,omitempty"`
	AllowedHosts     []string      `json:"allowedHosts,omitempty"`
	Contributes      Contributions `json:"contributes,omitempty"`
	ConfigSchema     []ConfigField `json:"configSchema,omitempty"`
}

var (
	ErrInvalidManifest = errors.New("plugin: invalid manifest")
	ErrIncompatible    = errors.New("plugin: incompatible host version")
)

// ParseManifest reads and validates manifest.json from disk.
func ParseManifest(path string) (Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if err := ValidateManifest(m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ValidateManifest checks required fields, ID safety, permissions, and entry path bounds.
func ValidateManifest(m Manifest) error {
	if m.SchemaVersion != 1 {
		return fmt.Errorf("%w: unsupported schemaVersion %d (expected 1)", ErrInvalidManifest, m.SchemaVersion)
	}
	if !isSupportedAPIVersion(m.APIVersion) {
		return fmt.Errorf("%w: unsupported apiVersion %q (expected 1.0, 1.1, 1.2 or 1.3)", ErrInvalidManifest, m.APIVersion)
	}
	if !idRegexp.MatchString(m.ID) {
		return fmt.Errorf("%w: invalid id %q", ErrInvalidManifest, m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidManifest)
	}
	if _, ok := parseSemVer(m.Version); !ok {
		return fmt.Errorf("%w: invalid semver version %q", ErrInvalidManifest, m.Version)
	}
	main := strings.TrimSpace(m.Main)
	if main == "" || filepath.IsAbs(main) || strings.Contains(main, "..") {
		return fmt.Errorf("%w: invalid main entry %q", ErrInvalidManifest, m.Main)
	}
	for _, perm := range m.Permissions {
		if !validPermissions[perm] {
			return fmt.Errorf("%w: unknown permission %q", ErrInvalidManifest, perm)
		}
	}
	seenSrc := make(map[string]bool)
	for _, src := range m.Contributes.Sources {
		if strings.TrimSpace(src.ID) == "" || strings.TrimSpace(src.Name) == "" {
			return fmt.Errorf("%w: source contribution missing id or name", ErrInvalidManifest)
		}
		if src.ID == "netease" || src.ID == "qq" {
			return fmt.Errorf("%w: source id %q conflicts with built-in catalog", ErrInvalidManifest, src.ID)
		}
		if seenSrc[src.ID] {
			return fmt.Errorf("%w: duplicate source id %q", ErrInvalidManifest, src.ID)
		}
		seenSrc[src.ID] = true
	}
	seenBd := make(map[string]bool)
	for _, bd := range m.Contributes.Backdrops {
		bdID := strings.TrimSpace(bd.ID)
		if bdID == "" || strings.TrimSpace(bd.Name) == "" {
			return fmt.Errorf("%w: backdrop contribution missing id or name", ErrInvalidManifest)
		}
		if seenBd[bdID] {
			return fmt.Errorf("%w: duplicate backdrop id %q", ErrInvalidManifest, bdID)
		}
		seenBd[bdID] = true
		for _, tgt := range bd.Targets {
			switch strings.ToLower(strings.TrimSpace(tgt)) {
			case "home", "nowplaying":
			default:
				return fmt.Errorf("%w: invalid backdrop target %q (expected home or nowplaying)", ErrInvalidManifest, tgt)
			}
		}
	}
	return nil
}

// CheckHostCompatibility returns ErrIncompatible if m.Engines.Cloudy is not satisfied by hostVersion.
func CheckHostCompatibility(m Manifest, hostVersion string) error {
	if strings.TrimSpace(m.Engines.Cloudy) == "" {
		return nil
	}
	ok, err := SatisfiesRange(hostVersion, m.Engines.Cloudy)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	if !ok {
		return fmt.Errorf("%w: host %s does not satisfy %q", ErrIncompatible, hostVersion, m.Engines.Cloudy)
	}
	return nil
}

func (m Manifest) HasPermission(perm string) bool {
	for _, p := range m.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}

// ActivationOnStartup reports whether the plugin should activate eagerly when loaded.
func (m Manifest) ActivationOnStartup() bool {
	if len(m.ActivationEvents) == 0 {
		return true
	}
	for _, ev := range m.ActivationEvents {
		if ev == "*" || ev == "onStartup" {
			return true
		}
	}
	return false
}

// MatchesActivation reports whether event should trigger lazy activation of this plugin.
func (m Manifest) MatchesActivation(event string) bool {
	for _, ev := range m.ActivationEvents {
		if ev == "*" || ev == event {
			return true
		}
	}
	return false
}

type semVer struct {
	major, minor, patch int
}

func parseSemVer(s string) (semVer, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return semVer{}, false
	}
	nums := [3]int{}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return semVer{}, false
		}
		nums[i] = n
	}
	return semVer{major: nums[0], minor: nums[1], patch: nums[2]}, true
}

func compareSemVer(a, b semVer) int {
	if a.major != b.major {
		if a.major < b.major {
			return -1
		}
		return 1
	}
	if a.minor != b.minor {
		if a.minor < b.minor {
			return -1
		}
		return 1
	}
	if a.patch != b.patch {
		if a.patch < b.patch {
			return -1
		}
		return 1
	}
	return 0
}

// SatisfiesRange evaluates space-separated SemVer comparator clauses (>=, <=, >, <, =, ^, ~, *).
func SatisfiesRange(versionStr, constraint string) (bool, error) {
	v, ok := parseSemVer(versionStr)
	if !ok {
		return false, fmt.Errorf("invalid host semver %q", versionStr)
	}
	constraint = strings.TrimSpace(constraint)
	if constraint == "" || constraint == "*" {
		return true, nil
	}
	// Support simple OR branches (`||`) containing AND clauses separated by spaces.
	orBranches := strings.Split(constraint, "||")
	for _, branch := range orBranches {
		clauses := strings.Fields(strings.TrimSpace(branch))
		if len(clauses) == 0 {
			continue
		}
		branchOK := true
		for _, cl := range clauses {
			match, err := matchClause(v, cl)
			if err != nil {
				return false, err
			}
			if !match {
				branchOK = false
				break
			}
		}
		if branchOK {
			return true, nil
		}
	}
	return false, nil
}

func matchClause(v semVer, clause string) (bool, error) {
	switch {
	case clause == "*":
		return true, nil
	case strings.HasPrefix(clause, ">="):
		target, ok := parseSemVer(clause[2:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		return compareSemVer(v, target) >= 0, nil
	case strings.HasPrefix(clause, "<="):
		target, ok := parseSemVer(clause[2:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		return compareSemVer(v, target) <= 0, nil
	case strings.HasPrefix(clause, ">"):
		target, ok := parseSemVer(clause[1:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		return compareSemVer(v, target) > 0, nil
	case strings.HasPrefix(clause, "<"):
		target, ok := parseSemVer(clause[1:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		return compareSemVer(v, target) < 0, nil
	case strings.HasPrefix(clause, "^"):
		target, ok := parseSemVer(clause[1:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		upper := semVer{major: target.major + 1}
		if target.major == 0 {
			upper = semVer{major: 0, minor: target.minor + 1}
		}
		return compareSemVer(v, target) >= 0 && compareSemVer(v, upper) < 0, nil
	case strings.HasPrefix(clause, "~"):
		target, ok := parseSemVer(clause[1:])
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		upper := semVer{major: target.major, minor: target.minor + 1}
		return compareSemVer(v, target) >= 0 && compareSemVer(v, upper) < 0, nil
	default:
		clean := strings.TrimPrefix(clause, "=")
		target, ok := parseSemVer(clean)
		if !ok {
			return false, fmt.Errorf("invalid range %q", clause)
		}
		return compareSemVer(v, target) == 0, nil
	}
}
