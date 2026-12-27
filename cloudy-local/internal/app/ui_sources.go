package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/lx"
)

type lxFileInput struct {
	Name      string
	Content   string
	SourceURL string
}

type lxHealthState struct {
	checking bool
	ok       bool
	has      bool
	label    string
}

type pluginAuthCacheEntry struct {
	checking    bool
	loaded      bool
	loggedIn    bool
	accountName string
	avatarURL   string
	err         string
	checkedAt   time.Time
}

type pluginQRState struct {
	open        bool
	isUpstream  bool
	gen         int
	sourceID    string
	sourceName  string
	ticket      string
	qrURL       string
	code        *qr.Code
	status      string
	waitHint    string
	accountName string
	avatarURL   string
	errMsg      string
	finished    bool
	cookieMode  bool
	cookieDraft string
	cookieBusy  bool
	cookieErr   string
	cancel      context.CancelFunc
}

type sourcesUIState struct {
	lxHeaders           []lxHeaderCache
	lxImportURL         string
	lxImportBusy        bool
	lxUpdateAllBusy     bool
	lxUpdatingByID      map[string]bool
	lxHealthAll         bool
	lxHealthByID        map[string]lxHealthState
	lxManualOpen        bool
	lxManualName        string
	lxManualURL         string
	lxManualKey         string
	sourceFilter        string
	sourceListCollapsed bool
	sort                sideSort
	authCache           map[string]pluginAuthCacheEntry
	upstreamAuthCache   map[string]pluginAuthCacheEntry
	pluginQR            pluginQRState
}

var (
	fetchLXURL             = lx.FetchImportContent
	probeLXEntryWithMirror = lx.CheckHealthWithMirrors
)

func pluginFieldAuthSourceID(key string) string {
	trimmed := strings.TrimSpace(key)
	if !strings.HasPrefix(trimmed, "enable") || len(trimmed) <= len("enable") {
		return ""
	}
	return strings.ToLower(trimmed[len("enable"):])
}

