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
		s.SourceOrder = lx.NormalizeSourceOrder(s.SourceOrder, s.LXSources)
	} else {
		s.SourceOrder = lx.NormalizeSourceOrder(s.SourceOrder, s.LXSources)
	}
}

func (a *app) normalizedSourceOrder() []string {
	a.ensureLXSourcesMigrated()
	return a.settings.SourceOrder
}

// syncLXSource pushes the current unified source order and multi-LX entries
// (including unavailable markers and mirror-resolved URLs) to Bridge.
func (a *app) syncLXSource() {
	a.ensureLXSourcesMigrated()
	order := slices.Clone(a.settings.SourceOrder)
	entries := slices.Clone(a.settings.LXSources)
	enabled := a.settings.LXSourceEnabled
	bestMatch := a.settings.LXQualityBestMatch
	unavailable := make(map[string]bool)
	resolved := make(map[string]string)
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
	for i := range a.settings.LXSources {
		if a.settings.LXSources[i].ID == entry.ID {
			a.settings.LXSources[i] = entry
			a.settings.SourceOrder = lx.NormalizeSourceOrder(a.settings.SourceOrder, a.settings.LXSources)
			return
		}
	}
	for i := range a.settings.LXSources {
		if entry.Script != "" && a.settings.LXSources[i].Script != "" && a.settings.LXSources[i].Name == entry.Name {
			a.settings.LXSources[i].Script = entry.Script
			a.settings.LXSources[i].BaseURL = entry.BaseURL
			a.settings.LXSources[i].APIKey = entry.APIKey
			a.settings.LXSources[i].Enabled = entry.Enabled
			a.settings.SourceOrder = lx.NormalizeSourceOrder(a.settings.SourceOrder, a.settings.LXSources)
			return
		}
		if entry.BaseURL != "" && a.settings.LXSources[i].BaseURL == entry.BaseURL && a.settings.LXSources[i].APIKey == entry.APIKey {
			a.settings.LXSources[i].Name = entry.Name
			a.settings.LXSources[i].Enabled = entry.Enabled
			a.settings.SourceOrder = lx.NormalizeSourceOrder(a.settings.SourceOrder, a.settings.LXSources)
			return
		}
	}
	if entry.ID == "" {
		entry.ID = a.nextLXEntryID(entry.Name)
	}
	a.settings.LXSources = append(a.settings.LXSources, entry)
	a.settings.SourceOrder = lx.NormalizeSourceOrder(a.settings.SourceOrder, a.settings.LXSources)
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
		a.settings.SourceOrder = lx.NormalizeSourceOrder(importedBundle.SourceOrder, a.settings.LXSources)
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
		})
	}()
}

// checkOneLXHealth probes a single LX entry (with mirror fallback) and updates
// its UI health state and Bridge routing policy.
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
	a.lxHealth[id] = lxHealthState{checking: true, label: "检测中…"}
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
			a.lxHealth[id] = lxHealthState{
				checked:     true,
				ok:          res.OK,
				label:       res.Label,
				resolvedURL: res.ResolvedURL,
				detail:      res.Err,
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
// fallback and updates Bridge so unavailable entries are skipped at playback.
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
					a.lxHealth[e.ID] = lxHealthState{
						checked:     true,
						ok:          res.OK,
						label:       res.Label,
						resolvedURL: res.ResolvedURL,
						detail:      res.Err,
					}
					a.syncLXSource()
					a.redraw()
				})
			}(entry)
		}
		wg.Wait()
		n := int(okCount.Load())
		post(a, func() {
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
	a.settings.SourceOrder = lx.NormalizeSourceOrder(a.settings.SourceOrder, a.settings.LXSources)
	a.syncLXSource()
	a.settings.save()
	a.toast = "已移除洛雪音源"
	a.redraw()
}

func (a *app) reorderSources(order []string) {
	a.ensureLXSourcesMigrated()
	a.settings.SourceOrder = lx.NormalizeSourceOrder(order, a.settings.LXSources)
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
			_, _ = a.importLXFilesContent(inputs)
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
		for i := range a.settings.LXSources {
			if e := &a.settings.LXSources[i]; e.ID == id {
				sub := e.BaseURL
				if sub == "" && strings.TrimSpace(e.Script) != "" {
					sub = "JS 音源脚本"
				}
				return e.Name, sub, e
			}
		}
		return id, "洛雪音源", nil
	}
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
	k.opens("source-order-manage", label+"排序列表", "音源优先级（网易云 / QQ / 洛雪）", a.sourceOrderSummary(), open, func() { a.sourceDrawer = !open })
	if k.probe {
		return
	}
	drawer(c, "source-order-drawer", open, func() {
		ui.Box(c).Padding(0, 20, 16, 20).Children(func() { a.sourceOrderManager(c, k.ink) })
	})
}

func (a *app) sourceOrderManager(c *ui.Context, ink paneInk) {
	order := slices.Clone(a.normalizedSourceOrder())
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
				moved := slices.Delete(slices.Clone(order), from, from+1)
				moved = slices.Insert(moved, to, id)
				a.reorderSources(moved)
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

	ui.Column(c).Gap(6).Children(func() {
		ui.Text(c, "拖动调整优先级（越靠前越优先；若把洛雪拖到官方源之前则会优先使用该洛雪音源）").FontSize(12).FontWeight(600).TextColor(ink.muted).Margin(4, 0, 4, 4)
		ui.Box(c.Key("source-order-list")).Height(float32(len(order))*step - rowGap).Children(func() {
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
