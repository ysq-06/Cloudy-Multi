// Package plugins embeds Cloudy's official plugins so they can be materialized
// into the user's standard plugins directory and loaded exclusively through the
// public plugin Manager (zero host backdoors).
package plugins

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed official/multisource
var officialFS embed.FS

// EnsureOfficialPlugins writes or refreshes bundled official plugins inside
// pluginsDir so they are discovered by plugin.Manager's regular directory scan.
func EnsureOfficialPlugins(pluginsDir string) error {
	if pluginsDir == "" {
		return nil
	}
	return fs.WalkDir(officialFS, "official", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "official" {
			return nil
		}
		rel, err := filepath.Rel("official", p)
		if err != nil {
			return err
		}
		// Map "official/multisource/..." -> "<pluginsDir>/cloudy.official.multisource/..."
		parts := filepath.SplitList(rel)
		_ = parts
		cleanRel := filepath.FromSlash(p[len("official/"):])
		if len(cleanRel) >= len("multisource") && cleanRel[:len("multisource")] == "multisource" {
			cleanRel = "cloudy.official.multisource" + cleanRel[len("multisource"):]
		}
		dst := filepath.Join(pluginsDir, cleanRel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := officialFS.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
}
