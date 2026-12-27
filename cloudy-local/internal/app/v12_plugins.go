package app

import (
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/sourceplugin"
)

const officialMultisourcePluginID = "cloudy.official.multisource"

type v12RegistryItem struct {
	RegistryURL string
	Entry       v12plugin.RegistryEntry
}

type v12PluginView struct {
	qqCookieDraft       string
	proxyURLDraft       string
	proxyErr            string
	showQQCookie        bool
	qqBrowserBusy       bool
	qqProfileCheckedUIN string
	qqProfileChecking   bool
	qqProfileCheckedAt  time.Time
	qqQR                qqQRState
	mountedLXIDs        []string
	fieldDrafts         map[string]string
	regURLDraft         string
	regNameDraft        string
	regEditingURL       string
	regEditName         string
	regFetchedNames     map[string]string
	regMirror           bool
	regFetching         bool
	regChecked          time.Time
	regInstalling       string
	regErr              string
	regEntries          []v12RegistryItem
	toggling            map[string]bool
	studio              pluginStudioState
}

var executablePath = os.Executable

func isUnderTempDir(p string) bool {
	if p == "" {
		return false
	}
	cleanP := filepath.Clean(p)
	cleanTmp := filepath.Clean(os.TempDir())
	if cleanTmp == "" {
		return false
	}
	rel, err := filepath.Rel(cleanTmp, cleanP)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && rel != "")
}

func isWritableDir(dir string) bool {
	if dir == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func isGoTempExecutable(exe string) bool {
	if !isUnderTempDir(exe) {
		return false
	}
	base := strings.ToLower(filepath.Base(exe))
	dir := strings.ToLower(filepath.Base(filepath.Dir(exe)))
	return strings.HasPrefix(dir, "go-build") || strings.Contains(base, ".test")
}

func installPluginsDir() (string, bool) {
	exe, err := executablePath()
	if err != nil || strings.TrimSpace(exe) == "" {
		return "", false
	}
	if isGoTempExecutable(exe) {
		return "", false
	}
	cand := filepath.Join(filepath.Dir(exe), "plugins")
	if !isWritableDir(cand) {
		return "", false
	}
	return cand, true
}

func (a *app) v12PluginsDir() string {
	// Keep explicit temporary test sandboxes isolated per test.
	if a.settings.path != "" && isUnderTempDir(a.settings.path) {
		return filepath.Join(filepath.Dir(a.settings.path), "v12-plugins")
	}
	if dir, ok := installPluginsDir(); ok {
		return dir
	}
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "v12-plugins")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "v12-plugins")
	}
	return filepath.Join(os.TempDir(), "cloudy-v12-plugins")
}

func (a *app) v12PluginDataDir() string {
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "v12-plugin-data")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "v12-plugin-data")
	}
	return filepath.Join(os.TempDir(), "cloudy-v12-plugin-data")
}

func cloneV12Configs(src map[string]map[string]any) map[string]map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(src))
	for k, v := range src {
		out[k] = maps.Clone(v)
	}
	return out
}

func (a *app) ensureV12Manager() *v12plugin.Manager {
	if a.v12Plugins != nil {
		return a.v12Plugins
	}
	if a.settings.DisabledV12Plugins == nil {
		a.settings.DisabledV12Plugins = []string{}
	}
	m := v12plugin.NewManager(v12plugin.ManagerConfig{
		HostVersion: v12plugin.CurrentHostVersion,
		Host:        a.v12HostBridge(),
		PluginsDir:  a.v12PluginsDir(),
		DataDir:     a.v12PluginDataDir(),
		RefSources:  sources,
		CanRegisterRefSource: func(id string) bool {
			return !strings.EqualFold(strings.TrimSpace(id), accountSource)
		},
		DisabledIDs: slices.Clone(a.settings.DisabledV12Plugins),
		Configs:     cloneV12Configs(a.settings.V12PluginConfigs),
		OnSourcesChanged: func() {
			if a.win != nil {
				a.post(a.redraw)
			}
		},
	})
	a.v12Plugins = m
	return m
}

func (a *app) syncLXRefSources() {
	a.ensureLXSourcesMigrated()
	for _, oldID := range a.v12UI.mountedLXIDs {
		sources.Remove(oldID)
	}
	a.v12UI.mountedLXIDs = nil
	if !a.settings.LXSourceEnabled {
		return
	}
	for _, ent := range a.settings.LXSources {
		if !ent.Enabled || strings.TrimSpace(ent.ID) == "" {
			continue
		}
		rs := lx.NewRefSource(ent)
		sources.Set(rs)
		a.v12UI.mountedLXIDs = append(a.v12UI.mountedLXIDs, rs.SourceID())
	}
}

func (a *app) initV12PluginsSync() error {
	a.syncLXRefSources()
	m := a.ensureV12Manager()
	_ = os.RemoveAll(filepath.Join(m.PluginsDir(), officialMultisourcePluginID))
	return m.ScanAndLoad()
}

func (a *app) initV12Plugins() {
	// Mount LX RefSources synchronously (pure in-memory wrapper construction)
	// so early playback right after window open never races with startup.
	a.syncLXRefSources()
	m := a.ensureV12Manager()
	go func() {
		_ = os.RemoveAll(filepath.Join(m.PluginsDir(), officialMultisourcePluginID))
		if err := m.ScanAndLoad(); err != nil {
			log.Printf("[v12-plugin] scan plugins: %v", err)
		}
		a.post(a.redraw)
	}()
}

func (a *app) stopV12Plugins() {
	if a.v12Plugins != nil {
		a.v12Plugins.UnloadAll()
	}
	a.stopPluginBackdrops()
}

