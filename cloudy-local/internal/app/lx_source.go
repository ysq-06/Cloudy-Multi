package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/source/multi"
)

type lxFileInput struct {
	Name    string
	Content string
}

type lxHealthState struct {
	checking    bool
	checked     bool
	ok          bool
	label       string
	resolvedURL string
	platforms   []string
	detail      string
}

const lxHealthCheckInterval = 10 * time.Minute

var (
	postLXUpdate           = (*app).post
	fetchLXURL             = lx.FetchImportContent
	probeLXEntryWithMirror = lx.CheckHealthWithMirrors
)

// ensureLXSourcesMigrated migrates legacy single-LX fields into LXSources.
func (a *app) ensureLXSourcesMigrated() {
	s := &a.settings
	if len(s.LXSources) == 0 && strings.TrimSpace(s.LXSourceURL) != "" {
		name := strings.TrimSpace(s.LXSourceName)
		if name == "" {
			name = "自定义洛雪音源"
		}
		entry := lx.Entry{
			ID:      "lx-legacy-1",
			Name:    name,
			BaseURL: strings.TrimSpace(s.LXSourceURL),
			APIKey:  strings.TrimSpace(s.LXSourceKey),
			Enabled: true,
		}
		s.LXSources = []lx.Entry{entry}
		s.SourceOrder = lx.NormalizeSourceOrderWithExtras(s.SourceOrder, s.LXSources, a.mountedPluginSourceIDs())
	} else {
		s.SourceOrder = lx.NormalizeSourceOrderWithExtras(s.SourceOrder, s.LXSources, a.mountedPluginSourceIDs())
	}
}

func (a *app) mountedPluginSourceIDs() []string {
	if a.plugins == nil {
		return nil
	}
	mounted := a.plugins.MountedSources()
	out := make([]string, 0, len(mounted))
	for _, sc := range mounted {
		if id := strings.TrimSpace(sc.Source.ID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func (a *app) mountedPluginSourceInfo(id string) (plugin.SourceCardInfo, bool) {
	if a.plugins == nil {
		return plugin.SourceCardInfo{}, false
	}
	for _, sc := range a.plugins.MountedSources() {
		if sc.Source.ID == id {
			return sc, true
		}
	}
	return plugin.SourceCardInfo{}, false
}

func (a *app) normalizedSourceOrder() []string {
	a.ensureLXSourcesMigrated()
	return a.settings.SourceOrder
}

// lxEntryPlatforms returns the detected or persisted platforms for entry.
func (a *app) lxEntryPlatforms(entry lx.Entry) []string {
	if st, ok := a.lxHealth[entry.ID]; ok && st.checked && st.ok && len(st.platforms) > 0 {
		return lx.NormalizePlatforms(st.platforms)
	}
	return lx.NormalizePlatforms(entry.Platforms)
}

func lxPlatformBadge(platforms []string) string {
	norm := lx.NormalizePlatforms(platforms)
	switch len(norm) {
	case 2:
		return "网易云 + QQ"
	case 1:
		if norm[0] == lx.SourceNetease {
			return "仅网易云"
		}
		return "仅 QQ"
	default:
		return "待检测分类"
	}
}

// syncLXSource pushes the current unified source order and multi-LX entries
// (including unavailable markers, mirror-resolved URLs, and platform classification)
// to Bridge.
func (a *app) syncLXSource() {
	a.ensureLXSourcesMigrated()
	order := slices.Clone(a.settings.SourceOrder)
	entries := slices.Clone(a.settings.LXSources)
	enabled := a.settings.LXSourceEnabled
	bestMatch := a.settings.LXQualityBestMatch
	unavailable := make(map[string]bool)
	resolved := make(map[string]string)
	supported := make(map[string][]string, len(entries))
	for _, entry := range entries {
		if ps := a.lxEntryPlatforms(entry); len(ps) > 0 {
			supported[entry.ID] = ps
		}
		if st, checked := a.lxHealth[entry.ID]; !checked || !st.checked {
			if entry.LastHealthOK != nil && !*entry.LastHealthOK {
				unavailable[entry.ID] = true
			}
		}
	}
	for id, st := range a.lxHealth {
		if !st.checked {
			continue
		}
		if !st.ok {
			unavailable[id] = true
		} else if st.resolvedURL != "" {
			resolved[id] = st.resolvedURL
		}
	}
	multiBridge.SetSourcePolicy(func() multi.SourcePolicy {
		return multi.SourcePolicy{
			Order:              order,
			LXEnabled:          enabled,
			LXQualityBestMatch: bestMatch,
			LXSources:          entries,
			Unavailable:        unavailable,
			ResolvedURLs:       resolved,
			SupportedPlatforms: supported,
		}
	})
}

func (a *app) nextLXEntryID(baseName string) string {
	existing := make(map[string]bool, len(a.settings.LXSources))
	for _, e := range a.settings.LXSources {
		existing[e.ID] = true
	}
	slug := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return '-'
	}, baseName)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "source"
	}
	for i := 1; ; i++ {
		cand := fmt.Sprintf("lx-%s-%d", slug, i)
		if cand == lx.SourceNetease || cand == lx.SourceQQ {
			continue
		}
		if !existing[cand] {
			return cand
		}
	}
}

