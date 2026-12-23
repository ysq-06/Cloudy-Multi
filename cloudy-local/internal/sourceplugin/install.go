// Ported from egoist/mygo-music, internal/plugin/install.go (AGPL-3.0).
package plugin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// Plugins install from GitHub: a repository's latest release, as the zip it
// offers for this platform, or for all, or else its source; without a release,
// the latest commit of its default branch. plugin.json is at the root of what
// that holds, or of its one folder, as GitHub's own archives have it. They
// install from this machine too, from a plugin's folder or a zip of one.

// Origin is where a plugin was installed from.
type Origin struct {
	Repo         string `json:"repo"`          // owner/repo
	Version      string `json:"version"`       // from the manifest
	Tag          string `json:"tag,omitempty"` // release tag or commit
	LocalInstall string `json:"localInstall,omitempty"`
}

// Release is what a repository offers to install.
type Release struct {
	Repo    string
	Version string // the tag, or the commit
	url     string // of the archive
	sig     string
	digest  string
	// signed is set on a release found without the API, which alone gives a
	// digest: it installs only with Cloudy's signature on it.
	signed bool
}

// Pending is a plugin downloaded and checked, waiting for the listener to say
// whether to install it.
type Pending struct {
	Release
	Official bool
	Size     int64 // total bytes of the unpacked plugin, excluding proof
	// Path is the folder or zip it came from, for one from this machine, which
	// has no Repo.
	Path     string
	Manifest Manifest
	root     string // where it unpacked
	tmp      string // the folder to remove with it
}

// ErrNoRepo says there's no such public repository.
var ErrNoRepo = errors.New("no such public repository on GitHub")

// ErrLimited says GitHub's API answers this address no more for now: without
// an account it takes 60 requests an hour from one, which a proxy's or a
// company's listeners share (#640).
var ErrLimited = errors.New("GitHub says to slow down; try again in a while")

const (
	githubAPI = "https://api.github.com"
	giteeAPI  = "https://gitee.com/api/v5"
)

var (
	installClient = &http.Client{Timeout: 10 * time.Minute}
	giteeMirrors  atomic.Pointer[map[string]string]
)

// SetGiteeMirrors configures fallback Gitee repositories (github "owner/repo" -> gitee "owner/repo")
// used when GitHub release metadata lookups fail due to network/TLS errors.
func SetGiteeMirrors(m map[string]string) {
	if len(m) == 0 {
		giteeMirrors.Store(nil)
		return
	}
	copied := make(map[string]string, len(m))
	for k, v := range m {
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			copied[k] = v
		}
	}
	giteeMirrors.Store(&copied)
}

func giteeMirrorFor(repo string) string {
	p := giteeMirrors.Load()
	if p == nil || *p == nil {
		return ""
	}
	return (*p)[strings.ToLower(strings.TrimSpace(repo))]
}

// ParseRepo reads a repository as the listener may write it: owner/repo, or its
// address on GitHub, as copied from the browser on any of its pages, such as
// github.com/owner/repo/tree/main, or to clone it.
func ParseRepo(in string) (string, error) {
	s := strings.TrimSpace(in)
	if rest, ok := cutPrefixFold(s, "git@github.com:"); ok {
		s = rest
	} else {
		if rest, ok := cutPrefixFold(s, "https://"); ok {
			s = rest
		} else if rest, ok := cutPrefixFold(s, "http://"); ok {
			s = rest
		}
		if rest, ok := cutPrefixFold(s, "www."); ok {
			s = rest
		}
		if rest, ok := cutPrefixFold(s, "github.com/"); ok {
			// A page of the repository's: its first two parts name it.
			rest, _, _ = strings.Cut(rest, "#")
			rest, _, _ = strings.Cut(rest, "?")
			if parts := strings.SplitN(rest, "/", 3); len(parts) == 3 {
				rest = parts[0] + "/" + parts[1]
			}
			s = rest
		}
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	if !validRepo(s) {
		return "", fmt.Errorf("not a GitHub repository: %s", strings.TrimSpace(in))
	}
	return s, nil
}

// cutPrefixFold is strings.CutPrefix, ignoring case.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}

var mirrors atomic.Pointer[[]string]

// SetMirrors sets the download prefixes at startup, in fallback order.
func SetMirrors(prefixes ...string) { mirrors.Store(&prefixes) }

// Metadata selects both the code and its digest. Never let a mirror supply it.
func githubGet(path string, out any) (int, error) {
	client := *installClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := client.Get(githubAPI + path)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
	case http.StatusNotFound:
		return res.StatusCode, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		return res.StatusCode, ErrLimited
	}
	return res.StatusCode, fmt.Errorf("GitHub answered %s", res.Status)
}

