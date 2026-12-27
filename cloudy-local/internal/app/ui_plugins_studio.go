package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	v12plugin "netease-music-mygo/internal/plugin"
	sourceplugin "netease-music-mygo/internal/sourceplugin"
)

type wpThumbEntry struct {
	bmp    *ui.Bitmap
	w      int
	h      int
	failed bool
}

var wpThumbSem = make(chan struct{}, 2)

type pluginStudioState struct {
	confirmRemove, removingID string
	marketMode                bool
	selectedKey               string // "v12:<id>" or "up:<id>"
	detailTab                 int    // 0: 设置, 1: 权限与来源, 2: 管理
	filterQuery               string
	filterCat                 int // 0: 全部, 1: 音源, 2: 外观, 3: 工具
	adjustExpanded            bool

	// BetterNCM-style market state
	marketTab    int    // 0: 全部, 1: 扩展, 2: 主题, 3: 已安装, 4: 有更新
	marketQuery  string // search box in market
	marketSort   int    // 0: 默认, 1: 推荐, 2: 最新, 3: 名称
	showRegInput bool

	// Cached Wallpaper Engine preview metadata (lightweight local index: image & video only)
	wpDir          string
	wpScanning     bool
	wpItems        []v12plugin.WorkshopItem
	wpSkipped      int
	wpPreviewPath  string
	wpPreviewBmp   *ui.Bitmap
	wpPreviewW     int
	wpPreviewH     int
	wpPreviewTried map[string]bool
	wpThumbs       map[string]wpThumbEntry
	wpThumbLoading map[string]bool
	listScroll     ui.ScrollState
	detailScroll   ui.ScrollState
	marketScroll   ui.ScrollState
}

type pluginStudioItem struct {
	key        string // "v12:<id>" or "up:<id>"
	id         string
	name       string
	author     string
	version    string
	subtitle   string
	category   string // "音源", "外观", "工具"
	enabled    bool
	badge      string
	color      ui.Color
	glyph      string
	isUpstream bool
	hasUpdate  bool
	up         *installedPlugin
	v12        *v12plugin.PluginInfo
}

func pluginBadgeColor(id, category string) ui.Color {
	switch id {
	case "community.wallpaper-engine", "example.wallpaper-engine-backdrop":
		return ui.Hex("#6366f1")
	case "example.aurora-backdrop":
		return ui.Hex("#14b8a6")
	case "qq":
		return ui.Hex("#1db954")
	case "kugou":
		return ui.Hex("#2b7de9")
	case "bilibili":
		return ui.Hex("#fb7299")
	case "bodian":
		return ui.Hex("#475569")
	case "fnos":
		return ui.Hex("#d97706")
	case "lx":
		return ui.Hex("#3b82f6")
	case "netease":
		return ui.Hex("#e5484d")
	}
	switch category {
	case "外观":
		return ui.Hex("#6366f1")
	case "音源":
		return ui.Hex("#2563eb")
	default:
		return ui.Hex("#64748b")
	}
}

func pluginBadgeGlyph(name, id string) string {
	switch id {
	case "community.wallpaper-engine", "example.wallpaper-engine-backdrop":
		return "◐"
	case "example.aurora-backdrop":
		return "✦"
	case "qq":
		return "♪"
	case "kugou":
		return "K"
	case "bilibili":
		return "B"
	case "bodian":
		return "◉"
	case "fnos":
		return "F"
	case "lx":
		return "❄"
	case "netease":
		return "云"
	}
	r := []rune(strings.TrimSpace(name))
	if len(r) > 0 {
		return strings.ToUpper(string(r[0]))
	}
	return "P"
}

func classifyV12Plugin(info v12plugin.PluginInfo) (cat, subtitle string) {
	if strings.Contains(info.Manifest.ID, "wallpaper") {
		return "外观", "Wallpaper Engine"
	}
	if len(info.Manifest.Contributes.Backdrops) > 0 || info.Manifest.HasPermission(v12plugin.PermUIBackdrop) {
		return "外观", "外观"
	}
	if len(info.Manifest.Contributes.Sources) > 0 || info.Manifest.HasPermission(v12plugin.PermSourceRegister) {
		return "音源", "音源"
	}
	return "工具", "扩展"
}

func (a *app) marketUpdate(id, current string) (v12RegistryItem, bool) {
	for _, item := range a.v12UI.regEntries {
		e := item.Entry
		if e.ID != id || e.Revoked || e.Version == "" || current == "" {
			continue
		}
		newer, err := v12plugin.SatisfiesRange(e.Version, ">"+strings.TrimPrefix(current, "v"))
		if err == nil && newer {
			return item, true
		}
	}
	return v12RegistryItem{}, false
}

func (a *app) collectStudioPlugins() []pluginStudioItem {
	var items []pluginStudioItem
	if a.v12Plugins != nil {
		for _, info := range a.v12Plugins.List() {
			info := info
			id := info.Manifest.ID
			name := info.Manifest.Name
			if name == "" {
				name = id
			}
			cat, sub := classifyV12Plugin(info)
			on := !a.isV12PluginDisabled(id) && info.Status != "incompatible" && info.Status != "quarantined" && info.Status != "disabled" && info.Status != "error"
			if a.isV12PluginBusy(id) {
				on = !a.isV12PluginDisabled(id)
			}
			_, hasUpdate := a.marketUpdate(id, info.Manifest.Version)
			items = append(items, pluginStudioItem{hasUpdate: hasUpdate,
				key:      "v12:" + id,
				id:       id,
				name:     name,
				author:   resolvePluginAuthor(id, info.Manifest.Author),
				version:  strings.TrimPrefix(info.Manifest.Version, "v"),
				subtitle: sub,
				category: cat,
				enabled:  on,
				badge:    v12ProvenanceBadge(info),
				color:    pluginBadgeColor(id, cat),
				glyph:    pluginBadgeGlyph(name, id),
				v12:      &info,
			})
		}
	}
	for _, p := range a.pluginList() {
		p := p
		id := p.Info.ID
		name := p.Info.Name
		if name == "" {
			name = id
		}
		badge := "本地"
		if p.Info.Official {
			badge = "官方"
		} else if inst := a.plugins.installed[id]; inst != nil && inst.Repository() != "" && !strings.Contains(inst.Repository(), ":") {
			badge = "远程"
		}
		items = append(items, pluginStudioItem{
			key:        "up:" + id,
			id:         id,
			name:       name,
			author:     resolvePluginAuthor(id, ""),
			version:    strings.TrimPrefix(p.Info.Version, "v"),
			subtitle:   "音源",
			category:   "音源",
			enabled:    p.Active,
			badge:      badge,
			color:      pluginBadgeColor(id, "音源"),
			glyph:      pluginBadgeGlyph(name, id),
			isUpstream: true,
			hasUpdate:  p.Update != nil,
			up:         &p,
		})
	}
	slices.SortFunc(items, func(x, y pluginStudioItem) int {
		// Float Wallpaper Engine / backdrop plugins near the top as in Image 1.
		xr, yr := 1, 1
		if strings.Contains(x.id, "wallpaper") {
			xr = 0
		}
		if strings.Contains(y.id, "wallpaper") {
			yr = 0
		}
		if xr != yr {
			return xr - yr
		}
		if x.category != y.category {
			return strings.Compare(x.category, y.category)
		}
		return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
	})
	return items
}

func (a *app) ensureWorkshopPreview(pluginID, workshopDir, mediaDir string) ([]v12plugin.WorkshopItem, *v12plugin.WorkshopItem, *ui.Bitmap, int, int) {
	st := &a.v12UI.studio
	workshopDir = strings.TrimSpace(workshopDir)
	mediaDir = strings.TrimSpace(mediaDir)
	scanKey := workshopDir + "\n" + mediaDir
	if workshopDir == "" && mediaDir == "" {
		return nil, nil, nil, 0, 0
	}
	if st.wpDir != scanKey {
		st.wpDir = scanKey
		st.wpScanning = true
		st.wpItems = nil
		st.wpSkipped = 0
		st.wpPreviewPath = ""
		st.wpPreviewBmp = nil
		st.wpPreviewW = 0
		st.wpPreviewH = 0
		st.wpPreviewTried = map[string]bool{}
		st.wpThumbs = map[string]wpThumbEntry{}
		st.wpThumbLoading = map[string]bool{}
		wDir, mDir, key := workshopDir, mediaDir, scanKey
		go func() {
			seen := map[string]bool{}
			filtered := make([]v12plugin.WorkshopItem, 0, 32)
			skipped := 0
			appendUnique := func(it v12plugin.WorkshopItem) {
				if it.DirectMediaKind() == "" {
					return
				}
				pk := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(it.FilePath), "\\", "/"))
				if pk == "" || seen[pk] {
					return
				}
				seen[pk] = true
				filtered = append(filtered, it)
			}
			if wDir != "" {
				if items, err := v12plugin.ScanWorkshopDir(wDir, []string{wDir}); err == nil {
					for _, it := range items {
						if it.DirectMediaKind() == "" {
							skipped++
							continue
						}
						appendUnique(it)
					}
				}
				if localItems, err := v12plugin.ScanLocalMedia(wDir, []string{wDir}); err == nil {
					for _, it := range localItems {
						appendUnique(it)
					}
				}
			}
			if mDir != "" {
				if localItems, err := v12plugin.ScanLocalMedia(mDir, []string{mDir}); err == nil {
					for _, it := range localItems {
						appendUnique(it)
					}
				}
			}
			slices.SortFunc(filtered, func(x, y v12plugin.WorkshopItem) int {
				if len(x.ID) != len(y.ID) {
					return len(x.ID) - len(y.ID)
				}
				return strings.Compare(x.ID, y.ID)
			})
			a.post(func() {
				if st.wpDir != key {
					return
				}
				st.wpScanning = false
				st.wpItems = filtered
				st.wpSkipped = skipped
				a.redraw()
			})
		}()
	}
	if st.wpScanning || len(st.wpItems) == 0 {
		return nil, nil, nil, 0, 0
	}
	sel := ""
	if cfg := a.settings.V12PluginConfigs[pluginID]; cfg != nil {
		if s, ok := cfg["selectedId"].(string); ok {
			sel = strings.TrimSpace(s)
		}
	}
	var chosen *v12plugin.WorkshopItem
	if sel != "" {
		for i := range st.wpItems {
			if st.wpItems[i].ID == sel {
				chosen = &st.wpItems[i]
				break
			}
		}
		if chosen == nil {
			low := strings.ToLower(sel)
			for i := range st.wpItems {
				if strings.Contains(strings.ToLower(st.wpItems[i].Title), low) {
					chosen = &st.wpItems[i]
					break
				}
			}
		}
	}
	if chosen == nil {
		chosen = &st.wpItems[0]
	}
	thumb, hasThumb := a.ensureWorkshopThumb(*chosen)
	if hasThumb {
		return st.wpItems, chosen, thumb.bmp, thumb.w, thumb.h
	}
	return st.wpItems, chosen, nil, 0, 0
}

