package app

import (
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/plugins"
)

func (a *app) pluginsRootDir() string {
	if a.settings.path != "" {
		return filepath.Join(filepath.Dir(a.settings.path), "plugins")
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		return filepath.Join(dir, "plugins")
	}
	return filepath.Join(os.TempDir(), "cloudy-plugins")
}

func (a *app) pluginDataDir() string {
	return filepath.Join(filepath.Dir(a.pluginsRootDir()), "plugin-data")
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

// initPlugins mounts the v1.10 Plugin Manager without blocking window startup,
// extracting bundled official plugins on first launch and scanning local plugins.
func (a *app) initPlugins() {
	if a.plugins != nil {
		return
	}
	pDir := a.pluginsRootDir()
	dDir := a.pluginDataDir()
	m := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: plugin.CurrentHostVersion,
		PluginsDir:  pDir,
		DataDir:     dDir,
		Bridge:      multiBridge,
		DisabledIDs: slices.Clone(a.settings.DisabledPlugins),
		Configs:     clonePluginConfigs(a.settings.PluginConfigs),
	})
	a.plugins = m
	go func() {
		if err := plugins.EnsureOfficialPlugins(pDir); err != nil {
			log.Printf("[plugin] extract official plugins: %v", err)
		}
		if err := m.ScanAndLoad(); err != nil {
			log.Printf("[plugin] scan plugins: %v", err)
		}
		a.post(a.redraw)
	}()
}

// unloadPlugins disposes every active plugin runtime cleanly before app exit.
func (a *app) unloadPlugins() {
	if a.plugins == nil {
		return
	}
	a.plugins.UnloadAll()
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
