package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/source/lx"
)

func runPosted(t *testing.T, a *app, timeout time.Duration, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		postMu.Lock()
		batch := a.pendingPost
		a.pendingPost = nil
		postMu.Unlock()
		for _, fn := range batch {
			fn()
		}
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for async post completion (toast=%q)", a.toast)
}

func makeLXTestScript(name, version, marker string) string {
	return `/*!
 * @name ` + name + `
 * @version ` + version + `
 * @homepage https://example.com/` + name + `
 */
const { EVENT_NAMES, on } = globalThis.lx;
on(EVENT_NAMES.request, async () => 'https://cdn.example/` + marker + `.mp3');
`
}

func lxImportTestApp(t *testing.T) *app {
	t.Helper()
	withSources(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.booting = true
	return a
}

// Legacy scripts recover their update information without replacing a saved URL.
func TestEnsureLXSourcesMigratedBackfillsScriptMetadata(t *testing.T) {
	a := lxImportTestApp(t)
	script := strings.Replace(makeLXTestScript("Demo", "1.2", "a"), " * @name", " * @updateUrl https://example.com/demo.js\n * @name", 1)
	a.settings.LXSources = []lx.Entry{{ID: "old", Script: script}, {ID: "custom", Script: script, UpdateURL: "https://example.com/custom.js"}}
	a.ensureLXSourcesMigrated()
	e := a.settings.LXSources[0]
	if !a.hasUpdatableLXSources() || e.UpdateURL != "https://example.com/demo.js" || e.Homepage != "https://example.com/Demo" || e.Version != "1.2" || a.settings.LXSources[1].UpdateURL != "https://example.com/custom.js" {
		t.Fatal("incorrect script metadata")
	}
}

// Two identically named scripts may have different contents and update URLs.
func TestImportLXFromURLBackfillsUpdateURLOnExactDuplicate(t *testing.T) {
	a := lxImportTestApp(t)
	body := makeLXTestScript("Demo", "1", "b")
	a.settings.LXSources = []lx.Entry{{ID: "one", Name: "Demo", Script: makeLXTestScript("Demo", "1", "a")}, {ID: "two", Name: "Demo", Script: body}}
	file := lxFileInput{Name: "demo.js", Content: body, SourceURL: "https://example.com/two.js"}
	n, errs := a.importLXFilesContent([]lxFileInput{file, file})
	if n != 0 || len(errs) != 1 || len(a.settings.LXSources) != 2 || a.settings.LXSources[0].UpdateURL != "" || a.settings.LXSources[1].UpdateURL != file.SourceURL {
		t.Fatalf("added %d, errors %v, toast %q", n, errs, a.toast)
	}
}

// An empty list of eligible updates gives feedback instead of starting a job.
func TestUpdateAllLXSourcesWithNoUpdatableShowsToast(t *testing.T) {
	a := lxImportTestApp(t)
	a.settings.LXSources = []lx.Entry{{ID: "old", UpdateURL: "http://example.com/demo.js"}}
	a.updateAllLXSources(false)
	if a.sourcesUI.lxUpdateAllBusy || !strings.Contains(a.toast, "HTTPS") {
		t.Fatal(a.toast)
	}
}

func TestImportLXFromURLRecordsHTTPSUpdateURL(t *testing.T) {
	withSources(t)
	oldFetch := fetchLXURL
	fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
		return makeLXTestScript("DemoSrc", "1.0.0", "v1"), rawURL, nil
	}
	defer func() { fetchLXURL = oldFetch }()

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.booting = true
	a.sourcesUI.lxImportURL = "https://example.com/demo.js"
	a.importLXFromURL()
	runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxImportBusy })

	if len(a.settings.LXSources) != 1 {
		t.Fatalf("expected 1 imported source, got %d (toast=%q)", len(a.settings.LXSources), a.toast)
	}
	ent := a.settings.LXSources[0]
	if ent.UpdateURL != "https://example.com/demo.js" {
		t.Fatalf("UpdateURL = %q, want https://example.com/demo.js", ent.UpdateURL)
	}
	if ent.Version != "1.0.0" || ent.Homepage != "https://example.com/DemoSrc" || ent.UpdatedAt == "" {
		t.Fatalf("unexpected metadata: %+v", ent)
	}
}