func (a *app) upsertLXEntry(entry lx.Entry) {
	a.ensureLXSourcesMigrated()
	entry.Platforms = lx.NormalizePlatforms(entry.Platforms)
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == entry.ID {
			if len(entry.Platforms) == 0 {
				entry.Platforms = a.settings.LXSources[i].Platforms
			}
			a.settings.LXSources[i] = entry
			a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
			return
		}
	}
	for i := range a.settings.LXSources {
		if entry.Script != "" && a.settings.LXSources[i].Script != "" && a.settings.LXSources[i].Name == entry.Name {
			a.settings.LXSources[i].Script = entry.Script
			a.settings.LXSources[i].BaseURL = entry.BaseURL
			a.settings.LXSources[i].APIKey = entry.APIKey
			if len(entry.Platforms) > 0 {
				a.settings.LXSources[i].Platforms = entry.Platforms
			}
			a.settings.LXSources[i].Enabled = entry.Enabled
			a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
			return
		}
		if entry.BaseURL != "" && a.settings.LXSources[i].BaseURL == entry.BaseURL && a.settings.LXSources[i].APIKey == entry.APIKey {
			a.settings.LXSources[i].Name = entry.Name
			if len(entry.Platforms) > 0 {
				a.settings.LXSources[i].Platforms = entry.Platforms
			}
			a.settings.LXSources[i].Enabled = entry.Enabled
			a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
			return
		}
	}
	if entry.ID == "" {
		entry.ID = a.nextLXEntryID(entry.Name)
	}
	a.settings.LXSources = append(a.settings.LXSources, entry)
	a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
}

// importLXScriptContent imports one plain .js script (compatibility helper).
func (a *app) importLXScriptContent(raw string) error {
	n, errs := a.importLXFilesContent([]lxFileInput{{Name: "script.js", Content: raw}})
	if n == 0 && len(errs) > 0 {
		msg := errs[0]
		a.toast = msg
		a.redraw()
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// importLXFilesContent parses multiple .js LX scripts and/or .json exported bundles.
func (a *app) importLXFilesContent(files []lxFileInput) (imported int, errs []string) {
	a.ensureLXSourcesMigrated()
	var importedBundle *lx.ExportBundle
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name))
		if ext == ".json" || (ext == "" && strings.HasPrefix(strings.TrimSpace(f.Content), "{")) {
			bundle, err := lx.ParseBundle([]byte(f.Content))
			if err != nil {
				errs = append(errs, filepath.Base(f.Name)+": "+err.Error())
				continue
			}
			for _, e := range bundle.LXSources {
				a.upsertLXEntry(e)
				imported++
			}
			bCopy := bundle
			importedBundle = &bCopy
			continue
		}
		parsed, err := lx.ParseScript(f.Content)
		if err != nil {
			errs = append(errs, filepath.Base(f.Name)+": "+err.Error())
			continue
		}
		name := parsed.Name
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(f.Name), filepath.Ext(f.Name))
		}
		if name == "" {
			name = "洛雪脚本"
		}
		if parsed.Version != "" {
			name += " v" + parsed.Version
		}
		baseURL := parsed.BaseURL
		scriptContent := ""
		if parsed.IsJSBridge {
			baseURL = ""
			scriptContent = parsed.RawScript
		}
		a.upsertLXEntry(lx.Entry{
			ID:      a.nextLXEntryID(name),
			Name:    name,
			BaseURL: baseURL,
			APIKey:  parsed.APIKey,
			Script:  scriptContent,
			Enabled: true,
		})
		imported++
	}

	if importedBundle != nil {
		// Restore exact order from bundle while keeping any extra local entries.
		a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(importedBundle.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
	}
	if imported > 0 {
		a.settings.LXSourceEnabled = true
		if len(a.settings.LXSources) > 0 {
			last := a.settings.LXSources[len(a.settings.LXSources)-1]
			a.settings.LXSourceName = last.Name
			a.settings.LXSourceURL = last.BaseURL
			a.settings.LXSourceKey = last.APIKey
		}
		a.syncLXSource()
		a.settings.save()
		if len(errs) > 0 {
			a.toast = fmt.Sprintf("已导入 %d 个音源，%d 个失败", imported, len(errs))
		} else if imported == 1 && len(a.settings.LXSources) > 0 {
			a.toast = "已导入洛雪音源：" + a.settings.LXSources[len(a.settings.LXSources)-1].Name
		} else {
			a.toast = fmt.Sprintf("已批量导入 %d 个洛雪音源", imported)
		}
	} else if len(errs) > 0 {
		a.toast = errs[0]
	}
	a.redraw()
	return imported, errs
}