func (a *app) ensureWorkshopThumb(wp v12plugin.WorkshopItem) (wpThumbEntry, bool) {
	st := &a.v12UI.studio
	if st.wpThumbs == nil {
		st.wpThumbs = map[string]wpThumbEntry{}
	}
	if st.wpThumbLoading == nil {
		st.wpThumbLoading = map[string]bool{}
	}
	prevPath := wp.PreviewPath
	isVideo := false
	if prevPath == "" && wp.FilePath != "" {
		ext := strings.ToLower(filepath.Ext(wp.FilePath))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".jfif", ".gif", ".webp", ".bmp", ".tif", ".tiff":
			prevPath = wp.FilePath
		default:
			if wp.DirectMediaKind() == "video" {
				prevPath = wp.FilePath
				isVideo = true
			}
		}
	}
	if prevPath == "" {
		return wpThumbEntry{failed: true}, false
	}
	if ent, ok := st.wpThumbs[prevPath]; ok {
		return ent, ent.bmp != nil
	}
	if !st.wpThumbLoading[prevPath] {
		st.wpThumbLoading[prevPath] = true
		path := prevPath
		dir := st.wpDir
		video := isVideo
		ffmpegPath := ""
		if video {
			ffmpegPath = a.resolveFFmpegPath()
		}
		go func() {
			var ent wpThumbEntry
			if video {
				wpThumbSem <- struct{}{}
				img, w, h, err := decodeVideoFirstFrame(path, ffmpegPath, 640, 480)
				<-wpThumbSem
				if err == nil && img != nil {
					ent = wpThumbEntry{bmp: ui.NewBitmap(img), w: w, h: h}
				} else {
					ent = wpThumbEntry{failed: true}
				}
			} else if img, _, _, err := decodePreviewPosterImage(path); err == nil && img != nil {
				scaled, w, h := downscaleImageMax(img, 640, 480)
				ent = wpThumbEntry{bmp: ui.NewBitmap(scaled), w: w, h: h}
			} else {
				ent = wpThumbEntry{failed: true}
			}
			a.post(func() {
				if st.wpDir != dir {
					return
				}
				if st.wpThumbs == nil {
					st.wpThumbs = map[string]wpThumbEntry{}
				}
				st.wpThumbs[path] = ent
				delete(st.wpThumbLoading, path)
				a.redraw()
			})
		}()
	}
	return wpThumbEntry{}, false
}

func workshopItemTag(wp v12plugin.WorkshopItem) string {
	switch {
	case wp.DirectMediaKind() == "video":
		return "视频"
	case strings.EqualFold(filepath.Ext(wp.FilePath), ".gif"):
		return "GIF"
	default:
		return "图片"
	}
}

func studioIconBadge(c *ui.Context, id, glyph string, bg ui.Color, size, radius, fontSize float32) {
	icon := pluginBadgeIcon(id)
	ui.Box(c).Size(size, size).Radius(radius).Background(bg).Center().Shrink(0).Children(func() {
		if icon != nil && icon != iconPuzzle {
			s := size * 0.56
			ui.Icon(c, icon).Size(s, s).TextColor(white)
			return
		}
		ui.Text(c, glyph).FontSize(fontSize).FontWeight(700).TextColor(white).SingleLine()
	})
}

func (a *app) settingsPluginsStudio(k *settingsKit) {
	c, ink := k.c, k.ink
	st := &a.v12UI.studio
	allItems := a.collectStudioPlugins()

	// Warm-prefetch plugin registries as soon as the user opens Settings -> Plugins
	// so switching to「插件市场」shows results immediately. Skip inside temp test dirs.
	if len(a.v12UI.regEntries) == 0 && !a.v12UI.regFetching && a.v12UI.regErr == "" &&
		len(a.effectiveV12Registries()) > 0 && !isUnderTempDir(a.settings.path) {
		a.refreshV12Registries()
	}

	// Sync external showPlugin(id) navigation into master-detail selection.
	if a.pluginUI.detail != "" {
		st.selectedKey = "up:" + a.pluginUI.detail
		st.marketMode = false
		a.pluginUI.detail = ""
	}

	// Header row (matches Image 1: 插件 · 已安装 N · 插件市场 · + 添加插件)
	ui.Row(c.Key("studio-header")).Gap(10).AlignItems(ui.Center).Margin(0, 44, 14, 2).Children(func() {
		ui.Text(c, "插件").FontSize(26).FontWeight(700).Shrink(0)
		ui.Text(c, fmt.Sprintf("已安装 %d", len(allItems))).FontSize(12.5).TextColor(ink.muted).Shrink(0).Margin(6, 0, 0, 2)

		modeLabel := "插件市场"
		if st.marketMode {
			modeLabel = "已安装"
		}
		pillBg := ink.hover
		pillFg := ink.text
		if st.marketMode {
			pillBg = a.pal.accent.Alpha(0.16)
			pillFg = a.pal.accent
		}
		btn := ui.ButtonBase(c.Key("studio-mode-toggle")).Height(28).PaddingX(12).Radius(14).
			Background(pillBg).Center().Shrink(0).Cursor(ui.CursorPointer).Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconPuzzle).Size(12, 12).TextColor(pillFg)
				ui.Text(c, modeLabel).FontSize(12.5).FontWeight(600).TextColor(pillFg).SingleLine()
			})
		})
		if btn.Clicked() {
			st.confirmRemove = ""
			st.marketMode = !st.marketMode
			if st.marketMode && len(a.v12UI.regEntries) == 0 && !a.v12UI.regFetching && a.v12UI.regErr == "" && len(a.effectiveV12Registries()) > 0 {
				a.refreshV12Registries()
			}
		}

		if st.marketMode {
			label := "刷新"
			if a.v12UI.regFetching {
				label = "刷新中…"
			}
			if k.button("market-refresh", label, nil, a.v12UI.regFetching, false).Clicked() {
				a.refreshV12Registries()
			}
		}
		addBtn := ui.ButtonBase(c.Key("studio-add-plugin")).Height(30).PaddingX(14).Radius(8).
			Background(a.pal.accent).Center().Shrink(0).Cursor(ui.CursorPointer).Children(func() {
			ui.Text(c, "+ 添加插件").FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
		})
		if addBtn.Clicked() {
			a.pluginUI.adding, a.pluginUI.asked = true, false
		}
	})

	if st.marketMode {
		a.settingsPluginMarketView(k, allItems)
		return
	}

	// Master-Detail two-column layout (matches Image 1)
	catLabels := []string{"全部", "音源", "外观", "工具"}
	if st.filterCat < 0 || st.filterCat >= len(catLabels) {
		st.filterCat = 0
	}
	fq := strings.ToLower(strings.TrimSpace(st.filterQuery))
	filtered := make([]pluginStudioItem, 0, len(allItems))
	for _, it := range allItems {
		if st.filterCat > 0 && it.category != catLabels[st.filterCat] {
			continue
		}
		if fq != "" && !strings.Contains(strings.ToLower(it.name+" "+it.id+" "+it.subtitle), fq) {
			continue
		}
		filtered = append(filtered, it)
	}
	var selected *pluginStudioItem
	for i := range filtered {
		if filtered[i].key == st.selectedKey {
			selected = &filtered[i]
			break
		}
	}
	if selected == nil && len(filtered) > 0 {
		selected = &filtered[0]
		st.selectedKey = selected.key
	}

	winW, _ := c.Size()
	pw, _ := a.settingsPanelSize(winW, 760)
	navW := a.settingsNavWidth(pw)
	listW := a.pluginListWidth(pw, navW)
	minListW := float32(160)
	maxListW := max(minListW, min(float32(400), pw-navW-280))
	sv := &a.settingsView

	ui.Row(c.Key("studio-split")).Gap(0).Grow(1).MinHeight(360).AlignItems(ui.Stretch).Children(func() {
		// Left Master Column
		ui.Column(c.Key("studio-left")).Width(listW).Shrink(0).Gap(8).Children(func() {
			ui.TextInput(c.Key("studio-search-in"), &st.filterQuery).
				Placeholder("搜索已安装插件").FontSize(12.5).Grow(0).MinWidth(0)
			k.choose("studio-cat-filter", "分类筛选", catLabels[st.filterCat], catLabels, func(idx int) {
				st.filterCat = idx
			})
			ui.Column(c.Key("studio-list")).Gap(6).Margin(4, 0, 0, 0).Children(func() {
				for _, it := range filtered {
					it := it
					active := selected != nil && selected.key == it.key
					bg := ui.Transparent
					border := ink.line.Alpha(0.0)
					if active {
						bg = a.pal.accent.Alpha(0.10)
						border = a.pal.accent
					}
					row := ui.ButtonBase(c.Key("studio-item-"+it.key)).
						Padding(8, 10).Radius(14).Background(bg).Border(1, border).Cursor(ui.CursorPointer)
					row.Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Grow(1).Children(func() {
							studioIconBadge(c, it.id, it.glyph, it.color, 34, 9, 14)
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, it.name).FontSize(13.5).FontWeight(600).TextColor(ink.text).SingleLine()
								ui.Text(c, it.subtitle).FontSize(11.5).TextColor(ink.muted).SingleLine()
							})
							dotColor := ink.faint
							if it.enabled {
								dotColor = ui.Hex("#22c55e")
							}
							ui.Box(c).Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
						})
					})
					if row.Clicked() {
						st.selectedKey = it.key
						st.confirmRemove = ""
						st.detailTab = 0
					}
				}
				if len(filtered) == 0 {
					ui.Box(c).Padding(20, 8).Center().Children(func() {
						ui.Text(c, "没有匹配的插件").FontSize(12.5).TextColor(ink.muted)
					})
				}
			})
		})

		// Draggable divider between plugin master list and detail pane (Arrow 2).
		sdiv := ui.Box(c.Key("studio-split-resize")).Width(18).Shrink(0).
			Cursor(ui.CursorResizeEW).Label("调整插件列表宽度")
		if sdiv.DoubleClicked() {
			a.settings.PluginListWidth = 0
			a.settings.save()
		} else if dx, _, ok := sdiv.Dragged(); ok {
			if dx != 0 {
				a.settings.PluginListWidth = int(min(max(listW+dx, minListW), maxListW))
				sv.resizeMode = "plist"
			}
		} else if sv.resizeMode == "plist" {
			sv.resizeMode = ""
			a.settings.save()
		}
		sdivActive := sdiv.Hovered() || sv.resizeMode == "plist"
		sdiv.Draw(func(p *ui.Painter, r ui.Rect) {
			if sdivActive {
				p.Fill(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y + 4, W: 2, H: max(0, r.H-8)}, a.pal.accent.Alpha(0.65), 1)
			} else {
				p.Fill(ui.Rect{X: r.X + r.W/2, Y: r.Y + 4, W: 1, H: max(0, r.H-8)}, ink.line.Alpha(0.45), 0)
			}
		})

		// Right Detail Pane
		ui.Column(c.Key("studio-right")).Grow(1).Shrink(1).MinWidth(0).Gap(12).Children(func() {
			if selected == nil {
				ui.Box(c).Padding(60, 20).Center().Children(func() {
					ui.Text(c, "暂无已安装插件，可点击右上角「+ 添加插件」或前往「插件市场」").FontSize(13).TextColor(ink.muted)
				})
				return
			}
			a.studioDetailPane(k, *selected)
		})
	})
}