func (a *app) mountedPluginSourceIDs() []string {
	var out []string
	if a.v12Plugins != nil {
		for _, sc := range a.v12Plugins.MountedSources() {
			id := strings.TrimSpace(sc.Source.ID)
			low := strings.ToLower(id)
			if id == "" || low == music.NetEase || low == music.Local || low == "qq" || strings.HasPrefix(low, "lx.") {
				continue
			}
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	for id, p := range a.plugins.installed {
		if id == "" || id == music.NetEase || id == music.Local || id == "qq" {
			continue
		}
		if p != nil && pluginActive(p) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, s := range sources.All() {
		id := strings.TrimSpace(s.Info().ID)
		if id == "" || id == music.NetEase || id == music.Local || id == "qq" || strings.HasPrefix(id, "lx.") {
			continue
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

type lxHeaderCache struct {
	head string
	meta lx.ScriptMetadata
}

func (a *app) ensureLXSourcesMigrated() {
	s := &a.settings
	if len(s.LXSources) == 0 && strings.TrimSpace(s.LXSourceURL) != "" {
		name := strings.TrimSpace(s.LXSourceName)
		if name == "" {
			name = "洛雪脚本"
		}
		s.LXSources = []lx.Entry{{
			ID:        "lx-migrated-1",
			Name:      name,
			BaseURL:   strings.TrimSpace(s.LXSourceURL),
			APIKey:    strings.TrimSpace(s.LXSourceKey),
			Platforms: []string{lx.SourceNetease, lx.SourceQQ},
			Enabled:   true,
		}}
	}
	// This also runs while drawing settings. Cache missing tags as well as
	// present ones so older scripts aren't scanned on every frame.
	if len(a.sourcesUI.lxHeaders) != len(s.LXSources) {
		a.sourcesUI.lxHeaders = make([]lxHeaderCache, len(s.LXSources))
	}
	for i := range s.LXSources {
		script := s.LXSources[i].Script
		if strings.TrimSpace(script) == "" {
			continue
		}
		needUpd := lx.NormalizeUpdateURL(s.LXSources[i].UpdateURL) == ""
		needHome := strings.TrimSpace(s.LXSources[i].Homepage) == ""
		needVer := strings.TrimSpace(s.LXSources[i].Version) == ""
		if !needUpd && !needHome && !needVer {
			continue
		}
		head := script
		if len(head) > 8192 {
			head = head[:8192]
		}
		if !strings.Contains(head, "@") {
			continue
		}
		cached := &a.sourcesUI.lxHeaders[i]
		if cached.head != head {
			cached.head = strings.Clone(head)
			cached.meta = lx.ParseScriptMetadata(cached.head)
		}
		meta := cached.meta
		if needUpd && meta.UpdateURL != "" {
			s.LXSources[i].UpdateURL = meta.UpdateURL
		}
		if needHome && meta.Homepage != "" {
			s.LXSources[i].Homepage = meta.Homepage
		}
		if needVer && meta.Version != "" {
			s.LXSources[i].Version = meta.Version
		}
	}
	s.SourceOrder = lx.NormalizeSourceOrderWithExtras(s.SourceOrder, s.LXSources, a.mountedPluginSourceIDs())
}

func (a *app) normalizedSourceOrder() []string {
	a.ensureLXSourcesMigrated()
	return a.settings.SourceOrder
}

func (a *app) moveSourceOrder(id string, delta int) {
	order := slices.Clone(a.normalizedSourceOrder())
	idx := slices.Index(order, id)
	if idx < 0 {
		return
	}
	nextIdx := idx + delta
	if nextIdx < 0 || nextIdx >= len(order) {
		return
	}
	order[idx], order[nextIdx] = order[nextIdx], order[idx]
	a.settings.SourceOrder = order
	a.changed()
	a.redraw()
}

// reorderSourceOrder moves visible[from] to visible[to] inside full order while
// preserving the positions and relative order of any filtered-out items.
func reorderSourceOrder(order, visible []string, from, to int) []string {
	out := slices.Clone(order)
	if from < 0 || from >= len(visible) || to < 0 || to >= len(visible) || from == to {
		return out
	}
	slots := make([]int, 0, len(visible))
	for _, id := range visible {
		pos := slices.Index(out, id)
		if pos < 0 {
			return out
		}
		slots = append(slots, pos)
	}
	movedID := visible[from]
	reordered := slices.Delete(slices.Clone(visible), from, from+1)
	reordered = slices.Insert(reordered, to, movedID)
	for i, pos := range slots {
		out[pos] = reordered[i]
	}
	return out
}

func sourceMatchesFilter(sid, filter string, lxByID map[string]lx.Entry, healthByID map[string]lxHealthState, pluginIDs []string) bool {
	switch filter {
	case "", "all":
		return true
	case lx.SourceNetease:
		if sid == lx.SourceNetease {
			return true
		}
		if ent, ok := lxByID[sid]; ok {
			return slices.Contains(lx.NormalizePlatforms(ent.Platforms), lx.SourceNetease)
		}
		return false
	case lx.SourceQQ:
		if sid == lx.SourceQQ {
			return true
		}
		if ent, ok := lxByID[sid]; ok {
			return slices.Contains(lx.NormalizePlatforms(ent.Platforms), lx.SourceQQ)
		}
		return false
	case "plugin":
		return slices.Contains(pluginIDs, sid)
	case "unclassified":
		ent, ok := lxByID[sid]
		if !ok {
			return false
		}
		if hst, exists := healthByID[sid]; exists && hst.has && !hst.ok {
			return true
		}
		if ent.LastHealthOK != nil && !*ent.LastHealthOK {
			return true
		}
		return len(ent.Platforms) == 0
	default:
		return true
	}
}

func lxSourceSubtitle(ent lx.Entry) string {
	plats := lx.NormalizePlatforms(ent.Platforms)
	scope := "待识别"
	hasNE := slices.Contains(plats, lx.SourceNetease)
	hasQQ := slices.Contains(plats, lx.SourceQQ)
	switch {
	case hasNE && hasQQ:
		scope = "网易云 + QQ"
	case hasNE:
		scope = "仅网易云"
	case hasQQ:
		scope = "仅 QQ"
	}
	kind := "HTTP 音源接口"
	if strings.TrimSpace(ent.Script) != "" {
		kind = "JS 音源脚本"
	}
	if lx.NormalizeUpdateURL(ent.UpdateURL) != "" {
		return scope + " · " + kind + " · 可更新"
	}
	return scope + " · " + kind
}

func (a *app) sourceDisplayName(id string) (title, desc string) {
	switch id {
	case lx.SourceNetease:
		return "网易云音乐", "主账号曲库与榜单推荐"
	case lx.SourceQQ:
		return "QQ 音乐", "内置多音源搜索、歌单与无损"
	}
	for _, ent := range a.settings.LXSources {
		if ent.ID == id || "lx."+ent.ID == id {
			name := strings.TrimSpace(ent.Name)
			if name == "" {
				name = ent.ID
			}
			plats := strings.Join(lxPlatformLabels(lx.NormalizePlatforms(ent.Platforms)), "/")
			return name, "洛雪音源 · " + plats
		}
	}
	if s, err := sources.Of(music.Ref{Source: id}); err == nil {
		n := strings.TrimSpace(s.Info().Name)
		if n == "" {
			n = id
		}
		return n, "扩展插件挂载音源"
	}
	return sourceName(id), "音源"
}

func lxPlatformLabels(plats []string) []string {
	out := make([]string, 0, len(plats))
	for _, p := range plats {
		switch p {
		case lx.SourceNetease:
			out = append(out, "网易云")
		case lx.SourceQQ:
			out = append(out, "QQ")
		default:
			out = append(out, p)
		}
	}
	return out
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
	mergeMeta := func(dst *lx.Entry, src lx.Entry) {
		if v := lx.NormalizeUpdateURL(src.UpdateURL); v != "" {
			dst.UpdateURL = v
		}
		if v := strings.TrimSpace(src.Homepage); v != "" {
			dst.Homepage = v
		}
		if v := strings.TrimSpace(src.Version); v != "" {
			dst.Version = v
		}
		if v := strings.TrimSpace(src.UpdatedAt); v != "" {
			dst.UpdatedAt = v
		}
	}
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == entry.ID {
			if len(entry.Platforms) == 0 {
				entry.Platforms = a.settings.LXSources[i].Platforms
			}
			prev := a.settings.LXSources[i]
			if lx.NormalizeUpdateURL(entry.UpdateURL) == "" {
				entry.UpdateURL = prev.UpdateURL
			}
			if strings.TrimSpace(entry.Homepage) == "" {
				entry.Homepage = prev.Homepage
			}
			if strings.TrimSpace(entry.Version) == "" {
				entry.Version = prev.Version
			}
			if strings.TrimSpace(entry.UpdatedAt) == "" {
				entry.UpdatedAt = prev.UpdatedAt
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
			mergeMeta(&a.settings.LXSources[i], entry)
			a.settings.LXSources[i].Enabled = entry.Enabled
			a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
			return
		}
		if entry.BaseURL != "" && a.settings.LXSources[i].BaseURL == entry.BaseURL && a.settings.LXSources[i].APIKey == entry.APIKey {
			a.settings.LXSources[i].Name = entry.Name
			if len(entry.Platforms) > 0 {
				a.settings.LXSources[i].Platforms = entry.Platforms
			}
			mergeMeta(&a.settings.LXSources[i], entry)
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

func (a *app) importLXFilesContent(files []lxFileInput) (imported int, errs []string) {
	a.ensureLXSourcesMigrated()
	var importedBundle *lx.ExportBundle
	var overlapNotes []string
	var backfilled int
	var lastBackfilledName string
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
		updateURL := lx.NormalizeUpdateURL(f.SourceURL)
		if updateURL == "" {
			updateURL = lx.NormalizeUpdateURL(parsed.UpdateURL)
		}
		updatedAt := ""
		if updateURL != "" {
			updatedAt = time.Now().Format(time.RFC3339)
		}
		entry := lx.Entry{
			ID:        a.nextLXEntryID(name),
			Name:      name,
			BaseURL:   baseURL,
			APIKey:    parsed.APIKey,
			Script:    scriptContent,
			Enabled:   true,
			UpdateURL: updateURL,
			Homepage:  parsed.Homepage,
			Version:   parsed.Version,
			UpdatedAt: updatedAt,
		}
		rep := lx.CheckOverlap(entry, a.settings.LXSources)
		if rep.ExactMatchName != "" {
			dst := &a.settings.LXSources[rep.ExactMatchIndex]
			if entry.UpdateURL != "" && lx.NormalizeUpdateURL(dst.UpdateURL) == "" {
				dst.UpdateURL, dst.UpdatedAt = entry.UpdateURL, entry.UpdatedAt
				if strings.TrimSpace(dst.Homepage) == "" {
					dst.Homepage = entry.Homepage
				}
				if strings.TrimSpace(dst.Version) == "" {
					dst.Version = entry.Version
				}
				backfilled++
				lastBackfilledName = dst.Name
				continue
			}
			errs = append(errs, fmt.Sprintf("%s: 与已有音源「%s」完全重复，已跳过", filepath.Base(f.Name), rep.ExactMatchName))
			continue
		}
		if rep.BestMatchCount > 0 && rep.TotalHosts > 0 {
			overlapNotes = append(overlapNotes, fmt.Sprintf("与「%s」重合 %d/%d 个接口", rep.BestMatchName, rep.BestMatchCount, rep.TotalHosts))
		}
		a.upsertLXEntry(entry)
		imported++
	}
	if importedBundle != nil {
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
		a.syncLXRefSources()
		a.changed()
		if len(errs) > 0 {
			a.toast = fmt.Sprintf("已导入 %d 个洛雪音源，%d 个跳过/失败（%s）", imported, len(errs), errs[0])
		} else if imported == 1 && len(a.settings.LXSources) > 0 {
			a.toast = "已导入洛雪音源：" + a.settings.LXSources[len(a.settings.LXSources)-1].Name
		} else {
			a.toast = fmt.Sprintf("已批量导入 %d 个洛雪音源", imported)
		}
		if len(overlapNotes) > 0 {
			a.toast += "（" + overlapNotes[0] + "）"
		}
		if backfilled > 0 {
			a.toast += fmt.Sprintf("；已为 %d 个已有音源补充更新地址", backfilled)
		}
	} else if backfilled > 0 {
		a.changed()
		if backfilled == 1 && len(errs) == 0 && lastBackfilledName != "" {
			a.toast = "已为已有音源补充更新地址：" + lastBackfilledName
		} else if len(errs) > 0 {
			a.toast = fmt.Sprintf("已为 %d 个已有音源补充更新地址，%d 个跳过/失败（%s）", backfilled, len(errs), errs[0])
		} else {
			a.toast = fmt.Sprintf("已为 %d 个已有音源补充更新地址", backfilled)
		}
	} else if len(errs) > 0 {
		a.toast = errs[0]
	}
	a.redraw()
	return imported, errs
}

func (a *app) chooseLXScripts() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   win,
			Title:    "选择洛雪音源脚本或配置 (.js / .json)",
			Multiple: true,
			Filters:  []mygo.FileFilter{{Name: "洛雪脚本或配置", Extensions: []string{"js", "json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		inputs := make([]lxFileInput, 0, len(paths))
		for _, p := range paths {
			data, rErr := os.ReadFile(p)
			if rErr != nil {
				continue
			}
			inputs = append(inputs, lxFileInput{Name: p, Content: string(data)})
		}
		if len(inputs) == 0 {
			return
		}
		a.post(func() {
			a.importLXFilesContent(inputs)
		})
	}()
}

func (a *app) importLXFromURL() {
	rawURL := strings.TrimSpace(a.sourcesUI.lxImportURL)
	if rawURL == "" {
		a.toast = "请先输入在线导入链接"
		a.redraw()
		return
	}
	if a.sourcesUI.lxImportBusy {
		return
	}
	a.sourcesUI.lxImportBusy = true
	a.toast = "正在在线获取音源配置…"
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		body, usedURL, err := fetchLXURL(ctx, rawURL, mirror)
		a.post(func() {
			a.sourcesUI.lxImportBusy = false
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
			imported, errs := a.importLXFilesContent([]lxFileInput{{Name: fileName, Content: body, SourceURL: rawURL}})
			if imported > 0 && len(errs) == 0 {
				a.sourcesUI.lxImportURL = ""
			}
		})
	}()
}

var lxAutoUpdateDelay = 8 * time.Second

func (a *app) hasUpdatableLXSources() bool {
	for _, e := range a.settings.LXSources {
		if lx.NormalizeUpdateURL(e.UpdateURL) != "" {
			return true
		}
	}
	return false
}

type lxUpdateOutcome struct {
	next     lx.Entry
	updated  bool
	upToDate bool
	health   lx.HealthResult
	label    string
	errMsg   string
}

func fetchAndValidateLXUpdate(ctx context.Context, ent lx.Entry, mirror string) lxUpdateOutcome {
	updURL := lx.NormalizeUpdateURL(ent.UpdateURL)
	if updURL == "" {
		return lxUpdateOutcome{errMsg: "该音源未记录 HTTPS 更新地址"}
	}
	body, _, err := fetchLXURL(ctx, updURL, mirror)
	if err != nil {
		return lxUpdateOutcome{errMsg: err.Error()}
	}
	parsed, err := lx.ParseScript(body)
	if err != nil {
		return lxUpdateOutcome{errMsg: "新脚本解析失败，已保留原音源：" + err.Error()}
	}
	next := ent
	next.BaseURL = parsed.BaseURL
	next.APIKey = parsed.APIKey
	next.Script = ""
	if parsed.IsJSBridge {
		next.BaseURL = ""
		next.Script = parsed.RawScript
	}
	if parsed.Name != "" {
		name := parsed.Name
		if parsed.Version != "" {
			name += " v" + parsed.Version
		}
		next.Name = name
	}
	if v := strings.TrimSpace(parsed.Version); v != "" {
		next.Version = v
	}
	if v := strings.TrimSpace(parsed.Homepage); v != "" {
		next.Homepage = v
	}
	if v := lx.NormalizeUpdateURL(parsed.UpdateURL); v != "" {
		next.UpdateURL = v
	} else {
		next.UpdateURL = updURL
	}
	next.UpdatedAt = time.Now().Format(time.RFC3339)

	if strings.TrimSpace(next.Script) == strings.TrimSpace(ent.Script) &&
		next.BaseURL == ent.BaseURL &&
		next.APIKey == ent.APIKey {
		return lxUpdateOutcome{next: next, upToDate: true}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	res := probeLXEntryWithMirror(probeCtx, next, mirror)
	cancel()
	if !res.OK {
		return lxUpdateOutcome{errMsg: "新版本测速未通过，已保留原音源：" + ent.Name}
	}
	label := strings.TrimSpace(res.Label)
	if label == "" {
		label = fmt.Sprintf("连通正常 · %dms", res.Latency.Milliseconds())
	}
	okTrue := true
	next.LastHealthOK = &okTrue
	next.LastHealthLabel = label
	if len(res.Platforms) > 0 {
		next.Platforms = lx.NormalizePlatforms(res.Platforms)
	}
	return lxUpdateOutcome{next: next, updated: true, health: res, label: label}
}

func (a *app) applyLXUpdateOutcome(id string, out lxUpdateOutcome) bool {
	idx := slices.IndexFunc(a.settings.LXSources, func(e lx.Entry) bool { return e.ID == id })
	if idx < 0 {
		return false
	}
	if out.upToDate {
		cur := a.settings.LXSources[idx]
		cur.Version = out.next.Version
		cur.Homepage = out.next.Homepage
		cur.UpdateURL = out.next.UpdateURL
		cur.UpdatedAt = out.next.UpdatedAt
		a.settings.LXSources[idx] = cur
		return true
	}
	if !out.updated {
		return false
	}
	cur := a.settings.LXSources[idx]
	next := out.next
	// Strictly preserve user-owned ID, Enabled state, and SourceOrder.
	next.ID = cur.ID
	next.Enabled = cur.Enabled
	if len(next.Platforms) == 0 {
		next.Platforms = cur.Platforms
	}
	a.settings.LXSources[idx] = next
	if a.sourcesUI.lxHealthByID == nil {
		a.sourcesUI.lxHealthByID = make(map[string]lxHealthState)
	}
	a.sourcesUI.lxHealthByID[id] = lxHealthState{
		checking: false,
		has:      true,
		ok:       true,
		label:    out.label,
	}
	if a.multiMedia != nil {
		a.multiMedia.recordSourceSuccess("lx." + id)
	}
	return true
}

func (a *app) updateOneLXSource(id string, silent bool) {
	a.ensureLXSourcesMigrated()
	idx := slices.IndexFunc(a.settings.LXSources, func(e lx.Entry) bool { return e.ID == id })
	if idx < 0 {
		return
	}
	ent := a.settings.LXSources[idx]
	if lx.NormalizeUpdateURL(ent.UpdateURL) == "" {
		if !silent {
			a.toast = "该音源未记录 HTTPS 更新地址"
			a.redraw()
		}
		return
	}
	if a.sourcesUI.lxUpdatingByID == nil {
		a.sourcesUI.lxUpdatingByID = make(map[string]bool)
	}
	if a.sourcesUI.lxUpdatingByID[id] {
		return
	}
	a.sourcesUI.lxUpdatingByID[id] = true
	if !silent {
		a.toast = "正在检查并更新音源：" + ent.Name
	}
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out := fetchAndValidateLXUpdate(ctx, ent, mirror)
		a.post(func() {
			delete(a.sourcesUI.lxUpdatingByID, id)
			switch {
			case out.updated:
				if a.applyLXUpdateOutcome(id, out) {
					a.syncLXRefSources()
					a.changed()
					if !silent {
						a.toast = "已更新音源：" + out.next.Name
					}
				}
			case out.upToDate:
				if a.applyLXUpdateOutcome(id, out) {
					a.changed()
				}
				if !silent {
					a.toast = "已是最新：" + ent.Name
				}
			default:
				if !silent {
					a.toast = out.errMsg
				}
			}
			a.redraw()
		})
	}()
}

func (a *app) updateAllLXSources(silent bool) {
	a.ensureLXSourcesMigrated()
	if a.sourcesUI.lxUpdateAllBusy {
		return
	}
	targets := make([]lx.Entry, 0, len(a.settings.LXSources))
	for _, e := range a.settings.LXSources {
		if lx.NormalizeUpdateURL(e.UpdateURL) != "" {
			targets = append(targets, e)
		}
	}
	if len(targets) == 0 {
		if !silent {
			a.toast = "当前音源均未绑定 HTTPS 更新地址，请使用 HTTPS 链接重新导入"
			a.redraw()
		}
		return
	}
	a.sourcesUI.lxUpdateAllBusy = true
	if a.sourcesUI.lxUpdatingByID == nil {
		a.sourcesUI.lxUpdatingByID = make(map[string]bool)
	}
	for _, e := range targets {
		a.sourcesUI.lxUpdatingByID[e.ID] = true
	}
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	if !silent {
		a.toast = fmt.Sprintf("正在检查 %d 个可更新音源…", len(targets))
	}
	a.redraw()

	go func() {
		updated, upToDate, failed := 0, 0, 0
		for _, ent := range targets {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			out := fetchAndValidateLXUpdate(ctx, ent, mirror)
			cancel()
			entID := ent.ID
			switch {
			case out.updated:
				updated++
			case out.upToDate:
				upToDate++
			default:
				failed++
			}
			a.post(func() {
				delete(a.sourcesUI.lxUpdatingByID, entID)
				if out.updated || out.upToDate {
					a.applyLXUpdateOutcome(entID, out)
				}
				a.redraw()
			})
		}
		a.post(func() {
			a.sourcesUI.lxUpdateAllBusy = false
			if updated > 0 {
				a.syncLXRefSources()
				a.changed()
			} else if upToDate > 0 {
				a.changed()
			}
			if !silent {
				a.toast = fmt.Sprintf("音源更新完成：更新 %d 个，已是最新 %d 个，跳过/失败 %d 个", updated, upToDate, failed)
			} else if updated > 0 {
				a.toast = fmt.Sprintf("洛雪音源自动更新完成：已更新 %d 个", updated)
			}
			a.redraw()
		})
	}()
}

func (a *app) autoUpdateLXSources() {
	if !a.settings.LXAutoUpdate {
		return
	}
	time.Sleep(lxAutoUpdateDelay)
	if a.quitting {
		return
	}
	a.post(func() {
		if a.quitting || !a.settings.LXAutoUpdate || !a.hasUpdatableLXSources() {
			return
		}
		a.updateAllLXSources(true)
	})
}

func (a *app) addManualLXEntry() {
	name := strings.TrimSpace(a.sourcesUI.lxManualName)
	baseURL := strings.TrimSpace(a.sourcesUI.lxManualURL)
	key := strings.TrimSpace(a.sourcesUI.lxManualKey)
	if baseURL == "" {
		a.toast = "请先填写接口地址"
		return
	}
	if name == "" {
		name = "自定义接口"
	}
	a.upsertLXEntry(lx.Entry{
		ID:      a.nextLXEntryID(name),
		Name:    name,
		BaseURL: baseURL,
		APIKey:  key,
		Enabled: true,
	})
	a.settings.LXSourceEnabled = true
	a.sourcesUI.lxManualOpen = false
	a.sourcesUI.lxManualName, a.sourcesUI.lxManualURL, a.sourcesUI.lxManualKey = "", "", ""
	a.syncLXRefSources()
	a.changed()
	a.toast = "已添加自定义洛雪接口：" + name
	a.redraw()
}

func (a *app) exportLXSources() {
	a.ensureLXSourcesMigrated()
	raw, err := lx.MarshalBundle(a.settings.SourceOrder, a.settings.LXSources)
	if err != nil {
		a.toast = "导出失败：" + err.Error()
		return
	}
	win := a.win
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出洛雪音源配置",
			ButtonLabel: "保存",
			DefaultPath: "cloudy-lx-sources.json",
			Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			a.post(func() { a.toast = "保存失败：" + err.Error(); a.redraw() })
			return
		}
		a.post(func() { a.toast = "已导出洛雪音源配置"; a.redraw() })
	}()
}

func (a *app) checkOneLXHealth(id string) {
	a.checkLXHealth(lx.WithRequestBatch(context.Background()), id)
}

func (a *app) checkLXHealth(batch context.Context, id string) {
	a.ensureLXSourcesMigrated()
	idx := slices.IndexFunc(a.settings.LXSources, func(e lx.Entry) bool { return e.ID == id })
	if idx < 0 {
		return
	}
	ent := a.settings.LXSources[idx]
	if a.sourcesUI.lxHealthByID == nil {
		a.sourcesUI.lxHealthByID = make(map[string]lxHealthState)
	}
	a.sourcesUI.lxHealthByID[id] = lxHealthState{checking: true}
	mirror := strings.TrimSpace(a.settings.LXMirrorURL)
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(batch, 20*time.Second)
		defer cancel()
		res := probeLXEntryWithMirror(ctx, ent, mirror)
		a.post(func() {
			label := strings.TrimSpace(res.Label)
			if label == "" {
				if res.OK {
					label = fmt.Sprintf("连通正常 · %dms", res.Latency.Milliseconds())
				} else {
					label = "不可用：" + res.Err
				}
			}
			a.sourcesUI.lxHealthByID[id] = lxHealthState{
				checking: false,
				has:      true,
				ok:       res.OK,
				label:    label,
			}
			for i := range a.settings.LXSources {
				if a.settings.LXSources[i].ID == id {
					okCopy := res.OK
					a.settings.LXSources[i].LastHealthOK = &okCopy
					a.settings.LXSources[i].LastHealthLabel = label
					if len(res.Platforms) > 0 {
						a.settings.LXSources[i].Platforms = lx.NormalizePlatforms(res.Platforms)
					}
					break
				}
			}
			a.syncLXRefSources()
			a.changed()
			a.redraw()
		})
	}()
}

func (a *app) checkAllLXHealth() {
	a.ensureLXSourcesMigrated()
	if len(a.settings.LXSources) == 0 {
		a.toast = "暂无可检测的洛雪音源"
		return
	}
	batch := lx.WithRequestBatch(context.Background())
	for _, ent := range a.settings.LXSources {
		a.checkLXHealth(batch, ent.ID)
	}
}

func (a *app) toggleLXSource(id string, on bool) {
	a.ensureLXSourcesMigrated()
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == id {
			a.settings.LXSources[i].Enabled = on
			break
		}
	}
	a.syncLXRefSources()
	a.changed()
	a.redraw()
}

func (a *app) removeLXSource(id string) {
	a.ensureLXSourcesMigrated()
	a.settings.LXSources = slices.DeleteFunc(a.settings.LXSources, func(e lx.Entry) bool { return e.ID == id })
	a.settings.SourceOrder = lx.NormalizeSourceOrderWithExtras(a.settings.SourceOrder, a.settings.LXSources, a.mountedPluginSourceIDs())
	if a.sourcesUI.lxHealthByID != nil {
		delete(a.sourcesUI.lxHealthByID, id)
	}
	a.syncLXRefSources()
	a.changed()
	a.redraw()
}

func (a *app) refreshPluginAuthStatus(sourceID string) {
	if a.v12Plugins == nil || sourceID == "" || !a.v12Plugins.HasAuth(sourceID) {
		return
	}
	if a.sourcesUI.authCache == nil {
		a.sourcesUI.authCache = make(map[string]pluginAuthCacheEntry)
	}
	cur := a.sourcesUI.authCache[sourceID]
	if cur.checking || (cur.loaded && time.Since(cur.checkedAt) < 10*time.Second) {
		return
	}
	cur.checking = true
	a.sourcesUI.authCache[sourceID] = cur
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st, err := a.v12Plugins.AuthStatus(ctx, sourceID)
		a.post(func() {
			if a.sourcesUI.authCache == nil {
				a.sourcesUI.authCache = make(map[string]pluginAuthCacheEntry)
			}
			entry := pluginAuthCacheEntry{
				checking:  false,
				loaded:    true,
				checkedAt: time.Now(),
			}
			if err == nil {
				entry.loggedIn = st.LoggedIn
				entry.accountName = strings.TrimSpace(st.AccountName)
				entry.avatarURL = strings.TrimSpace(st.AvatarURL)
			}
			a.sourcesUI.authCache[sourceID] = entry
			a.redraw()
		})
	}()
}

func (a *app) invalidatePluginAuthCache(sourceID string) {
	if a.sourcesUI.authCache != nil {
		delete(a.sourcesUI.authCache, sourceID)
	}
	a.refreshPluginAuthStatus(sourceID)
}

func (a *app) logoutPluginAuth(sourceID string) {
	if a.v12Plugins == nil || sourceID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err := a.v12Plugins.LogoutAuth(ctx, sourceID)
		a.post(func() {
			if err != nil {
				a.say("v12-plugin", "退出登录失败："+err.Error())
			} else {
				a.toast = "已退出 " + sourceName(sourceID) + " 登录"
				a.invalidatePluginAuthCache(sourceID)
			}
			a.redraw()
		})
	}()
}

func (a *app) invalidateUpstreamPluginAccountCache(id string) {
	if a.sourcesUI.upstreamAuthCache != nil {
		delete(a.sourcesUI.upstreamAuthCache, id)
	}
	a.refreshUpstreamPluginAccount(id)
}

func (a *app) refreshUpstreamPluginAccount(id string) {
	p := a.plugins.installed[id]
	if p == nil || !pluginActive(p) || !p.Can("account") {
		return
	}
	if a.sourcesUI.upstreamAuthCache == nil {
		a.sourcesUI.upstreamAuthCache = make(map[string]pluginAuthCacheEntry)
	}
	cur := a.sourcesUI.upstreamAuthCache[id]
	if cur.checking || (cur.loaded && time.Since(cur.checkedAt) < 10*time.Second) {
		return
	}
	cur.checking = true
	a.sourcesUI.upstreamAuthCache[id] = cur
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		acct, err := p.Account(ctx)
		a.post(func() {
			if a.sourcesUI.upstreamAuthCache == nil {
				a.sourcesUI.upstreamAuthCache = make(map[string]pluginAuthCacheEntry)
			}
			entry := pluginAuthCacheEntry{
				checking:  false,
				loaded:    true,
				checkedAt: time.Now(),
			}
			if err == nil && acct != nil {
				entry.loggedIn = true
				entry.accountName = strings.TrimSpace(acct.Name)
				if entry.accountName == "" {
					entry.accountName = strings.TrimSpace(acct.ID)
				}
				entry.avatarURL = strings.TrimSpace(acct.ImageURL)
			}
			a.sourcesUI.upstreamAuthCache[id] = entry
			if id == "qq" && entry.loggedIn && len(a.qqPlaylists) == 0 {
				a.loadQQPlaylists()
			}
			a.redraw()
		})
	}()
}

func (a *app) openUpstreamPluginLogin(id string) {
	p := a.plugins.installed[id]
	if p == nil || !pluginActive(p) || !p.Can("signIn") {
		a.toast = "该插件未启用或未实现登录接口"
		a.redraw()
		return
	}
	displayName := strings.TrimSpace(p.Info().Name)
	if displayName == "" {
		displayName = id
	}
	q := &a.sourcesUI.pluginQR
	if q.cancel != nil {
		q.cancel()
	}
	q.gen++
	gen := q.gen
	ctx, cancel := context.WithCancel(context.Background())
	*q = pluginQRState{
		open:       true,
		isUpstream: true,
		gen:        gen,
		sourceID:   id,
		sourceName: displayName,
		waitHint:   "正在连接登录服务…（如弹出网页窗口请在窗口内完成登录）",
		cancel:     cancel,
	}
	a.redraw()

	go func() {
		defer cancel()
		signCtx, signCancel := context.WithTimeout(ctx, 3*time.Minute)
		defer signCancel()
		acct, err := p.SignIn(signCtx, func(pr music.SignInPrompt) {
			var code *qr.Code
			if strings.TrimSpace(pr.QR) != "" {
				code, _ = qr.Encode(strings.TrimSpace(pr.QR), qr.M)
			}
			a.post(func() {
				q := &a.sourcesUI.pluginQR
				if gen != q.gen || !q.open {
					return
				}
				if code != nil {
					q.code = code
					q.status = "waiting"
					q.waitHint = ""
				} else if strings.TrimSpace(pr.Text) != "" {
					q.waitHint = strings.TrimSpace(pr.Text)
				} else if strings.TrimSpace(pr.Name) != "" || strings.TrimSpace(pr.Avatar) != "" {
					q.status = "scanned"
					if strings.TrimSpace(pr.Name) != "" {
						q.accountName = strings.TrimSpace(pr.Name)
					}
					if strings.TrimSpace(pr.Avatar) != "" {
						q.avatarURL = strings.TrimSpace(pr.Avatar)
					}
				}
				a.redraw()
			})
		})
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			q := &a.sourcesUI.pluginQR
			if gen != q.gen || !q.open {
				return
			}
			if err != nil {
				q.errMsg = err.Error()
				a.redraw()
				return
			}
			q.finished = true
			if acct != nil {
				q.accountName = strings.TrimSpace(acct.Name)
				if q.accountName == "" {
					q.accountName = strings.TrimSpace(acct.ID)
				}
				q.avatarURL = strings.TrimSpace(acct.ImageURL)
			}
			if a.sourcesUI.upstreamAuthCache == nil {
				a.sourcesUI.upstreamAuthCache = make(map[string]pluginAuthCacheEntry)
			}
			a.sourcesUI.upstreamAuthCache[id] = pluginAuthCacheEntry{
				loaded:      true,
				loggedIn:    true,
				accountName: q.accountName,
				avatarURL:   q.avatarURL,
				checkedAt:   time.Now(),
			}
			if id == "qq" {
				a.loadQQPlaylists()
			}
			a.toast = displayName + " 登录成功"
			a.redraw()
			go func() {
				time.Sleep(1100 * time.Millisecond)
				a.post(func() {
					if a.sourcesUI.pluginQR.gen == gen {
						a.closePluginQRLogin()
					}
				})
			}()
		})
	}()
}

