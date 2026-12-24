package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	sourceplugin "netease-music-mygo/internal/sourceplugin"
)

func TestBuildQQSignInMethods(t *testing.T) {
	in := []sourceplugin.SignInMethod{
		{ID: "wechat", Label: "微信扫码"},
		{ID: "web", Label: "网页登录"},
	}
	got := buildQQSignInMethods(in)
	if len(got) != 3 || got[0].ID != "qq" || got[0].Label != "QQ 扫码" || got[1].ID != "wechat" || got[2].ID != "web" {
		t.Fatalf("unexpected methods: %+v", got)
	}
	again := buildQQSignInMethods(got)
	if len(again) != 3 {
		t.Fatalf("expected no duplicate qq method, got %+v", again)
	}
}

func TestQQUnifiedLoginShowsThreeMethods(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	dir := t.TempDir()
	manifest := `{"id":"qq","name":"QQ 音乐","version":"1.1.0","cloudy":{"api":1,"color":"#1db954","signInMethods":[{"id":"wechat","label":"微信扫码"},{"id":"web","label":"网页登录"}]}}`
	script := `export const account = () => null; export const signIn = () => new Promise(() => {}); export const signOut = () => null;`
	for name, content := range map[string]string{"plugin.json": manifest, "index.js": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	withSources(t)
	p, err := sourceplugin.Load(dir, t.TempDir(), sourceplugin.Host{Sources: sources})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a.plugins.installed = map[string]*sourceplugin.Plugin{"qq": p}

	stubQQScan(t)
	a.openQQUnifiedLogin("qq", true)
	t.Cleanup(func() {
		a.login.open = false
		a.stopPluginLogin()
	})
	if got := a.pluginUI.login.methods; len(got) != 3 || got[0].ID != "qq" || got[1].ID != "wechat" || got[2].ID != "web" {
		t.Fatalf("unexpected login methods: %+v", got)
	}
	if a.pluginUI.login.method != 0 {
		t.Fatalf("expected QQ 扫码 (index 0) selected, got %d", a.pluginUI.login.method)
	}

	tt := ui.NewTester(a.view, 900, 620)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(100 * time.Millisecond)

	for _, want := range []string{"登录 QQ 音乐", "QQ 扫码", "微信扫码", "网页登录"} {
		if !tt.HasText(want) {
			t.Errorf("expected %q in unified QQ login dialog", want)
		}
	}

	if err := tt.Click("微信扫码"); err != nil {
		t.Fatalf("click 微信扫码 failed: %v", err)
	}
	tt.Advance(100 * time.Millisecond)
	if a.settings.SignInMethods["qq"] != "wechat" {
		t.Fatalf("expected SignInMethods[qq]=wechat, got %q", a.settings.SignInMethods["qq"])
	}
	if a.pluginUI.login.method != 1 {
		t.Fatalf("expected method index 1 after clicking 微信扫码, got %d", a.pluginUI.login.method)
	}
}
