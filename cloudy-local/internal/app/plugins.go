package app

import (
	"context"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"rsc.io/qr"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/plugins"
)

type pluginQRState struct {
	open        bool
	gen         int
	sourceID    string
	sourceName  string
	ticket      string
	code        *qr.Code
	status      string // "" | "waiting" | "scanned" | "confirmed" | "expired"
	scanner     string
	avatar      string
	err         string
	finished    bool
	cookieMode  bool
	cookieDraft string
	cookieBusy  bool
	cookieErr   string
}

type pluginUIState struct {
	expandedConfigID string
	expandedPermsID  string
	configDrafts     map[string]map[string]*string
	authSourceID     string
	authCookieDraft  string
	authStatuses     map[string]plugin.PluginAuthStatus
	qr               pluginQRState

	registryURLDraft  string
	registryIndices   map[string]*plugin.RegistryIndex
	registryErrors    map[string]string
	registryBusy      bool
	installingID      string
	githubRepoDraft   string
	githubInstallBusy bool
	lastQueueLen      int
	hasQueueLen       bool
}

const officialMultisourcePluginID = "cloudy.official.multisource"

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

func (a *app) pluginsRootDir() string {
	// Keep explicit temporary test sandboxes isolated per test.
	if a.settings.path != "" && isUnderTempDir(a.settings.path) {
		return filepath.Join(filepath.Dir(a.settings.path), "plugins")
	}
	if dir, ok := installPluginsDir(); ok {
		return dir
	}
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "plugins")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "plugins")
	}
	return filepath.Join(os.TempDir(), "cloudy-plugins")
}

func (a *app) pluginDataDir() string {
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "plugin-data")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "plugin-data")
	}
	return filepath.Join(os.TempDir(), "cloudy-plugin-data")
}

func clonePluginConfigs(src map[string]map[string]any) map[string]map[string]any {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(src))
	for k, v := range src {
		out[k] = maps.Clone(v)
	}
	return out
}

// initPlugins mounts the Plugin Manager without blocking window startup,
// extracting bundled official plugins on first launch and scanning local plugins.
func (a *app) initPlugins() {
	if a.plugins != nil {
		return
	}
	multiBridge.SetBuiltinNeteaseEnabled(!a.settings.DecoupleBuiltinNetease)
	pDir := a.pluginsRootDir()
	dDir := a.pluginDataDir()
	m := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: plugin.CurrentHostVersion,
		PluginsDir:  pDir,
		DataDir:     dDir,
		Bridge:      multiBridge,
		Host:        a.pluginHostBridge(),
		BundledIDs:  []string{officialMultisourcePluginID},
		DisabledIDs: slices.Clone(a.settings.DisabledPlugins),
		Configs:     clonePluginConfigs(a.settings.PluginConfigs),
		OnSourcesChanged: func() {
			a.onPluginSourcesChanged()
		},
	})
	a.plugins = m
	go func() {
		if err := plugins.EnsureOfficialPlugins(pDir); err != nil {
			log.Printf("[plugin] extract official plugins: %v", err)
		}
		if err := m.ScanAndLoad(); err != nil {
			log.Printf("[plugin] scan plugins: %v", err)
		}
		a.syncPluginPlayerState()
		a.post(func() {
			a.handlePluginSourcesChanged()
			a.refreshAllPluginAuthStatuses()
			a.redraw()
		})
	}()
}

func (a *app) handlePluginSourcesChanged() {
	a.syncLXSource()
	if !a.searchSourceAvailable(a.settings.SearchSource) {
		a.setSearchSource(multi.ModeAll)
	}
	a.redraw()
}

func (a *app) onPluginSourcesChanged() {
	if a.win == nil {
		a.handlePluginSourcesChanged()
		return
	}
	a.post(func() {
		a.handlePluginSourcesChanged()
	})
}

// unloadPlugins disposes every active plugin runtime cleanly before app exit.
func (a *app) unloadPlugins() {
	if a.plugins == nil {
		return
	}
	a.plugins.UnloadAll()
}

