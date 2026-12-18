// Ported from egoist/mygo-music, internal/plugin/install.go (AGPL-3.0).
package plugin

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// maxArchive and maxUnpacked bound what an archive may take, for one that
	// isn't what it says not to fill the disk.
	maxArchive  = 256 << 20
	maxUnpacked = 512 << 20
	maxFiles    = 5000
)

// copyPlugin copies a plugin's folder to dir, as unzip unpacks one: within
// the same bounds, without links, and keeping programs executable. What's
// hidden stays behind, such as .git, and folders being installed, if dir is
// in it.
func copyPlugin(from, dir string) error {
	var files int
	var total int64
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		to := filepath.Join(dir, rel)
		if e.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("a link in the plugin: %s", filepath.ToSlash(rel))
		}
		if e.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !e.Type().IsRegular() {
			return nil
		}
		if files++; files > maxFiles {
			return errors.New("too many files")
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if info.Mode()&0o111 != 0 {
			perm = 0o755
		}
		n, err := copyFile(path, to, perm, int64(maxUnpacked)-total)
		if err != nil {
			return err
		}
		total += n
		return nil
	})
}

func copyFile(from, to string, perm os.FileMode, limit int64) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	return writeLimited(in, to, perm, limit)
}

// unzip unpacks an archive into dir, refusing anything that would land outside
// it. Links go too, as they could point anywhere. A file keeps being executable:
// a plugin's programs have to be.
func unzip(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > maxFiles {
		return errors.New("too many files")
	}
	var total int64
	for _, f := range z.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("a file outside the plugin: %s", f.Name)
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("a link in the plugin: %s", f.Name)
		}
		path := filepath.Join(dir, name)
		if mode.IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if mode&0o111 != 0 {
			perm = 0o755
		}
		left := int64(maxUnpacked) - total
		n, err := unpackFile(f, path, perm, left)
		if err != nil {
			return err
		}
		total += n
	}
	return nil
}

func unpackFile(f *zip.File, path string, perm os.FileMode, limit int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	return writeLimited(in, path, perm, limit)
}

func writeLimited(in io.Reader, path string, perm os.FileMode, limit int64) (int64, error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	// One byte over says it's too large, rather than cutting it short.
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, errors.New("plugin file exceeds size limit")
	}
	return n, out.Close()
}

// pluginRoot finds plugin.json: at the top, or in the one folder there.
func pluginRoot(dir fs.FS) (string, error) {
	if _, err := fs.Stat(dir, "plugin.json"); err == nil {
		return ".", nil
	}
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return "", err
	}
	var folders []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			folders = append(folders, e.Name())
		}
	}
	if len(folders) == 1 {
		root := folders[0]
		if _, err := fs.Stat(dir, root+"/plugin.json"); err == nil {
			return root, nil
		}
	}
	return "", errors.New("it has no plugin.json at its top: it isn't a plugin")
}

// IsNewer reports whether a repository's version is one to update to from what's
// installed. Tags that are version numbers compare as such, for a release taken
// back not to read as new. Anything else has no order: a commit is just the latest,
// so one that's different is new.
func IsNewer(latest, installed string) bool {
	if latest == installed {
		return false
	}
	a, okA := versionNumbers(latest)
	b, okB := versionNumbers(installed)
	if !okA || !okB {
		return true
	}
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// versionNumbers reads a tag such as v1.2.3, or 1.2. A tag with a label, such as
// 1.2.3-beta, isn't one: its order isn't only in its numbers.
func versionNumbers(tag string) ([]int, bool) {
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	numbers := make([]int, len(parts))
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		numbers[i] = n
	}
	return numbers, true
}
