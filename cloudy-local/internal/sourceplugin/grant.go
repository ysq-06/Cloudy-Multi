package plugin

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type processGrant struct {
	Programs []string `json:"programs"`
	Digest   string   `json:"digest"`
}

func (p *Plugin) checkGrant() {
	path := filepath.Join(p.data, "granted.json")
	var approved processGrant
	readJSON(path, &approved)
	if approved.Digest == "" {
		return
	}
	if slices.Equal(approved.Programs, p.manifest.Permissions.Process) {
		digest, err := p.processDigest()
		p.granted = err == nil && digest == approved.Digest
	}
	if !p.granted {
		os.Remove(path)
	}
}

// Include both the calling script and the programs the listener approved.
// A local replacement needs a fresh grant even for identical files.
func (p *Plugin) processDigest() (string, error) {
	h := sha256.New()
	fmt.Fprintf(h, "%q\n", p.localInstall)
	files := []string{filepath.Join(p.dir, p.manifest.Main)}
	for _, pattern := range p.manifest.Permissions.Process {
		if pattern == "*" {
			err := filepath.WalkDir(p.dir, func(path string, e fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if e.IsDir() && e.Name() == proof {
					return filepath.SkipDir
				}
				if e.Type().IsRegular() {
					files = append(files, path)
				}
				return nil
			})
			if err != nil {
				return "", err
			}
			continue
		}
		name := filepath.FromSlash(pattern)
		if !strings.ContainsAny(name, "/\\") {
			if resolved, err := exec.LookPath(name); err == nil {
				files = append(files, resolved)
			}
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(p.dir, name)
		}
		matches, err := filepath.Glob(name)
		if err != nil {
			return "", err
		}
		files = append(files, matches...)
	}
	slices.Sort(files)
	for _, path := range slices.Compact(files) {
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%q %d\n", path, info.Size())
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