func (a *app) studioDetailPane(k *settingsKit, it pluginStudioItem) {
	c, ink := k.c, k.ink
	st := &a.v12UI.studio

	// Detail header
	ui.Row(c.Key("studio-detail-head-" + it.key)).Gap(12).AlignItems(ui.Center).Children(func() {
		studioIconBadge(c, it.id, it.glyph, it.color, 44, 12, 18)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, it.name).FontSize(20).FontWeight(700).SingleLine()
				if it.badge != "" {
					ui.Box(c).Padding(1, 7).Radius(8).Background(ink.hover).Children(func() {
						ui.Text(c, it.badge).FontSize(10.5).FontWeight(600).TextColor(ink.muted).SingleLine()
					})
				}
			})
			ui.Text(c, fmt.Sprintf("%s · %s", it.subtitle, it.version)).FontSize(12.5).TextColor(ink.muted).SingleLine()
		})
		busy := a.isV12PluginBusy(it.id)
		stateText := "已停用"
		if busy {
			if it.enabled {
				stateText = "启用中…"
			} else {
				stateText = "停用中…"
			}
		} else if it.enabled {
			stateText = "已启用"
		}
		ui.Text(c, stateText).FontSize(12.5).TextColor(ink.muted).Shrink(0)
		if !it.isUpstream && it.v12 != nil {
			on := it.enabled
			if settingSwitch(c.Key("studio-enable-"+it.id), &on).
				Label("启用 " + it.name).
				Disabled(it.v12.Status == "incompatible" || busy).
				Changed() {
				a.toggleV12Plugin(it.id, on)
			}
		}
	})

	// Sub-tabs: 设置 | 权限与来源 | 管理
	tabs := []string{"设置", "权限与来源", "管理"}
	ui.Row(c.Key("studio-subtabs")).Gap(20).AlignItems(ui.Center).Padding(4, 0, 8, 0).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, ink.line.Alpha(0.4), 0)
	}).Children(func() {
		for idx, lbl := range tabs {
			idx := idx
			active := st.detailTab == idx
			fg := ink.muted
			if active {
				fg = ink.text
			}
			tb := ui.ButtonBase(c.Key("studio-tab-"+lbl)).Padding(4, 2, 8, 2).Cursor(ui.CursorPointer)
			if active {
				tb.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, a.pal.accent, 1)
				})
			}
			tb.Children(func() {
				w := 500
				if active {
					w = 700
				}
				ui.Text(c, lbl).FontSize(13.5).FontWeight(w).TextColor(fg).SingleLine()
			})
			if tb.Clicked() {
				st.confirmRemove = ""
				st.detailTab = idx
			}
		}
	})

	switch st.detailTab {
	case 0:
		a.studioDetailSettings(k, it)
	case 1:
		a.studioDetailPermissions(k, it)
	case 2:
		a.studioDetailManage(k, it)
	}
}

func (a *app) studioDetailSettings(k *settingsKit, it pluginStudioItem) {
	c, ink := k.c, k.ink
	st := &a.v12UI.studio

	if it.isUpstream {
		p := a.plugins.installed[it.id]
		if p == nil {
			return
		}
		a.studioUpstreamAuthBlock(k, it.id, p)
		a.pluginSettings(k, p)
		return
	}
	if it.v12 == nil {
		return
	}
	info := *it.v12
	id := info.Manifest.ID

	// Wallpaper Engine / Backdrop rich preview card when workshopDir or mediaDir is configured
	if strings.Contains(id, "wallpaper") || info.Manifest.HasPermission(v12plugin.PermFSMediaRead) {
		wsDir, mediaDir := "", ""
		if cfg := a.settings.V12PluginConfigs[id]; cfg != nil {
			if s, ok := cfg["workshopDir"].(string); ok {
				wsDir = strings.TrimSpace(s)
			}
			if s, ok := cfg["mediaDir"].(string); ok {
				mediaDir = strings.TrimSpace(s)
			}
		}
		if wsDir != "" || mediaDir != "" {
			items, chosen, bmp, bw, bh := a.ensureWorkshopPreview(id, wsDir, mediaDir)
			if st.wpScanning {
				ui.Text(c, "正在扫描壁纸目录…").FontSize(12).TextColor(ink.muted).Margin(0, 0, 4, 2)
			} else if chosen == nil && st.wpSkipped > 0 {
				ui.Text(c, fmt.Sprintf("未在所选目录检测到图片或动态视频壁纸（已跳过 %d 个场景/网页项目）。", st.wpSkipped)).
					FontSize(12).TextColor(ink.muted).Margin(0, 0, 4, 2)
			} else if chosen != nil {
				ui.Box(c.Key("wp-preview-card")).Height(168).Radius(14).Clip().Background(ui.Hex("#1e1f26")).Children(func() {
					if bmp != nil && bw > 0 && bh > 0 {
						ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
							p.ImageRegion(bmp, ui.Rect{}, coverRect(r, float32(bw), float32(bh)), ui.ImageOptions{})
							p.FillGradient(r, ui.LinearGradient{Angle: 180, From: ui.RGBA(0, 0, 0, 0.05), To: ui.RGBA(0, 0, 0, 0.72)}, 0)
						})
					}
					badgeText := "Image · 图片"
					switch {
					case chosen.DirectMediaKind() == "video":
						badgeText = "Video · 动态视频"
					case strings.EqualFold(filepath.Ext(chosen.FilePath), ".gif"):
						badgeText = "GIF · 动态图"
					}
					ui.Box(c).Absolute().Top(12).Left(12).Padding(3, 10).Radius(8).Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
						ui.Text(c, badgeText).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
					})
					ui.Column(c).Absolute().Bottom(12).Left(14).Right(82).Gap(2).Children(func() {
						ui.Text(c, chosen.Title).FontSize(18).FontWeight(700).TextColor(white).SingleLine()
						dimTxt := chosen.ID
						if bw > 0 && bh > 0 {
							dimTxt = fmt.Sprintf("%s · %d × %d", chosen.ID, bw, bh)
						}
						ui.Text(c, dimTxt).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
					})
					ui.Row(c).Absolute().Bottom(12).Right(12).Gap(6).Children(func() {
						prev := ui.ButtonBase(c.Key("wp-prev")).Size(28, 28).Radius(14).Background(ui.RGBA(0, 0, 0, 0.55)).Center().Cursor(ui.CursorPointer)
						prev.Children(func() { ui.Text(c, "‹").FontSize(16).FontWeight(700).TextColor(white) })
						if prev.Clicked() {
							a.runV12PluginCommand(id+":prev", "上一张")
						}
						next := ui.ButtonBase(c.Key("wp-next")).Size(28, 28).Radius(14).Background(ui.RGBA(0, 0, 0, 0.55)).Center().Cursor(ui.CursorPointer)
						next.Children(func() { ui.Text(c, "›").FontSize(16).FontWeight(700).TextColor(white) })
						if next.Clicked() {
							a.runV12PluginCommand(id+":next", "下一张")
						}
					})
				})
				note := "已识别本地静态图片壁纸。"
				switch {
				case chosen.DirectMediaKind() == "video":
					note = "支持 D3D11/DXGI 零拷贝硬解、FFmpeg 或 Windows Media Foundation 循环播放（仅检测图片与视频）。"
				case strings.EqualFold(filepath.Ext(chosen.FilePath), ".gif"):
					note = "已识别本地 GIF 动态图片，支持循环播放。"
				}
				ui.Text(c, note).FontSize(12).TextColor(ink.muted).Margin(0, 0, 2, 2)

				// Compact wallpaper selector + scope + collapsible adjustments
				imageCnt, videoCnt := 0, 0
				labels := make([]string, len(items))
				chosenLabel := chosen.Title
				for idx, wp := range items {
					tag := workshopItemTag(wp)
					if wp.DirectMediaKind() == "video" {
						videoCnt++
					} else {
						imageCnt++
					}
					labels[idx] = wp.Title + " · " + tag
					if wp.ID == chosen.ID {
						chosenLabel = labels[idx]
					}
				}
				k.group("", func() {
					k.row("工坊壁纸", "快速切换已索引的图片与视频壁纸", func() {
						k.choose("wp-picker-"+id, "工坊壁纸", chosenLabel, labels, func(idx int) {
							a.setV12PluginConfig(id, "selectedId", items[idx].ID)
						})
					})
					for _, field := range info.Manifest.ConfigSchema {
						if field.Key == "target" {
							a.renderV12ConfigField(k, id, field, it.enabled)
						}
					}
					adjLabel := "▸ 画面调整"
					if st.adjustExpanded {
						adjLabel = "▾ 画面调整"
					}
					hdr := ui.ButtonBase(c.Key("wp-adj-toggle")).Padding(10, 14).Cursor(ui.CursorPointer)
					hdr.Children(func() {
						ui.Text(c, adjLabel).FontSize(13).FontWeight(600).TextColor(a.pal.accent).SingleLine()
					})
					if hdr.Clicked() {
						st.adjustExpanded = !st.adjustExpanded
					}
					if st.adjustExpanded {
						for _, field := range info.Manifest.ConfigSchema {
							if field.Key == "target" || field.Key == "selectedId" {
								continue
							}
							a.renderV12ConfigField(k, id, field, it.enabled)
						}
					}
				})
				summary := fmt.Sprintf("本地壁纸 · %d 个视频, %d 个图片", videoCnt, imageCnt)
				if st.wpSkipped > 0 {
					summary += fmt.Sprintf("（已跳过 %d 个场景/网页）", st.wpSkipped)
				}
				ui.Text(c, summary).FontSize(11.5).TextColor(ink.muted).Margin(0, 0, 0, 4)
				a.studioPluginCommandsBlock(k, id)
				a.studioWorkshopGrid(k, id, items, chosen.ID)
				return
			}
		}
	}

	// Standard ConfigSchema block (with Image-1 account card + full-width inputs + action card for mygo-compat plugins)
	a.studioV12AuthBlock(k, info)
	if len(info.Manifest.ConfigSchema) > 0 {
		var regular, actions []v12plugin.ConfigField
		for _, field := range info.Manifest.ConfigSchema {
			if field.Key == "webLogin" {
				continue
			}
			if field.Type == "action" {
				actions = append(actions, field)
			} else {
				regular = append(regular, field)
			}
		}
		if len(regular) > 0 {
			groupTitle := ""
			if info.Manifest.CompatFormat == "mygo" {
				groupTitle = "插件设置"
			}
			k.group(groupTitle, func() {
				for _, field := range regular {
					a.renderV12ConfigField(k, id, field, it.enabled)
				}
			})
		}
		if len(actions) > 0 {
			k.group("操作与诊断", func() {
				for _, field := range actions {
					a.renderV12ActionField(k, id, field)
				}
			})
		}
	} else {
		ui.Box(c).Padding(18, 12).Children(func() {
			ui.Text(c, "该插件没有可配置项。").FontSize(13).TextColor(ink.muted)
		})
	}
	a.studioPluginCommandsBlock(k, id)
}