func (a *app) isV12PluginDisabled(id string) bool {
	return slices.Contains(a.settings.DisabledV12Plugins, id)
}

func (a *app) setV12PluginDisabledSetting(id string, disabled bool) {
	if disabled {
		if !slices.Contains(a.settings.DisabledV12Plugins, id) {
			a.settings.DisabledV12Plugins = append(a.settings.DisabledV12Plugins, id)
		}
		return
	}
	idx := slices.Index(a.settings.DisabledV12Plugins, id)
	if idx >= 0 {
		a.settings.DisabledV12Plugins = slices.Delete(a.settings.DisabledV12Plugins, idx, idx+1)
	}
	if a.settings.DisabledV12Plugins == nil {
		a.settings.DisabledV12Plugins = []string{}
	}
}

func (a *app) isV12PluginBusy(id string) bool {
	return a.v12UI.toggling != nil && a.v12UI.toggling[id]
}

func (a *app) toggleV12Plugin(id string, enable bool) {
	if a.isV12PluginBusy(id) {
		return
	}
	a.setV12PluginDisabledSetting(id, !enable)
	a.changed()
	if a.v12Plugins == nil {
		a.redraw()
		return
	}
	if a.win == nil {
		var err error
		if enable {
			err = a.v12Plugins.Enable(id)
		} else {
			err = a.v12Plugins.Disable(id)
		}
		if err != nil {
			a.say("v12-plugin", err.Error())
		}
		a.redraw()
		return
	}
	if a.v12UI.toggling == nil {
		a.v12UI.toggling = make(map[string]bool)
	}
	a.v12UI.toggling[id] = true
	a.redraw()
	mgr := a.v12Plugins
	go func() {
		var err error
		if enable {
			err = mgr.Enable(id)
		} else {
			err = mgr.Disable(id)
		}
		a.post(func() {
			delete(a.v12UI.toggling, id)
			if err != nil {
				a.say("v12-plugin", err.Error())
			}
			a.redraw()
		})
	}()
}

func (a *app) reloadV12Plugin(id string) {
	if a.v12Plugins == nil || a.isV12PluginBusy(id) {
		return
	}
	if a.win == nil {
		if err := a.v12Plugins.Reload(id); err != nil {
			a.say("v12-plugin", "重载扩展插件失败："+err.Error())
		}
		a.redraw()
		return
	}
	if a.v12UI.toggling == nil {
		a.v12UI.toggling = make(map[string]bool)
	}
	a.v12UI.toggling[id] = true
	a.redraw()
	mgr := a.v12Plugins
	go func() {
		err := mgr.Reload(id)
		a.post(func() {
			delete(a.v12UI.toggling, id)
			if err != nil {
				a.say("v12-plugin", "重载扩展插件失败："+err.Error())
			}
			a.redraw()
		})
	}()
}

func (a *app) clearV12PluginData(id string) {
	if a.v12Plugins == nil {
		return
	}
	if err := a.v12Plugins.ClearPluginData(id); err != nil {
		a.say("v12-plugin", "清除插件数据失败："+err.Error())
		return
	}
	a.say("v12-plugin", "已清除扩展插件 "+id+" 的本地数据与凭据")
	a.redraw()
}

func (a *app) v12PluginConfigValue(pluginID string, field v12plugin.ConfigField) any {
	if a.settings.V12PluginConfigs != nil {
		if m := a.settings.V12PluginConfigs[pluginID]; m != nil {
			if val, ok := m[field.Key]; ok {
				return val
			}
		}
	}
	return field.Default
}

func (a *app) v12PluginConfigBool(pluginID string, field v12plugin.ConfigField) bool {
	if v, ok := a.v12PluginConfigValue(pluginID, field).(bool); ok {
		return v
	}
	return false
}

func (a *app) v12PluginConfigString(pluginID string, field v12plugin.ConfigField) string {
	val := a.v12PluginConfigValue(pluginID, field)
	if val == nil {
		return ""
	}
	return fmt.Sprint(val)
}

func (a *app) setV12PluginConfig(pluginID, key string, val any) {
	if gpuTraceBuild != "" && pluginID == wallpaperPluginID {
		switch key {
		case "selectedId", "workshopDir", "mediaDir", "target", "filter", "fit", "fps", "opacity", "dim":
			traceNote("wallpaper setting=%s", key)
		}
	}
	if a.settings.V12PluginConfigs == nil {
		a.settings.V12PluginConfigs = make(map[string]map[string]any)
	}
	cfg := maps.Clone(a.settings.V12PluginConfigs[pluginID])
	if cfg == nil {
		cfg = make(map[string]any)
	}
	cfg[key] = val
	a.settings.V12PluginConfigs[pluginID] = cfg
	if a.multiMedia != nil {
		a.multiMedia.clearSourceNeedsSetup(pluginID)
	}
	if a.v12Plugins != nil {
		mgr := a.v12Plugins
		pid := pluginID
		snapshot := map[string]any{key: val}
		strVal := fmt.Sprint(val)
		go func() {
			mgr.SetPluginConfig(pid, snapshot)
			if mgr.HasMyGoExport(pid, "setSetting") {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err := mgr.CallMyGoSetSetting(ctx, pid, key, strVal)
				cancel()
				a.post(func() {
					if err != nil {
						a.say("plugin", clampText(err.Error(), 200))
					} else {
						a.toast = "已保存设置"
					}
					a.invalidateV12MyGoAccount(pid)
					a.redraw()
				})
			}
		}()
	}
	a.changed()
	a.redraw()
}

