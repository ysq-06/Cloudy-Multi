package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

func TestLXSourceMultiImportReorderExportAndMigration(t *testing.T) {
	def := defaultSettings()
	if def.LXSourceEnabled {
		t.Fatal("experimental LX source must be disabled by default")
	}

	a := newTestApp()
	a.settings = def
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")

	script1 := `/*!
 * @name 洛雪甲
 * @version 1.0.0
 */
const API_URL = 'https://lx-a.test.invalid/api'
const API_KEY = 'key-a'
`
	script2 := `/*!
 * @name 洛雪乙
 * @version 2.0.0
 */
const API_URL = 'https://lx-b.test.invalid/api'
`
	imported, errs := a.importLXFilesContent([]lxFileInput{
		{Name: "a.js", Content: script1},
		{Name: "b.js", Content: script2},
	})
	if imported != 2 || len(errs) != 0 {
		t.Fatalf("expected 2 imported without errors, got imported=%d errs=%v", imported, errs)
	}
	if len(a.settings.LXSources) != 2 || !a.settings.LXSourceEnabled {
		t.Fatalf("unexpected LXSources after multi-import: %+v", a.settings.LXSources)
	}

	idA, idB := a.settings.LXSources[0].ID, a.settings.LXSources[1].ID
	wantOrder := []string{idB, lx.SourceQQ, lx.SourceNetease, idA}
	a.reorderSources(wantOrder)
	if !slices.Equal(a.normalizedSourceOrder(), wantOrder) {
		t.Fatalf("reordered list mismatch: got %v, want %v", a.normalizedSourceOrder(), wantOrder)
	}

	// Toggle one entry off and verify export + re-import into a fresh app preserves exact order and state.
	a.toggleLXSource(idA, false)
	exported, err := a.exportLXBundleBytes()
	if err != nil {
		t.Fatalf("exportLXBundleBytes failed: %v", err)
	}

	a2 := newTestApp()
	a2.settings = defaultSettings()
	a2.settings.path = filepath.Join(t.TempDir(), "settings2.json")
	n2, errs2 := a2.importLXFilesContent([]lxFileInput{{Name: "bundle.json", Content: string(exported)}})
	if n2 != 2 || len(errs2) != 0 {
		t.Fatalf("bundle re-import failed: n=%d errs=%v", n2, errs2)
	}
	if !slices.Equal(a2.normalizedSourceOrder(), wantOrder) {
		t.Fatalf("re-imported order mismatch: got %v, want %v", a2.normalizedSourceOrder(), wantOrder)
	}
	if a2.settings.LXSources[0].Enabled || !a2.settings.LXSources[1].Enabled {
		t.Fatalf("re-imported enabled flags mismatch: %+v", a2.settings.LXSources)
	}

	// Remove one LX source and confirm order shrinks cleanly while keeping netease + qq.
	a2.removeLXSource(idA)
	if !slices.Equal(a2.normalizedSourceOrder(), []string{idB, lx.SourceQQ, lx.SourceNetease}) {
		t.Fatalf("order after remove mismatch: %v", a2.normalizedSourceOrder())
	}

	// Legacy single-source settings migration.
	a3 := newTestApp()
	a3.settings = defaultSettings()
	a3.settings.LXSourceName = "旧版单源"
	a3.settings.LXSourceURL = "https://legacy.test.invalid"
	a3.settings.LXSourceKey = "legacy-k"
	a3.ensureLXSourcesMigrated()
	if len(a3.settings.LXSources) != 1 || a3.settings.LXSources[0].BaseURL != "https://legacy.test.invalid" || a3.settings.LXSources[0].APIKey != "legacy-k" {
		t.Fatalf("legacy migration failed: %+v", a3.settings.LXSources)
	}
}

func TestLXOnlineImportAndHealthCheck(t *testing.T) {
	oldVerify := lx.VerifyStreamURL
	lx.VerifyStreamURL = nil
	t.Cleanup(func() { lx.VerifyStreamURL = oldVerify })

	oldPost := postLXUpdate
	t.Cleanup(func() { postLXUpdate = oldPost })
	posted := make(chan func(), 16)
	postLXUpdate = func(_ *app, fn func()) { posted <- fn }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "good.js"):
			_, _ = w.Write([]byte("// @name 在线洛雪\nconst API_URL = '" + "http://" + r.Host + "/api/ok'\n"))
		case strings.Contains(r.URL.Path, "/api/ok/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/186016.mp3"})
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	a := newTestApp()
	a.settings = defaultSettings()
	if a.settings.LXManualHealthCheck {
		t.Fatal("periodic health check should be enabled (manual=false) by default")
	}
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LXMirrorURL = srv.URL + "/"
	a.lxImportURL = "https://ghproxy.net/https://raw.githubusercontent.com/demo/good.js"
	a.importLXFromURL()

	select {
	case fn := <-posted:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for online import")
	}
	if len(a.settings.LXSources) != 1 || a.settings.LXSources[0].Name != "在线洛雪" {
		t.Fatalf("expected online LX source imported via mirror, got %+v toast=%q", a.settings.LXSources, a.toast)
	}

	// Add one broken source and run batch health check.
	a.upsertLXEntry(lx.Entry{ID: "lx-bad", Name: "坏源", BaseURL: srv.URL + "/bad", Enabled: true})
	a.checkAllLXHealth(false)
	// 2 per-entry updates + 1 summary update = 3 posted callbacks.
	for range 3 {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for health check callbacks")
		}
	}
	goodID := a.settings.LXSources[0].ID
	if !a.lxHealth[goodID].checked || !a.lxHealth[goodID].ok || a.lxHealth[goodID].resolvedURL == "" {
		t.Fatalf("expected good LX source healthy with resolvedURL, got %+v", a.lxHealth[goodID])
	}
	if !a.lxHealth["lx-bad"].checked || a.lxHealth["lx-bad"].ok {
		t.Fatalf("expected bad LX source unhealthy, got %+v", a.lxHealth["lx-bad"])
	}
	if a.toast != "畅通性检测完成：1/2 个可用" {
		t.Fatalf("unexpected health summary toast: %q", a.toast)
	}
}