func (a *app) renderV12ActionField(k *settingsKit, id string, field v12plugin.ConfigField) {
	fLabel := cmp0(field.Label, field.Key)
	resKey := "v12-action-" + id + "-" + field.Key
	desc := field.Description
	warn := false
	if res, ok := a.pluginUI.actionResults[resKey]; ok && res.text != "" {
		desc = res.text
		warn = res.err
	}
	btnLabel := cmp0(field.Button, "执行")
	busy := a.pluginUI.acting[resKey]
	if busy {
		btnLabel = "正在处理…"
	}
	canAct := a.v12Plugins != nil && a.v12Plugins.HasMyGoExport(id, "action")
	k.rowOf(settingRow{label: fLabel, desc: desc, detail: desc != "", warn: warn}, func() {
		if k.button(resKey, btnLabel, nil, busy || !canAct, false).Clicked() {
			a.runV12MyGoAction(id, field)
		}
	})
}

func (a *app) renderV12ConfigField(k *settingsKit, id string, field v12plugin.ConfigField, enabled bool) {
	c := k.c
	fLabel := cmp0(field.Label, field.Key)
	if field.Type == "string" || field.Type == "secret" || field.Type == "number" || field.Type == "" {
		if !k.match(fLabel, field.Description) {
			return
		}
		if k.probe {
			k.hits++
			return
		}
		first := k.rows == 0
		k.rows++
		line := k.ink.line.Alpha(0.75)
		draftKey := id + ":" + field.Key
		if a.v12UI.fieldDrafts == nil {
			a.v12UI.fieldDrafts = make(map[string]string)
		}
		curVal := a.v12PluginConfigString(id, field)
		draft, ok := a.v12UI.fieldDrafts[draftKey]
		if !ok {
			draft = curVal
		}
		isSecret := field.Type == "secret"
		revealed := isSecret && a.pluginUI.showSecret[draftKey]
		placeholder := cmp0(field.Placeholder, "输入后按回车或点保存")
		if field.Type == "number" && field.Placeholder == "" {
			placeholder = "输入数值后按回车或点保存"
		}
		if isSecret {
			if curVal != "" {
				placeholder = "已保存（清空或点清除可移除）"
			} else {
				placeholder = cmp0(field.Placeholder, "粘贴凭据或密码")
			}
		}
		saveVal := func() {
			delete(a.v12UI.fieldDrafts, draftKey)
			var val any = draft
			if field.Type == "number" {
				if n, err := strconv.ParseFloat(strings.TrimSpace(draft), 64); err == nil {
					val = n
				}
			}
			a.setV12PluginConfig(id, field.Key, val)
		}
		dirty := draft != curVal
		ui.Column(c.Key("v12-stacked-"+draftKey)).Padding(10, 16, 12, 16).Gap(6).
			Draw(func(pt *ui.Painter, b ui.Rect) {
				if !first {
					pt.Fill(ui.Rect{X: b.X + 16, Y: b.Y, W: b.W - 16, H: 1}, line, 0)
				}
			}).Children(func() {
			ui.Text(c, fLabel).FontSize(14).FontWeight(500).TextColor(k.ink.text)
			if field.Description != "" {
				ui.Text(c, field.Description).FontSize(12).TextColor(k.ink.muted).LineHeight(1.35)
			}
			ui.Row(c.Key("v12-row-" + draftKey)).Gap(6).AlignItems(ui.Center).Children(func() {
				box := ui.Row(c.Key("v12-box-"+draftKey)).Height(34).Padding(0, 10).Radius(8).
					AlignItems(ui.Center).Background(k.ink.press).Grow(1).Shrink(1).MinWidth(0)
				box.Children(func() {
					in := ui.TextInputBase(c.Key("v12-cfg-in-"+draftKey), &draft).Grow(1).MinWidth(0).
						FontSize(13).TextColor(k.ink.text).Placeholder(placeholder).Label(fLabel)
					if isSecret && !revealed {
						in.Password()
					}
					a.v12UI.fieldDrafts[draftKey] = draft
					if in.Submitted() {
						saveVal()
					}
				})
				if dirty {
					if k.button("v12-cfg-save-"+draftKey, "保存", nil, false, false).Clicked() {
						saveVal()
					}
				}
				if isSecret && (curVal != "" || draft != "") {
					lbl := "显示"
					if revealed {
						lbl = "隐藏"
					}
					if k.button("v12-cfg-eye-"+draftKey, lbl, nil, false, false).Clicked() {
						if a.pluginUI.showSecret == nil {
							a.pluginUI.showSecret = map[string]bool{}
						}
						a.pluginUI.showSecret[draftKey] = !revealed
					}
				}
				if isSecret && curVal != "" && !dirty {
					if k.button("v12-cfg-clear-"+draftKey, "清除", nil, false, true).Clicked() {
						delete(a.v12UI.fieldDrafts, draftKey)
						a.setV12PluginConfig(id, field.Key, "")
					}
				}
			})
		})
		return
	}
	k.rowOf(settingRow{label: fLabel, desc: field.Description, detail: field.Description != ""}, func() {
		switch field.Type {
		case "boolean":
			if authID := pluginFieldAuthSourceID(field.Key); authID != "" && a.v12Plugins != nil && a.v12Plugins.HasAuth(authID) {
				a.refreshPluginAuthStatus(authID)
				st := a.sourcesUI.authCache[authID]
				srcTitle := strings.TrimPrefix(fLabel, "启用")
				if srcTitle == "" {
					srcTitle = authID
				}
				if st.loggedIn {
					lbl := "已登录"
					if st.accountName != "" {
						lbl = "已登录：" + st.accountName
					}
					ui.Text(c, lbl).FontSize(12).TextColor(k.ink.muted).SingleLine().Shrink(0).Margin(0, 4, 0, 0)
					if k.button("v12-auth-out-"+id+"-"+authID, "退出", nil, false, true).Clicked() {
						a.logoutPluginAuth(authID)
					}
				}
				qrLbl := "扫码登录"
				if st.loggedIn {
					qrLbl = "重扫"
				}
				if k.button("v12-auth-qr-"+id+"-"+authID, qrLbl, nil, false, false).Clicked() {
					a.openPluginQRLogin(authID, srcTitle)
				}
			}
			val := a.v12PluginConfigBool(id, field)
			if settingSwitch(c.Key("v12-cfg-"+id+"-"+field.Key), &val).Label(fLabel).Changed() {
				a.setV12PluginConfig(id, field.Key, val)
			}
		case "select":
			if len(field.Options) == 0 {
				return
			}
			curVal := a.v12PluginConfigString(id, field)
			labels := make([]string, len(field.Options))
			chosen := field.Options[0].Label
			for idx, opt := range field.Options {
				labels[idx] = opt.Label
				if opt.Value == curVal {
					chosen = opt.Label
				}
			}
			k.choose("v12-cfg-"+id+"-"+field.Key, fLabel, chosen, labels, func(idx int) {
				a.setV12PluginConfig(id, field.Key, field.Options[idx].Value)
			})
		}
	})
}