func (a *app) runV12PluginCommand(fullID, title string) {
	if a.v12Plugins == nil {
		return
	}
	if fullID == wallpaperPluginID+":scan" && !a.v12UI.studio.wpScanning {
		a.v12UI.studio.wpDir = ""
		a.redraw()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := a.v12Plugins.RunCommand(ctx, fullID)
		a.post(func() {
			if err != nil {
				a.say("v12-plugin", "命令「"+title+"」执行失败："+err.Error())
			} else if a.toast == "" {
				a.toast = "已执行命令：" + title
			}
			a.redraw()
		})
	}()
}

// defaultOfficialPluginRegistry is the built-in official Cloudy Multi plugin catalog.
// Each entry stores only plugin metadata and its GitHub repository; the host resolves
// the latest Release archive at install time.
const defaultOfficialPluginRegistry = "https://github.com/ysq-06/cloudy-plugins/releases/download/index/index.json"

// defaultGiteePluginRegistry is the official Gitee mirror of cloudy-plugins used
// automatically as a fallback when GitHub cannot be reached.
const defaultGiteePluginRegistry = "https://gitee.com/shuoqi628/cloudy-plugins/releases/download/index/index.json"

// Overridable in tests to verify GitHub -> Gitee fallback routing and timeouts.
var (
	officialPluginRegistryURL = defaultOfficialPluginRegistry
	giteePluginRegistryURL    = defaultGiteePluginRegistry
	primaryRegistryTimeout    = 4 * time.Second
	mirrorRegistryTimeout     = 5 * time.Second
	primaryInstallTimeout     = 12 * time.Second
	mirrorInstallTimeout      = 45 * time.Second
)

func isGitHubPluginEntry(ent v12plugin.RegistryEntry) bool {
	if strings.Contains(strings.ToLower(ent.DownloadURL), "github.com") ||
		strings.Contains(strings.ToLower(ent.DownloadURL), "githubusercontent.com") {
		return true
	}
	repo := strings.TrimSpace(ent.Repo)
	if repo == "" {
		repo = strings.TrimSpace(ent.Repository)
	}
	if repo == "" {
		return false
	}
	if _, _, ok := v12plugin.ParseGiteeRepo(repo); ok {
		return false
	}
	_, _, ok := v12plugin.ParseGitHubRepo(repo)
	return ok
}

func registryFailure(name string, err error) string {
	reason := "请求失败"
	if err != nil && strings.HasPrefix(err.Error(), "registry: HTTP ") {
		reason = strings.TrimPrefix(err.Error(), "registry: ")
	}
	if err == context.DeadlineExceeded {
		reason = "连接超时"
	}
	return name + "（" + reason + "）"
}

// Fetch both in parallel, but a fast stale mirror must not mask new releases.
func fetchOfficialRegistryFast(ctx context.Context, ghURL, gtURL string) (srcURL string, idx *v12plugin.RegistryIndex, usedMirror bool, errs []string) {
	type result struct {
		url    string
		idx    *v12plugin.RegistryIndex
		mirror bool
		err    error
	}
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan result, 2)
	launch := func(u string, isMirror bool, timeout time.Duration) {
		go func() {
			rCtx, rCancel := context.WithTimeout(raceCtx, timeout)
			defer rCancel()
			res, err := v12plugin.FetchRegistry(rCtx, u)
			ch <- result{url: u, idx: res, mirror: isMirror, err: err}
		}()
	}
	launch(ghURL, false, primaryRegistryTimeout)
	launch(gtURL, true, mirrorRegistryTimeout)

	var fallback *v12plugin.RegistryIndex

	for range 2 {
		r := <-ch
		if r.err == nil && r.idx != nil {
			if r.mirror {
				fallback = r.idx
				continue
			}
			return r.url, r.idx, false, nil
		}
		name := "GitHub"
		if r.mirror {
			name = "Gitee"
		}
		errs = append(errs, registryFailure(name, r.err))
	}
	if fallback != nil {
		return gtURL, fallback, true, nil
	}
	if gtURL == defaultGiteePluginRegistry && ghURL == defaultOfficialPluginRegistry && ctx.Err() == nil {
		backupCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		if idx, err := v12plugin.FetchGiteeMirrorIndex(backupCtx); err == nil {
			return gtURL, idx, true, nil
		}
	}
	return "", nil, false, errs
}

func (a *app) fetchV12Registries(ctx context.Context, urls []string) (collected []v12RegistryItem, fetchedNames map[string]string, usedMirror bool, errs []string) {
	seenIDs := make(map[string]bool)
	fetchedNames = make(map[string]string, len(urls))
	appendIndex := func(srcURL string, idx *v12plugin.RegistryIndex) {
		if n := strings.TrimSpace(idx.Name); n != "" && n != "Cloudy Plugins" {
			fetchedNames[srcURL] = n
		}
		for _, ent := range idx.Plugins {
			id := strings.TrimSpace(ent.ID)
			if id != "" && seenIDs[id] {
				continue
			}
			if id != "" {
				seenIDs[id] = true
			}
			collected = append(collected, v12RegistryItem{RegistryURL: srcURL, Entry: ent})
		}
	}
	// Merge in configured order even when later registries respond first.
	type result struct {
		url    string
		idx    *v12plugin.RegistryIndex
		mirror bool
		errs   []string
	}
	results := make([]result, len(urls))
	jobs := make(chan int, len(urls))
	for i := range urls {
		jobs <- i
	}
	close(jobs)
	workers := min(4, len(urls))
	done := make(chan struct{}, workers)
	for range workers {
		go func() {
			for i := range jobs {
				u := urls[i]
				r := &results[i]
				if u == officialPluginRegistryURL && giteePluginRegistryURL != "" && !slices.Contains(urls, giteePluginRegistryURL) {
					r.url, r.idx, r.mirror, r.errs = fetchOfficialRegistryFast(ctx, u, giteePluginRegistryURL)
					continue
				}
				reqCtx, cancel := context.WithTimeout(ctx, mirrorRegistryTimeout)
				idx, err := v12plugin.FetchRegistry(reqCtx, u)
				cancel()
				if err != nil {
					r.errs = []string{registryFailure(inferRegistryName(u), err)}
					continue
				}
				r.url, r.idx = u, idx
			}
			done <- struct{}{}
		}()
	}
	for range workers {
		<-done
	}
	for _, r := range results {
		if r.idx != nil {
			appendIndex(r.url, r.idx)
			usedMirror = usedMirror || r.mirror
		}
		errs = append(errs, r.errs...)
	}
	return collected, fetchedNames, usedMirror, errs
}