func TestPlayGreyAllowsVIPWhenLXEnabled(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.CrossSourceFallback = false
	a.settings.LXSourceEnabled = true
	a.settings.LXSources = []lx.Entry{{ID: "lx-1", Name: "可用源", BaseURL: "https://lx.test", Enabled: true}}
	played := false
	a.playGrey([]netease.Track{{ID: 1, Fee: 1}}, 0, func() { played = true })
	if !played {
		t.Fatal("expected playGrey to bypass VIP gate and play directly when enabled LX source exists")
	}

	a.lxHealth = map[string]lxHealthState{"lx-1": {checked: true, ok: false, label: "不可用"}}
	if a.hasAlternatePlaybackSource() {
		t.Fatal("expected hasAlternatePlaybackSource false when only LX source is unavailable")
	}
}

func TestLXPlatformClassificationPersistenceAndSubsetReorder(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.LXSources = []lx.Entry{
		{ID: "lx-ne", Name: "网易源", BaseURL: "https://ne.test", Enabled: true},
		{ID: "lx-qq", Name: "QQ源", BaseURL: "https://qq.test", Enabled: true},
		{ID: "lx-both", Name: "双平台源", BaseURL: "https://both.test", Enabled: true},
	}
	a.ensureLXSourcesMigrated()
	a.lxHealth = map[string]lxHealthState{
		"lx-ne":   {checked: true, ok: true, platforms: []string{lx.SourceNetease}},
		"lx-qq":   {checked: true, ok: true, platforms: []string{lx.SourceQQ}},
		"lx-both": {checked: true, ok: true, platforms: []string{lx.SourceNetease, lx.SourceQQ}},
	}
	if !a.applyLXPlatforms("lx-ne", []string{lx.SourceNetease}) {
		t.Fatal("expected applyLXPlatforms to report change on first classification")
	}
	if !a.applyLXPlatforms("lx-qq", []string{lx.SourceQQ}) {
		t.Fatal("expected applyLXPlatforms to report change for QQ")
	}
	if a.applyLXPlatforms("lx-qq", []string{lx.SourceQQ}) {
		t.Fatal("expected applyLXPlatforms idempotent when classification unchanged")
	}
	if lxPlatformBadge(a.lxEntryPlatforms(a.settings.LXSources[0])) != "仅网易云" ||
		lxPlatformBadge(a.lxEntryPlatforms(a.settings.LXSources[1])) != "仅 QQ" ||
		lxPlatformBadge(a.lxEntryPlatforms(a.settings.LXSources[2])) != "网易云 + QQ" ||
		lxPlatformBadge(nil) != "待检测分类" {
		t.Fatal("unexpected lxPlatformBadge outputs")
	}

	full := []string{lx.SourceNetease, "lx-ne", lx.SourceQQ, "lx-qq", "lx-both"}
	qqVisible := []string{lx.SourceQQ, "lx-qq", "lx-both"}
	got := reorderSubset(full, qqVisible, 2, 0)
	want := []string{lx.SourceNetease, "lx-ne", "lx-both", lx.SourceQQ, "lx-qq"}
	if !slices.Equal(got, want) {
		t.Fatalf("reorderSubset mismatch: got %v, want %v", got, want)
	}
}

func TestSettingsBackupRecoveryAndGuestHomeDegradation(t *testing.T) {
	// 1. Corrupt settings.json automatically recovers from settings.json.bak.
	path := filepath.Join(t.TempDir(), "settings.json")
	s := defaultSettings()
	s.path = path
	s.Quality = "lossless"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	s.Quality = "hires"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{corrupt json"), 0o600); err != nil {
		t.Fatal(err)
	}
	recovered := loadSettingsFrom(path)
	if !recovered.loaded || recovered.Quality != "lossless" || recovered.SchemaVersion != settingsSchemaVersion {
		t.Fatalf("expected settings recovered from .bak (lossless, v%d), got %+v", settingsSchemaVersion, recovered)
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("expected broken settings moved to .bad: %v", err)
	}

	// 2. Guest mode keeps charts alive when NetEase featured playlists fail and emits guestNotice,
	// while full failure produces clear guest guidance.
	a := newTestApp()
	a.loadHome()
	a.homeAnswered(a.homeGen, time.Now(), homeReply{
		charts:      []netease.Playlist{{ID: -101, Name: "热歌榜 · QQ"}},
		guestNotice: "未登录网易云：已展示可用榜单与本地聚合收藏，登录后可加载完整推荐与个人歌单",
	})
	if a.homeErr != "" || len(a.charts) != 1 || a.homeNotice == "" {
		t.Fatalf("expected guest partial charts with notice and no blocking homeErr, got err=%q notice=%q charts=%d", a.homeErr, a.homeNotice, len(a.charts))
	}

	a2 := newTestApp()
	a2.loadHome()
	a2.homeAnswered(a2.homeGen, time.Now(), homeReply{err: errors.New("offline")})
	if !strings.Contains(a2.homeErr, "未登录状态") {
		t.Fatalf("expected guest-specific guidance on empty homeErr, got %q", a2.homeErr)
	}
}