func (a *app) studioWorkshopGrid(k *settingsKit, pluginID string, items []v12plugin.WorkshopItem, activeID string) {
	c, ink := k.c, k.ink
	if len(items) == 0 {
		return
	}
	winW, _ := c.Size()
	pw, _ := a.settingsPanelSize(winW, 760)
	navW := a.settingsNavWidth(pw)
	listW := a.pluginListWidth(pw, navW)
	detailW := max(float32(280), pw-navW-listW-84)
	cols := max(2, min(5, int(detailW/126)))

	ui.Row(c.Key("wp-grid-head")).AlignItems(ui.Center).Margin(14, 2, 6, 2).Children(func() {
		ui.Text(c, "已识别壁纸").FontSize(13.5).FontWeight(700).TextColor(ink.text).Grow(1)
		ui.Text(c, fmt.Sprintf("共 %d 项 · 点击卡片切换并应用", len(items))).FontSize(11.5).TextColor(ink.muted).Shrink(0)
	})
	ui.Column(c.Key("wp-thumb-grid")).Gap(8).Margin(0, 0, 8, 0).Children(func() {
		for rowIdx := 0; rowIdx < len(items); rowIdx += cols {
			end := min(len(items), rowIdx+cols)
			ui.Row(c.Key(fmt.Sprintf("wp-grid-row-%d", rowIdx))).Gap(8).AlignItems(ui.Stretch).Children(func() {
				for _, wp := range items[rowIdx:end] {
					wp := wp
					selected := wp.ID == activeID
					thumb, hasThumb := a.ensureWorkshopThumb(wp)
					borderCol := ink.line.Alpha(0.35)
					var borderW float32 = 1
					if selected {
						borderCol = ui.Hex("#38bdf8")
						borderW = 2
					}
					tile := ui.ButtonBase(c.Key("wp-tile-"+wp.ID)).Height(112).Grow(1).Shrink(1).MinWidth(0).
						Radius(6).Clip().Border(borderW, borderCol).Background(ui.Hex("#1b1d24")).Cursor(ui.CursorPointer)
					tile.Children(func() {
						if hasThumb && thumb.bmp != nil && thumb.w > 0 && thumb.h > 0 {
							ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
								p.ImageRegion(thumb.bmp, ui.Rect{}, coverRect(r, float32(thumb.w), float32(thumb.h)), ui.ImageOptions{})
							})
						} else {
							placeholder := "预览加载中"
							if thumb.failed {
								placeholder = "暂无预览"
							}
							ui.Box(c).Fill().Center().Children(func() {
								ui.Text(c, placeholder).FontSize(10.5).TextColor(ui.RGBA(255, 255, 255, 0.45)).SingleLine()
							})
						}
						// Top-left type badge (matches Image 3 badge corner placement)
						ui.Box(c).Absolute().Top(5).Left(5).Padding(1, 5).Radius(4).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
							ui.Text(c, workshopItemTag(wp)).FontSize(9.5).FontWeight(600).TextColor(white).SingleLine()
						})
						// Bottom title strip (matches Wallpaper Engine Image 3 tile caption bar)
						ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Padding(4, 6).Background(ui.RGBA(0, 0, 0, 0.66)).Children(func() {
							ui.Text(c, wp.Title).FontSize(10.5).FontWeight(500).TextColor(white).SingleLine()
						})
					})
					if tile.Clicked() {
						a.setV12PluginConfig(pluginID, "selectedId", wp.ID)
					}
				}
				for pad := end - rowIdx; pad < cols; pad++ {
					ui.Box(c.Key(fmt.Sprintf("wp-grid-pad-%d-%d", rowIdx, pad))).Grow(1).Shrink(1).MinWidth(0)
				}
			})
		}
	})
}

const wallpaperPluginID = "community.wallpaper-engine"

// The manual pause belongs to the selected wallpaper. A replacement
// starts playing normally and other backdrop providers are unaffected.
func (a *app) pausableWallpaper() *pluginBackdropEntry {
	if a.pluginBackdrops == nil {
		return nil
	}
	for _, target := range []string{"home", "nowplaying"} {
		e := a.pluginBackdrops.activeFor(target)
		if e == nil || e.pluginID != wallpaperPluginID {
			continue
		}
		e.mu.RLock()
		moving := !e.stopped && ((e.effectiveKind == "video" && !e.videoFallback) || len(e.frames) > 1)
		e.mu.RUnlock()
		if moving {
			return e
		}
	}
	return nil
}

var wallpaperActions = [...]struct {
	id, label string
	icon      *ui.SVG
}{
	{"prev", "上一张", iconPrev}, {"random", "随机换一张", iconShuffle}, {"next", "下一张", iconNext},
	{"apply", "应用当前筛选", iconCheck}, {"scan", "重新扫描壁纸", iconRefresh}, {"clear", "恢复默认背景", iconReload},
}

// Keep the registered full IDs and leave unrecognized commands in the
// ordinary list, including any a newer plugin may add.
func (a *app) wallpaperControls(k *settingsKit, cmds []v12plugin.PluginCommand, run func(string, string)) []v12plugin.PluginCommand {
	var actions [len(wallpaperActions)]string
	var rest []v12plugin.PluginCommand
	for _, cmd := range cmds {
		found := false
		if cmd.PluginID == wallpaperPluginID {
			for i, action := range wallpaperActions {
				if cmd.ID == action.id {
					actions[i] = cmd.FullID
					found = true
					break
				}
			}
		}
		if !found {
			rest = append(rest, cmd)
		}
	}
	k.group("壁纸控制", func() {
		e := a.pausableWallpaper()
		paused := e != nil && e.manualPaused.Load()
		title, icon := "暂停壁纸", iconPause
		if paused {
			title, icon = "继续播放壁纸", iconPlay
		}
		k.row("动态壁纸", "仅控制当前视频或动图，不影响音乐播放", func() {
			c := k.c
			b := ui.ButtonBase(c.Key("wp-playback")).Height(32).Radius(9).PaddingX(12).Gap(6).AlignItems(ui.Center).Label(title).Disabled(e == nil)
			bg := k.ink.hover
			if e == nil {
				b.Opacity(0.4)
			} else {
				b.Cursor(ui.CursorPointer)
				if paused {
					bg = a.pal.accent.Alpha(0.18)
				}
				if b.Hovered() {
					bg = k.ink.press
				}
			}
			b.Background(bg).Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(k.ink.text)
				ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(k.ink.text).SingleLine()
			})
			if b.Clicked() && e != nil {
				e.manualPaused.Store(!paused)
				traceNote("wallpaper manualPause=%t", !paused)
				a.redraw()
			}
		})
		const label = "失焦时自动暂停壁纸"
		k.rowOf(settingRow{label: label, desc: "切到其他应用 2 秒后暂停，回到 Cloudy 后继续播放", detail: true}, func() {
			on := a.settings.pauseBackdropOnBlur()
			k.toggle("wp-pause-on-blur", label+"开关", &on, false, func() { a.setPauseBackdropOnBlur(on) })
		})
		for start := 0; start < len(actions); start += 3 {
			var indices []int
			for i := start; i < start+3; i++ {
				if actions[i] != "" && k.match(wallpaperActions[i].label, "映幕") {
					indices = append(indices, i)
				}
			}
			if len(indices) == 0 {
				continue
			}
			if k.probe {
				k.hits++
				continue
			}
			c, ink := k.c, k.ink
			ui.Row(c.Key(start)).Padding(0, 12, 10, 12).Gap(7).Children(func() {
				for _, i := range indices {
					action := wallpaperActions[i]
					b := ui.ButtonBase(c.Key("wp-action-" + action.id)).Label(action.label).Basis(0).Grow(1).MinWidth(0).
						Height(54).Radius(10).Center().Cursor(ui.CursorPointer)
					bg, fg := ink.hover, ink.text
					if action.id == "apply" {
						bg = a.pal.accent.Alpha(0.18)
					}
					if b.Hovered() {
						bg = ink.press
					}
					if b.Pressed() {
						bg = a.pal.accent.Alpha(0.32)
					}
					b.Background(bg).Children(func() {
						ui.Column(c).Center().Gap(4).Children(func() {
							ui.Icon(c, action.icon).Size(15, 15).TextColor(fg)
							ui.Text(c, action.label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
						})
					})
					if b.Clicked() {
						if action.id == "scan" && !a.v12UI.studio.wpScanning {
							a.v12UI.studio.wpDir = ""
						}
						traceNote("wallpaper action=%s", action.id)
						run(actions[i], action.label)
					}
				}
			})
		}
	})
	return rest
}

func (a *app) studioPluginCommandsBlock(k *settingsKit, pluginID string) {
	if a.v12Plugins == nil {
		return
	}
	var mine []v12plugin.PluginCommand
	for _, cmd := range a.v12Plugins.Commands() {
		if cmd.PluginID == pluginID {
			mine = append(mine, cmd)
		}
	}
	if pluginID == wallpaperPluginID {
		mine = a.wallpaperControls(k, mine, a.runV12PluginCommand)
	}
	if len(mine) == 0 {
		return
	}
	k.group("扩展命令", func() {
		for _, cmd := range mine {
			cmd := cmd
			title := cmd.Title
			if title == "" {
				title = cmd.ID
			}
			k.row(title, cmd.Description, func() {
				if k.button("v12-cmd-"+cmd.FullID, "执行", nil, false, false).Clicked() {
					a.runV12PluginCommand(cmd.FullID, title)
				}
			})
		}
	})
}

func studioAccountHint(id string) string {
	switch id {
	case accountSource:
		return "支持手机网易云扫码或 Cookie 登录"
	case "qq":
		return "支持手机 QQ / 微信直接扫码，或网页登录"
	case "kugou":
		return "使用酷狗音乐 App 扫码快速登录"
	case "bodian":
		return "使用波点音乐 App 扫码快速登录"
	case "bilibili":
		return "使用哔哩哔哩 App 扫码登录，解锁更高音质"
	case "fnos":
		return "填好 NAS 地址后，支持账号密码或 HTTPS 网页登录"
	default:
		return "点击按钮前往统一登录窗口完成登录"
	}
}