func (a *app) signOutUpstreamPlugin(id string) {
	p := a.plugins.installed[id]
	if p == nil || !pluginActive(p) || !p.Can("signOut") {
		return
	}
	displayName := strings.TrimSpace(p.Info().Name)
	if displayName == "" {
		displayName = id
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err := p.SignOut(ctx)
		a.post(func() {
			if err != nil {
				a.say("plugin", "退出登录失败："+err.Error())
				return
			}
			a.toast = "已退出 " + displayName + " 登录"
			if a.sourcesUI.upstreamAuthCache == nil {
				a.sourcesUI.upstreamAuthCache = make(map[string]pluginAuthCacheEntry)
			}
			a.sourcesUI.upstreamAuthCache[id] = pluginAuthCacheEntry{
				loaded:    true,
				loggedIn:  false,
				checkedAt: time.Now(),
			}
			if id == "qq" {
				if _, ok := a.qqLoggedIn(); !ok {
					a.qqPlGen++
					a.qqPlaylists = nil
					a.qqPlExpanded = nil
				}
			}
			a.redraw()
		})
	}()
}

func (a *app) closePluginQRLogin() {
	q := &a.sourcesUI.pluginQR
	q.gen++
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
	q.open = false
	a.redraw()
}

func (a *app) openPluginQRLogin(sourceID, sourceNameStr string) {
	if a.v12Plugins == nil || !a.v12Plugins.HasAuth(sourceID) {
		a.say("v12-plugin", "请先启用扩展插件后再扫码登录")
		return
	}
	if strings.TrimSpace(sourceNameStr) == "" {
		sourceNameStr = sourceName(sourceID)
	}
	q := &a.sourcesUI.pluginQR
	if q.cancel != nil {
		q.cancel()
	}
	q.gen++
	gen := q.gen
	ctx, cancel := context.WithCancel(context.Background())
	*q = pluginQRState{
		open:       true,
		gen:        gen,
		sourceID:   sourceID,
		sourceName: sourceNameStr,
		cancel:     cancel,
	}
	a.redraw()

	go func() {
		sCtx, sCancel := context.WithTimeout(ctx, 12*time.Second)
		sess, err := a.v12Plugins.StartAuthQR(sCtx, sourceID)
		sCancel()
		var code *qr.Code
		if err == nil && strings.TrimSpace(sess.URL) != "" {
			code, err = qr.Encode(sess.URL, qr.M)
		} else if err == nil {
			err = fmt.Errorf("未获取到有效二维码链接")
		}
		a.post(func() {
			q := &a.sourcesUI.pluginQR
			if gen != q.gen || !q.open {
				return
			}
			if err != nil {
				q.errMsg = "获取二维码失败：" + err.Error()
				a.redraw()
				return
			}
			q.ticket = sess.Ticket
			q.qrURL = sess.URL
			q.code = code
			q.status = "waiting"
			interval := time.Duration(sess.PollIntervalMs) * time.Millisecond
			if interval < time.Second {
				interval = 2 * time.Second
			}
			a.pollPluginQR(ctx, gen, sourceID, sess.Ticket, interval)
			a.redraw()
		})
	}()
}