func TestUpdateOneLXSource(t *testing.T) {
	oldFetch := fetchLXURL
	oldProbe := probeLXEntryWithMirror
	defer func() {
		fetchLXURL = oldFetch
		probeLXEntryWithMirror = oldProbe
	}()

	v1 := makeLXTestScript("DemoSrc", "1.0.0", "v1")
	v2 := makeLXTestScript("DemoSrc", "2.0.0", "v2")

	setup := func(t *testing.T, updateURL string, enabled bool) *app {
		t.Helper()
		withSources(t)
		a := newTestApp()
		a.settings = defaultSettings()
		a.settings.path = filepath.Join(t.TempDir(), "settings.json")
		a.booting = true
		a.settings.LXSources = []lx.Entry{
			{
				ID:        "lx-demo",
				Name:      "DemoSrc v1.0.0",
				Script:    v1,
				Platforms: []string{lx.SourceQQ},
				Enabled:   enabled,
				UpdateURL: updateURL,
				Version:   "1.0.0",
			},
		}
		a.settings.SourceOrder = []string{lx.SourceNetease, "lx-demo", lx.SourceQQ}
		return a
	}

	t.Run("healthy-update-preserves-id-enabled-and-order", func(t *testing.T) {
		fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
			return v2, rawURL, nil
		}
		probeLXEntryWithMirror = func(ctx context.Context, entry lx.Entry, mirror string) lx.HealthResult {
			return lx.HealthResult{OK: true, Label: "畅通(QQ) 120ms", Platforms: []string{lx.SourceQQ}}
		}
		a := setup(t, "https://example.com/demo.js", false)
		wantOrder := slices.Clone(a.settings.SourceOrder)

		a.updateOneLXSource("lx-demo", false)
		runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxUpdatingByID["lx-demo"] })

		got := a.settings.LXSources[0]
		if got.ID != "lx-demo" || got.Enabled != false {
			t.Fatalf("lost ID/Enabled: %+v", got)
		}
		if !slices.Equal(a.settings.SourceOrder, wantOrder) {
			t.Fatalf("SourceOrder changed: got %v want %v", a.settings.SourceOrder, wantOrder)
		}
		if got.Version != "2.0.0" || !strings.Contains(got.Script, "v2.mp3") {
			t.Fatalf("expected updated script/version, got version=%q", got.Version)
		}
		if got.LastHealthOK == nil || !*got.LastHealthOK {
			t.Fatalf("expected LastHealthOK=true, got %+v", got.LastHealthOK)
		}
	})

	t.Run("failed-probe-preserves-old-script", func(t *testing.T) {
		fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
			return v2, rawURL, nil
		}
		probeLXEntryWithMirror = func(ctx context.Context, entry lx.Entry, mirror string) lx.HealthResult {
			return lx.HealthResult{OK: false, Label: "不可用", Err: "boom"}
		}
		a := setup(t, "https://example.com/demo.js", true)

		a.updateOneLXSource("lx-demo", false)
		runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxUpdatingByID["lx-demo"] })

		got := a.settings.LXSources[0]
		if got.Version != "1.0.0" || !strings.Contains(got.Script, "v1.mp3") {
			t.Fatalf("old script should be preserved on failed probe, got version=%q", got.Version)
		}
		if !strings.Contains(a.toast, "保留原音源") {
			t.Fatalf("unexpected toast: %q", a.toast)
		}
	})

	t.Run("invalid-script-preserves-old-script", func(t *testing.T) {
		fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
			return "not a valid script without url", rawURL, nil
		}
		probeLXEntryWithMirror = func(ctx context.Context, entry lx.Entry, mirror string) lx.HealthResult {
			t.Fatal("probe must not run on unparseable script")
			return lx.HealthResult{}
		}
		a := setup(t, "https://example.com/demo.js", true)

		a.updateOneLXSource("lx-demo", false)
		runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxUpdatingByID["lx-demo"] })

		got := a.settings.LXSources[0]
		if got.Version != "1.0.0" || !strings.Contains(got.Script, "v1.mp3") {
			t.Fatalf("old script should be preserved on parse error, got version=%q", got.Version)
		}
		if !strings.Contains(a.toast, "解析失败") {
			t.Fatalf("unexpected toast: %q", a.toast)
		}
	})

	t.Run("identical-script-reports-up-to-date", func(t *testing.T) {
		fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
			return v1, rawURL, nil
		}
		probeLXEntryWithMirror = func(ctx context.Context, entry lx.Entry, mirror string) lx.HealthResult {
			t.Fatal("probe should not run when script is unchanged")
			return lx.HealthResult{}
		}
		a := setup(t, "https://example.com/demo.js", true)

		a.updateOneLXSource("lx-demo", false)
		runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxUpdatingByID["lx-demo"] })

		if !strings.Contains(a.toast, "已是最新") {
			t.Fatalf("unexpected toast: %q", a.toast)
		}
	})

	t.Run("non-https-update-url-rejected", func(t *testing.T) {
		fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
			t.Fatal("must not fetch non-HTTPS update URL")
			return "", "", nil
		}
		a := setup(t, "http://example.com/demo.js", true)
		a.updateOneLXSource("lx-demo", false)
		if !strings.Contains(a.toast, "HTTPS") {
			t.Fatalf("unexpected toast: %q", a.toast)
		}
	})
}