func (a *app) studioAccountCard(k *settingsKit, id, name, avatar, accountName, statusText, hint string, loggedIn, loading, stackActions bool, actions func()) {
	c, ink := k.c, k.ink
	brand := a.sourceColor(id)
	fill, edge := a.cardColors()
	tintFrom := brand.Alpha(0.14)
	if !a.pal.dark {
		tintFrom = brand.Alpha(0.10)
	}
	borderCol := edge
	if loggedIn {
		borderCol = ui.Hex("#22c55e").Alpha(0.35)
	} else {
		borderCol = brand.Alpha(0.28)
	}
	ui.Text(c, "账号").FontSize(12.5).FontWeight(600).TextColor(ink.muted).Margin(14, 0, 8, 16)
	card := ui.Column(c.Key("studio-acct-card-"+id)).Padding(14, 18, 14, 16).Gap(12).
		Radius(16).Border(0.75, borderCol).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, fill, 16)
			p.FillGradient(r, ui.LinearGradient{Angle: 135, From: tintFrom, To: ui.Transparent, End: 0.72}, 16)
		})
	card.Children(func() {
		ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
			// Circular avatar or crisp plugin emblem with brand ring and online dot.
			ui.Box(c).Size(50, 50).Shrink(0).Center().Children(func() {
				ui.Box(c).Absolute().Top(0).Left(0).Size(50, 50).Radius(25).Border(1.5, brand.Alpha(0.45))
				if avatar != "" {
					a.avatar(c, avatar, 42, ink.press)
				} else {
					studioIconBadge(c, id, pluginBadgeGlyph(name, id), brand, 42, 21, 18)
				}
				dotCol := ink.faint
				if loggedIn {
					dotCol = ui.Hex("#22c55e")
				}
				ui.Box(c).Absolute().Right(1).Bottom(1).Size(12, 12).Radius(6).Background(a.settingsPlate()).Center().Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(dotCol)
				})
			})
			// Status text column (gets full remaining width when actions stack).
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					title := "未登录"
					if loggedIn {
						title = cmp0(accountName, "已登录")
					} else if loading {
						title = "正在读取…"
					}
					ui.Text(c, title).FontSize(15).FontWeight(700).TextColor(ink.text).SingleLine().Shrink(1).MinWidth(0)
					badgeBg := ink.hover
					badgeFg := ink.muted
					if loggedIn {
						badgeBg = ui.Hex("#22c55e").Alpha(0.18)
						badgeFg = ui.Hex("#22c55e")
						if !a.pal.dark {
							badgeFg = ui.Hex("#15803d")
						}
					}
					ui.Box(c).Height(20).PaddingX(8).Radius(999).Center().Shrink(0).Background(badgeBg).Children(func() {
						ui.Text(c, statusText).FontSize(11).FontWeight(600).TextColor(badgeFg).SingleLine()
					})
				})
				ui.Text(c, hint).FontSize(12).TextColor(ink.muted).LineHeight(1.35)
			})
			if !stackActions {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(actions)
			}
		})
		if stackActions {
			ui.Row(c).Gap(8).Padding(0, 0, 0, 64).AlignItems(ui.Center).Children(actions)
		}
	})
}

func (a *app) studioUpstreamAuthBlock(k *settingsKit, id string, p *sourceplugin.Plugin) {
	if !pluginActive(p) {
		return
	}
	c, ink := k.c, k.ink
	brand := a.sourceColor(id)
	name := cmp0(p.Info().Name, id)
	hint := studioAccountHint(id)

	// NetEase (official signed plugin)
	if id == accountSource {
		loggedIn := a.profile != nil
		acctName, acctAvatar, status := "", "", "未登录"
		if loggedIn {
			status = "已登录"
			acctName = cmp0(strings.TrimSpace(a.profile.Name), "网易云账号")
			acctAvatar = a.profile.ImageURL
		}
		a.studioAccountCard(k, id, name, acctAvatar, acctName, status, hint, loggedIn, false, true, func() {
			if !loggedIn {
				if pillButton(c.Key("netease-qr-login"), iconQR, "扫码登录", brand, white).Height(32).PaddingX(14).Clicked() {
					a.openLoginFor(accountSource)
				}
				if settingButton(c.Key("netease-cookie-login"), ink, "Cookie 登录", nil, false, false).Height(32).PaddingX(12).Clicked() {
					a.openLoginFor(accountSource)
					a.showCookieLogin()
				}
				return
			}
			if pillButton(c.Key("netease-manage-login"), nil, "管理账号", brand, white).Height(32).PaddingX(14).Clicked() {
				a.openLoginFor(accountSource)
			}
			k.confirm("netease-studio-signout", "退出登录", false, func() {
				a.signOut()
			})
		})
		return
	}

	if !p.Can("signIn") {
		return
	}

	// QQ Music: expose native direct QQ & WeChat QR scan buttons prominently!
	if id == "qq" {
		a.refreshUpstreamPluginAccount(id)
		st := a.sourcesUI.upstreamAuthCache[id]
		loggedIn, acctName, acctAvatar := st.loggedIn, st.accountName, st.avatarURL
		if _, qName, qAvatar, qOk := a.qqAccountInfo(); qOk {
			loggedIn = true
			if qName != "" {
				acctName = qName
			}
			if qAvatar != "" {
				acctAvatar = qAvatar
			}
		}
		status := "未登录"
		if loggedIn {
			status = "已登录"
		} else if st.checking && !st.loaded {
			status = "检查中"
		}
		a.studioAccountCard(k, id, name, acctAvatar, acctName, status, hint, loggedIn, st.checking && !st.loaded && !loggedIn, true, func() {
			if !loggedIn {
				if pillButton(c.Key("qq-qr-btn"), iconQR, "QQ 扫码", brand, white).Height(32).PaddingX(14).Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				if settingButton(c.Key("qq-wx-btn"), ink, "微信扫码", iconQR, false, false).Height(32).PaddingX(12).Clicked() {
					a.openQQUnifiedLogin("wechat", true)
				}
				if len(p.SignInMethods()) > 0 {
					if k.button("qq-web-login", "网页登录", nil, false, false).Clicked() {
						a.openQQUnifiedLogin("web", true)
					}
				}
				return
			}
			if pillButton(c.Key("qq-rescan-btn"), iconRefresh, "重扫", brand, white).Height(32).PaddingX(14).Clicked() {
				a.openQQUnifiedLogin("qq", true)
			}
			if p.Can("signOut") {
				k.confirm("qq-upstream-signout", "退出登录", false, func() {
					a.signOutQQ()
				})
			}
		})
		return
	}

	// Kugou, Bodian, Bilibili, fnOS, and any third-party source plugin.
	s := a.pluginAccountOf(p)
	if !s.asked {
		a.askPluginAccount(p, nil)
	}
	loggedIn := s.prof != nil
	acctName, acctAvatar := "", ""
	if loggedIn {
		acctName = s.prof.Name
		acctAvatar = s.prof.ImageURL
	}
	status := "未登录"
	loading := !s.known && !s.failed
	switch {
	case loggedIn:
		status = "已登录"
	case s.failed:
		status = "读取失败"
	case loading:
		status = "检查中"
	}
	btnLabel := "扫码登录"
	btnIcon := iconQR
	if id == "fnos" {
		btnLabel = "登录"
		btnIcon = iconUser
	} else if loggedIn {
		btnLabel = "重新扫码"
		btnIcon = iconRefresh
	}
	if id == "fnos" && loggedIn {
		btnLabel = "切换账号"
		btnIcon = iconRefresh
	}
	a.studioAccountCard(k, id, name, acctAvatar, acctName, status, hint, loggedIn, loading, loggedIn && p.Can("signOut"), func() {
		if !loggedIn {
			if pillButton(c.Key("plugin-sign-in"), btnIcon, btnLabel, brand, white).Height(32).PaddingX(14).Clicked() {
				a.openPluginLogin(p)
			}
			return
		}
		if pillButton(c.Key("plugin-resign-in"), btnIcon, btnLabel, brand, white).Height(32).PaddingX(14).Clicked() {
			a.openPluginLogin(p)
		}
		if p.Can("signOut") {
			k.confirm("plugin-sign-out", "退出登录", s.leaving, func() {
				a.pluginSignOut(p)
			})
		}
	})
}

func (a *app) studioDetailPermissions(k *settingsKit, it pluginStudioItem) {
	if it.isUpstream {
		p := a.plugins.installed[it.id]
		if p == nil {
			return
		}
		repo := p.Repository()
		if repo == "" || strings.Contains(repo, ":") {
			repo = "本地安装"
		}
		k.group("来源与权限", func() {
			k.stateRow("来源仓库", repo, func() {})
			perms := p.Permissions()
			hosts := "未申请网络访问"
			if len(perms.Network) > 0 {
				hosts = strings.Join(perms.Network, ", ")
			}
			k.stateRow("网络域名", hosts, func() {})
			if len(perms.Process) > 0 {
				k.stateRow("本地进程", strings.Join(perms.Process, ", "), func() {})
			}
			k.rowOf(settingRow{label: "权限控制说明", desc: "当前不支持单独撤销某项声明权限；如需收回授权可停用或卸载插件。", warn: true}, func() {})
		})
		return
	}
	if it.v12 == nil {
		return
	}
	info := *it.v12
	k.group("来源与签名", func() {
		k.stateRow("来源分类", v12ProvenanceBadge(info), func() {})
		k.stateRow("判断依据", string(info.Provenance.Basis), func() {})
		sigText := "无签名数据"
		switch info.Provenance.SignatureStatus {
		case v12plugin.SignatureVerified:
			sigText = "Ed25519 已验签"
			if info.Provenance.SignerID != "" {
				sigText += "（" + info.Provenance.SignerID + "）"
			}
		case v12plugin.SignatureUnverified:
			sigText = "未验证签名数据，仅供展示"
		case v12plugin.SignatureInvalid:
			sigText = "签名无效"
		}
		k.stateRow("签名状态", sigText, func() {})
		if info.Provenance.SHA256 != "" {
			k.stateRow("包校验和 (SHA-256)", info.Provenance.SHA256, func() {})
		}
		if len(info.Manifest.AllowedHosts) > 0 {
			k.stateRow("允许访问域名", strings.Join(info.Manifest.AllowedHosts, ", "), func() {})
		}
	})
	k.group("声明权限", func() {
		perms := v12plugin.ManifestPermissions(info.Manifest)
		if len(perms) == 0 {
			k.stateRow("权限列表", "未申请任何敏感权限", func() {})
		}
		for _, pm := range perms {
			badge := "低风险"
			warn := false
			switch pm.Risk {
			case v12plugin.RiskHigh:
				badge, warn = "高风险", true
			case v12plugin.RiskMedium:
				badge = "中风险"
			}
			k.rowOf(settingRow{label: pm.Title + " (" + pm.ID + ")", desc: pm.Description, badge: badge, warn: warn}, func() {})
		}
		k.rowOf(settingRow{label: "权限控制说明", desc: "当前不支持单独撤销单项权限；可通过停用、清除数据或卸载插件收回全部权限。", warn: true}, func() {})
	})
}