func (a *app) syncPluginPlayerState() {
	if a.plugins == nil || a.pl == nil {
		return
	}
	var snap plugin.PlayerSnapshot
	if tr := a.pl.Current(); tr != nil {
		artists := make([]string, 0, len(tr.Artists))
		for _, ar := range tr.Artists {
			if s := strings.TrimSpace(ar.Name); s != "" {
				artists = append(artists, s)
			}
		}
		src := "netease"
		if tr.LocalPath != "" {
			src = "local"
		} else if route, ok := multiBridge.LastRoute(tr.ID); ok && route.SourceID != "" {
			src = route.SourceID
		} else if multiBridge.IsQQTrack(tr.ID) {
			src = "qq"
		} else if multiBridge.IsExternalTrack(tr.ID) {
			src = "external"
		}
		durMs := tr.Duration
		if d := a.pl.Duration(); d > 0 {
			durMs = d.Milliseconds()
		}
		snap = plugin.PlayerSnapshot{
			TrackID:    tr.ID,
			Title:      tr.Name,
			Artist:     strings.Join(artists, " / "),
			Album:      tr.Album.Name,
			Source:     src,
			DurationMs: durMs,
			PositionMs: a.pl.Position().Milliseconds(),
			Playing:    a.pl.Playing(),
			Loading:    a.pl.Loading(),
			Paused:     !a.pl.Playing() && !a.pl.Loading(),
		}
	}
	a.plugins.UpdatePlayerSnapshot(snap)
	qLen := len(a.pl.Queue())
	if !a.pluginUI.hasQueueLen || a.pluginUI.lastQueueLen != qLen {
		a.pluginUI.hasQueueLen = true
		a.pluginUI.lastQueueLen = qLen
		a.plugins.NotifyQueueChanged(qLen)
	}
}

func (a *app) pluginInfos() []plugin.PluginInfo {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.List()
}

func (a *app) pluginSourceCards() []plugin.SourceCardInfo {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.Sources()
}

func (a *app) isPluginDisabled(id string) bool {
	return slices.Contains(a.settings.DisabledPlugins, id)
}

func (a *app) setPluginDisabledSetting(id string, disabled bool) {
	if disabled {
		if !slices.Contains(a.settings.DisabledPlugins, id) {
			a.settings.DisabledPlugins = append(a.settings.DisabledPlugins, id)
		}
		return
	}
	idx := slices.Index(a.settings.DisabledPlugins, id)
	if idx >= 0 {
		a.settings.DisabledPlugins = slices.Delete(a.settings.DisabledPlugins, idx, idx+1)
	}
	if a.settings.DisabledPlugins == nil {
		a.settings.DisabledPlugins = []string{}
	}
}

func (a *app) togglePlugin(id string, enable bool) {
	a.setPluginDisabledSetting(id, !enable)
	a.changed()
	if a.plugins == nil {
		a.redraw()
		return
	}
	if enable {
		if err := a.plugins.Enable(id); err != nil {
			a.toast = "启用插件失败：" + err.Error()
		} else {
			a.toast = "已启用插件 " + id
			a.refreshAllPluginAuthStatuses()
		}
	} else {
		if err := a.plugins.Disable(id); err != nil {
			a.toast = "停用插件失败：" + err.Error()
		} else {
			a.toast = "已停用插件 " + id
			if !a.searchSourceAvailable(a.settings.SearchSource) {
				a.setSearchSource(multi.ModeAll)
			}
		}
	}
	a.redraw()
}

func (a *app) searchSourceAvailable(value string) bool {
	if value == "" || value == multi.ModeAll {
		return true
	}
	for _, opt := range a.activeSearchSources(netease.SearchSongs) {
		if opt.value == value {
			return true
		}
	}
	return false
}

func (a *app) reloadPlugin(id string) {
	if a.plugins == nil {
		return
	}
	if err := a.plugins.Reload(id); err != nil {
		a.toast = "重载插件失败：" + err.Error()
	} else {
		a.toast = "已重载插件 " + id
		a.refreshAllPluginAuthStatuses()
	}
	a.redraw()
}