// importLXFromURL fetches an online .js script or .json bundle using the
// configured acceleration mirror and automatic fallback mirrors.
func (a *app) importLXFromURL() {
	rawURL := strings.TrimSpace(a.lxImportURL)
	if rawURL == "" {
		a.toast = "请先输入在线导入链接"
		a.redraw()
		return
	}
	if a.lxImportBusy {
		return
	}
	a.lxImportBusy = true
	a.toast = "正在在线获取音源配置…"
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	post := postLXUpdate
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		body, usedURL, err := fetchLXURL(ctx, rawURL, mirror)
		post(a, func() {
			a.lxImportBusy = false
			if err != nil {
				a.toast = err.Error()
				a.redraw()
				return
			}
			fileName := "online.js"
			if strings.HasSuffix(strings.ToLower(strings.Split(usedURL, "?")[0]), ".json") ||
				strings.HasPrefix(strings.TrimSpace(body), "{") {
				fileName = "online.json"
			}
			n, errs := a.importLXFilesContent([]lxFileInput{{Name: fileName, Content: body}})
			if n > 0 && len(errs) == 0 {
				a.lxImportURL = ""
				if usedURL != rawURL {
					a.toast = "已通过加速站点导入音源"
				}
			}
			if n > 0 && a.win != nil && !a.settings.LXManualHealthCheck {
				a.checkAllLXHealth(true)
			}
		})
	}()
}

// applyLXPlatforms updates persisted Platforms for id when the probe reports
// newly detected platforms, returning whether settings changed.
func (a *app) applyLXPlatforms(id string, platforms []string) bool {
	norm := lx.NormalizePlatforms(platforms)
	if len(norm) == 0 {
		return false
	}
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == id {
			if slices.Equal(lx.NormalizePlatforms(a.settings.LXSources[i].Platforms), norm) {
				return false
			}
			a.settings.LXSources[i].Platforms = norm
			return true
		}
	}
	return false
}

// applyLXHealthPersistence stores health check results (and newly detected
// platforms when healthy) in settings, returning whether settings changed.
func (a *app) applyLXHealthPersistence(id string, ok bool, label string, platforms []string) bool {
	changed := false
	for i := range a.settings.LXSources {
		e := &a.settings.LXSources[i]
		if e.ID != id {
			continue
		}
		if e.LastHealthOK == nil || *e.LastHealthOK != ok {
			v := ok
			e.LastHealthOK = &v
			changed = true
		}
		if e.LastHealthLabel != label {
			e.LastHealthLabel = label
			changed = true
		}
		if ok {
			norm := lx.NormalizePlatforms(platforms)
			if len(norm) > 0 && !slices.Equal(lx.NormalizePlatforms(e.Platforms), norm) {
				e.Platforms = norm
				changed = true
			}
		}
		break
	}
	return changed
}