func (a *app) studioDetailManage(k *settingsKit, it pluginStudioItem) {
	if it.isUpstream {
		p := a.plugins.installed[it.id]
		if p == nil {
			return
		}
		id := it.id
		repo := p.Repository()
		if repo == "" || strings.Contains(repo, ":") {
			repo = "本地安装"
		}
		k.group("插件管理", func() {
			k.stateRow("插件 ID", id, func() {})
			k.stateRow("版本", p.Info().Version, func() {})
			k.stateRow("目录", p.Dir(), func() {
				if k.button("up-open-"+id, "打开目录", nil, false, false).Clicked() {
					mygo.Shell.ShowItemInFolder(p.Dir())
				}
			})
			if rel, checked := a.plugins.updates[id]; rel != nil {
				k.row("插件更新", "发现新版本 "+rel.Version, func() {
					if k.button("up-upd-"+id, "更新到 "+rel.Version, nil, false, false).Clicked() {
						if err := a.preparePluginUpdate(id); err != nil {
							a.say("plugin", pluginError(err))
						}
					}
				})
			} else if repo != "本地安装" {
				lbl := "检查更新"
				if checked {
					lbl = "重新检查"
				}
				k.row("插件更新", "", func() {
					if k.button("up-chk-"+id, lbl, nil, false, false).Clicked() {
						if err := a.checkPluginUpdate(id); err != nil {
							a.say("plugin", pluginError(err))
						}
					}
				})
			}
			if len(p.Permissions().Process) > 0 {
				on := !p.Granted()
				lbl := "允许运行程序"
				if !on {
					lbl = "不再允许运行程序"
				}
				k.row("程序权限", "", func() {
					if k.button("up-grant-"+id, lbl, nil, false, false).Clicked() {
						if err := a.grantPlugin(id, on); err != nil {
							a.say("plugin", pluginError(err))
						}
					}
				})
			}
			k.row("卸载", "移除该插件及其运行时挂载", func() {
				if k.button("up-rm-"+id, "卸载插件", nil, false, true).Clicked() {
					a.pluginUI.removing, a.pluginUI.clearLogin, a.pluginUI.removeTarget = true, false, p
				}
			})
		})
		return
	}
	if it.v12 == nil {
		return
	}
	info := *it.v12
	id := info.Manifest.ID
	k.group("插件管理", func() {
		if update, ok := a.marketUpdate(id, info.Manifest.Version); ok {
			k.row("插件更新", a.v12RegistryName(update.RegistryURL), func() {
				label := "更新到 " + update.Entry.Version
				if a.v12UI.regInstalling == id {
					label = "更新中…"
				}
				if k.button("v12-update-"+id, label, nil, a.v12UI.regInstalling != "" || a.v12UI.studio.removingID != "", false).Clicked() {
					a.installV12RegistryEntry(update)
				}
			})
		}
		st := &a.v12UI.studio
		busy := st.removingID != "" || a.v12UI.regInstalling != ""
		if st.confirmRemove == id {
			k.rowOf(settingRow{label: "确认卸载 " + it.name + "？", desc: "保留设置和登录数据，不删除本地媒体。", detail: true}, func() {
				if k.button("cancel-remove-"+id, "取消", nil, busy, false).Clicked() {
					st.confirmRemove = ""
				}
				if k.button("confirm-remove-"+id, "确认卸载", nil, busy, true).Clicked() {
					a.removeStudioPlugin(id)
				}
			})
		} else {
			k.row("卸载", "", func() {
				label := "卸载插件"
				if st.removingID == id {
					label = "卸载中…"
				}
				if k.button("v12-remove-"+id, label, nil, busy, true).Clicked() {
					st.confirmRemove = id
				}
			})
		}
		k.stateRow("插件 ID", id, func() {})
		k.stateRow("版本 / API", fmt.Sprintf("v%s · API %s", info.Manifest.Version, info.Manifest.APIVersion), func() {})
		k.stateRow("目录", a.v12PluginsDir(), func() {
			if k.button("v12-open-dir", "打开目录", nil, false, false).Clicked() {
				mygo.Shell.ShowItemInFolder(a.v12PluginsDir())
			}
			if k.button("v12-rescan", "重新扫描", nil, busy, false).Clicked() {
				go func() {
					_ = a.v12Plugins.ScanAndLoad()
					a.post(a.redraw)
				}()
			}
		})
		k.row("运行时操作", "重载插件或清空该插件本地存储与加密凭据", func() {
			if k.button("v12-reload-"+id, "重载", nil, busy || a.isV12PluginBusy(id), false).Clicked() {
				a.reloadV12Plugin(id)
			}
			if k.button("v12-clear-"+id, "清除数据", nil, busy, true).Clicked() {
				a.clearV12PluginData(id)
			}
		})
	})
}

func (a *app) removeStudioPlugin(id string) {
	m := a.v12Plugins
	st := &a.v12UI.studio
	if m == nil || st.confirmRemove != id || st.removingID != "" || a.v12UI.regInstalling != "" {
		return
	}
	st.confirmRemove, st.removingID = "", id
	go func() {
		err := m.Uninstall(id)
		a.post(func() {
			st.removingID = ""
			if err != nil {
				a.say("v12-plugin", "卸载失败："+err.Error())
				return
			}
			if a.pluginBackdrops != nil {
				a.pluginBackdrops.ClearPlugin(id)
			}
			if st.selectedKey == "v12:"+id {
				st.selectedKey = ""
				st.detailTab = 0
			}
			a.toast = "已卸载插件，已保留设置和登录数据"
			a.redraw()
		})
	}()
}

type marketCardItem struct {
	id        string
	name      string
	author    string
	version   string
	desc      string
	category  string // "扩展" or "主题"
	installed bool
	enabled   bool
	hasUpdate bool
	isNew     bool
	color     ui.Color
	studioKey string
	regItem   *v12RegistryItem
}