func (a *app) rescanPlugins() {
	if a.plugins == nil {
		a.initPlugins()
		return
	}
	if err := plugins.EnsureOfficialPlugins(a.plugins.PluginsDir()); err != nil {
		a.toast = "释放官方插件失败：" + err.Error()
		a.redraw()
		return
	}
	if err := a.plugins.ScanAndLoad(); err != nil {
		a.toast = "扫描插件失败：" + err.Error()
	} else {
		a.toast = "插件目录已重新扫描"
		a.refreshAllPluginAuthStatuses()
	}
	a.redraw()
}

func (a *app) openPluginsDir() {
	dir := a.pluginsRootDir()
	if a.plugins != nil && a.plugins.PluginsDir() != "" {
		dir = a.plugins.PluginsDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.toast = "无法创建插件目录：" + err.Error()
		a.redraw()
		return
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		a.toast = "打开插件目录失败：" + err.Error()
		a.redraw()
	}
}

func (a *app) pluginConfigValue(pluginID string, field plugin.ConfigField) any {
	if a.settings.PluginConfigs != nil {
		if m := a.settings.PluginConfigs[pluginID]; m != nil {
			if val, ok := m[field.Key]; ok {
				return val
			}
		}
	}
	return field.Default
}

func (a *app) pluginConfigBool(pluginID string, field plugin.ConfigField) bool {
	if v, ok := a.pluginConfigValue(pluginID, field).(bool); ok {
		return v
	}
	return false
}

func (a *app) pluginConfigString(pluginID string, field plugin.ConfigField) string {
	val := a.pluginConfigValue(pluginID, field)
	if val == nil {
		return ""
	}
	return fmt.Sprint(val)
}

func (a *app) pluginConfigDraftPtr(pluginID string, field plugin.ConfigField) *string {
	if a.pluginUI.configDrafts == nil {
		a.pluginUI.configDrafts = make(map[string]map[string]*string)
	}
	m := a.pluginUI.configDrafts[pluginID]
	if m == nil {
		m = make(map[string]*string)
		a.pluginUI.configDrafts[pluginID] = m
	}
	ptr, ok := m[field.Key]
	if !ok {
		initial := a.pluginConfigString(pluginID, field)
		ptr = &initial
		m[field.Key] = ptr
	}
	return ptr
}

func (a *app) savePluginConfigField(pluginID string, field plugin.ConfigField, val any) {
	if field.Type == "number" {
		if s, ok := val.(string); ok {
			if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
				val = n
			} else {
				a.toast = field.Label + " 需要有效的数字"
				a.redraw()
				return
			}
		}
	}
	if a.settings.PluginConfigs == nil {
		a.settings.PluginConfigs = make(map[string]map[string]any)
	}
	if a.settings.PluginConfigs[pluginID] == nil {
		a.settings.PluginConfigs[pluginID] = make(map[string]any)
	}
	a.settings.PluginConfigs[pluginID][field.Key] = val
	a.changed()
	if a.plugins != nil {
		a.plugins.SetPluginConfig(pluginID, map[string]any{field.Key: val})
		if !a.searchSourceAvailable(a.settings.SearchSource) {
			a.setSearchSource(multi.ModeAll)
		}
	}
	a.toast = "已保存扩展配置：" + field.Label
	a.redraw()
}

func (a *app) refreshAllPluginAuthStatuses() {
	if a.plugins == nil {
		return
	}
	if a.pluginUI.authStatuses == nil {
		a.pluginUI.authStatuses = make(map[string]plugin.PluginAuthStatus)
	}
	cards := a.plugins.Sources()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for _, sc := range cards {
		if sc.PluginStatus != plugin.StatusEnabled || !a.plugins.HasAuth(sc.Source.ID) {
			continue
		}
		if st, err := a.plugins.AuthStatus(ctx, sc.Source.ID); err == nil {
			a.pluginUI.authStatuses[sc.Source.ID] = st
		}
	}
}