func (a *app) installV12EntryWithFallback(ctx context.Context, item v12RegistryItem, targetRoot, dataDir string) (v12plugin.Manifest, bool, error) {
	canFallback := giteePluginRegistryURL != "" &&
		item.RegistryURL != giteePluginRegistryURL &&
		(item.RegistryURL == officialPluginRegistryURL || isGitHubPluginEntry(item.Entry))

	pCtx := ctx
	cancel := func() {}
	if canFallback {
		pCtx, cancel = context.WithTimeout(ctx, primaryInstallTimeout)
	}
	manifest, err := v12plugin.InstallRegistryEntry(pCtx, v12plugin.RegistryInstallOptions{
		RegistryURL:       item.RegistryURL,
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       v12plugin.CurrentHostVersion,
		TrustedPublicKeys: v12plugin.DefaultTrustedPublicKeys(),
	}, item.Entry)
	cancel()
	if err == nil || !canFallback {
		return manifest, false, err
	}

	log.Printf("[v12-plugin] install %s from %s failed (%v), routing to Gitee mirror %s", item.Entry.ID, item.RegistryURL, err, giteePluginRegistryURL)
	mIdxCtx, mIdxCancel := context.WithTimeout(ctx, mirrorRegistryTimeout)
	gIdx, gErr := v12plugin.FetchRegistry(mIdxCtx, giteePluginRegistryURL)
	if gErr != nil && giteePluginRegistryURL == defaultGiteePluginRegistry {
		gIdx, gErr = v12plugin.FetchGiteeMirrorIndex(mIdxCtx)
	}
	mIdxCancel()
	if gErr != nil {
		return v12plugin.Manifest{}, false, fmt.Errorf("%w（Gitee 镜像索引失败：%v）", err, gErr)
	}
	var match *v12plugin.RegistryEntry
	for i := range gIdx.Plugins {
		if strings.EqualFold(strings.TrimSpace(gIdx.Plugins[i].ID), strings.TrimSpace(item.Entry.ID)) {
			match = &gIdx.Plugins[i]
			break
		}
	}
	if match == nil {
		return v12plugin.Manifest{}, false, fmt.Errorf("%w（Gitee 镜像未收录 %s）", err, item.Entry.ID)
	}
	// An update selected by version must not silently install an older mirror package.
	if item.Entry.Version != "" {
		if match.Version != "" && strings.TrimPrefix(match.Version, "v") != strings.TrimPrefix(item.Entry.Version, "v") {
			return v12plugin.Manifest{}, false, err
		}
		match.Version = strings.TrimPrefix(item.Entry.Version, "v")
	}
	mInstCtx, mInstCancel := context.WithTimeout(ctx, mirrorInstallTimeout)
	defer mInstCancel()
	gm, mErr := v12plugin.InstallRegistryEntry(mInstCtx, v12plugin.RegistryInstallOptions{
		RegistryURL:       giteePluginRegistryURL,
		TargetRoot:        targetRoot,
		DataDir:           dataDir,
		HostVersion:       v12plugin.CurrentHostVersion,
		TrustedPublicKeys: v12plugin.DefaultTrustedPublicKeys(),
	}, *match)
	if mErr != nil {
		return v12plugin.Manifest{}, false, fmt.Errorf("%w（Gitee 镜像安装失败：%v）", err, mErr)
	}
	return gm, true, nil
}

func (a *app) effectiveV12Registries() []string {
	out := make([]string, 0, 1+len(a.settings.V12PluginRegistries))
	if officialPluginRegistryURL != "" {
		out = append(out, officialPluginRegistryURL)
	}
	for _, u := range a.settings.V12PluginRegistries {
		u = strings.TrimSpace(u)
		if u == "" || slices.Contains(out, u) {
			continue
		}
		out = append(out, u)
	}
	return out
}