// checkOneLXHealth probes a single LX entry (with mirror fallback) and updates
// its UI health state, platform classification, and Bridge routing policy.
func (a *app) checkOneLXHealth(id string) {
	a.ensureLXSourcesMigrated()
	var target *lx.Entry
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == id {
			e := a.settings.LXSources[i]
			target = &e
			break
		}
	}
	if target == nil {
		return
	}
	if a.lxHealth == nil {
		a.lxHealth = make(map[string]lxHealthState)
	}
	a.lxHealth[id] = lxHealthState{checking: true, label: "检测中…", platforms: target.Platforms}
	a.redraw()

	entry := *target
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	post := postLXUpdate
	go func() {
		res := probeLXEntryWithMirror(context.Background(), entry, mirror)
		post(a, func() {
			if a.lxHealth == nil {
				a.lxHealth = make(map[string]lxHealthState)
			}
			platforms := lx.NormalizePlatforms(res.Platforms)
			a.lxHealth[id] = lxHealthState{
				checked:     true,
				ok:          res.OK,
				label:       res.Label,
				resolvedURL: res.ResolvedURL,
				platforms:   platforms,
				detail:      res.Err,
			}
			if res.OK {
				multiBridge.ResetLXCircuit(id)
			}
			if a.applyLXHealthPersistence(id, res.OK, res.Label, platforms) {
				a.settings.save()
			}
			a.syncLXSource()
			if res.OK {
				a.toast = entry.Name + "：" + res.Label
			} else if res.Err != "" {
				a.toast = entry.Name + " 不可用（" + res.Err + "）"
			} else {
				a.toast = entry.Name + " 不可用"
			}
			a.redraw()
		})
	}()
}

// checkAllLXHealth probes every configured LX entry concurrently using mirror
// fallback and updates Bridge so unavailable entries are skipped at playback
// and each source is classified by supported platform (NetEase / QQ).
func (a *app) checkAllLXHealth(silent bool) {
	a.ensureLXSourcesMigrated()
	entries := slices.Clone(a.settings.LXSources)
	if len(entries) == 0 {
		if !silent {
			a.toast = "当前没有可检测的洛雪音源"
			a.redraw()
		}
		return
	}
	if a.lxHealth == nil {
		a.lxHealth = make(map[string]lxHealthState)
	}
	for _, e := range entries {
		prev := a.lxHealth[e.ID]
		prev.checking = true
		if prev.label == "" {
			prev.label = "检测中…"
		}
		a.lxHealth[e.ID] = prev
	}
	if !silent {
		a.toast = fmt.Sprintf("正在检测 %d 个洛雪音源畅通性…", len(entries))
	}
	a.redraw()

	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	post := postLXUpdate
	go func() {
		var wg sync.WaitGroup
		var okCount atomic.Int32
		for _, entry := range entries {
			wg.Add(1)
			go func(e lx.Entry) {
				defer wg.Done()
				res := probeLXEntryWithMirror(context.Background(), e, mirror)
				if res.OK {
					okCount.Add(1)
				}
				post(a, func() {
					if a.lxHealth == nil {
						a.lxHealth = make(map[string]lxHealthState)
					}
					platforms := lx.NormalizePlatforms(res.Platforms)
					a.lxHealth[e.ID] = lxHealthState{
						checked:     true,
						ok:          res.OK,
						label:       res.Label,
						resolvedURL: res.ResolvedURL,
						platforms:   platforms,
						detail:      res.Err,
					}
					if a.applyLXHealthPersistence(e.ID, res.OK, res.Label, platforms) {
						a.settings.save()
					}
					a.syncLXSource()
					a.redraw()
				})
			}(entry)
		}
		wg.Wait()
		n := int(okCount.Load())
		post(a, func() {
			multiBridge.ResetLXCircuit("")
			a.syncLXSource()
			if !silent {
				a.toast = fmt.Sprintf("畅通性检测完成：%d/%d 个可用", n, len(entries))
			}
			a.redraw()
		})
	}()
}

// startLXHealthMonitor periodically checks imported LX sources unless
// LXManualHealthCheck is enabled.
func (a *app) startLXHealthMonitor() {
	go func() {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		<-timer.C
		trigger := func() {
			a.post(func() {
				if a.settings.LXSourceEnabled && !a.settings.LXManualHealthCheck && len(a.settings.LXSources) > 0 {
					a.checkAllLXHealth(true)
				}
			})
		}
		trigger()
		ticker := time.NewTicker(lxHealthCheckInterval)
		defer ticker.Stop()
		for range ticker.C {
			trigger()
		}
	}()
}