func (a *app) pollPluginQR(parent context.Context, gen int, sourceID, ticket string, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-parent.Done():
				return
			case <-ticker.C:
			}
			pCtx, pCancel := context.WithTimeout(parent, 12*time.Second)
			res, err := a.v12Plugins.PollAuthQR(pCtx, sourceID, ticket)
			pCancel()

			stopCh := make(chan bool, 1)
			a.post(func() {
				q := &a.sourcesUI.pluginQR
				if gen != q.gen || !q.open || q.finished {
					stopCh <- true
					return
				}
				if err != nil {
					stopCh <- false
					return
				}
				if res.Status != "" {
					q.status = res.Status
				}
				if res.AccountName != "" {
					q.accountName = res.AccountName
				}
				if res.AvatarURL != "" {
					q.avatarURL = res.AvatarURL
				}
				switch {
				case res.Status == "confirmed" || res.Done && res.Status != "expired":
					q.finished = true
					a.toast = q.sourceName + " 登录成功"
					a.invalidatePluginAuthCache(sourceID)
					go func() {
						time.Sleep(900 * time.Millisecond)
						a.post(func() {
							if a.sourcesUI.pluginQR.gen == gen {
								a.closePluginQRLogin()
							}
						})
					}()
					stopCh <- true
				case res.Status == "expired":
					q.status = "expired"
					stopCh <- true
				default:
					stopCh <- false
				}
				a.redraw()
			})
			select {
			case stop := <-stopCh:
				if stop {
					return
				}
			case <-parent.Done():
				return
			}
		}
	}()
}