func inferRegistryName(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == defaultOfficialPluginRegistry || u == officialPluginRegistryURL {
		return "Cloudy Multi 官方插件源"
	}
	if u == defaultGiteePluginRegistry || u == giteePluginRegistryURL {
		return "Cloudy Multi 官方插件源（Gitee 镜像）"
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if strings.HasPrefix(rest, "github.com/") || strings.HasPrefix(rest, "raw.githubusercontent.com/") || strings.HasPrefix(rest, "gitee.com/") {
		parts := strings.Split(rest, "/")
		if len(parts) >= 3 && parts[1] != "" && parts[2] != "" {
			return parts[1] + "/" + parts[2]
		}
	}
	host, _, _ := strings.Cut(rest, "/")
	if host != "" {
		return host
	}
	return "自定义插件源"
}

func (a *app) v12RegistryName(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if name := strings.TrimSpace(a.settings.V12PluginRegistryNames[u]); name != "" {
		return name
	}
	if name := strings.TrimSpace(a.v12UI.regFetchedNames[u]); name != "" {
		return name
	}
	return inferRegistryName(u)
}

func (a *app) renameV12Registry(rawURL, newName string) {
	u := strings.TrimSpace(rawURL)
	name := strings.TrimSpace(newName)
	if u == "" {
		return
	}
	if a.settings.V12PluginRegistryNames == nil {
		a.settings.V12PluginRegistryNames = map[string]string{}
	}
	if name == "" {
		delete(a.settings.V12PluginRegistryNames, u)
	} else {
		a.settings.V12PluginRegistryNames[u] = name
	}
	a.v12UI.regEditingURL = ""
	a.v12UI.regEditName = ""
	a.changed()
	a.redraw()
}

func (a *app) addV12Registry(rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
		a.v12UI.regErr = "请输入有效的 http:// 或 https:// 插件索引地址"
		a.redraw()
		return
	}
	a.v12UI.regErr = ""
	if !slices.Contains(a.settings.V12PluginRegistries, u) && u != defaultOfficialPluginRegistry {
		a.settings.V12PluginRegistries = append(a.settings.V12PluginRegistries, u)
	}
	if customName := strings.TrimSpace(a.v12UI.regNameDraft); customName != "" {
		if a.settings.V12PluginRegistryNames == nil {
			a.settings.V12PluginRegistryNames = map[string]string{}
		}
		a.settings.V12PluginRegistryNames[u] = customName
	}
	a.changed()
	a.v12UI.regURLDraft = ""
	a.v12UI.regNameDraft = ""
	a.refreshV12Registries()
}

func (a *app) removeV12Registry(rawURL string) {
	a.settings.V12PluginRegistries = slices.DeleteFunc(slices.Clone(a.settings.V12PluginRegistries), func(x string) bool { return x == rawURL })
	delete(a.settings.V12PluginRegistryNames, rawURL)
	a.v12UI.regEntries = slices.DeleteFunc(slices.Clone(a.v12UI.regEntries), func(it v12RegistryItem) bool { return it.RegistryURL == rawURL })
	a.changed()
	a.redraw()
}

// Some catalogs contain only owner/repo. Resolve tags only for installed extensions.
func latestMarketTag(ctx context.Context, entry v12plugin.RegistryEntry) (string, error) {
	repo := strings.TrimSpace(entry.Repo)
	if repo == "" {
		repo = strings.TrimSpace(entry.Repository)
	}
	owner, name, ok := v12plugin.ParseGiteeRepo(repo)
	resolve := v12plugin.ResolveGiteeLatestRelease
	if !ok {
		owner, name, ok = v12plugin.ParseGitHubRepo(repo)
		resolve = v12plugin.ResolveGitHubLatestRelease
	}
	if !ok {
		return "", fmt.Errorf("invalid repository")
	}
	release, err := resolve(ctx, owner, name)
	if err != nil {
		return "", err
	}
	return release.Tag, nil
}

func resolveMarketVersions(ctx context.Context, items []v12RegistryItem, installed map[string]bool, lookup func(context.Context, v12plugin.RegistryEntry) (string, error)) int {
	return resolveMarketProgress(ctx, items, installed, lookup, nil)
}

func resolveMarketProgress(ctx context.Context, items []v12RegistryItem, installed map[string]bool, lookup func(context.Context, v12plugin.RegistryEntry) (string, error), publish func(v12RegistryItem)) int {
	jobs := make(chan int, len(items))
	for i, item := range items {
		e := item.Entry
		if installed[e.ID] && !e.Revoked && e.Version == "" && e.DownloadURL == "" && (e.Repo != "" || e.Repository != "") {
			jobs <- i
		}
	}
	close(jobs)
	workers := min(3, len(jobs))
	results := make(chan int, workers)
	for range workers {
		go func() {
			failed := 0
			for i := range jobs {
				e := &items[i].Entry
				lookupCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
				tag, err := lookup(lookupCtx, *e)
				cancel()
				version := strings.TrimPrefix(strings.TrimSpace(tag), "v")
				if err != nil || version == "" {
					failed++
					continue
				}
				if _, err := v12plugin.SatisfiesRange(version, "*"); err != nil {
					failed++
					continue
				}
				e.Version = version
				if publish != nil {
					publish(items[i])
				}
			}
			results <- failed
		}()
	}
	failed := 0
	for range workers {
		failed += <-results
	}
	return failed
}

func (a *app) refreshV12Registries() {
	urls := a.effectiveV12Registries()
	if len(urls) == 0 {
		a.v12UI.regEntries = nil
		a.v12UI.regErr = ""
		a.redraw()
		return
	}
	if a.v12UI.regFetching {
		return
	}
	installed := map[string]bool{}
	if a.v12Plugins != nil {
		for _, info := range a.v12Plugins.List() {
			installed[info.Manifest.ID] = true
		}
	}
	a.v12UI.regMirror = false
	a.v12UI.regFetching = true
	a.v12UI.regErr = ""
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		collected, fetchedNames, mirror, errs := a.fetchV12Registries(ctx, urls)
		if len(collected) > 0 && len(installed) > 0 {
			snapshot := slices.Clone(collected)
			a.post(func() {
				if len(a.v12UI.regEntries) == 0 {
					a.v12UI.regEntries = snapshot
					a.redraw()
				}
			})
		}
		failed := resolveMarketProgress(ctx, collected, installed, latestMarketTag, func(item v12RegistryItem) {
			a.post(func() {
				for i, existing := range a.v12UI.regEntries {
					if existing.RegistryURL == item.RegistryURL && existing.Entry.ID == item.Entry.ID {
						a.v12UI.regEntries[i] = item
						a.redraw()
						break
					}
				}
			})
		})
		a.post(func() {
			a.v12UI.regMirror = mirror
			a.v12UI.regFetching = false
			a.v12UI.regChecked = time.Time{}
			if len(errs) == 0 && failed == 0 && len(collected) > 0 {
				a.v12UI.regChecked = time.Now()
			}
			if len(collected) > 0 || len(errs) == 0 {
				a.v12UI.regEntries = collected
			}
			if len(fetchedNames) > 0 {
				if a.v12UI.regFetchedNames == nil {
					a.v12UI.regFetchedNames = map[string]string{}
				}
				maps.Copy(a.v12UI.regFetchedNames, fetchedNames)
			}
			if len(errs) > 0 {
				if len(collected) > 0 {
					a.v12UI.regErr = "部分源不可用，已显示其余结果：" + strings.Join(errs, "、")
				} else {
					a.v12UI.regErr = "插件源暂不可用：" + strings.Join(errs, "、") + "。请检查网络或代理后刷新。"
				}
			} else if failed > 0 {
				a.v12UI.regErr = fmt.Sprintf("%d 个插件未能获取发布版本，请重新检查更新", failed)
			}
			a.redraw()
		})
	}()
}

