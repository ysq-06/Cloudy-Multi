package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
	plugin "netease-music-mygo/internal/sourceplugin"
	"netease-music-mygo/internal/testmusic"
)

func TestV12ManagerDoesNotHijackReservedNetEase(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	m := a.ensureV12Manager()
	pluginsDir := m.PluginsDir()
	neDir := filepath.Join(pluginsDir, "netease")
	if err := os.MkdirAll(neDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{
		"id": "netease",
		"name": "Fake NetEase",
		"version": "0.1.2",
		"main": "index.js",
		"playback": "stream"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`export async function search(){return {tracks:[]};}`), 0o644); err != nil {
		t.Fatal(err)
	}

	prev, prevErr := sources.Of(accountRef(""))
	sentinel := &accountStandIn{Source: testmusic.Source{ID: accountSource}}
	sources.Set(sentinel)
	t.Cleanup(func() {
		m.UnloadAll()
		if prevErr == nil && prev != nil {
			sources.Set(prev)
		} else {
			sources.Remove(accountSource)
		}
	})

	if err := m.ScanAndLoad(); err != nil {
		t.Fatalf("ScanAndLoad: %v", err)
	}
	got, err := sources.Of(accountRef(""))
	if err != nil || got != sentinel {
		t.Fatalf("v12 manager overwrote reserved netease source: got=%T err=%v", got, err)
	}
}

func TestMarketInstallNetEaseRoutesToOfficialChannel(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.plugins.dir = filepath.Join(t.TempDir(), "installed")
	a.plugins.data = filepath.Join(t.TempDir(), "data")
	a.plugins.installed = map[string]*plugin.Plugin{}
	a.ensureV12Manager()

	called := make(chan string, 1)
	oldFetch := fetchOfficialNetEasePlugin
	fetchOfficialNetEasePlugin = func(dir string) (*plugin.Pending, error) {
		called <- dir
		return nil, errors.New("stub fetch")
	}
	t.Cleanup(func() { fetchOfficialNetEasePlugin = oldFetch })

	a.installV12RegistryEntry(v12RegistryItem{
		RegistryURL: "https://example.invalid/index.json",
		Entry:       v12plugin.RegistryEntry{ID: "netease", Name: "网易云音乐", Version: "0.1.2"},
	})
	select {
	case dir := <-called:
		if dir != a.plugins.dir {
			t.Fatalf("fetch dir = %q, want %q", dir, a.plugins.dir)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected market install of netease to route through official sourceplugin channel")
	}
	if _, err := os.Stat(filepath.Join(a.v12PluginsDir(), "netease")); !os.IsNotExist(err) {
		t.Fatalf("v12-plugins/netease should not be created: %v", err)
	}
}

func TestFormatNetEaseLoginErr(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		hasQR bool
		want  string
	}{
		{"unsupported", music.ErrUnsupported, false, "不支持扫码登录"},
		{"noSource", music.ErrNoSource, false, "尚未就绪"},
		{"canceled", context.Canceled, false, "已取消或被中断"},
		{"aborted", errors.New("This operation was aborted"), false, "已取消或被中断"},
		{"timeout", context.DeadlineExceeded, false, "超时"},
		{"proxy", errors.New("proxyconnect tcp: connection refused"), false, "网络或代理设置"},
		{"sanitized", errors.New("https://music.163.com/api/login?codekey=SECRET"), false, "无法获取二维码：https://music.163.com/api/login"},
		{"afterQR", errors.New("二维码已过期"), true, "二维码已过期"},
	}
	for _, tc := range tests {
		got := formatNetEaseLoginErr(tc.err, tc.hasQR)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want substring %q", tc.name, got, tc.want)
		}
		if strings.Contains(got, "SECRET") {
			t.Errorf("%s: leaked query secret in %q", tc.name, got)
		}
		if tc.hasQR && strings.HasPrefix(got, "无法获取二维码：") {
			t.Errorf("%s: unexpected pre-QR prefix in %q", tc.name, got)
		}
	}
}

type blockingSignInSource struct {
	accountStandIn
	mu       sync.Mutex
	started  chan struct{}
	canceled chan struct{}
	calls    int
}

func (b *blockingSignInSource) SignIn(ctx context.Context, _ func(music.SignInPrompt)) (*music.Account, error) {
	b.mu.Lock()
	b.calls++
	first := b.calls == 1
	b.mu.Unlock()
	if first {
		close(b.started)
	}
	<-ctx.Done()
	if first {
		close(b.canceled)
	}
	return nil, ctx.Err()
}

func TestOpenLoginCancelsPreviousImmediately(t *testing.T) {
	a := newTestApp()
	prev, prevErr := sources.Of(accountRef(""))
	stub := &blockingSignInSource{
		accountStandIn: accountStandIn{Source: testmusic.Source{ID: accountSource}},
		started:        make(chan struct{}),
		canceled:       make(chan struct{}),
	}
	sources.Set(stub)
	t.Cleanup(func() {
		a.cancelLogin()
		if prevErr == nil && prev != nil {
			sources.Set(prev)
		} else {
			sources.Remove(accountSource)
		}
	})

	a.openLogin()
	select {
	case <-stub.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first SignIn did not start")
	}

	// Reopening immediately cancels the first login without waiting 2s for watchLogin.
	a.openLogin()
	select {
	case <-stub.canceled:
	case <-time.After(300 * time.Millisecond):
		t.Fatal("previous SignIn context was not canceled immediately")
	}
}