func (a *app) submitPluginQRCookie() {
	q := &a.sourcesUI.pluginQR
	cookie := strings.TrimSpace(q.cookieDraft)
	if cookie == "" || q.cookieBusy {
		return
	}
	if q.isUpstream {
		srcID := q.sourceID
		settingKey := "cookie"
		if srcID == "kugou" {
			settingKey = "token"
		}
		if err := a.setPluginSetting(srcID, settingKey, cookie); err != nil {
			q.cookieErr = pluginError(err)
			a.redraw()
			return
		}
		q.finished = true
		a.toast = q.sourceName + " 登录凭据已保存"
		a.invalidateUpstreamPluginAccountCache(srcID)
		a.closePluginQRLogin()
		a.redraw()
		return
	}
	if a.v12Plugins == nil {
		return
	}
	q.cookieBusy = true
	q.cookieErr = ""
	srcID, gen := q.sourceID, q.gen
	a.redraw()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := a.v12Plugins.SetAuthCookie(ctx, srcID, cookie)
		a.post(func() {
			q := &a.sourcesUI.pluginQR
			if gen != q.gen {
				return
			}
			q.cookieBusy = false
			if err != nil {
				q.cookieErr = err.Error()
			} else {
				q.finished = true
				a.toast = q.sourceName + " 登录凭据已保存"
				a.invalidatePluginAuthCache(srcID)
				a.closePluginQRLogin()
			}
			a.redraw()
		})
	}()
}

func (a *app) pluginQRDialog(c *ui.Context) {
	p := a.pal
	q := &a.sourcesUI.pluginQR
	open := q.open
	a.dialog(c, "v12-plugin-login", 0.35, &open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		panel.Width(348).Padding(26, 28, 24, 28).Gap(6).AlignItems(ui.Center)
		if q.cookieMode && !q.finished {
			panel.AlignItems(ui.Stretch)
			ui.Text(c, q.sourceName+" Cookie 登录").FontSize(20).FontWeight(700).TextAlign(ui.Center)
			ui.Text(c, "粘贴该音源的完整 Cookie，保存于本地插件隔离存储中").
				FontSize(12.5).TextColor(p.muted).LineHeight(1.45).TextAlign(ui.Center).Margin(0, 0, 12, 0)
			in := ui.TextInput(c.Key("plugin-qr-cookie"), &q.cookieDraft).Placeholder("粘贴完整 Cookie…").
				Label("插件 Cookie").Password().FontSize(13).AutoFocus().Disabled(q.cookieBusy)
			if in.Submitted() {
				a.submitPluginQRCookie()
			}
			if q.cookieErr != "" {
				ui.Text(c, q.cookieErr).FontSize(12).TextColor(dangerColor).LineHeight(1.4).Margin(4, 0, 0, 0)
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(16, 0, 0, 0).Children(func() {
				if textLink(c.Key("plugin-to-qr"), "返回扫码登录", p.muted).Clicked() {
					q.cookieMode, q.cookieErr = false, ""
					if q.code == nil && q.ticket == "" {
						if q.isUpstream {
							a.openUpstreamPluginLogin(q.sourceID)
						} else {
							a.openPluginQRLogin(q.sourceID, q.sourceName)
						}
					}
				}
				ui.Box(c).Grow(1)
				lbl := "保存"
				if q.cookieBusy {
					lbl = "保存中…"
				}
				if primaryButton(c.Key("plugin-cookie-save"), lbl, nil, p, q.cookieBusy || strings.TrimSpace(q.cookieDraft) == "").Clicked() {
					a.submitPluginQRCookie()
				}
			})
			return
		}

		title := q.sourceName + " 扫码登录"
		sub := "请使用对应手机 App 扫一扫确认登录"
		switch {
		case q.finished:
			title = "登录成功"
			if q.accountName != "" {
				sub = "欢迎回来，" + q.accountName
			} else {
				sub = "已保存登录凭据"
			}
		case q.errMsg != "":
			sub = q.errMsg
		case q.status == "scanned":
			title = "扫描成功"
			sub = "请在手机上点击确认登录"
		case q.status == "expired":
			sub = "二维码已过期，请点击刷新"
		}

		ui.Text(c, title).FontSize(20).FontWeight(700)
		ui.Text(c, sub).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).Margin(0, 0, 12, 0)

		ui.Box(c).Size(212, 212).Radius(14).Background(ui.RGB(255, 255, 255)).Border(1, p.hairline).Children(func() {
			if q.code != nil {
				code := q.code
				opacity := float32(1)
				if q.status == "scanned" || q.status == "expired" || q.finished || q.errMsg != "" {
					opacity = 0.14
				}
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Opacity(opacity).
					Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 14) })
			} else if q.errMsg == "" {
				s := shimmer{base: ui.RGBA(0, 0, 0, 0.08), sheen: ui.RGBA(0, 0, 0, 0.03)}.in(c)
				qrSkeleton(c, s, 14).Absolute().Top(0).Left(0).Right(0).Bottom(0)
			}
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(16, 16, 16, 16).Gap(10).Children(func() {
				if (q.finished || q.status == "scanned") && q.avatarURL != "" {
					a.avatar(c, q.avatarURL, 44, ui.RGBA(0, 0, 0, 0.08))
				}
				switch {
				case q.finished:
					ui.Text(c, "登录成功").FontSize(15).FontWeight(700).TextColor(ui.Hex("#1d1d1f"))
				case q.status == "scanned":
					ui.Text(c, "已扫码，请在手机确认").FontSize(13).FontWeight(600).TextColor(ui.Hex("#1d1d1f"))
				case q.status == "expired" || q.errMsg != "":
					lbl := "刷新二维码"
					if q.isUpstream && q.code == nil {
						lbl = "重试登录"
					}
					if pillButton(c.Key("plugin-qr-refresh"), iconRefresh, lbl, p.accent, p.onAccent).Clicked() {
						if q.isUpstream {
							a.openUpstreamPluginLogin(q.sourceID)
						} else {
							a.openPluginQRLogin(q.sourceID, q.sourceName)
						}
					}
				case q.isUpstream && q.code == nil && q.waitHint != "":
					ui.Text(c, q.waitHint).FontSize(12.5).TextColor(ui.Hex("#1d1d1f")).TextAlign(ui.Center).LineHeight(1.45)
				}
			})
		})

		if !q.finished {
			ui.Box(c).Height(8)
			if textLink(c.Key("plugin-qr-to-cookie"), "改用手动输入 Cookie", p.muted).Clicked() {
				q.cookieMode = true
			}
		}
	})
	if !open && q.open {
		a.closePluginQRLogin()
	}
}

