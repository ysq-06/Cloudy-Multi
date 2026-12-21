package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	githubAPIBase    = "https://api.github.com"
	giteeAPIBase     = "https://gitee.com/api/v5"
	githubSegmentReg = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// GitHubReleaseInfo describes the resolved archive and optional signature sidecar
// from a GitHub repository's latest release.
type GitHubReleaseInfo struct {
	Tag       string
	AssetURL  string
	AssetName string
	SigURL    string
	SigText   string
	HTMLURL   string
}

type githubReleaseAPIResponse struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	ZipballURL string `json:"zipball_url"`
	Assets     []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// ParseGitHubRepo parses "owner/repo", "github.com/owner/repo", or "https://github.com/owner/repo(.git)".
func ParseGitHubRepo(spec string) (owner, repo string, ok bool) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", "", false
	}
	if strings.HasPrefix(strings.ToLower(s), "https://") || strings.HasPrefix(strings.ToLower(s), "http://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", "", false
		}
		if !strings.EqualFold(u.Hostname(), "github.com") {
			return "", "", false
		}
		s = strings.Trim(u.Path, "/")
	} else {
		s = strings.Trim(s, "/")
		if strings.HasPrefix(strings.ToLower(s), "github.com/") {
			s = s[len("github.com/"):]
		}
	}

	s = strings.TrimSuffix(s, ".git")
	parts := strings.Split(s, "/")
	if len(parts) < 2 {
		return "", "", false
	}
	owner = strings.TrimSpace(parts[0])
	repo = strings.TrimSpace(parts[1])
	if !isValidGitHubSegment(owner) || !isValidGitHubSegment(repo) {
		return "", "", false
	}
	return owner, repo, true
}

func isValidGitHubSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "..") {
		return false
	}
	return githubSegmentReg.MatchString(seg)
}

// ResolveGitHubLatestRelease queries the GitHub Releases API for owner/repo's latest release,
// selecting a ZIP asset (or zipball fallback) and reading any accompanying `cloudy.sig` sidecar.
func ResolveGitHubLatestRelease(ctx context.Context, owner, repo string) (*GitHubReleaseInfo, error) {
	if !isValidGitHubSegment(owner) || !isValidGitHubSegment(repo) {
		return nil, fmt.Errorf("plugin github: invalid repository %q/%q", owner, repo)
	}
	endpoint := strings.TrimRight(githubAPIBase, "/") + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
	resp, err := registryHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugin github: releases/latest HTTP %d", resp.StatusCode)
	}
	body, err := readAllStrictLimit(resp.Body, maxRegistryJSONBytes, "plugin github: release json")
	if err != nil {
		return nil, err
	}
	var rel githubReleaseAPIResponse
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("plugin github: decode release: %w", err)
	}

	preferredZip := strings.ToLower(repo + ".zip")
	var assetURL, assetName, sigURL string
	for _, a := range rel.Assets {
		nameLower := strings.ToLower(strings.TrimSpace(a.Name))
		dl := strings.TrimSpace(a.BrowserDownloadURL)
		if dl == "" {
			continue
		}
		if nameLower == "cloudy.sig" {
			sigURL = dl
			continue
		}
		if strings.HasSuffix(nameLower, ".zip") {
			if assetURL == "" || nameLower == preferredZip {
				assetURL = dl
				assetName = a.Name
			}
		}
	}
	if assetURL == "" {
		assetURL = strings.TrimSpace(rel.ZipballURL)
		assetName = repo + "-zipball.zip"
	}
	if assetURL == "" {
		return nil, errors.New("plugin github: no zip archive found in latest release")
	}

	info := &GitHubReleaseInfo{
		Tag:       strings.TrimSpace(rel.TagName),
		AssetURL:  assetURL,
		AssetName: assetName,
		SigURL:    sigURL,
		HTMLURL:   strings.TrimSpace(rel.HTMLURL),
	}
	if sigURL != "" {
		sigReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sigURL, nil)
		if err == nil {
			sigReq.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
			sigResp, err := registryHTTPClient.Do(sigReq)
			if err == nil {
				func() {
					defer sigResp.Body.Close()
					if sigResp.StatusCode == http.StatusOK {
						if sigBytes, rerr := readAllStrictLimit(sigResp.Body, 4<<10, "plugin github: cloudy.sig"); rerr == nil {
							info.SigText = strings.TrimSpace(string(sigBytes))
						}
					}
				}()
			}
		}
	}
	return info, nil
}