func (a *app) installLocalV12Plugin(path string) error {
	m := a.ensureV12Manager()
	targetRoot, dataDir := a.v12PluginsDir(), a.v12PluginDataDir()
	return a.pluginJob(func() (func(), error) {
		manifest, err := v12plugin.InstallLocalPackage(path, v12plugin.LocalInstallOptions{
			TargetRoot: targetRoot, DataDir: dataDir, HostVersion: v12plugin.CurrentHostVersion,
		})
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		depNote, depIDs := a.ensureV12Dependencies(ctx, m, manifest, path)
		if err := m.ScanAndLoad(); err != nil {
			return nil, err
		}
		_ = m.Enable(manifest.ID)
		for _, depID := range depIDs {
			_ = m.Enable(depID)
		}
		return func() {
			a.setV12PluginDisabledSetting(manifest.ID, false)
			for _, depID := range depIDs {
				a.setV12PluginDisabledSetting(depID, false)
			}
			a.changed()
			a.toast = "已安装插件：" + manifest.Name + " v" + manifest.Version + depNote
			a.redraw()
		}, nil
	})
}

var fetchOfficialNetEasePlugin = func(dir string) (*plugin.Pending, error) {
	return plugin.Fetch(netEaseRepo, dir)
}

func (a *app) installOfficialNetEaseFromMarket(item v12RegistryItem) {
	if a.plugins.dir == "" || a.v12UI.regInstalling != "" || a.v12UI.studio.removingID != "" {
		return
	}
	a.v12UI.regInstalling = accountSource
	a.v12UI.regErr = ""
	a.redraw()
	m := &a.plugins
	targetDir := m.dir
	old := m.installed[accountSource]
	go func() {
		p, err := fetchOfficialNetEasePlugin(targetDir)
		if err != nil {
			a.post(func() {
				a.v12UI.regInstalling = ""
				a.v12UI.regErr = "安装网易云官方插件失败：" + err.Error()
				a.say("v12-plugin", a.v12UI.regErr)
				a.redraw()
			})
			return
		}
		if p.Manifest.ID != accountSource || !p.Official || p.Manifest.Cloudy.Claims != accountSource {
			p.Discard()
			a.post(func() {
				a.v12UI.regInstalling = ""
				a.v12UI.regErr = errReservedSource.Error()
				a.say("v12-plugin", a.v12UI.regErr)
				a.redraw()
			})
			return
		}
		if err := p.Check(targetDir); err != nil {
			p.Discard()
			a.post(func() {
				a.v12UI.regInstalling = ""
				a.v12UI.regErr = "安装网易云官方插件失败：" + err.Error()
				a.say("v12-plugin", a.v12UI.regErr)
				a.redraw()
			})
			return
		}
		if old != nil {
			old.StopAndWait()
		}
		installErr := p.Install(targetDir)
		if installErr != nil && old == nil {
			p.Discard()
			a.post(func() {
				a.v12UI.regInstalling = ""
				a.v12UI.regErr = "安装网易云官方插件失败：" + installErr.Error()
				a.say("v12-plugin", a.v12UI.regErr)
				a.redraw()
			})
			return
		}
		finish, reloadErr := a.reloadPlugin(accountSource, filepath.Join(targetDir, accountSource), installErr)
		a.post(func() {
			a.v12UI.regInstalling = ""
			if finish != nil {
				finish()
				a.refreshPluginPlayer()
			}
			if reloadErr != nil {
				a.v12UI.regErr = "安装网易云官方插件失败：" + reloadErr.Error()
				a.say("v12-plugin", a.v12UI.regErr)
			} else {
				a.removeMisinstalledV12NetEase()
				a.toast = "已安装插件：" + p.Manifest.Name + " v" + p.Manifest.Version
			}
			a.redraw()
		})
	}()
}

// removeMisinstalledV12NetEase cleans up a legacy v12-plugins/netease folder
// once the official sourceplugin copy is active.
func (a *app) removeMisinstalledV12NetEase() {
	root := filepath.Clean(a.v12PluginsDir())
	legacy := filepath.Join(root, accountSource)
	if filepath.Dir(legacy) != root {
		return
	}
	if _, err := os.Stat(legacy); err != nil {
		return
	}
	if a.v12Plugins != nil {
		_ = a.v12Plugins.Uninstall(accountSource)
		return
	}
	_ = os.RemoveAll(legacy)
}

