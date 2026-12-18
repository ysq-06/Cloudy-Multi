package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
)

func TestSidebarAccountAutoAndManualResolution(t *testing.T) {
	a := &app{settings: defaultSettings()}
	a.settings.QQCookie = "uin=987654; qqmusic_key=testkey; qm_keyst=testkey"
	a.qqClient = qq.New(a.settings.QQCookie)
	a.qqRef = a.qqClient.AsMusicSource()

	// 1. Auto mode with NetEase signed out and QQ signed in selects QQ.
	ent := a.resolveSidebarAccount()
	if ent.sourceID != "qq" || !ent.loggedIn || ent.accountName != "QQ 987654" {
		t.Fatalf("auto with only QQ logged in = %+v, want logged-in qq (QQ 987654)", ent)
	}

	// 2. Auto mode with both NetEase and QQ signed in prefers NetEase.
	a.profile = &music.Account{ID: "1001", Name: "NetEaseUser"}
	entBoth := a.resolveSidebarAccount()
	if !entBoth.isNetease || !entBoth.loggedIn || entBoth.accountName != "NetEaseUser" {
		t.Fatalf("auto with both logged in = %+v, want netease (NetEaseUser)", entBoth)
	}

	// 3. Explicit QQ selection overrides auto NetEase preference.
	a.settings.SidebarAccountSource = "qq"
	entQQ := a.resolveSidebarAccount()
	if entQQ.sourceID != "qq" || !entQQ.loggedIn || entQQ.accountName != "QQ 987654" {
		t.Fatalf("explicit qq selection = %+v, want logged-in qq", entQQ)
	}

	// 4. Explicit kugou selection resolves cleanly with expected label.
	a.settings.SidebarAccountSource = "kugou"
	entKugou := a.resolveSidebarAccount()
	if entKugou.sourceID != "kugou" || entKugou.sourceLabel != "酷狗音乐" || entKugou.loggedIn {
		t.Fatalf("explicit kugou selection = %+v, want signed-out kugou", entKugou)
	}
}

func TestSidebarAccountSettingsAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := defaultSettings()
	s.path = path
	s.SidebarAccountSource = "qq"
	if err := s.save(); err != nil {
		t.Fatalf("save settings failed: %v", err)
	}

	loaded := loadSettingsFrom(path)
	if loaded.SidebarAccountSource != "qq" {
		t.Fatalf("reloaded SidebarAccountSource = %q, want qq", loaded.SidebarAccountSource)
	}

	a := newTestApp()
	a.settings = loaded
	a.settingsView.open = true
	a.settingsView.tab = settingsHome
	tt := ui.NewTester(a.view, 1000, 760)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if !tt.HasText("侧边栏底部账号") || !tt.HasText("QQ 音乐") {
		t.Fatalf("expected 侧边栏底部账号 setting row and QQ 音乐 selection in settingsHome")
	}
}