// InstallFromGitHubRepo resolves the latest release of repoSpec ("owner/repo" or URL),
// verifies any `cloudy.sig` sidecar against trusted Ed25519 keys, and installs into opts.TargetRoot.
func InstallFromGitHubRepo(ctx context.Context, repoSpec string, opts RegistryInstallOptions) (Manifest, error) {
	owner, repo, ok := ParseGitHubRepo(repoSpec)
	if !ok {
		return Manifest{}, fmt.Errorf("plugin github: invalid repository %q", repoSpec)
	}
	rel, err := ResolveGitHubLatestRelease(ctx, owner, repo)
	if err != nil {
		return Manifest{}, err
	}
	hostVer := strings.TrimSpace(opts.HostVersion)
	if hostVer == "" {
		hostVer = CurrentHostVersion
	}
	trusted := opts.TrustedPublicKeys
	if trusted == nil {
		trusted = DefaultTrustedPublicKeys()
	}
	var prov *PluginProvenance
	if strings.TrimSpace(opts.DataDir) != "" {
		prov = &PluginProvenance{
			Origin:              OriginRemote,
			Basis:               ProvenanceBasisRegistryRecord,
			RegistryURL:         "github:" + owner + "/" + repo,
			Repo:                owner + "/" + repo,
			DownloadURL:         rel.AssetURL,
			InstalledAt:         time.Now().UTC().Format(time.RFC3339),
			UnverifiedSignature: rel.SigText,
		}
	}
	m, _, err := installFromArchiveURL(ctx, rel.AssetURL, "", installPackageOptions{
		TargetRoot:        opts.TargetRoot,
		DataDir:           opts.DataDir,
		HostVersion:       hostVer,
		HostProvenanceIn:  prov,
		TrustedPublicKeys: trusted,
		RequireSignature:  opts.RequireSignature,
		SignatureText:     rel.SigText,
	})
	return m, err
}

// ParseGiteeRepo parses "gitee.com/owner/repo" or "https://gitee.com/owner/repo(.git)".
func ParseGiteeRepo(spec string) (owner, repo string, ok bool) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", "", false
	}
	if strings.HasPrefix(strings.ToLower(s), "https://") || strings.HasPrefix(strings.ToLower(s), "http://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", "", false
		}
		if !strings.EqualFold(u.Hostname(), "gitee.com") {
			return "", "", false
		}
		s = strings.Trim(u.Path, "/")
	} else {
		s = strings.Trim(s, "/")
		if !strings.HasPrefix(strings.ToLower(s), "gitee.com/") {
			return "", "", false
		}
		s = s[len("gitee.com/"):]
	}

	s = strings.TrimSuffix(s, ".git")
	parts := strings.Split(s, "/")
	if len(parts) < 2 {
		return "", "", false
	}
	owner = strings.TrimSpace(parts[0])
	repo = strings.TrimSpace(parts[1])
	if !isValidGitHubSegment(owner) || !isValidGitHubSegment(repo) {
		return "", "", false
	}
	return owner, repo, true
}

// ResolveGiteeLatestRelease queries Gitee Releases API v5 for owner/repo's latest release,
// preferring an uploaded ZIP asset (and avoiding Gitee's auto-attached source archive when
// a real release asset exists), plus any accompanying `cloudy.sig` sidecar.
func ResolveGiteeLatestRelease(ctx context.Context, owner, repo string) (*GitHubReleaseInfo, error) {
	if !isValidGitHubSegment(owner) || !isValidGitHubSegment(repo) {
		return nil, fmt.Errorf("plugin gitee: invalid repository %q/%q", owner, repo)
	}
	endpoint := strings.TrimRight(giteeAPIBase, "/") + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
	resp, err := registryHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("plugin gitee: releases/latest HTTP %d", resp.StatusCode)
	}
	body, err := readAllStrictLimit(resp.Body, maxRegistryJSONBytes, "plugin gitee: release json")
	if err != nil {
		return nil, err
	}
	var rel githubReleaseAPIResponse
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("plugin gitee: decode release: %w", err)
	}

	preferredZip := strings.ToLower(repo + ".zip")
	var assetURL, assetName, fallbackArchiveURL, fallbackArchiveName, sigURL string
	for _, a := range rel.Assets {
		nameLower := strings.ToLower(strings.TrimSpace(a.Name))
		dl := strings.TrimSpace(a.BrowserDownloadURL)
		if dl == "" {
			continue
		}
		if nameLower == "cloudy.sig" {
			sigURL = dl
			continue
		}
		if strings.HasSuffix(nameLower, ".zip") {
			if strings.Contains(strings.ToLower(dl), "/archive/refs/tags/") {
				if fallbackArchiveURL == "" {
					fallbackArchiveURL = dl
					fallbackArchiveName = a.Name
				}
				continue
			}
			if assetURL == "" || nameLower == preferredZip {
				assetURL = dl
				assetName = a.Name
			}
		}
	}
	if assetURL == "" {
		assetURL = fallbackArchiveURL
		assetName = fallbackArchiveName
	}
	if assetURL == "" {
		return nil, errors.New("plugin gitee: no zip archive found in latest release")
	}

	info := &GitHubReleaseInfo{
		Tag:       strings.TrimSpace(rel.TagName),
		AssetURL:  assetURL,
		AssetName: assetName,
		SigURL:    sigURL,
		HTMLURL:   strings.TrimSpace(rel.HTMLURL),
	}
	if sigURL != "" {
		sigReq, err := http.NewRequestWithContext(ctx, http.MethodGet, sigURL, nil)
		if err == nil {
			sigReq.Header.Set("User-Agent", "Cloudy-Multi-PluginRegistry/1.0")
			sigResp, err := registryHTTPClient.Do(sigReq)
			if err == nil {
				func() {
					defer sigResp.Body.Close()
					if sigResp.StatusCode == http.StatusOK {
						if sigBytes, rerr := readAllStrictLimit(sigResp.Body, 4<<10, "plugin gitee: cloudy.sig"); rerr == nil {
							info.SigText = strings.TrimSpace(string(sigBytes))
						}
					}
				}()
			}
		}
	}
	return info, nil
}