// addManualLXSource adds one HTTP LX entry from the manual draft inputs.
func (a *app) addManualLXSource() bool {
	baseURL := strings.TrimSpace(a.lxDraftURL)
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		a.toast = "请输入以 http:// 或 https:// 开头的洛雪接口地址"
		a.redraw()
		return false
	}
	name := strings.TrimSpace(a.lxDraftName)
	if name == "" {
		name = "自定义洛雪音源"
	}
	a.upsertLXEntry(lx.Entry{
		ID:      a.nextLXEntryID(name),
		Name:    name,
		BaseURL: baseURL,
		APIKey:  strings.TrimSpace(a.lxDraftKey),
		Enabled: true,
	})
	a.settings.LXSourceEnabled = true
	a.lxDraftName, a.lxDraftURL, a.lxDraftKey = "", "", ""
	a.syncLXSource()
	a.settings.save()
	a.toast = "已添加洛雪音源：" + name
	a.redraw()
	if a.win != nil && !a.settings.LXManualHealthCheck {
		a.checkAllLXHealth(true)
	}
	return true
}

func (a *app) toggleLXSource(id string, on bool) {
	a.ensureLXSourcesMigrated()
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == id {
			a.settings.LXSources[i].Enabled = on
			a.syncLXSource()
			a.settings.save()
			a.redraw()
			return
		}
	}
}

func (a *app) removeLXSource(id string) {
	a.ensureLXSourcesMigrated()
	a.settings.LXSources = slices.DeleteFunc(a.settings.LXSources, func(e lx.Entry) bool { return e.ID == id })
	delete(a.lxHealth, id)
	a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
	a.syncLXSource()
	a.settings.save()
	a.toast = "已移除洛雪音源"
	a.redraw()
}

func (a *app) reorderSources(order []string) {
	a.ensureLXSourcesMigrated()
	a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(order, a.settings.LXSources, a.mountedPluginSourceIDs())
	a.syncLXSource()
	a.settings.save()
	a.redraw()
}

// exportLXBundleBytes serializes all imported LX sources and the unified source order.
func (a *app) exportLXBundleBytes() ([]byte, error) {
	a.ensureLXSourcesMigrated()
	if len(a.settings.LXSources) == 0 {
		return nil, fmt.Errorf("当前没有可导出的洛雪音源")
	}
	return lx.MarshalBundle(a.settings.SourceOrder, a.settings.LXSources)
}

// chooseLXScripts opens a multi-select picker for .js scripts or .json bundles.
func (a *app) chooseLXScripts() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "导入洛雪音源 (.js) 或批量配置 (.json)",
			Multiple: true,
			Filters: []mygo.FileFilter{
				{Name: "洛雪音源与配置", Extensions: []string{"js", "json"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		inputs := make([]lxFileInput, 0, len(paths))
		for _, p := range paths {
			data, readErr := os.ReadFile(p)
			if readErr != nil {
				continue
			}
			inputs = append(inputs, lxFileInput{Name: p, Content: string(data)})
		}
		if len(inputs) == 0 {
			a.post(func() { a.toast = "未能读取选中的文件" })
			return
		}
		a.post(func() {
			imported, _ := a.importLXFilesContent(inputs)
			if imported > 0 && a.win != nil && !a.settings.LXManualHealthCheck {
				a.checkAllLXHealth(true)
			}
		})
	}()
}

// exportLXSources prompts for a save path and writes all LX sources and order as JSON.
func (a *app) exportLXSources() {
	data, err := a.exportLXBundleBytes()
	if err != nil {
		a.toast = err.Error()
		a.redraw()
		return
	}
	win := a.win
	go func() {
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		if dir == "" {
			dir, _ = os.UserHomeDir()
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "批量导出洛雪音源与排序配置",
			ButtonLabel: "导出",
			DefaultPath: filepath.Join(dir, "cloudy-lx-sources.json"),
			Filters:     []mygo.FileFilter{{Name: "JSON 配置文件", Extensions: []string{"json"}}},
		})
		if err != nil || path == "" {
			return
		}
		if strings.ToLower(filepath.Ext(path)) != ".json" {
			path += ".json"
		}
		if writeErr := os.WriteFile(path, data, 0o600); writeErr != nil {
			a.post(func() { a.toast = "导出失败：" + writeErr.Error() })
			return
		}
		a.post(func() {
			a.toast = fmt.Sprintf("已导出 %d 个洛雪音源配置（含顺序）", len(a.settings.LXSources))
		})
	}()
}