func TestUpdateAllLXSourcesSkipsEntriesWithoutUpdateURL(t *testing.T) {
	withSources(t)
	oldFetch := fetchLXURL
	oldProbe := probeLXEntryWithMirror
	defer func() {
		fetchLXURL = oldFetch
		probeLXEntryWithMirror = oldProbe
	}()

	var fetched []string
	fetchLXURL = func(ctx context.Context, rawURL, mirror string) (string, string, error) {
		fetched = append(fetched, rawURL)
		return makeLXTestScript("Updatable", "2.0.0", "new"), rawURL, nil
	}
	probeLXEntryWithMirror = func(ctx context.Context, entry lx.Entry, mirror string) lx.HealthResult {
		return lx.HealthResult{OK: true, Label: "畅通(QQ) 80ms", Platforms: []string{lx.SourceQQ}}
	}

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.booting = true
	a.settings.LXSources = []lx.Entry{
		{ID: "lx-local", Name: "LocalOnly", Script: makeLXTestScript("LocalOnly", "1.0.0", "local"), Enabled: true},
		{ID: "lx-remote", Name: "Updatable v1.0.0", Script: makeLXTestScript("Updatable", "1.0.0", "old"), Enabled: true, UpdateURL: "https://example.com/up.js", Version: "1.0.0"},
	}
	a.updateAllLXSources(false)
	runPosted(t, a, 2*time.Second, func() bool { return !a.sourcesUI.lxUpdateAllBusy })

	if !slices.Equal(fetched, []string{"https://example.com/up.js"}) {
		t.Fatalf("fetched = %v, want only https://example.com/up.js", fetched)
	}
	if !strings.Contains(a.settings.LXSources[0].Script, "local.mp3") {
		t.Fatalf("local entry should not change")
	}
	if a.settings.LXSources[1].Version != "2.0.0" {
		t.Fatalf("remote entry version = %q, want 2.0.0", a.settings.LXSources[1].Version)
	}
	if !strings.Contains(a.toast, "更新 1 个") {
		t.Fatalf("unexpected toast: %q", a.toast)
	}
}