func (a *app) migrateMisinstalledV12NetEase() {
	if isolatedProfile || a.plugins.dir == "" {
		return
	}
	legacy := filepath.Join(a.v12PluginsDir(), accountSource)
	if _, err := os.Stat(legacy); err != nil {
		return
	}
	if a.plugins.installed[accountSource] != nil {
		go a.removeMisinstalledV12NetEase()
		return
	}
	log.Printf("[v12-plugin] detected misinstalled v12-plugins/%s; migrating to official sourceplugin channel", accountSource)
	a.installOfficialNetEaseFromMarket(v12RegistryItem{})
}

func (a *app) installV12RegistryEntry(item v12RegistryItem) {
	if strings.EqualFold(strings.TrimSpace(item.Entry.ID), accountSource) {
		a.installOfficialNetEaseFromMarket(item)
		return
	}
	if a.v12Plugins == nil || a.v12UI.regInstalling != "" || a.v12UI.studio.removingID != "" {
		return
	}
	item.Entry.Version = strings.TrimPrefix(strings.TrimSpace(item.Entry.Version), "v")
	a.v12UI.regInstalling = item.Entry.ID
	a.v12UI.regErr = ""
	a.redraw()
	targetRoot := a.v12PluginsDir()
	dataDir := a.v12PluginDataDir()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		manifest, usedMirror, err := a.installV12EntryWithFallback(ctx, item, targetRoot, dataDir)
		var depNote string
		var depIDs []string
		if err == nil {
			depNote, depIDs = a.ensureV12Dependencies(ctx, a.v12Plugins, manifest, "")
			err = a.v12Plugins.LoadDir(filepath.Join(targetRoot, manifest.ID))
			for _, depID := range depIDs {
				if depErr := a.v12Plugins.LoadDir(filepath.Join(targetRoot, depID)); depErr != nil {
					err = depErr
					break
				}
				_ = a.v12Plugins.Enable(depID)
			}
		}
		a.post(func() {
			a.v12UI.regInstalling = ""
			if err != nil {
				a.v12UI.regErr = "安装失败：" + err.Error()
				a.say("v12-plugin", a.v12UI.regErr)
			} else {
				if len(depIDs) > 0 {
					for _, depID := range depIDs {
						a.setV12PluginDisabledSetting(depID, false)
					}
					a.changed()
				}
				via := ""
				if usedMirror {
					via = "（经 Gitee 镜像）"
				}
				a.toast = "已安装插件：" + manifest.Name + " v" + manifest.Version + via + depNote
			}
			a.redraw()
		})
	}()
}

// defaultCompanionPluginURLs maps optional companion plugin IDs to their
// official release archives when not present locally or in a subscribed registry.
var defaultCompanionPluginURLs = map[string]string{
	ffmpegCompanionPluginID: "https://github.com/ysq-06/Cloudy-Multi/releases/download/ffmpeg-1.0.0/cloudy.media.ffmpeg-1.0.0-win-x64.zip",
}

// defaultCompanionPluginFallbackURLs provides mirror URLs (e.g. Gitee) tried in
// order when the primary companion archive URL cannot be reached.
var defaultCompanionPluginFallbackURLs = map[string][]string{
	ffmpegCompanionPluginID: {
		"https://gitee.com/shuoqi628/cloudy-plugins/releases/download/ffmpeg-1.0.0/cloudy.media.ffmpeg-1.0.0-win-x64.zip",
	},
}

const ffmpegCompanionPluginID = "cloudy.media.ffmpeg"

func pluginRequiredDependencies(m v12plugin.Manifest) []string {
	var deps []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || id == m.ID || slices.Contains(deps, id) {
			return
		}
		deps = append(deps, id)
	}
	for _, d := range m.Dependencies {
		add(d)
	}
	// Legacy Wallpaper Engine packages may omit explicit dependencies in manifest.json.
	idLower := strings.ToLower(m.ID)
	if idLower == "community.wallpaper-engine" || idLower == "example.wallpaper-engine-backdrop" || strings.Contains(idLower, "wallpaper") {
		add(ffmpegCompanionPluginID)
	}
	return deps
}