func (a *app) sourceDisplayInfo(id string) (title, sub string, entry *lx.Entry) {
	switch id {
	case lx.SourceNetease:
		return "网易云音乐", "官方音源", nil
	case lx.SourceQQ:
		return "QQ 音乐", "官方音源", nil
	default:
		if sc, ok := a.mountedPluginSourceInfo(id); ok {
			title = strings.TrimSpace(sc.Source.Name)
			if title == "" {
				title = id
			}
			sub = "插件音源"
			if d := strings.TrimSpace(sc.Source.Detail); d != "" {
				sub = "插件音源 · " + d
			}
			return title, sub, nil
		}
		for i := range a.settings.LXSources {
			if e := &a.settings.LXSources[i]; e.ID == id {
				rawSub := e.BaseURL
				if rawSub == "" && strings.TrimSpace(e.Script) != "" {
					rawSub = "JS 音源脚本"
				}
				badge := lxPlatformBadge(a.lxEntryPlatforms(*e))
				if rawSub != "" {
					return e.Name, badge + " · " + rawSub, e
				}
				return e.Name, badge, e
			}
		}
		return id, "洛雪音源", nil
	}
}

func (a *app) sourceMatchesCategory(id, filter string) bool {
	if filter == "" || filter == "all" {
		return true
	}
	if id == lx.SourceNetease {
		return filter == lx.SourceNetease
	}
	if id == lx.SourceQQ {
		return filter == lx.SourceQQ
	}
	if _, ok := a.mountedPluginSourceInfo(id); ok {
		return filter == "plugin"
	}
	for _, e := range a.settings.LXSources {
		if e.ID != id {
			continue
		}
		st, hasHealth := a.lxHealth[e.ID]
		unavailable := (hasHealth && st.checked && !st.ok) ||
			((!hasHealth || !st.checked) && e.LastHealthOK != nil && !*e.LastHealthOK)
		ps := a.lxEntryPlatforms(e)
		switch filter {
		case lx.SourceNetease, lx.SourceQQ:
			return !unavailable && len(ps) > 0 && slices.Contains(ps, filter)
		case "other":
			return unavailable || len(ps) == 0
		}
		return false
	}
	return filter == "other"
}

// reorderSubset reorders visibleOrder[from] to index to and writes the updated
// visible items back into the slots they occupied in fullOrder.
func reorderSubset(fullOrder, visibleOrder []string, from, to int) []string {
	if from < 0 || from >= len(visibleOrder) || to < 0 || to >= len(visibleOrder) || from == to {
		return slices.Clone(fullOrder)
	}
	movedVisible := slices.Clone(visibleOrder)
	item := movedVisible[from]
	movedVisible = slices.Delete(movedVisible, from, from+1)
	movedVisible = slices.Insert(movedVisible, to, item)

	visSet := make(map[string]bool, len(visibleOrder))
	for _, id := range visibleOrder {
		visSet[id] = true
	}
	out := slices.Clone(fullOrder)
	vi := 0
	for i, id := range out {
		if visSet[id] && vi < len(movedVisible) {
			out[i] = movedVisible[vi]
			vi++
		}
	}
	return out
}

func (a *app) sourceOrderSummary() string {
	order := a.normalizedSourceOrder()
	names := make([]string, 0, len(order))
	for _, id := range order {
		title, _, _ := a.sourceDisplayInfo(id)
		names = append(names, title)
	}
	return strings.Join(names, " → ")
}

func (a *app) sourceOrderSettings(k *settingsKit) {
	c := k.c
	open := a.sourceDrawer
	label := "展开"
	if open {
		label = "收起"
	}
	k.opens("source-order-manage", label+"排序列表", "音源优先级与平台分类（网易云 / QQ / 洛雪 / 插件）", a.sourceOrderSummary(), open, func() { a.sourceDrawer = !open })
	if k.probe {
		return
	}
	drawer(c, "source-order-drawer", open, func() {
		ui.Box(c).Padding(0, 20, 16, 20).Children(func() { a.sourceOrderManager(c, k.ink) })
	})
}