func (a *app) openPluginLogin(sourceID, sourceName string) {
	if a.plugins == nil || !a.plugins.HasAuth(sourceID) {
		return
	}
	gen := a.pluginUI.qr.gen + 1
	a.pluginUI.qr = pluginQRState{
		open:       true,
		gen:        gen,
		sourceID:   sourceID,
		sourceName: sourceName,
	}
	if a.pluginUI.authStatuses != nil {
		if st, ok := a.pluginUI.authStatuses[sourceID]; ok && st.SupportsCookie && !st.SupportsQR {
			a.pluginUI.qr.cookieMode = true
			a.redraw()
			return
		}
	}
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		sess, err := a.plugins.StartAuthQR(ctx, sourceID)
		cancel()
		var code *qr.Code
		if err == nil {
			if strings.TrimSpace(sess.URL) == "" || strings.TrimSpace(sess.Ticket) == "" {
				err = fmt.Errorf("未返回有效的扫码会话")
			} else {
				code, err = qr.Encode(sess.URL, qr.M)
			}
		}
		interval := time.Duration(sess.PollIntervalMs) * time.Millisecond
		if interval < time.Second {
			interval = 1500 * time.Millisecond
		}
		a.post(func() {
			q := &a.pluginUI.qr
			if gen != q.gen || !q.open {
				return
			}
			if err != nil {
				q.err = "无法获取二维码：" + err.Error()
				return
			}
			q.ticket = sess.Ticket
			q.code = code
			q.status = "waiting"
			a.pollPluginQR(gen, sourceID, sess.Ticket, interval)
		})
	}()
}

func (a *app) pollPluginQR(gen int, sourceID, ticket string, interval time.Duration) {
	go func() {
		for {
			time.Sleep(interval)
			if a.plugins == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			res, err := a.plugins.PollAuthQR(ctx, sourceID, ticket)
			cancel()

			doneCh := make(chan bool, 1)
			a.post(func() {
				q := &a.pluginUI.qr
				if gen != q.gen || !q.open || q.cookieMode {
					doneCh <- true
					return
				}
				if err != nil {
					if res.Message != "" {
						q.err = res.Message
					}
					doneCh <- q.err != ""
					return
				}
				if res.AccountName != "" {
					q.scanner = res.AccountName
				}
				if res.AvatarURL != "" {
					q.avatar = res.AvatarURL
				}
				switch {
				case res.Done && (res.Status == "confirmed" || res.Status == ""):
					q.status = "confirmed"
					q.finished = true
					a.refreshAllPluginAuthStatuses()
					a.closePluginQRSoon(gen)
					doneCh <- true
					return
				case res.Done && res.Status == "expired":
					q.status = "expired"
					if res.Message != "" {
						q.err = res.Message
					} else {
						q.err = "二维码已失效"
					}
					doneCh <- true
					return
				case res.Status == "scanned":
					q.status = "scanned"
				default:
					q.status = "waiting"
				}
				doneCh <- false
			})
			if <-doneCh {
				return
			}
		}
	}()
}

func (a *app) closePluginQRSoon(gen int) {
	go func() {
		time.Sleep(1100 * time.Millisecond)
		a.post(func() {
			if gen == a.pluginUI.qr.gen {
				a.pluginUI.qr.open = false
				a.toast = "已完成 " + a.pluginUI.qr.sourceName + " 登录"
			}
		})
	}()
}

func (a *app) submitPluginQRCookie() {
	if a.plugins == nil {
		return
	}
	q := &a.pluginUI.qr
	raw := strings.TrimSpace(q.cookieDraft)
	if raw == "" || q.cookieBusy {
		return
	}
	q.cookieBusy = true
	q.cookieErr = ""
	gen := q.gen
	sourceID := q.sourceID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		err := a.plugins.SetAuthCookie(ctx, sourceID, raw)
		var st plugin.PluginAuthStatus
		if err == nil {
			st, _ = a.plugins.AuthStatus(ctx, sourceID)
		}
		cancel()
		a.post(func() {
			q := &a.pluginUI.qr
			if gen != q.gen {
				return
			}
			q.cookieBusy = false
			if err != nil {
				q.cookieErr = err.Error()
				return
			}
			if a.pluginUI.authStatuses == nil {
				a.pluginUI.authStatuses = make(map[string]plugin.PluginAuthStatus)
			}
			a.pluginUI.authStatuses[sourceID] = st
			q.cookieDraft = ""
			q.finished = true
			q.status = "confirmed"
			q.scanner = st.AccountName
			q.avatar = st.AvatarURL
			a.closePluginQRSoon(gen)
		})
	}()
}