// Latest finds what a repository offers now.
func Latest(repo string) (*Release, error) {
	var err error
	repo, err = ParseRepo(repo)
	if err != nil {
		return nil, err
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Zip    string `json:"zipball_url"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	status, err := githubGet("/repos/"+repo+"/releases/latest", &rel)
	if errors.Is(err, ErrLimited) {
		if r := latestSigned(repo); r != nil {
			return r, nil
		}
	}
	if err != nil {
		if gm := giteeMirrorFor(repo); gm != "" {
			if r, gerr := giteeLatest(repo, gm); gerr == nil {
				return r, nil
			}
		}
		return nil, err
	}
	if status == http.StatusOK {
		r := &Release{Repo: repo, Version: rel.Tag, url: rel.Zip}
		names := make([]string, len(rel.Assets))
		for i, a := range rel.Assets {
			names[i] = a.Name
			if a.Name == "cloudy.sig" {
				r.sig = a.URL
			}
		}
		if at := pickAsset(names, runtime.GOOS, runtime.GOARCH); at >= 0 {
			asset := rel.Assets[at]
			r.url, r.digest = asset.URL, asset.Digest
		}
		if !githubAsset(r.url) || r.sig != "" && !githubAsset(r.sig) {
			return nil, errors.New("invalid GitHub release asset URL")
		}
		return r, nil
	}
	// No release: the latest commit of its default branch.
	var commit struct {
		SHA string `json:"sha"`
	}
	status, err = githubGet("/repos/"+repo+"/commits/HEAD", &commit)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || commit.SHA == "" {
		return nil, ErrNoRepo
	}
	return &Release{Repo: repo, Version: commit.SHA[:min(len(commit.SHA), 12)], url: githubAPI + "/repos/" + repo + "/zipball/" + commit.SHA}, nil
}

// latestSigned finds a repository's latest release from its pages, which have
// no such limit as the API: where releases/latest leads names the tag. Without
// the API's list, only a release signed by Cloudy is taken, its zip named for
// the repository and the tag as cloudy-netease's are; nil for any other.
func latestSigned(repo string) *Release {
	client := *installClient
	client.Timeout = 20 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	head := func(address string) (*http.Response, bool) {
		res, err := client.Head(address)
		if err != nil {
			return nil, false
		}
		res.Body.Close()
		return res, res.StatusCode == http.StatusFound
	}
	res, ok := head("https://github.com/" + repo + "/releases/latest")
	if !ok {
		return nil
	}
	_, tag, ok := strings.Cut(res.Header.Get("Location"), "/releases/tag/")
	if !ok || !releaseTag.MatchString(tag) {
		return nil
	}
	_, name, _ := strings.Cut(repo, "/")
	files := "https://github.com/" + repo + "/releases/download/" + tag + "/"
	r := &Release{Repo: repo, Version: tag, url: files + name + "-" + tag + ".zip", sig: files + "cloudy.sig", signed: true}
	// A file that is there leads on to where it is kept.
	for _, address := range []string{r.url, r.sig} {
		if _, ok := head(address); !ok {
			return nil
		}
	}
	return r
}

// releaseTag is a tag that can go into an address as it is.
var releaseTag = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// pickAsset chooses the zip for a platform: the one named for it, or else one
// named for none. A release of zips for other platforms alone has none to offer,
// and -1 leaves its source.
func pickAsset(names []string, goos, goarch string) int {
	platforms := []string{"darwin", "linux", "windows"}
	general := -1
	for i, name := range names {
		n := strings.ToLower(name)
		if !strings.HasSuffix(n, ".zip") {
			continue
		}
		if strings.Contains(n, goos) && strings.Contains(n, goarch) {
			return i
		}
		other := false
		for _, p := range platforms {
			other = other || strings.Contains(n, p)
		}
		if !other && general < 0 {
			general = i
		}
	}
	return general
}

// Fetch downloads and unpacks what a repository offers now into dir, the plugins'
// folder, without installing it, and checks it's a plugin that compiles. Nothing
// of it runs. Discard or Install it next.
func Fetch(repo, dir string) (*Pending, error) {
	rel, err := Latest(repo)
	if err != nil {
		return nil, err
	}
	return FetchRelease(rel, dir)
}

// FetchRelease is Fetch of a release Latest found already, without asking GitHub
// again what there is.
func FetchRelease(rel *Release, dir string) (*Pending, error) {
	return pending(dir, func(tmp string) (*Pending, error) { return fetchInto(rel, tmp) })
}

// pending makes a plugin waiting to be installed, in a folder of its own in dir
// that goes with it if that fails. The folder is in the same one as the
// plugins, for moving it in place to be one step, and its dot leaves it out of
// Discover, if the app quits with it here.
func pending(dir string, into func(tmp string) (*Pending, error)) (*Pending, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), ".installing-") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		// A failed rollback may have left the only copy of the old plugin here.
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
			if _, err := os.Stat(filepath.Join(path, "replaced")); os.IsNotExist(err) {
				os.RemoveAll(path)
			}
		}
	}
	tmp, err := os.MkdirTemp(dir, ".installing-")
	if err != nil {
		return nil, err
	}
	p, err := into(tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	return p, nil
}

func fetchInto(rel *Release, tmp string) (*Pending, error) {
	archive := filepath.Join(tmp, "archive.zip")
	if err := fetchFile(rel.url, archive, maxArchive, rel.digest, rel.signed); err != nil {
		return nil, err
	}
	unpacked := filepath.Join(tmp, "unpacked")
	if err := unzip(archive, unpacked); err != nil {
		return nil, fmt.Errorf("unpacking %s: %w", rel.Repo, err)
	}
	p := &Pending{Release: *rel}
	if rel.sig != "" {
		if err := fetchFile(rel.sig, filepath.Join(tmp, "cloudy.sig"), 1024, "", true); err == nil {
			p.Official = validSignature(tmp)
		}
	}
	if rel.signed && !p.Official {
		return nil, errors.New("the plugin's signature could not be checked")
	}
	return checked(unpacked, tmp, rel.Repo, p)
}

// checked finds the plugin in what was unpacked, and fills in p with it if it's
// one that compiles, with a name that can be a folder's. Nothing of it runs.
func checked(unpacked, tmp, from string, p *Pending) (*Pending, error) {
	name, err := pluginRoot(os.DirFS(unpacked))
	root := filepath.Join(unpacked, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", from, err)
	}
	for _, reserved := range []string{originFile, proof} {
		if _, err := os.Stat(filepath.Join(root, reserved)); err == nil {
			return nil, fmt.Errorf("reserved plugin file %s", reserved)
		}
	}
	loaded, err := load(root, filepath.Join(tmp, "data"), p.Official, Host{})
	if err != nil {
		return nil, err
	}
	if err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			p.Size += info.Size()
		}
		return err
	}); err != nil {
		return nil, err
	}
	if p.Official {
		dest := filepath.Join(root, proof)
		if err := os.Mkdir(dest, 0700); err != nil {
			return nil, err
		}
		for _, name := range []string{"archive.zip", "cloudy.sig"} {
			if err := os.Rename(filepath.Join(tmp, name), filepath.Join(dest, name)); err != nil {
				return nil, err
			}
		}
	}
	if p.Version == "" {
		p.Version = loaded.manifest.Version
	}
	p.Manifest, p.root, p.tmp = loaded.manifest, root, tmp
	return p, nil
}

// Open copies a plugin from this machine, its folder or a zip of one, into dir,
// the plugins' folder, without installing it, and checks it as Fetch does. Its
// version is what plugin.json says.
func Open(path, dir string) (*Pending, error) {
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		u, err := url.Parse(path)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, errors.New("expected an HTTPS plugin URL")
		}
		return FetchRelease(&Release{Repo: path, url: path, sig: u.JoinPath("../cloudy.sig").String()}, dir)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	return pending(dir, func(tmp string) (*Pending, error) {
		unpacked := filepath.Join(tmp, "unpacked")
		p := &Pending{Path: path}
		if info.IsDir() {
			err = copyPlugin(path, unpacked)
		} else {
			archive := filepath.Join(tmp, "archive.zip")
			if _, err = copyFile(path, archive, 0600, maxArchive); err != nil {
				return nil, err
			}
			err = unzip(archive, unpacked)
			if _, e := copyFile(filepath.Join(filepath.Dir(path), "cloudy.sig"), filepath.Join(tmp, "cloudy.sig"), 0600, 1024); e == nil {
				p.Official = validSignature(tmp)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return checked(unpacked, tmp, name, p)
	})
}

func giteeAsset(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	return u.Host == "gitee.com"
}

func giteeLatest(githubRepo, giteeRepo string) (*Release, error) {
	client := *installClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "gitee.com" || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := client.Get(giteeAPI + "/repos/" + giteeRepo + "/releases/latest")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gitee answered %s", res.Status)
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil {
		return nil, err
	}
	r := &Release{Repo: githubRepo, Version: rel.Tag}
	names := make([]string, len(rel.Assets))
	for i, a := range rel.Assets {
		names[i] = a.Name
		if a.Name == "cloudy.sig" {
			r.sig = a.URL
		}
	}
	if at := pickAsset(names, runtime.GOOS, runtime.GOARCH); at >= 0 {
		r.url = rel.Assets[at].URL
	}
	if r.url == "" || !giteeAsset(r.url) || (r.sig != "" && !giteeAsset(r.sig)) {
		return nil, errors.New("invalid Gitee release asset URL")
	}
	return r, nil
}

func githubAsset(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "github.com", "api.github.com", "codeload.github.com", "objects.githubusercontent.com":
		return true
	}
	return false
}

func fetchFile(address, path string, limit int64, digest string, signed bool) error {
	err := downloadFile(address, path, limit, digest)
	if err == nil || !githubAsset(address) {
		return err
	}
	// Without an API digest we cannot authenticate a mirrored archive, unless
	// it must be signed. Signatures, and what they sign, can travel through
	// mirrors since we verify them ourselves.
	if !signed && !strings.HasPrefix(digest, "sha256:") {
		return err
	}
	var prefixes []string
	if v := mirrors.Load(); v != nil {
		prefixes = *v
	}
	for _, prefix := range prefixes {
		err = downloadFile(prefix+address, path, limit, digest)
		if err == nil {
			break
		}
	}
	return err
}

func downloadFile(address, path string, limit int64, digest string) error {
	client := *installClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := client.Get(address)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading the plugin: %s", res.Status)
	}
	var body io.Reader = res.Body
	sum := sha256.New()
	if digest != "" {
		body = io.TeeReader(body, sum)
	}
	if _, err := writeLimited(body, path, 0600, limit); err != nil {
		return err
	}
	if digest != "" && !strings.EqualFold(digest, fmt.Sprintf("sha256:%x", sum.Sum(nil))) {
		return errors.New("plugin download digest mismatch")
	}
	return nil
}

// Discard forgets a plugin that won't be installed.
func (p *Pending) Discard() { os.RemoveAll(p.tmp) }

// Check lets the app reject a replacement before stopping the old plugin.
func (p *Pending) Check(dir string) error {
	target := filepath.Join(dir, p.Manifest.ID)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	var installed Manifest
	readJSON(filepath.Join(target, "plugin.json"), &installed)
	_, oldOK := versionNumbers(installed.Version)
	_, newOK := versionNumbers(p.Manifest.Version)
	if oldOK && newOK && IsNewer(installed.Version, p.Manifest.Version) {
		return fmt.Errorf("cannot downgrade %s from %s to %s", p.Manifest.ID, installed.Version, p.Manifest.Version)
	}
	var was Origin
	readJSON(filepath.Join(target, originFile), &was)
	if was.Repo != p.Repo {
		return fmt.Errorf("a plugin called %s is already installed", p.Manifest.ID)
	}

	return nil
}

// Close the old plugin before Install so its helpers release their files.
// Install puts the plugin in the plugins' folder dir, in place of the one it
// replaces, if any, whose data stays. A plugin of that name from elsewhere stays
// too: the new one can't take its name, and what it signed in to. One from this
// machine is from nowhere, as one dropped in is, and replaces only such.
func (p *Pending) Install(dir string) error {
	cleanup := true
	defer func() {
		if cleanup {
			p.Discard()
		}
	}()
	if err := p.Check(dir); err != nil {
		return err
	}
	target := filepath.Join(dir, p.Manifest.ID)
	origin := Origin{Repo: p.Repo, Version: p.Manifest.Version, Tag: p.Version}
	if p.Repo == "" {
		// A local replacement has no repository to vouch for continuity.
		// Invalidate the old grant on next load even for identical files.
		origin.LocalInstall = rand.Text()
		origin.Tag = ""
	}
	b, err := json.Marshal(origin)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(p.root, originFile), b, 0644); err != nil {
		return err
	}
	// Out of the way, then in, so that what fails leaves the one there.
	old := filepath.Join(p.tmp, "replaced")
	hadOne := false
	if err := os.Rename(target, old); err == nil {
		hadOne = true
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(p.root, target); err != nil {
		if hadOne {
			if restore := os.Rename(old, target); restore != nil {
				cleanup = false
				return errors.Join(err, fmt.Errorf("previous version left in %s: %w", old, restore))
			}
		}
		return err
	}
	return nil
}

// StopAndWait releases helper executables before a Windows replacement.
func (p *Plugin) StopAndWait() {
	p.Close()
	p.starting.Lock()
	p.starting.Unlock()
	p.shutdown.Wait()
}

// Remove takes a plugin's folder away once it has stopped, with trash, which moves
// it to the Trash, or deletes it only for a nil callback, as on a system with none.
// Its data stays, for it to find if it's installed again.
func (p *Plugin) Remove(trash func(path string) error) error {
	p.StopAndWait()
	if trash != nil {
		return trash(p.dir)
	}
	return os.RemoveAll(p.dir)
}

// Dir is the plugin's folder.
func (p *Plugin) Dir() string { return p.dir }

// Origin is where the plugin was installed from, or nil if it was just dropped in.
func (p *Plugin) Origin() *Origin {
	var o Origin
	readJSON(filepath.Join(p.dir, originFile), &o)
	if o.Repo == "" {
		return nil
	}
	return &o
}

// Reloaded reads the plugin in the same place again, as it's been updated. This
// one stops.
func (p *Plugin) Reloaded(dataDir string) (*Plugin, error) {
	next, err := Load(p.dir, dataDir, p.host)
	if err != nil {
		return p, err
	}
	p.Close()
	return next, nil
}

// CheckUpdate returns nil when the installed release is current.
func (p *Plugin) CheckUpdate() (*Release, error) {
	o := p.Origin()
	if o == nil || strings.Contains(o.Repo, ":") {
		return nil, nil
	}
	rel, err := Latest(o.Repo)
	if err != nil {
		return nil, err
	}
	if !IsNewer(rel.Version, o.Tag) {
		return nil, nil
	}
	return rel, nil
}