func (a *app) sourceOrderManager(c *ui.Context, ink paneInk) {
	fullOrder := slices.Clone(a.normalizedSourceOrder())
	filter := a.sourceFilter
	if filter == "" {
		filter = "all"
	}

	var countNE, countQQ, countPlugin, countOther int
	for _, id := range fullOrder {
		if a.sourceMatchesCategory(id, lx.SourceNetease) {
			countNE++
		}
		if a.sourceMatchesCategory(id, lx.SourceQQ) {
			countQQ++
		}
		if a.sourceMatchesCategory(id, "plugin") {
			countPlugin++
		}
		if a.sourceMatchesCategory(id, "other") {
			countOther++
		}
	}

	order := make([]string, 0, len(fullOrder))
	for _, id := range fullOrder {
		if a.sourceMatchesCategory(id, filter) {
			order = append(order, id)
		}
	}

	const rowH, rowGap = float32(54), float32(6)
	const step = rowH + rowGap

	d := &a.sourceSort
	if d.dragging && !slices.Contains(order, d.id) {
		d.dragging = false
	}
	from, to := -1, -1
	if d.dragging {
		from = slices.Index(order, d.id)
		to = max(0, min(len(order)-1, from+int(math.Round(float64(d.dy/step)))))
	}
	slot := func(i int) int {
		switch {
		case from < 0 || i == from:
			return i
		case from < i && i <= to:
			return i - 1
		case to <= i && i < from:
			return i + 1
		}
		return i
	}
	glide := ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.15}}

	row := func(i int, id string) {
		title, sub, entry := a.sourceDisplayInfo(id)
		r := ui.Row(c.Key("src-"+id)).Absolute().Top(0).Left(0).Right(0).Height(rowH).Gap(10).Padding(6, 10, 6, 10).Radius(14).
			Background(ink.hover).AlignItems(ui.Center).Label("拖动排序 " + title).Cursor(ui.CursorGrab)
		dragged := d.dragging && d.id == id
		if _, dy, ok := r.Dragged(); ok {
			if !d.dragging || d.id != id {
				*d = sideSort{id: id, dragging: true}
			}
			d.dy += dy
			dragged = true
		}
		if _, _, ok := r.DragEnded(); ok && d.dragging && d.id == id {
			if from >= 0 && to != from {
				a.reorderSources(reorderSubset(fullOrder, order, from, to))
			}
			d.dragging, dragged = false, false
		}
		pose := ui.Pose{Y: float32(slot(i)) * step}
		if dragged {
			lo, hi := -float32(i)*step-6, float32(len(order)-1-i)*step+6
			pose = ui.Pose{Y: float32(i)*step + max(lo, min(hi, d.dy)), Scale: 1.02}
			lifted := ui.Hex("#ffffff")
			if a.pal.dark {
				lifted = ui.Hex("#323238")
			}
			r.Cursor(ui.CursorGrabbing).Shadow(0, 10, 24, -8, ui.RGBA(0, 0, 0, 0.35)).Background(lifted)
			r.AnimatePose(pose, ui.Animation{Spring: ui.SpringOptions{Duration: 70 * time.Millisecond}})
		} else {
			r.AnimatePose(pose, glide)
		}
		r.Children(func() {
			ui.Box(c).Size(14, 20).Shrink(0).Draw(func(p *ui.Painter, b ui.Rect) {
				for x := range 2 {
					for y := range 3 {
						p.Fill(ui.Rect{X: b.X + 3 + float32(x)*6, Y: b.Y + 3 + float32(y)*6, W: 2.5, H: 2.5}, ink.faint, 1.25)
					}
				}
			})
			ui.Textf(c, "%d.", slot(i)+1).FontSize(12.5).FontWeight(700).FontFeatures("tnum").TextColor(a.pal.accent).Shrink(0)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(ink.text).SingleLine()
				ui.Text(c, sub).FontSize(11.5).TextColor(ink.muted).SingleLine()
			})
			if entry != nil {
				if st, ok := a.lxHealth[entry.ID]; ok {
					col := ink.muted
					if st.checked {
						if st.ok {
							col = ui.RGB(42, 168, 92)
						} else {
							col = dangerColor
						}
					}
					ui.Text(c, st.label).FontSize(11.5).FontWeight(600).TextColor(col).Shrink(0)
				} else if entry.LastHealthOK != nil && entry.LastHealthLabel != "" {
					col := dangerColor
					if *entry.LastHealthOK {
						col = ui.RGB(42, 168, 92)
					}
					ui.Text(c, entry.LastHealthLabel).FontSize(11.5).FontWeight(600).TextColor(col).Shrink(0)
				}
				checking := a.lxHealth[entry.ID].checking
				if settingButton(c.Key("lx-ping-"+entry.ID), ink, "测速", nil, checking, false).Clicked() {
					a.checkOneLXHealth(entry.ID)
				}
				on := entry.Enabled
				if settingSwitch(c.Key("lx-on-"+entry.ID), &on).Label("启用 " + title).Changed() {
					a.toggleLXSource(entry.ID, on)
				}
				if iconButton(c.Key("lx-del-"+entry.ID), iconTrash, 16, ink.muted, "移除 "+title).Clicked() {
					a.removeLXSource(entry.ID)
				}
			}
		})
	}

	type filterTab struct {
		id    string
		label string
	}
	tabs := []filterTab{
		{id: "all", label: fmt.Sprintf("全部 (%d)", len(fullOrder))},
		{id: lx.SourceNetease, label: fmt.Sprintf("网易云 (%d)", countNE)},
		{id: lx.SourceQQ, label: fmt.Sprintf("QQ 音乐 (%d)", countQQ)},
	}
	if countPlugin > 0 || filter == "plugin" {
		tabs = append(tabs, filterTab{id: "plugin", label: fmt.Sprintf("插件扩展 (%d)", countPlugin)})
	}
	if countOther > 0 || filter == "other" {
		tabs = append(tabs, filterTab{id: "other", label: fmt.Sprintf("待分类/不可用 (%d)", countOther)})
	}

	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, tab := range tabs {
				tab := tab
				active := filter == tab.id
				btn := ui.ButtonBase(c.Key("src-filter-"+tab.id)).Height(28).PaddingX(12).Radius(999).AlignItems(ui.Center).Shrink(0).
					FocusRing(false).Label(tab.label)
				bg, fg := ink.hover, ink.muted
				edge := ink.line
				if active {
					bg = a.pal.accent.Alpha(0.16)
					fg = a.pal.accent
					edge = a.pal.accent.Alpha(0.45)
				} else if btn.Hovered() {
					bg = ink.press
					fg = ink.text
				}
				btn.Background(bg).Border(0.5, edge).TextColor(fg)
				btn.Children(func() {
					ui.Text(c, tab.label).FontSize(12).FontWeight(600).SingleLine()
				})
				if btn.Clicked() {
					a.sourceFilter = tab.id
					a.sourceSort.dragging = false
				}
			}
		})
		ui.Text(c, "拖动调整优先级（越靠前越优先；测速后自动识别并按网易云 / QQ 音乐分类）").FontSize(12).FontWeight(600).TextColor(ink.muted).Margin(2, 0, 2, 4)
		if len(order) == 0 {
			ui.Text(c, "暂无归类到此平台的音源，可点击“检测全部畅通性”自动识别分类").FontSize(12.5).TextColor(ink.muted).Margin(8, 0, 8, 4)
			return
		}
		ui.Box(c.Key("source-order-list-"+filter)).Height(float32(len(order))*step - rowGap).Children(func() {
			for i, id := range order {
				if !(d.dragging && d.id == id) {
					row(i, id)
				}
			}
			if from >= 0 {
				row(from, d.id)
			}
		})
	})
}

func (a *app) lxMirrorChoices() (labels, values []string, chosen string) {
	labels = []string{"自动轮询（默认）"}
	values = []string{""}
	for _, m := range lx.DefaultMirrors {
		labels = append(labels, strings.TrimRight(m, "/"))
		values = append(values, m)
	}
	labels = append(labels, "自定义")
	values = append(values, "__custom__")

	cur := strings.TrimSpace(a.settings.LXMirrorURL)
	if cur == "" {
		return labels, values, labels[0]
	}
	normCur := strings.TrimRight(cur, "/") + "/"
	for i, v := range values {
		if v != "" && v != "__custom__" && strings.TrimRight(v, "/")+"/" == normCur {
			return labels, values, labels[i]
		}
	}
	return labels, values, "自定义"
}