func (a *app) savePluginAuthCookie(sourceID string) {
	if a.plugins == nil {
		return
	}
	raw := strings.TrimSpace(a.pluginUI.authCookieDraft)
	if raw == "" {
		a.toast = "Cookie 不能为空"
		a.redraw()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.plugins.SetAuthCookie(ctx, sourceID, raw); err != nil {
		a.toast = "保存 Cookie 失败：" + err.Error()
		a.redraw()
		return
	}
	if st, err := a.plugins.AuthStatus(ctx, sourceID); err == nil {
		if a.pluginUI.authStatuses == nil {
			a.pluginUI.authStatuses = make(map[string]plugin.PluginAuthStatus)
		}
		a.pluginUI.authStatuses[sourceID] = st
	}
	a.pluginUI.authCookieDraft = ""
	a.pluginUI.authSourceID = ""
	a.toast = "已保存 " + strings.ToUpper(sourceID) + " 登录凭据"
	a.redraw()
}

func (a *app) logoutPluginAuth(sourceID string) {
	if a.plugins == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.plugins.LogoutAuth(ctx, sourceID); err != nil {
		a.toast = "清除凭据失败：" + err.Error()
		a.redraw()
		return
	}
	if a.pluginUI.authStatuses == nil {
		a.pluginUI.authStatuses = make(map[string]plugin.PluginAuthStatus)
	}
	a.pluginUI.authStatuses[sourceID] = plugin.PluginAuthStatus{SourceID: sourceID, LoggedIn: false}
	if a.pluginUI.authSourceID == sourceID {
		a.pluginUI.authSourceID = ""
		a.pluginUI.authCookieDraft = ""
	}
	a.toast = "已清除 " + strings.ToUpper(sourceID) + " 登录凭据"
	a.redraw()
}

func (a *app) addPluginRegistry() {
	raw := strings.TrimSpace(a.pluginUI.registryURLDraft)
	if raw == "" || (!strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://")) {
		a.toast = "请输入合法的 http:// 或 https:// 插件源 JSON 链接"
		a.redraw()
		return
	}
	if !slices.Contains(a.settings.PluginRegistries, raw) {
		a.settings.PluginRegistries = append(a.settings.PluginRegistries, raw)
		a.changed()
	}
	a.pluginUI.registryURLDraft = ""
	a.refreshPluginRegistries()
}

func (a *app) removePluginRegistry(regURL string) {
	idx := slices.Index(a.settings.PluginRegistries, regURL)
	if idx >= 0 {
		a.settings.PluginRegistries = slices.Delete(a.settings.PluginRegistries, idx, idx+1)
		a.changed()
	}
	delete(a.pluginUI.registryIndices, regURL)
	delete(a.pluginUI.registryErrors, regURL)
	a.redraw()
}

func (a *app) refreshPluginRegistrySync(ctx context.Context, urls []string) {
	indices := make(map[string]*plugin.RegistryIndex, len(urls))
	errs := make(map[string]string)
	for _, u := range urls {
		idx, err := plugin.FetchRegistry(ctx, u)
		if err != nil {
			errs[u] = err.Error()
		} else {
			indices[u] = idx
		}
	}
	a.pluginUI.registryIndices = indices
	a.pluginUI.registryErrors = errs
	a.pluginUI.registryBusy = false
}

func (a *app) refreshPluginRegistries() {
	urls := slices.Clone(a.settings.PluginRegistries)
	if len(urls) == 0 {
		a.toast = "请先添加远程插件源 URL"
		a.redraw()
		return
	}
	a.pluginUI.registryBusy = true
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()
		indices := make(map[string]*plugin.RegistryIndex, len(urls))
		errs := make(map[string]string)
		for _, u := range urls {
			idx, err := plugin.FetchRegistry(ctx, u)
			if err != nil {
				errs[u] = err.Error()
			} else {
				indices[u] = idx
			}
		}
		a.post(func() {
			a.pluginUI.registryIndices = indices
			a.pluginUI.registryErrors = errs
			a.pluginUI.registryBusy = false
			a.redraw()
		})
	}()
}