func (a *app) settingsPluginMarketView(k *settingsKit, installed []pluginStudioItem) {
	c, ink := k.c, k.ink
	st := &a.v12UI.studio

	// Build unified BetterNCM-style market items from installed + subscribed registries.
	installedByID := make(map[string]pluginStudioItem, len(installed))
	for _, it := range installed {
		installedByID[it.id] = it
	}
	var cards []marketCardItem
	hasUpdates := false
	for _, it := range installed {
		cat := "扩展"
		if it.category == "外观" {
			cat = "主题"
		}
		if it.hasUpdate {
			hasUpdates = true
		}
		cards = append(cards, marketCardItem{
			id:        it.id,
			name:      it.name,
			author:    resolvePluginAuthor(it.id, it.author),
			version:   it.version,
			category:  cat,
			installed: true,
			enabled:   it.enabled,
			hasUpdate: it.hasUpdate,
			color:     it.color,
			studioKey: it.key,
		})
	}
	for i := range a.v12UI.regEntries {
		ri := a.v12UI.regEntries[i]
		ent := ri.Entry
		cat := "扩展"
		if strings.Contains(strings.ToLower(ent.ID+" "+ent.Name+" "+ent.Description), "theme") ||
			strings.Contains(ent.ID+" "+ent.Name, "背景") || strings.Contains(ent.ID+" "+ent.Name, "wallpaper") {
			cat = "主题"
		}
		_, ok := installedByID[ent.ID]
		ev := strings.TrimPrefix(strings.TrimSpace(ent.Version), "v")
		author := ent.Author
		if author == "" {
			author = "社区插件"
		}
		if ok {
			continue
		}
		cards = append(cards, marketCardItem{
			id:        ent.ID,
			name:      ent.Name,
			author:    author,
			version:   ev,
			desc:      ent.Description,
			category:  cat,
			installed: false,

			isNew:   true,
			color:   pluginBadgeColor(ent.ID, cat),
			regItem: &ri,
		})
	}

	// BetterNCM-style top toolbar: 全部 | 扩展 | 主题 | 已安装 | 有更新  ...  search + sort + source
	tabNames := []string{"全部", "扩展", "主题", "已安装", "有更新"}
	ui.Row(c.Key("market-bar")).Gap(12).AlignItems(ui.Center).Margin(0, 0, 12, 0).Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Grow(1).Children(func() {
			for idx, lbl := range tabNames {
				idx := idx
				active := st.marketTab == idx
				fg := ink.muted
				if active {
					fg = ink.text
				}
				tb := ui.ButtonBase(c.Key("mkt-tab-"+lbl)).Padding(4, 2, 7, 2).Cursor(ui.CursorPointer)
				if active {
					tb.Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, a.pal.accent, 1)
					})
				}
				tb.Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, lbl).FontSize(14).FontWeight(600).TextColor(fg).SingleLine()
						if idx == 4 && hasUpdates {
							ui.Box(c).Size(6, 6).Radius(3).Background(dangerColor)
						}
					})
				})
				if tb.Clicked() {
					st.marketTab = idx
					if idx == 4 && !a.v12UI.regFetching && time.Since(a.v12UI.regChecked) >= time.Minute {
						a.refreshV12Registries()
					}
				}
			}
		})
		ui.TextInput(c.Key("mkt-search"), &st.marketQuery).Placeholder("搜索市场").FontSize(12).Width(132)
		sortLabels := []string{"默认", "推荐", "最新", "名称"}
		for sIdx, sLbl := range sortLabels {
			sIdx := sIdx
			bg := ink.hover
			fg := ink.muted
			if st.marketSort == sIdx {
				bg = a.pal.accent
				fg = white
			}
			sb := ui.ButtonBase(c.Key("mkt-sort-" + sLbl)).Height(26).PaddingX(8).Radius(8).Background(bg).Center().Cursor(ui.CursorPointer)
			sb.Children(func() { ui.Text(c, sLbl).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine() })
			if sb.Clicked() {
				st.marketSort = sIdx
			}
		}
		if k.button("mkt-reg-toggle", "源", nil, false, false).Clicked() {
			st.showRegInput = !st.showRegInput
		}
	})

	if st.showRegInput || len(a.effectiveV12Registries()) == 0 && len(a.v12UI.regEntries) == 0 {
		k.group("订阅远程插件源（Registry JSON）", func() {
			k.rowOf(settingRow{label: "添加插件源", desc: "支持聚合版 RegistryIndex JSON 与上游数组索引，名称留空将自动识别", keep: true}, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("v12-reg-name"), &a.v12UI.regNameDraft).
						Placeholder("名称（可选）").Label("插件源名称").FontSize(12.5).Width(106)
					in := ui.TextInput(c.Key("v12-reg-url"), &a.v12UI.regURLDraft).
						Placeholder("https://.../registry.json").Label("插件源地址").FontSize(12.5).Width(176)
					if in.Submitted() {
						a.addV12Registry(a.v12UI.regURLDraft)
					}
					if k.button("v12-reg-add", "订阅", nil, a.v12UI.regFetching, false).Clicked() {
						a.addV12Registry(a.v12UI.regURLDraft)
					}
					lbl := "刷新"
					if a.v12UI.regFetching {
						lbl = "拉取中…"
					}
					if k.button("v12-reg-refresh", lbl, nil, a.v12UI.regFetching || len(a.effectiveV12Registries()) == 0, false).Clicked() {
						a.refreshV12Registries()
					}
				})
			})
			if a.v12UI.regErr != "" {
				k.rowOf(settingRow{label: "订阅提示", desc: a.v12UI.regErr, keep: true, warn: true}, func() {})
			}
			for _, regURL := range a.effectiveV12Registries() {
				regURL := regURL
				isDefault := regURL == defaultOfficialPluginRegistry
				name := a.v12RegistryName(regURL)
				sub := regURL
				if isDefault {
					sub = "默认内置 · " + regURL
				}
				k.rowOf(settingRow{label: name, desc: sub, keep: true}, func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if a.v12UI.regEditingURL == regURL {
							ein := ui.TextInput(c.Key("v12-reg-edit-"+regURL), &a.v12UI.regEditName).
								Placeholder("输入新名称").Label("重命名插件源").FontSize(12).Width(128)
							if ein.Submitted() {
								a.renameV12Registry(regURL, a.v12UI.regEditName)
							}
							if k.button("v12-reg-save-"+regURL, "保存", nil, false, false).Clicked() {
								a.renameV12Registry(regURL, a.v12UI.regEditName)
							}
							if k.button("v12-reg-cancel-"+regURL, "取消", nil, false, false).Clicked() {
								a.v12UI.regEditingURL = ""
								a.v12UI.regEditName = ""
							}
						} else {
							if k.button("v12-reg-ren-"+regURL, "重命名", nil, false, false).Clicked() {
								a.v12UI.regEditingURL = regURL
								a.v12UI.regEditName = name
							}
							if !isDefault && k.button("v12-reg-del-"+regURL, "移除", nil, false, true).Clicked() {
								a.removeV12Registry(regURL)
							}
						}
					})
				})
			}
		})
	}

	// Filter & sort market cards
	mq := strings.ToLower(strings.TrimSpace(st.marketQuery))
	shown := make([]marketCardItem, 0, len(cards))
	for _, mc := range cards {
		switch st.marketTab {
		case 0:
			// 全部：显示源内及已安装的所有类型插件
		case 1:
			if mc.category != "扩展" {
				continue
			}
		case 2:
			if mc.category != "主题" {
				continue
			}
		case 3:
			if !mc.installed {
				continue
			}
		case 4:
			if !mc.hasUpdate {
				continue
			}
		}
		if mq != "" && !strings.Contains(strings.ToLower(mc.name+" "+mc.author+" "+mc.id), mq) {
			continue
		}
		shown = append(shown, mc)
	}
	if st.marketSort == 3 {
		slices.SortFunc(shown, func(x, y marketCardItem) int {
			return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
		})
	}

	// Responsive card grid (BetterNCM-style multi-column cards)
	winW, _ := c.Size()
	pw, _ := a.settingsPanelSize(winW, 760)
	availW := pw - a.settingsNavWidth(pw) - 56
	cols := max(2, min(5, int(availW/172)))

	if a.v12UI.regMirror && a.v12UI.regErr == "" {
		ui.Text(c, "已通过 Gitee 镜像获取插件列表").FontSize(12).TextColor(ink.muted)
	}
	if !a.v12UI.regFetching && a.v12UI.regErr != "" && !st.showRegInput {
		ui.Text(c, a.v12UI.regErr).FontSize(12).TextColor(ink.muted)
	}
	if a.v12UI.regFetching && (len(a.v12UI.regEntries) == 0 || st.marketTab == 4) {
		ui.Box(c).Padding(8, 2).Children(func() {
			ui.Text(c, "正在检查插件源和发布版本…").FontSize(12).TextColor(ink.muted)
		})
	}
	if len(shown) == 0 {
		ui.Box(c).Padding(48, 12).Center().Children(func() {
			msg := "该分类下暂无插件"
			if st.marketTab == 4 {
				if a.v12UI.regFetching || a.v12UI.regErr != "" {
					return
				}
				msg = "当前插件源未发现更高版本"
			}
			ui.Text(c, msg).FontSize(13).TextColor(ink.muted)
		})
		return
	}
	ui.Column(c.Key("market-grid")).Gap(10).Margin(14, 0, 0, 0).Children(func() {
		for rowIdx := 0; rowIdx < len(shown); rowIdx += cols {
			end := min(len(shown), rowIdx+cols)
			ui.Row(c.Key(fmt.Sprintf("mkt-row-%d", rowIdx))).Gap(10).AlignItems(ui.Stretch).Children(func() {
				for _, mc := range shown[rowIdx:end] {
					mc := mc
					card := ui.ButtonBase(c.Key("mkt-card-" + mc.id)).Height(108).Grow(1).Shrink(1).MinWidth(0).
						Radius(11).Clip().Cursor(ui.CursorPointer)
					cTop := mc.color.Alpha(0.55)
					cBot := ui.Hex("#16171d")
					card.Draw(func(p *ui.Painter, r ui.Rect) {
						p.FillGradient(r, ui.LinearGradient{Angle: 145, From: cTop, To: cBot}, 11)
						p.FillGradient(r, ui.LinearGradient{Angle: 180, From: ui.RGBA(0, 0, 0, 0.08), To: ui.RGBA(0, 0, 0, 0.72)}, 11)
						if mc.hasUpdate {
							p.Stroke(r, ui.RGBA(245, 158, 11, 0.55), 11, 1)
						}
					})
					card.Children(func() {
						mIcon := pluginBadgeIcon(mc.id)
						ui.Box(c).Absolute().Right(-6).Top(4).Size(70, 70).Center().PassThrough().Children(func() {
							ui.Icon(c, mIcon).Size(54, 54).TextColor(white.Alpha(0.14))
						})
						if mc.installed && !mc.hasUpdate {
							dotCol := ui.RGBA(255, 255, 255, 0.35)
							stateLbl := "已停用"
							if mc.enabled {
								dotCol = ui.Hex("#22c55e")
								stateLbl = "已启用"
							}
							ui.Row(c).Absolute().Top(10).Right(10).Gap(4).AlignItems(ui.Center).
								Padding(2, 7).Radius(999).Background(ui.RGBA(0, 0, 0, 0.38)).PassThrough().Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(dotCol)
								ui.Text(c, stateLbl).FontSize(10).FontWeight(600).TextColor(white.Alpha(0.88)).SingleLine()
							})
						}
						ui.Row(c).Absolute().Top(9).Left(9).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(24, 24).Radius(7).Background(mc.color.Alpha(0.92)).Center().Children(func() {
								ui.Icon(c, mIcon).Size(14, 14).TextColor(white)
							})
							if a.v12UI.regInstalling == mc.id {
								ui.Box(c).Padding(1, 6).Radius(4).Background(a.pal.accent).Children(func() {
									ui.Text(c, "安装中…").FontSize(9.5).FontWeight(800).TextColor(white).SingleLine()
								})
							} else if mc.isNew {
								ui.Box(c).Padding(1, 6).Radius(4).Background(ui.Hex("#eab308")).Children(func() {
									ui.Text(c, "NEW").FontSize(9.5).FontWeight(800).TextColor(ui.Hex("#111")).SingleLine()
								})
							} else if mc.hasUpdate {
								ui.Box(c).Padding(1, 6).Radius(4).Background(ui.Hex("#f59e0b")).Children(func() {
									ui.Text(c, "更新").FontSize(9.5).FontWeight(800).TextColor(ui.Hex("#111")).SingleLine()
								})
							}
						})
						ui.Column(c).Absolute().Bottom(10).Left(10).Right(10).Gap(2).Children(func() {
							ui.Text(c, mc.name).FontSize(13.5).FontWeight(700).TextColor(white).SingleLine()
							sub := mc.author
							if mc.version != "" {
								sub += " · v" + mc.version
							} else if !mc.installed {
								sub += " · 最新版"
							}
							ui.Text(c, sub).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
						})
					})
					if card.Clicked() {
						if mc.installed && mc.studioKey != "" {
							st.filterCat, st.filterQuery = 0, ""
							st.selectedKey = mc.studioKey
							st.marketMode = false
							st.detailTab = 0
							if mc.hasUpdate || st.marketTab == 3 {
								st.detailTab = 2
							}
						} else if mc.regItem != nil {
							a.installV12RegistryEntry(*mc.regItem)
						}
					}
				}
				// Fill empty trailing slots so cards keep uniform width.
				for pad := end - rowIdx; pad < cols; pad++ {
					ui.Box(c.Key(fmt.Sprintf("mkt-pad-%d-%d", rowIdx, pad))).Grow(1).Shrink(1).MinWidth(0)
				}
			})
		}
	})
}

var _ = time.Now
var _ = context.Background
