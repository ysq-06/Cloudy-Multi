package plugin

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestParseGiteeRepo(t *testing.T) {
	cases := []struct {
		in    string
		owner string
		repo  string
		ok    bool
	}{
		{"https://gitee.com/shuoqi628/cloudy-plugin-qq", "shuoqi628", "cloudy-plugin-qq", true},
		{"https://gitee.com/shuoqi628/cloudy-plugin-qq.git", "shuoqi628", "cloudy-plugin-qq", true},
		{"gitee.com/shuoqi628/cloudy-netease", "shuoqi628", "cloudy-netease", true},
		{"shuoqi628/cloudy-plugin-qq", "", "", false}, // bare owner/repo stays GitHub-default
		{"https://github.com/ysq-06/cloudy-plugin-qq", "", "", false},
		{"https://gitee.com/../evil", "", "", false},
	}
	for _, tc := range cases {
		owner, repo, ok := ParseGiteeRepo(tc.in)
		if ok != tc.ok || owner != tc.owner || repo != tc.repo {
			t.Fatalf("ParseGiteeRepo(%q) = (%q, %q, %v), want (%q, %q, %v)", tc.in, owner, repo, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestInstallRegistryEntryFromGiteeRepo(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkgZip, _ := buildTestPluginZip(t, map[string]string{
		"plugin.json": `{"id":"test.gitee.demo","name":"Gitee Demo","version":"1.0.1","main":"index.js"}`,
		"index.js":    `exports.onEnable = function() {};`,
	})
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, pkgZip))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/shuoqi628/demo-plugin/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v1.0.1",
				"assets": []map[string]string{
					// Put Gitee auto-generated source archive first to ensure real release asset wins.
					{"name": "v1.0.1.zip", "browser_download_url": srv.URL + "/archive/refs/tags/v1.0.1.zip"},
					{"name": "demo-plugin.zip", "browser_download_url": srv.URL + "/dl/demo-plugin.zip"},
					{"name": "cloudy.sig", "browser_download_url": srv.URL + "/dl/cloudy.sig"},
				},
			})
		case "/dl/demo-plugin.zip":
			_, _ = w.Write(pkgZip)
		case "/dl/cloudy.sig":
			_, _ = w.Write([]byte(sig))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevBase := giteeAPIBase
	giteeAPIBase = srv.URL
	t.Cleanup(func() { giteeAPIBase = prevBase })

	targetRoot := filepath.Join(t.TempDir(), "plugins")
	dataDir := filepath.Join(t.TempDir(), "data")
	trusted := map[string]ed25519.PublicKey{"shuoqi628": pub}

	m, err := InstallRegistryEntry(context.Background(), RegistryInstallOptions{
		RegistryURL:       srv.URL + "/index.json",
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       CurrentHostVersion,
		TrustedPublicKeys: trusted,
		RequireSignature:  true,
	}, RegistryEntry{
		ID:   "test.gitee.demo",
		Name: "Gitee Demo",
		Repo: "https://gitee.com/shuoqi628/demo-plugin",
	})
	if err != nil {
		t.Fatalf("InstallRegistryEntry gitee failed: %v", err)
	}
	if m.ID != "test.gitee.demo" || m.Version != "1.0.1" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	prov := resolveHostProvenance(dataDir, nil, m)
	if prov.SignatureStatus != SignatureVerified || prov.Repo != "gitee.com/shuoqi628/demo-plugin" {
		t.Fatalf("unexpected provenance: %+v", prov)
	}
}