func (a *app) clearPluginData(id string) {
	if a.plugins == nil {
		return
	}
	if err := a.plugins.ClearPluginData(id); err != nil {
		a.toast = "清除插件数据失败：" + err.Error()
		a.redraw()
		return
	}
	a.toast = "已清除插件 " + id + " 的本地数据与凭据"
	a.refreshAllPluginAuthStatuses()
	a.redraw()
}

func (a *app) installRegistryEntrySync(ctx context.Context, regURL string, entry plugin.RegistryEntry) error {
	pDir := a.pluginsRootDir()
	if a.plugins != nil && a.plugins.PluginsDir() != "" {
		pDir = a.plugins.PluginsDir()
	}
	m, err := plugin.InstallRegistryEntry(ctx, plugin.RegistryInstallOptions{
		RegistryURL:       regURL,
		TargetRoot:        pDir,
		DataDir:           a.pluginDataDir(),
		HostVersion:       plugin.CurrentHostVersion,
		TrustedPublicKeys: plugin.DefaultTrustedPublicKeys(),
	}, entry)
	if err != nil {
		return err
	}
	if a.plugins != nil {
		_ = a.plugins.LoadDir(filepath.Join(pDir, m.ID))
		if !a.isPluginDisabled(m.ID) {
			_ = a.plugins.Enable(m.ID)
		}
	}
	return nil
}

func (a *app) setDecoupleBuiltinNetease(decouple bool) {
	a.settings.DecoupleBuiltinNetease = decouple
	a.changed()
	multiBridge.SetBuiltinNeteaseEnabled(!decouple)
	a.handlePluginSourcesChanged()
	if decouple {
		a.toast = "已解耦内置网易云音乐音源（可通过插件提供网易云音乐或其他音源）"
	} else {
		a.toast = "已恢复内置网易云音乐音源"
	}
	a.redraw()
}

func (a *app) installPluginFromGitHub(repoSpec string) {
	spec := strings.TrimSpace(repoSpec)
	if spec == "" || a.pluginUI.githubInstallBusy {
		return
	}
	if _, _, ok := plugin.ParseGitHubRepo(spec); !ok {
		a.toast = "请输入合法的 GitHub 仓库（例如 owner/repo）"
		a.redraw()
		return
	}
	a.pluginUI.githubInstallBusy = true
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		pDir := a.pluginsRootDir()
		if a.plugins != nil && a.plugins.PluginsDir() != "" {
			pDir = a.plugins.PluginsDir()
		}
		m, err := plugin.InstallFromGitHubRepo(ctx, spec, plugin.RegistryInstallOptions{
			TargetRoot:        pDir,
			DataDir:           a.pluginDataDir(),
			HostVersion:       plugin.CurrentHostVersion,
			TrustedPublicKeys: plugin.DefaultTrustedPublicKeys(),
		})
		if err == nil && a.plugins != nil {
			_ = a.plugins.LoadDir(filepath.Join(pDir, m.ID))
			if !a.isPluginDisabled(m.ID) {
				_ = a.plugins.Enable(m.ID)
			}
		}
		a.post(func() {
			a.pluginUI.githubInstallBusy = false
			if err != nil {
				a.toast = "从 GitHub 安装插件失败：" + err.Error()
			} else {
				a.pluginUI.githubRepoDraft = ""
				a.toast = "已安装并加载插件：" + m.Name
				a.refreshAllPluginAuthStatuses()
			}
			a.redraw()
		})
	}()
}

func (a *app) installPluginFromRegistry(regURL string, entry plugin.RegistryEntry) {
	if a.pluginUI.installingID != "" {
		return
	}
	a.pluginUI.installingID = entry.ID
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := a.installRegistryEntrySync(ctx, regURL, entry)
		a.post(func() {
			a.pluginUI.installingID = ""
			if err != nil {
				a.toast = "安装插件失败：" + err.Error()
			} else {
				a.toast = "已安装并加载插件：" + entry.Name
				a.refreshAllPluginAuthStatuses()
			}
			a.redraw()
		})
	}()
}