func findLocalDependencyPackage(sourcePath, depID string) string {
	if strings.TrimSpace(sourcePath) == "" || strings.TrimSpace(depID) == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Clean(sourcePath))
	if dir == "" || dir == "." {
		return ""
	}
	exactDir := filepath.Join(dir, depID)
	if st, err := os.Stat(exactDir); err == nil && st.IsDir() {
		if ok, _ := v12plugin.DetectLocalManifest(exactDir); ok {
			return exactDir
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	depLower := strings.ToLower(depID)
	for _, ent := range entries {
		name := ent.Name()
		lower := strings.ToLower(name)
		if !strings.HasPrefix(lower, depLower) {
			continue
		}
		full := filepath.Join(dir, name)
		if ent.IsDir() || strings.EqualFold(filepath.Ext(name), ".zip") {
			if ok, _ := v12plugin.DetectLocalManifest(full); ok {
				return full
			}
		}
	}
	return ""
}

func v12PluginInstalledOnDisk(targetRoot, id string) bool {
	dir := filepath.Join(targetRoot, id)
	if st, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil && st.Mode().IsRegular() {
		return true
	}
	st, err := os.Stat(filepath.Join(dir, "plugin.json"))
	return err == nil && st.Mode().IsRegular()
}

func (a *app) ensureV12Dependencies(ctx context.Context, mgr *v12plugin.Manager, m v12plugin.Manifest, sourcePath string) (note string, enableIDs []string) {
	deps := pluginRequiredDependencies(m)
	if len(deps) == 0 {
		return "", nil
	}
	targetRoot, dataDir := a.v12PluginsDir(), a.v12PluginDataDir()
	var installedNames []string
	var failed []string
	var regChecked bool
	regEntries := slices.Clone(a.v12UI.regEntries)

	for _, depID := range deps {
		if v12PluginInstalledOnDisk(targetRoot, depID) {
			enableIDs = append(enableIDs, depID)
			continue
		}
		// 1. Sibling local package next to the main plugin archive/directory.
		if localDep := findLocalDependencyPackage(sourcePath, depID); localDep != "" {
			dm, err := v12plugin.InstallLocalPackage(localDep, v12plugin.LocalInstallOptions{
				TargetRoot: targetRoot, DataDir: dataDir, HostVersion: v12plugin.CurrentHostVersion,
			})
			if err == nil {
				enableIDs = append(enableIDs, dm.ID)
				name := dm.Name
				if name == "" {
					name = dm.ID
				}
				installedNames = append(installedNames, name)
				continue
			}
			log.Printf("[v12-plugin] local dependency %s install failed: %v", depID, err)
		}
		// 2. Subscribed / official registry lookup (with Gitee mirror fallback).
		if !regChecked && len(regEntries) == 0 {
			regChecked = true
			items, _, _, _ := a.fetchV12Registries(ctx, a.effectiveV12Registries())
			regEntries = append(regEntries, items...)
		}
		var regMatch *v12RegistryItem
		for i := range regEntries {
			if regEntries[i].Entry.ID == depID {
				regMatch = &regEntries[i]
				break
			}
		}
		if regMatch != nil {
			dm, _, err := a.installV12EntryWithFallback(ctx, *regMatch, targetRoot, dataDir)
			if err == nil {
				enableIDs = append(enableIDs, dm.ID)
				name := dm.Name
				if name == "" {
					name = dm.ID
				}
				installedNames = append(installedNames, name)
				continue
			}
			log.Printf("[v12-plugin] registry dependency %s install failed: %v", depID, err)
		}
		// 3. Built-in companion release URL fallback (e.g. cloudy.media.ffmpeg, with Gitee mirror).
		var candidateURLs []string
		if primary := strings.TrimSpace(defaultCompanionPluginURLs[depID]); primary != "" {
			candidateURLs = append(candidateURLs, primary)
		}
		for _, fb := range defaultCompanionPluginFallbackURLs[depID] {
			if fb = strings.TrimSpace(fb); fb != "" && !slices.Contains(candidateURLs, fb) {
				candidateURLs = append(candidateURLs, fb)
			}
		}
		if len(candidateURLs) > 0 {
			var installed bool
			for _, dlURL := range candidateURLs {
				dm, err := v12plugin.InstallFromURL(ctx, dlURL, "", targetRoot)
				if err == nil {
					enableIDs = append(enableIDs, dm.ID)
					name := dm.Name
					if name == "" {
						name = dm.ID
					}
					installedNames = append(installedNames, name)
					installed = true
					break
				}
				log.Printf("[v12-plugin] companion dependency %s download from %s failed: %v", depID, dlURL, err)
			}
			if installed {
				continue
			}
			failed = append(failed, depID)
			continue
		}
		failed = append(failed, depID)
	}
	_ = mgr
	var parts []string
	if len(installedNames) > 0 {
		parts = append(parts, "已自动安装依赖："+strings.Join(installedNames, "、"))
	}
	if len(failed) > 0 {
		parts = append(parts, "未找到依赖："+strings.Join(failed, "、"))
	}
	if len(parts) > 0 {
		return "（" + strings.Join(parts, "；") + "）", enableIDs
	}
	return "", enableIDs
}

func v12ProvenanceBadge(info v12plugin.PluginInfo) string {
	switch info.Provenance.Basis {
	case v12plugin.ProvenanceBasisBundled:
		return "内置"
	case v12plugin.ProvenanceBasisRegistryRecord:
		if info.Provenance.SignatureStatus == v12plugin.SignatureVerified {
			return "已验签"
		}
		return "远程"
	default:
		return "本地"
	}
}

func v12ShortStatus(info v12plugin.PluginInfo) string {
	var state string
	switch info.Status {
	case v12plugin.StatusEnabled:
		state = "已启用"
	case v12plugin.StatusLoaded:
		state = "待激活"
	case v12plugin.StatusDisabled:
		state = "已停用"
	case v12plugin.StatusIncompatible:
		state = "不兼容"
	case v12plugin.StatusQuarantined:
		state = "已隔离"
	case v12plugin.StatusError:
		state = "异常"
	default:
		state = string(info.Status)
	}
	if v := strings.TrimSpace(info.Manifest.Version); v != "" {
		return state + " · v" + strings.TrimPrefix(v, "v")
	}
	return state
}

func v12StatusSummary(info v12plugin.PluginInfo) (string, bool) {
	var state string
	warn := false
	switch info.Status {
	case v12plugin.StatusEnabled:
		state = "已启用"
	case v12plugin.StatusLoaded:
		state = "待激活"
	case v12plugin.StatusDisabled:
		state = "已停用"
	case v12plugin.StatusIncompatible:
		state = "不兼容"
		warn = true
	case v12plugin.StatusQuarantined:
		state = "已隔离"
		warn = true
	case v12plugin.StatusError:
		state = "异常"
		warn = true
	default:
		state = string(info.Status)
	}
	desc := state + " · v" + info.Manifest.Version
	if info.Provenance.Basis == v12plugin.ProvenanceBasisRegistryRecord && info.Provenance.SignatureStatus == v12plugin.SignatureVerified && info.Provenance.SignerID != "" {
		desc += " · 已通过 " + info.Provenance.SignerID + " 公钥验签"
	}
	if info.Manifest.Description != "" {
		desc += " · " + info.Manifest.Description
	}
	if strings.TrimSpace(info.LastError) != "" {
		desc += "\n" + info.LastError
	}
	return desc, warn
}