func (a *app) settingsSourcesPage(k *settingsKit) {
	c := k.c
	s := &a.settings
	a.ensureLXSourcesMigrated()

	// 1. 音源总览
	k.group("音源总览", func() {
		neDesc, neBadge, neAvatar := "未登录（可浏览公开榜单与搜索）", "", ""
		if !installedSource(accountSource) {
			neDesc = "网易云音源插件未安装"
		}
		if a.profile != nil {
			neDesc, neBadge, neAvatar = "已登录："+a.profile.Name, "已登录", a.profile.ImageURL
		}
		k.rowOf(settingRow{label: "网易云音乐", desc: neDesc, badge: neBadge, avatar: neAvatar}, func() {
			if a.profile != nil {
				if k.button("overview-ne-out", "退出", nil, false, true).Clicked() {
					a.signingOut = true
				}
			} else if installedSource(accountSource) {
				if k.button("overview-ne-in", "登录", nil, false, false).Clicked() {
					a.settingsView.open = false
					a.openLogin()
				}
			}
		})

		uin, qqName, qqAvatar, qqLogged := a.qqAccountInfo()
		if qqLogged {
			a.refreshQQProfile()
		}
		qqDesc, qqBadge := "未登录（支持匿名搜歌）", ""
		if qqLogged {
			qqDesc, qqBadge = "已登录："+qqName, "已登录"
		}
		if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) {
			a.refreshUpstreamPluginAccount("qq")
			upSt := a.sourcesUI.upstreamAuthCache["qq"]
			qqBadge = "上游插件"
			qqDesc = "已由上游适配插件接管（支持独立配置与音源管理协同）"
			if upSt.loggedIn || qqLogged {
				qqBadge = "已登录"
				shown := qqName
				if upSt.loggedIn && strings.TrimSpace(upSt.accountName) != "" && (shown == "" || shown == "QQ "+uin) {
					shown = strings.TrimSpace(upSt.accountName)
				}
				if upSt.loggedIn && upSt.avatarURL != "" && qqAvatar == "" {
					qqAvatar = upSt.avatarURL
				}
				if shown != "" {
					qqDesc = "上游插件 · 已登录：" + shown
				} else {
					qqDesc = "上游插件 · 已登录"
				}
			}
		}
		k.rowOf(settingRow{label: "QQ 音乐", desc: qqDesc, badge: qqBadge, avatar: qqAvatar}, func() {
			if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) {
				upSt := a.sourcesUI.upstreamAuthCache["qq"]
				qrLbl := "扫码登录"
				if upSt.loggedIn {
					qrLbl = "重新扫码"
				}
				if k.button("overview-qq-qr", qrLbl, nil, false, false).Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				if upSt.loggedIn {
					if k.button("overview-qq-upsignout", "退出", nil, false, true).Clicked() {
						a.signOutQQ()
					}
				}
				if k.button("overview-qq-plugin", "插件设置", nil, false, false).Clicked() {
					a.showPlugin("qq")
				}
				return
			}
			if qqLogged {
				if k.button("overview-qq-qr-re", "重新扫码", nil, false, false).Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				if k.button("overview-qq-out", "退出", nil, false, true).Clicked() {
					a.signOutQQ()
				}
			} else {
				if k.button("overview-qq-qr", "扫码登录", nil, false, false).Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				browserLbl := "浏览器登录（备用）"
				if a.v12UI.qqBrowserBusy {
					browserLbl = "等待登录…"
				}
				if k.button("overview-qq-browser", browserLbl, nil, a.v12UI.qqBrowserBusy, false).Clicked() {
					a.startQQBrowserLogin()
				}
			}
		})

		for _, pid := range a.mountedPluginSourceIDs() {
			pid := pid
			if low := strings.ToLower(strings.TrimSpace(pid)); low == "" || low == music.NetEase || low == music.Local || low == "qq" {
				continue
			}
			title, desc := a.sourceDisplayName(pid)
			upstreamPl := a.plugins.installed[pid]
			isUpstream := upstreamPl != nil && pluginActive(upstreamPl)
			badge := "已挂载"
			var upAuthSt pluginAuthCacheEntry
			if isUpstream {
				badge = "上游插件"
				desc = "上游插件规范 · 可在本页直接配置并参与多源换源"
				if upstreamPl.Can("account") {
					a.refreshUpstreamPluginAccount(pid)
					upAuthSt = a.sourcesUI.upstreamAuthCache[pid]
					if upAuthSt.loggedIn {
						badge = "已登录"
						if upAuthSt.accountName != "" {
							desc = "上游插件 · 已登录：" + upAuthSt.accountName
						} else {
							desc = "上游插件 · 已登录"
						}
					} else if upstreamPl.Can("signIn") {
						badge = "未登录"
					}
				}
			}
			hasAuth := !isUpstream && a.v12Plugins != nil && a.v12Plugins.HasAuth(pid)
			var authSt pluginAuthCacheEntry
			if hasAuth {
				a.refreshPluginAuthStatus(pid)
				authSt = a.sourcesUI.authCache[pid]
				if authSt.loggedIn {
					badge = "已登录"
					if authSt.accountName != "" {
						desc = "已登录：" + authSt.accountName
					} else {
						desc = "已登录 · 完整权限可用"
					}
				} else {
					badge = "未登录"
				}
			}
			avatarURL := ""
			if isUpstream && upAuthSt.loggedIn {
				avatarURL = upAuthSt.avatarURL
			} else if hasAuth && authSt.loggedIn {
				avatarURL = authSt.avatarURL
			}
			k.rowOf(settingRow{label: title, desc: desc, badge: badge, avatar: avatarURL}, func() {
				if isUpstream {
					if upstreamPl.Can("signIn") {
						lbl := "扫码登录"
						if pid == "lx" {
							lbl = "校验登录"
						}
						if upAuthSt.loggedIn {
							lbl = "重新扫码"
							if pid == "lx" {
								lbl = "重新校验"
							}
						}
						if k.button("ov-in-"+pid, lbl, nil, false, false).Clicked() {
							a.openUpstreamPluginLogin(pid)
						}
						if upAuthSt.loggedIn && upstreamPl.Can("signOut") {
							if k.button("ov-upout-"+pid, "退出", nil, false, true).Clicked() {
								a.signOutUpstreamPlugin(pid)
							}
						}
					}
					if k.button("ov-pl-"+pid, "插件设置", nil, false, false).Clicked() {
						a.showPlugin(pid)
					}
					return
				}
				if !hasAuth {
					ui.Text(c, "已启用").FontSize(12.5).TextColor(k.ink.muted)
					return
				}
				if authSt.loggedIn {
					if k.button("ov-out-"+pid, "退出", nil, false, true).Clicked() {
						a.logoutPluginAuth(pid)
					}
				}
				if k.button("ov-qr-"+pid, "扫码登录", nil, false, false).Clicked() {
					a.openPluginQRLogin(pid, title)
				}
			})
		}
	})

	// 2. QQ 音乐
	k.group("QQ 音乐", func() {
		a.settingsQQAccountRows(k)
		qqQuals := []struct{ id, label string }{
			{"best", "可用最高音质"},
			{"standard", "标准（128k）"},
			{"exhigh", "极高（320k）"},
			{"lossless", "无损（FLAC）"},
			{"hires", "臻品母带 / Hi-Res"},
		}
		curQQ := normalizeSourceQualityID("qq", s.QQQuality)
		if curQQ == "" {
			curQQ = normalizeSourceQualityID("qq", a.rawQualityPrefFor("qq"))
		}
		labels := make([]string, len(qqQuals))
		chosen := qqQuals[2].label
		for i, q := range qqQuals {
			labels[i] = q.label
			if q.id == curQQ {
				chosen = q.label
			}
		}
		k.row("QQ 音乐音质", "QQ 音乐与跨源匹配优先请求的音质档位", func() {
			k.choose("qq-quality", "QQ 音乐音质", chosen, labels, func(i int) {
				s.QQQuality = qqQuals[i].id
				if s.SourceQuality == nil {
					s.SourceQuality = map[string]string{}
				}
				s.SourceQuality["qq"] = qqQuals[i].id
				a.changed()
				if t := a.pl.Current(); t != nil && t.Source == "qq" {
					a.pl.Requality()
				}
			})
		})
	})

	// 3. 音源优先级排序、平台分类与洛雪音源
	k.group("音源排序与洛雪音源", func() {
		k.row("启用洛雪自定义音源（实验）", "挂载导入的 LX 自定义脚本 / API 作为候选播放与换源音源", func() {
			lxOn := s.LXSourceEnabled
			if settingSwitch(c.Key("lx-source-enabled"), &lxOn).Label("启用洛雪自定义音源").Changed() {
				s.LXSourceEnabled = lxOn
				a.syncLXRefSources()
				a.changed()
			}
		})
		k.row("跨源音质探寻与自动择优", "打开音质菜单时自动并发探测多音源可用音质并支持按源选播", func() {
			k.toggle("lx-quality-best", "跨源音质探寻与自动择优", &s.LXQualityBestMatch, false, nil)
		})
		k.row("导入与批量导出", "导入本地 .js / .json 音源、批量导出配置、测速或一键更新", func() {
			if k.button("lx-import-js", "导入音源 (.js / .json)…", iconFolder, false, false).Clicked() {
				a.chooseLXScripts()
			}
			if k.button("lx-export", "批量导出配置…", nil, len(s.LXSources) == 0, false).Clicked() {
				a.exportLXSources()
			}
			if k.button("lx-check-all", "检测全部畅通性", nil, len(s.LXSources) == 0, false).Clicked() {
				a.checkAllLXHealth()
			}
			updAllLbl := "更新全部音源"
			if a.sourcesUI.lxUpdateAllBusy {
				updAllLbl = "更新中…"
			}
			if k.button("lx-update-all", updAllLbl, nil, a.sourcesUI.lxUpdateAllBusy || len(s.LXSources) == 0, false).Clicked() {
				a.updateAllLXSources(false)
			}
		})
		k.row("在线导入音源", "输入 .js 脚本或 .json 订阅地址（支持镜像加速）", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("lx-import-url"), &a.sourcesUI.lxImportURL).
					Placeholder("https://.../source.js 或 .json").Label("在线脚本链接").FontSize(12.5).Width(220)
				if in.Submitted() {
					a.importLXFromURL()
				}
				lbl := "在线导入"
				if a.sourcesUI.lxImportBusy {
					lbl = "导入中…"
				}
				if k.button("lx-import-url-btn", lbl, nil, a.sourcesUI.lxImportBusy, false).Clicked() {
					a.importLXFromURL()
				}
			})
		})
		k.row("启动时自动更新洛雪音源", "仅对已记录 HTTPS 更新地址的脚本生效，测速通过后才替换旧脚本", func() {
			k.toggle("lx-auto-update", "启动时自动更新洛雪音源", &s.LXAutoUpdate, false, nil)
		})
		mirrorLabels := make([]string, 0, 1+len(lx.DefaultMirrors))
		mirrorValues := make([]string, 0, 1+len(lx.DefaultMirrors))
		mirrorLabels = append(mirrorLabels, "自动轮询 (默认)")
		mirrorValues = append(mirrorValues, "")
		curMirror := strings.TrimSpace(s.LXMirrorURL)
		chosenMirror := mirrorLabels[0]
		for _, m := range lx.DefaultMirrors {
			lbl := strings.TrimSuffix(strings.TrimPrefix(m, "https://"), "/")
			mirrorLabels = append(mirrorLabels, lbl)
			mirrorValues = append(mirrorValues, m)
			if strings.TrimRight(curMirror, "/") == strings.TrimRight(m, "/") {
				chosenMirror = lbl
			}
		}
		k.row("GitHub 加速站点", "在线拉取 GitHub 音源脚本或插件包时优先使用的镜像代理", func() {
			k.choose("lx-mirror", "GitHub 加速站点", chosenMirror, mirrorLabels, func(i int) {
				if i >= 0 && i < len(mirrorValues) {
					s.LXMirrorURL = mirrorValues[i]
					a.changed()
				}
			})
		})

		k.block("音源优先级与平台分类 网易云 QQ 洛雪 插件 拖拽排序 测速", func() {
			fullOrder := a.normalizedSourceOrder()
			order := fullOrder
			if !installedSource(accountSource) {
				order = slices.DeleteFunc(slices.Clone(fullOrder), func(id string) bool { return id == lx.SourceNetease })
			}
			lxByID := make(map[string]lx.Entry, len(s.LXSources))
			for _, ent := range s.LXSources {
				lxByID[ent.ID] = ent
			}
			pluginIDs := a.mountedPluginSourceIDs()

			countAll := len(order)
			countNE, countQQ, countPl, countUn := 0, 0, 0, 0
			for _, sid := range order {
				if sourceMatchesFilter(sid, lx.SourceNetease, lxByID, a.sourcesUI.lxHealthByID, pluginIDs) {
					countNE++
				}
				if sourceMatchesFilter(sid, lx.SourceQQ, lxByID, a.sourcesUI.lxHealthByID, pluginIDs) {
					countQQ++
				}
				if sourceMatchesFilter(sid, "plugin", lxByID, a.sourcesUI.lxHealthByID, pluginIDs) {
					countPl++
				}
				if sourceMatchesFilter(sid, "unclassified", lxByID, a.sourcesUI.lxHealthByID, pluginIDs) {
					countUn++
				}
			}

			filterKey := a.sourcesUI.sourceFilter
			if filterKey == "" {
				filterKey = "all"
			}
			if (filterKey == "plugin" && countPl == 0) || (filterKey == lx.SourceNetease && countNE == 0) {
				filterKey = "all"
				a.sourcesUI.sourceFilter = "all"
			}

			ui.Column(c).Padding(10, 16, 12, 16).Gap(8).Children(func() {
				// 折叠头部
				chev := iconDown
				if a.sourcesUI.sourceListCollapsed {
					chev = iconForward
				}
				hdr := ui.ButtonBase(c.Key("src-list-collapse")).Gap(8).AlignItems(ui.Center).
					Padding(2, 0, 2, 0).FocusRing(false).Label("展开或收起音源优先级列表")
				hdr.Children(func() {
					ui.Text(c, "音源优先级与平台分类（网易云 / QQ / 洛雪 / 插件）").
						FontSize(13.5).FontWeight(600).TextColor(k.ink.text).Grow(1)
					ui.Icon(c, chev).Size(15, 15).TextColor(k.ink.muted)
				})
				if hdr.Clicked() {
					a.sourcesUI.sourceListCollapsed = !a.sourcesUI.sourceListCollapsed
					a.redraw()
				}
				if a.sourcesUI.sourceListCollapsed {
					return
				}

				// 平台分类筛选胶囊
				type filterTab struct {
					id    string
					label string
				}
				tabs := []filterTab{
					{id: "all", label: fmt.Sprintf("全部 (%d)", countAll)},
					{id: lx.SourceNetease, label: fmt.Sprintf("网易云 (%d)", countNE)},
					{id: lx.SourceQQ, label: fmt.Sprintf("QQ 音乐 (%d)", countQQ)},
				}
				if countNE == 0 {
					tabs = slices.Delete(tabs, 1, 2)
				}
				if countPl > 0 {
					tabs = append(tabs, filterTab{id: "plugin", label: fmt.Sprintf("插件 (%d)", countPl)})
				}
				tabs = append(tabs, filterTab{id: "unclassified", label: fmt.Sprintf("待分类/不可用 (%d)", countUn)})

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					for _, tb := range tabs {
						tb := tb
						active := filterKey == tb.id
						bg, fg := k.ink.hover, k.ink.muted
						if active {
							bg, fg = a.pal.accent, a.pal.onAccent
						}
						btn := ui.ButtonBase(c.Key("src-tab-" + tb.id)).Height(28).PaddingX(12).Radius(999).
							AlignItems(ui.Center).FocusRing(false).Label(tb.label)
						if !active && btn.Hovered() {
							bg = k.ink.press
							fg = k.ink.text
						}
						btn.Background(btn.AnimateColor("bg", bg, motionHover)).TextColor(fg)
						if !active {
							btn.Border(0.5, k.ink.line)
						}
						btn.Children(func() {
							ui.Text(c, tb.label).FontSize(12).FontWeight(600).SingleLine()
						})
						if btn.Clicked() {
							a.sourcesUI.sourceFilter = tb.id
							a.sourcesUI.sort.dragging = false
							a.redraw()
						}
					}
				})

				ui.Text(c, "拖动调整优先级（越靠前越优先；测速后自动识别并按网易云 / QQ 音乐分类）").
					FontSize(11.5).TextColor(k.ink.muted)

				visible := make([]string, 0, len(order))
				for _, sid := range order {
					if sourceMatchesFilter(sid, filterKey, lxByID, a.sourcesUI.lxHealthByID, pluginIDs) {
						visible = append(visible, sid)
					}
				}
				if len(visible) == 0 {
					ui.Box(c).Padding(18, 12, 18, 12).Radius(14).Background(k.ink.hover).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "当前分类下暂无音源").FontSize(12.5).TextColor(k.ink.muted)
					})
					return
				}

				const rowH, rowGap = float32(54), float32(8)
				const step = rowH + rowGap
				d := &a.sourcesUI.sort
				if d.dragging && !slices.Contains(visible, d.id) {
					d.dragging = false
				}
				from, to := -1, -1
				if d.dragging {
					from = slices.Index(visible, d.id)
					to = max(0, min(len(visible)-1, from+int(math.Round(float64(d.dy/step)))))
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
				glide := ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.14}}

				renderSourceRow := func(i int, sid string) {
					title, desc := a.sourceDisplayName(sid)
					if sid == lx.SourceNetease || sid == lx.SourceQQ {
						desc = "官方音源"
					}
					ent, isLX := lxByID[sid]
					if isLX {
						desc = lxSourceSubtitle(ent)
					}
					isPlugin := slices.Contains(pluginIDs, sid)
					activeUpstream := a.plugins.installed[sid]
					isUpstreamPl := activeUpstream != nil && pluginActive(activeUpstream)
					if (isPlugin || isUpstreamPl) && !isLX {
						if isUpstreamPl {
							desc = "上游插件 · 可在本页或插件页配置"
						}
					}

					r := ui.Row(c.Key("src-row-"+sid)).Absolute().Top(0).Left(0).Right(0).Height(rowH).
						Gap(10).Padding(8, 12, 8, 12).Radius(14).Background(k.ink.hover).
						Border(0.5, k.ink.line).AlignItems(ui.Center)
					dragged := d.dragging && d.id == sid

					pose := ui.Pose{Y: float32(slot(i)) * step}
					if dragged {
						lo, hi := -float32(i)*step-6, float32(len(visible)-1-i)*step+6
						pose = ui.Pose{Y: float32(i)*step + max(lo, min(hi, d.dy)), Scale: 1.015}
						lifted := ui.Hex("#ffffff")
						if a.pal.dark {
							lifted = ui.Hex("#323238")
						}
						r.Shadow(0, 10, 24, -8, ui.RGBA(0, 0, 0, 0.35)).Background(lifted)
						r.AnimatePose(pose, ui.Animation{Spring: ui.SpringOptions{Duration: 70 * time.Millisecond}})
					} else {
						r.AnimatePose(pose, glide)
					}

					r.Children(func() {
						// 左侧拖拽热区：6 点手柄 + 序号 + 名称/副标题
						dragZone := ui.Row(c.Key("drag")).Grow(1).Shrink(1).MinWidth(0).Gap(10).
							AlignItems(ui.Center).Cursor(ui.CursorGrab).Label("拖动排序 " + title)
						if dragged {
							dragZone.Cursor(ui.CursorGrabbing)
						}
						if _, dy, ok := dragZone.Dragged(); ok {
							if !d.dragging || d.id != sid {
								*d = sideSort{id: sid, dragging: true}
							}
							d.dy += dy
							dragged = true
						}
						if _, _, ok := dragZone.DragEnded(); ok && d.dragging && d.id == sid {
							if from >= 0 && to != from {
								a.settings.SourceOrder = reorderSourceOrder(fullOrder, visible, from, to)
								a.syncLXRefSources()
								a.changed()
							}
							d.dragging, dragged = false, false
							a.redraw()
						}
						dragZone.Children(func() {
							// 6-dot grip
							ui.Box(c).Size(12, 18).Shrink(0).Draw(func(p *ui.Painter, b ui.Rect) {
								for x := range 2 {
									for y := range 3 {
										p.Fill(ui.Rect{X: b.X + 2 + float32(x)*5, Y: b.Y + 2 + float32(y)*5, W: 2.2, H: 2.2}, k.ink.faint, 1.1)
									}
								}
							})
							ui.Text(c, fmt.Sprintf("%d.", i+1)).FontSize(13).FontWeight(700).
								TextColor(a.pal.accent).Width(26).Shrink(0).SingleLine()
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(k.ink.text).SingleLine()
								ui.Text(c, desc).FontSize(11.5).TextColor(k.ink.muted).SingleLine()
							})
						})

						// 右侧状态与操作区
						if isLX {
							hst := a.sourcesUI.lxHealthByID[sid]
							statusText := strings.TrimSpace(ent.LastHealthLabel)
							statusColor := k.ink.muted
							if hst.checking {
								statusText = "测速中…"
							} else if hst.has {
								statusText = hst.label
								if hst.ok {
									statusColor = ui.Hex("#34c759")
								} else {
									statusColor = dangerColor
								}
							} else if ent.LastHealthOK != nil {
								if *ent.LastHealthOK {
									statusColor = ui.Hex("#34c759")
								} else {
									statusColor = dangerColor
								}
							}
							if statusText != "" {
								ui.Text(c, statusText).FontSize(11.5).FontWeight(600).
									TextColor(statusColor).Shrink(0).SingleLine()
							}
							if lx.NormalizeUpdateURL(ent.UpdateURL) != "" {
								updating := a.sourcesUI.lxUpdatingByID[sid]
								updLbl := "更新"
								if updating {
									updLbl = "更新中"
								}
								if settingButton(c.Key("update"), k.ink, updLbl, nil, updating, false).Height(28).PaddingX(12).Clicked() {
									a.updateOneLXSource(sid, false)
								}
							}
							probeLbl := "测速"
							if hst.checking {
								probeLbl = "测速中"
							}
							if settingButton(c.Key("probe"), k.ink, probeLbl, nil, hst.checking, false).Height(28).PaddingX(12).Clicked() {
								a.checkOneLXHealth(sid)
							}
							on := ent.Enabled
							if settingSwitch(c.Key("on"), &on).Label("启用 " + title).Changed() {
								a.toggleLXSource(sid, on)
							}
							if iconButton(c.Key("del"), iconTrash, 15, k.ink.muted, "删除 "+title).Clicked() {
								a.removeLXSource(sid)
							}
						} else if isPlugin || isUpstreamPl {
							if isUpstreamPl {
								pl := activeUpstream
								a.refreshUpstreamPluginAccount(sid)
								upSt := a.sourcesUI.upstreamAuthCache[sid]
								if upSt.loggedIn {
									lbl := "已登录"
									if upSt.accountName != "" {
										lbl = upSt.accountName
									}
									ui.Text(c, lbl).FontSize(11.5).FontWeight(600).TextColor(ui.Hex("#34c759")).Shrink(0).SingleLine()
								} else {
									ui.Text(c, "上游插件").FontSize(11.5).FontWeight(600).TextColor(k.ink.muted).Shrink(0)
								}
								if pl.Can("signIn") {
									inLbl := "扫码登录"
									if sid == "lx" {
										inLbl = "校验"
									}
									if upSt.loggedIn {
										inLbl = "重扫"
										if sid == "lx" {
											inLbl = "重验"
										}
									}
									if settingButton(c.Key("pllogin"), k.ink, inLbl, nil, false, false).Height(28).PaddingX(12).Clicked() {
										if sid == "qq" {
											a.openQQUnifiedLogin("qq", true)
										} else {
											a.openUpstreamPluginLogin(sid)
										}
									}
								}
								if settingButton(c.Key("plset"), k.ink, "插件设置", nil, false, false).Height(28).PaddingX(12).Clicked() {
									a.showPlugin(sid)
								}
							} else if a.v12Plugins != nil && a.v12Plugins.HasAuth(sid) {
								a.refreshPluginAuthStatus(sid)
								authSt := a.sourcesUI.authCache[sid]
								if authSt.loggedIn {
									ui.Text(c, "已登录").FontSize(11.5).FontWeight(600).TextColor(ui.Hex("#34c759")).Shrink(0)
								} else {
									if settingButton(c.Key("plqr"), k.ink, "扫码登录", nil, false, false).Height(28).PaddingX(12).Clicked() {
										a.openPluginQRLogin(sid, title)
									}
								}
							} else {
								ui.Text(c, "已挂载").FontSize(11.5).TextColor(k.ink.muted).Shrink(0)
							}
						}
					})
				}

				ui.Box(c.Key("source-sort-list")).Height(float32(len(visible))*step - rowGap).Children(func() {
					for i, sid := range visible {
						if !(d.dragging && d.id == sid) {
							renderSourceRow(i, sid)
						}
					}
					if from >= 0 {
						renderSourceRow(from, d.id)
					}
				})
			})
		})

		k.row("手动添加 HTTP 音源", "直接填入洛雪风格 OpenAPI 名称、地址与可选密钥", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("lx-man-name"), &a.sourcesUI.lxManualName).Placeholder("名称").Label("名称").FontSize(12.5).Width(96)
				ui.TextInput(c.Key("lx-man-url"), &a.sourcesUI.lxManualURL).Placeholder("https://.../").Label("地址").FontSize(12.5).Width(160)
				ui.TextInput(c.Key("lx-man-key"), &a.sourcesUI.lxManualKey).Placeholder("密钥(可选)").Label("密钥").FontSize(12.5).Width(92)
				if k.button("lx-man-save", "添加", iconPlus, false, false).Clicked() {
					a.addManualLXEntry()
				}
			})
		})
	})
}
