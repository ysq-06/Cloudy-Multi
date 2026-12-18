package plugin

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// From mygo.json, the same release key Cloudy trusts for its own updates.
var publicKey = "F3Su/2E+0t0xrBajRl0Ial0MP4+CxMihdafm/ujNAZg="

// originFile records in a plugin's folder where it was installed from.
const originFile = ".origin.json"

const proof = ".cloudy-proof"

func validSignature(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "cloudy.sig"))
	if err != nil {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "archive.zip"))
	return err == nil && ed25519.Verify(key, b, sig)
}

// Never trust a manifest flag. Check the installed files against the signed
// archive again on discovery, including any helpers the plugin can run.
func verified(dir string) bool {
	path := filepath.Join(dir, proof)
	if !validSignature(path) {
		return false
	}
	z, err := zip.OpenReader(filepath.Join(path, "archive.zip"))
	if err != nil {
		return false
	}
	defer z.Close()
	name, err := pluginRoot(z)
	if err != nil {
		return false
	}
	source, err := fs.Sub(z, name)
	if err != nil {
		return false
	}
	// Compare every signed file, including hidden scripts. Only extra metadata
	// in the installed tree may be ignored.
	disk := os.DirFS(dir)
	if err := fs.WalkDir(source, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		want, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		got, err := fs.ReadFile(disk, name)
		if err != nil {
			return err
		}
		if !bytes.Equal(want, got) {
			return errors.New("modified plugin")
		}
		return nil
	}); err != nil {
		return false
	}
	return fs.WalkDir(disk, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		base := e.Name()
		if name != "." && (strings.HasPrefix(base, ".") || base == "__pycache__" || strings.EqualFold(base, "Thumbs.db") || strings.EqualFold(base, "desktop.ini")) {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		_, err = fs.Stat(source, name)
		return err
	}) == nil
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func validRepo(repo string) bool {
	owner, name, _ := strings.Cut(repo, "/")
	return repoName.MatchString(repo) && !strings.Contains(repo, "..") && owner != "." && name != "."
}

// ParseInstallLink accepts only Cloudy installation links naming a single repository.
func ParseInstallLink(link string) (string, error) {
	raw, ok := strings.CutPrefix(link, "cloudy://install-plugin?repo=")
	repo, err := url.QueryUnescape(raw)
	if !ok || err != nil || !validRepo(repo) {
		return "", errors.New("invalid plugin link")
	}
	return repo, nil
}
