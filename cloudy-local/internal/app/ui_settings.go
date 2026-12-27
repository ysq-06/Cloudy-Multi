package app

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/netproxy"
)

type settingsCategory int

const (
	settingsAccount settingsCategory = iota
	settingsPlayback
	settingsNowPlaying
	settingsLyrics
	settingsAppearance
	settingsHome
	settingsStorage
	settingsSystem
	settingsPlugins
	settingsSources
	settingsAbout
	settingsCategoryCount
)

// settingsCategories are the settings' destinations, in the order the
// sidebar lists them, the account first, as a card of its own: gap sets
// one apart from those above it.
var settingsCategories = [...]struct {
	label string
	gap   bool
	icon  *ui.SVG
}{
	{"账号", false, iconUser},
	{"播放", false, iconHeadset},
	{"播放页", false, iconSparkles},
	{"歌词", false, iconLyrics},
	{"外观", true, iconSun},
	{"首页与侧栏", false, iconHome},
	{"下载与缓存", true, iconDownload},
	{"快捷键与窗口", false, iconKeyboard},
	{"插件", false, iconPuzzle},
	{"音源管理", false, iconLibrary},
	{"关于", true, iconInfo},
}

var (
	iconSparkles = strokeIcon(`<path d="M12 3l1.8 4.7L18.5 9.5l-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.8z"/><path d="M19 15l.8 2.2L22 18l-2.2.8L19 21l-.8-2.2L16 18l2.2-.8z"/>`)
	iconKeyboard = strokeIcon(`<rect x="2.5" y="6" width="19" height="12" rx="2.5"/><path d="M6.5 10h.01M10 10h.01M14 10h.01M17.5 10h.01M8 14h8"/>`)
	iconExternal = strokeIcon(`<path d="M14 4h6v6"/><path d="M20 4l-9 9"/><path d="M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>`)
	iconWarn     = strokeIcon(`<path d="M12 4 2.5 20h19z"/><path d="M12 10v4.5M12 17.5h.01"/>`)
)

// warnColor is the color of a word of caution under a setting.
var warnColor = ui.Hex("#e0a84e")

// dangerColor is the color of a button that deletes what it names.
var dangerColor = ui.Hex("#e5484d")

// openSettings shows the settings over the main window, where its glass has
// the app to show through: a window of its own would have nothing under it.
func (a *app) openSettings() {
	a.closePrivateMessages()
	a.measureCache()
	a.measureOtherCache()
	a.dl.pathDraft = a.downloadFolder()
	a.settingsView.query = ""
	a.settingsView.open = true
	a.settingsView.fromNp = false
	a.showMain()
	a.redraw()
}

// openSettingsAt shows the settings at a category.
func (a *app) openSettingsAt(category settingsCategory) {
	a.settingsView.tab = category
	a.openSettings()
}

// changed applies the settings everywhere and keeps them.
func (a *app) changed() {
	a.syncLyricEnhancementSettings()
	if a.settings.ProxyMode != netproxy.ModeCustom {
		_ = a.settings.applyProxy()
	}
	a.settings.save()
	// Every window, the floating ones too, from their next frame.
	ui.SetIgnoreReduceMotion(a.settings.IgnoreSystemMotion)
	if a.win != nil {
		// The theme source reaches the app's loop, which a view built in a
		// test has none of.
		a.settings.applyAppearance()
		if material := a.settings.mainWindowMaterial(); material != a.windowMaterial {
			a.windowMaterial = material
			a.win.SetVibrancy(material)
		}
	}
	if a.notch != nil {
		a.notch.setEnabled(a.settings.Notch)
	}
	a.redraw()
}

// settingsPanelSize returns the clamped width/height for the settings pane.
func (a *app) settingsPanelSize(winW, winH float32) (pw, ph float32) {
	defW := min(float32(940), max(float32(560), winW-48))
	defH := max(winH-72, float32(320))
	pw, ph = defW, defH
	minW := min(float32(680), max(float32(480), winW-32))
	maxW := max(minW, winW-24)
	minH := min(float32(460), max(float32(320), winH-48))
	maxH := max(minH, winH-24)
	if a.settings.SettingsWidth > 0 {
		pw = min(max(float32(a.settings.SettingsWidth), minW), maxW)
	}
	if a.settings.SettingsHeight > 0 {
		ph = min(max(float32(a.settings.SettingsHeight), minH), maxH)
	}
	return pw, ph
}

// settingsNavWidth returns the clamped width for the left settings navigation sidebar.
func (a *app) settingsNavWidth(pw float32) float32 {
	const defNavW float32 = 224
	const minNavW float32 = 160
	maxNavW := max(minNavW, min(float32(380), pw-360))
	if a.settings.SettingsNavWidth > 0 {
		return min(max(float32(a.settings.SettingsNavWidth), minNavW), maxNavW)
	}
	return min(max(defNavW, minNavW), maxNavW)
}

// pluginListWidth returns the clamped width for the left master list in the plugin studio.
func (a *app) pluginListWidth(pw, navW float32) float32 {
	const defListW float32 = 220
	const minListW float32 = 160
	maxListW := max(minListW, min(float32(400), pw-navW-280))
	if a.settings.PluginListWidth > 0 {
		return min(max(float32(a.settings.PluginListWidth), minListW), maxListW)
	}
	return min(max(defListW, minListW), maxListW)
}

// settingsPanelResizers attaches left, right, bottom, and corner drag handles to panel.
// Double-clicking any handle resets the corresponding dimension to default.
func (a *app) settingsPanelResizers(c *ui.Context, winW, winH, curW, curH float32) {
	sv := &a.settingsView
	minW := min(float32(680), max(float32(480), winW-32))
	maxW := max(minW, winW-24)
	minH := min(float32(460), max(float32(320), winH-48))
	maxH := max(minH, winH-24)

	left := ui.Box(c.Key("settings-resize-w")).Absolute().Left(0).Top(24).Bottom(20).Width(7).
		Cursor(ui.CursorResizeEW).Label("调整设置左侧宽度")
	right := ui.Box(c.Key("settings-resize-e")).Absolute().Right(0).Top(24).Bottom(20).Width(7).
		Cursor(ui.CursorResizeEW).Label("调整设置宽度")
	bottom := ui.Box(c.Key("settings-resize-s")).Absolute().Left(24).Right(20).Bottom(0).Height(7).
		Cursor(ui.CursorResizeNS).Label("调整设置高度")
	corner := ui.Box(c.Key("settings-resize-se")).Absolute().Right(0).Bottom(0).Size(18, 18).
		Cursor(ui.CursorResizeNWSE).Label("调整设置宽高")

	if left.DoubleClicked() || right.DoubleClicked() {
		a.settings.SettingsWidth = 0
		a.settings.save()
		return
	}
	if bottom.DoubleClicked() {
		a.settings.SettingsHeight = 0
		a.settings.save()
		return
	}
	if corner.DoubleClicked() {
		a.settings.SettingsWidth = 0
		a.settings.SettingsHeight = 0
		a.settings.save()
		return
	}

	dragging := false
	if dx, _, ok := left.Dragged(); ok {
		dragging = true
		if dx != 0 {
			// Panel is centered; pulling left edge left (dx < 0) widens the panel.
			a.settings.SettingsWidth = int(min(max(curW-dx, minW), maxW))
			sv.resizeMode = "wl"
		}
	} else if dx, _, ok := right.Dragged(); ok {
		dragging = true
		if dx != 0 {
			a.settings.SettingsWidth = int(min(max(curW+dx, minW), maxW))
			sv.resizeMode = "w"
		}
	} else if _, dy, ok := bottom.Dragged(); ok {
		dragging = true
		if dy != 0 {
			a.settings.SettingsHeight = int(min(max(curH+dy, minH), maxH))
			sv.resizeMode = "h"
		}
	} else if dx, dy, ok := corner.Dragged(); ok {
		dragging = true
		if dx != 0 {
			a.settings.SettingsWidth = int(min(max(curW+dx, minW), maxW))
		}
		if dy != 0 {
			a.settings.SettingsHeight = int(min(max(curH+dy, minH), maxH))
		}
		sv.resizeMode = "wh"
	}
	if !dragging && (sv.resizeMode == "w" || sv.resizeMode == "wl" || sv.resizeMode == "h" || sv.resizeMode == "wh") {
		sv.resizeMode = ""
		a.settings.save()
	}

	if left.Hovered() {
		left.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y, W: 2, H: r.H}, a.pal.accent.Alpha(0.55), 1)
		})
	}
	if right.Hovered() {
		right.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y, W: 2, H: r.H}, a.pal.accent.Alpha(0.55), 1)
		})
	}
	if bottom.Hovered() {
		bottom.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 1, W: r.W, H: 2}, a.pal.accent.Alpha(0.55), 1)
		})
	}
	if corner.Hovered() {
		corner.Draw(func(p *ui.Painter, r ui.Rect) {
			cCol := a.pal.accent.Alpha(0.7)
			p.Fill(ui.Rect{X: r.X + r.W - 8, Y: r.Y + r.H - 4, W: 5, H: 2}, cCol, 1)
			p.Fill(ui.Rect{X: r.X + r.W - 4, Y: r.Y + r.H - 8, W: 2, H: 6}, cCol, 1)
		})
	}
}

// settingsPanel is the settings, a pane over the window while they are open.
func (a *app) settingsPanel(c *ui.Context) {
	w, h := c.Size()
	pw, ph := a.settingsPanelSize(w, h)
	ink := a.inkOn(false)
	a.settingsView.drawn = a.dialogProgress(c, "settings", 0.3, &a.settingsView.open, func(panel ui.Element, _ float32, _ bool) {
		// It grows from the corner of who listens, whose row opens it.
		panel.Width(pw).Height(ph).TextColor(ink.text).Label("设置")
		a.dialogPane(panel, 26, false)
		panel.Children(func() {
			a.scalingBody(c, func() {
				ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
					a.settingsSidebar(c, pw)
					// Draggable divider on the hairline between settings nav and body (Arrow 1).
					navW := a.settingsNavWidth(pw)
					minNavW := float32(160)
					maxNavW := max(minNavW, min(float32(380), pw-360))
					sv := &a.settingsView
					div := ui.Box(c.Key("settings-nav-resize")).Width(8).Margin(20, -4, 20, -4).Shrink(0).
						Cursor(ui.CursorResizeEW).Label("调整左侧栏宽度")
					if div.DoubleClicked() {
						a.settings.SettingsNavWidth = 0
						a.settings.save()
					} else if dx, _, ok := div.Dragged(); ok {
						if dx != 0 {
							a.settings.SettingsNavWidth = int(min(max(navW+dx, minNavW), maxNavW))
							sv.resizeMode = "nav"
						}
					} else if sv.resizeMode == "nav" {
						sv.resizeMode = ""
						a.settings.save()
					}
					if div.Hovered() || sv.resizeMode == "nav" {
						div.Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(ui.Rect{X: r.X + r.W/2 - 1, Y: r.Y, W: 2, H: r.H}, a.pal.accent.Alpha(0.65), 1)
						})
					}
					a.settingsBody(c)
				})
				ui.Box(c).Absolute().Top(16).Right(16).Children(func() {
					// Over Now Playing in small, pinned under it, it is as
					// Now Playing's own buttons are: light on a shade.
					// Over a page scrolled under it, it is solid, for the cards
					// not to show through.
					fg, bg := ink.muted, ink.hover
					if a.settingsScrolled() {
						bg = a.settingsPlate()
					}
					if a.previewPinned() {
						fg, bg = a.inkOn(true).text, ui.RGBA(0, 0, 0, 0.28)
					}
					close := iconButton(c.Key("close"), iconX, 14, fg, "关闭")
					close.Background(close.AnimateColor("pinned", bg, motionHover)).TextColor(close.AnimateColor("pinned-ink", fg, motionHover))
					if close.Clicked() {
						a.settingsView.open = false
					}
				})
				a.settingsPanelResizers(c, w, h, pw, ph)
			})
		})
	})
}

// settingsScrolled reports whether the page shown is scrolled off its top.
func (a *app) settingsScrolled() bool {
	v := &a.settingsView
	switch {
	case v.searching():
		return v.searchScroll.Y > 8
	case v.tab == settingsPlugins && a.pluginUI.detail != "":
		return a.pluginUI.scroll.Y > 8
	}
	return v.scroll[v.tab].Y > 8
}

// settingsPlate is a small control's fill over what scrolls under it.
func (a *app) settingsPlate() ui.Color {
	if a.pal.dark {
		return ui.Hex("#3a3940")
	}
	return white
}

func (a *app) displayCompatGuideDialog(c *ui.Context) {
	a.dialog(c, "display-compat-guide", 0.25, &a.displayGuideOpen, func(panel ui.Element) {
		ink := a.inkOn(false)
		panel.Width(460).TextColor(ink.text).Label("显示兼容模式提醒")
		a.dialogPane(panel, 26, false)
		panel.Children(func() {
			dialogHeader(c, ink, "检测到显卡名称与硬件不一致", "", func() {
				a.displayGuideOpen = false
				setBoolPtr(&a.settings.DisplayCompat, false)
				a.changed()
			})
			ui.Column(c).PaddingX(28).Gap(12).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, iconWarn).Size(18, 18).Shrink(0).TextColor(warnColor)
					ui.Text(c, "如出现花屏、闪屏或重影，请切换到显示兼容模式").
						FontSize(18).FontWeight(700).LineHeight(1.35).TextColor(ink.text).Shrink(1).MinWidth(0)
				})
				ui.Text(c, "当前未强制开启兼容模式，仍保留完整透明与动态效果。开启兼容模式后将改为整帧重绘（BitBlt），仅禁用桌面透出材质，应用内液态玻璃与视频/图片壁纸仍可用；后续可随时在「设置 → 外观」中调整。").
					FontSize(13).LineHeight(1.45).TextColor(ink.muted).Shrink(1).MinWidth(0)
				ad := a.settings.displayAdapter
				if ad.Description != "" || ad.VendorID != 0 {
					ui.Text(c, "检测到："+formatAdapterSummary(ad)).
						FontSize(12).FontFeatures("tnum").TextColor(ink.muted.Alpha(0.85)).LineHeight(1.35)
				}
			})
			dialogFooter(c, func() {
				if settingButton(c.Key("keep-normal"), ink, "暂不开启", nil, false, false).Clicked() {
					a.displayGuideOpen = false
					setBoolPtr(&a.settings.DisplayCompat, false)
					a.changed()
				}
				if primaryButton(c.Key("enable-restart"), "切换并重启", nil, a.pal, false).Clicked() {
					a.displayGuideOpen = false
					setBoolPtr(&a.settings.DisplayCompat, true)
					_ = a.settings.save()
					relaunchApp()
				}
			})
		})
	})
}

func (a *app) globalGlassDialog(c *ui.Context) {
	sv := &a.settingsView
	if !sv.open {
		sv.confirmGlass = false
	}
	a.dialog(c, "confirm-global-glass", 0.25, &sv.confirmGlass, func(panel ui.Element) {
		ink := a.inkOn(false)
		panel.Width(410).TextColor(ink.text).Label("全局液态玻璃确认")
		a.dialogPane(panel, 26, false)
		panel.Children(func() {
			dialogHeader(c, ink, "开启全局液态玻璃？", "", func() { sv.confirmGlass = false })
			ui.Row(c).PaddingX(28).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, iconWarn).Size(16, 16).Shrink(0).TextColor(warnColor)
				ui.Text(c, "实时折射会增加性能开销，部分背景下文字可能略难读。").
					FontSize(13).LineHeight(1.4).TextColor(ink.muted).Shrink(1).MinWidth(0)
			})
			dialogFooter(c, func() {
				if settingButton(c.Key("cancel"), ink, "取消", nil, false, false).Clicked() {
					sv.confirmGlass = false
				}
				if primaryButton(c.Key("confirm"), "确认开启", nil, a.pal, false).Clicked() {
					sv.confirmGlass = false
					a.settings.GlobalGlass = true
					a.leavePowerSaver()
					a.changed()
				}
			})
		})
	})
}

// settingsSidebar keeps the destinations, and the search over all of them,
// visible while their contents scroll.
func (a *app) settingsSidebar(c *ui.Context, pw float32) {
	ink := a.inkOn(false)
	searching := strings.TrimSpace(a.settingsView.query) != ""
	line := ink.line
	navW := a.settingsNavWidth(pw)
	ui.Column(c.Key("settings-nav")).Width(navW).Shrink(0).Padding(22, 12, 16, 14).Gap(2).Label("设置分类").Draw(func(p *ui.Painter, r ui.Rect) {
		// A hairline between it and what it lists.
		p.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y + 20, W: 1, H: r.H - 40}, line, 0)
	}).Children(func() {
		field := ui.Row(c.Key("settings-search")).Height(34).PaddingX(10).Gap(8).Radius(8).AlignItems(ui.Center).
			Background(ink.hover).Margin(0, 0, 12, 0)
		field.Children(func() {
			ui.Icon(c, iconSearch).Size(15, 15).Shrink(0).TextColor(ink.muted)
			in := ui.TextInputBase(c.Key("settings-query"), &a.settingsView.query).Bind(&a.settingsView.searchBox).Grow(1).MinWidth(0).
				FontSize(13).Label("搜索设置").Placeholder("搜索")
			if in.Changed() {
				a.settingsView.searchScroll = ui.ScrollState{}
				a.settingsView.searchDescriptions = false
			}
			if a.settingsView.query != "" {
				if iconButton(c.Key("settings-clear"), iconX, 11, ink.muted, "清除搜索").Size(22, 22).Clicked() {
					a.settingsView.query = ""
				}
			}
		})
		ui.Scroll(c.Key("settings-nav-list")).Grow(1).MinHeight(0).Gap(2).Margin(0, -6, 0, -6).Padding(0, 6).Children(func() { a.settingsNavItems(c, ink, searching) })
	})
}

// settingsNavItems are the categories: who listens first, as a card,
// then the rest, each with its icon on a small square, the accent's
// where it is the one chosen.
func (a *app) settingsNavItems(c *ui.Context, ink paneInk, searching bool) {
	for i, category := range settingsCategories {
		selected := a.settingsView.tab == settingsCategory(i) && !searching
		account := settingsCategory(i) == settingsAccount
		button := ui.ButtonBase(c.Key(category.label)).Gap(10).AlignItems(ui.Center).Justify(ui.Start).
			FocusRing(false).Label("设置分类：" + category.label).Selected(selected)
		if account {
			button.Padding(8, 10).Radius(14).Margin(0, 0, 12, 0)
		} else {
			button.Height(36).PaddingX(8).Radius(8)
			if category.gap {
				button.Margin(12, 0, 0, 0)
			}
		}
		bg, weight := ui.Transparent, 400
		if selected {
			bg, weight = ink.press, 600
		} else if button.Hovered() {
			bg = ink.hover.Alpha(0.6)
		}
		// At once, as the page it names changes at once.
		button.Background(bg).TextColor(ink.text)
		button.Children(func() {
			if account {
				name, sub := "未登录", "登录"+accountSourceName()+"账号"
				avatar := ""
				if a.profile != nil {
					name, sub, avatar = a.profile.Name, accountSourceName()+"账号", a.profile.ImageURL
				} else if ent := a.resolveSidebarAccount(); ent.loggedIn {
					name, sub, avatar = ent.accountName, ent.sourceLabel+"已登录", ent.avatarURL
				}
				if avatar != "" {
					a.avatar(c, avatar, 42, ink.press)
				} else {
					ui.Box(c).Size(42, 42).Radius(999).Center().Shrink(0).Background(ink.press).Children(func() {
						ui.Icon(c, iconUser).Size(20, 20).TextColor(ink.muted)
					})
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, name).FontSize(15).FontWeight(600).SingleLine()
					ui.Text(c, sub).FontSize(12).TextColor(ink.muted).SingleLine()
				})
				return
			}
			// One color in the whole list: the accent, on the one chosen.
			tile, glyph := ink.hover, ink.muted
			if selected {
				tile, glyph = a.pal.accent, white
			}
			ui.Box(c).Size(24, 24).Radius(8).Center().Shrink(0).Background(tile).Children(func() {
				ui.Icon(c, category.icon).Size(15, 15).TextColor(glyph)
			})
			ui.Text(c, category.label).FontSize(14).FontWeight(weight)
		})
		if button.Clicked() {
			a.pluginUI.detail = ""
			a.settingsView.tab = settingsCategory(i)
			a.keepNpGear(a.settingsView.tab)
			a.settingsView.query = ""
			a.support.page = false
		}
	}
}

// A settingsKit builds the rows of the settings: in groups, on cards, with
// hairlines between. While the listener searches, it builds only the rows
// whose words match, and the groups and categories that have one; to know
// which, a category is first run as a probe, which counts rows and builds
// nothing.
type settingsKit struct {
	a     *app
	c     *ui.Context
	ink   paneInk
	query string // what is searched, lowered; empty while not searching
	// searching is whether the listener searches, while a group whose
	// title matched shows all its rows, query emptied.
	searching                            bool
	category                             string
	hasDescriptions, includeDescriptions bool
	probe                                bool // counting the rows that match, building nothing
	// plain is the settings' own way with rows: a row is its name and
	// its control, on one line; what more there is to say of it is said
	// under its card (foot), or as the pointer rests on it, unless it
	// is a caution, or says how things stand (settingRow.keep).
	plain bool
	hits  int // rows that matched in a probe
	rows  int // rows on the card being built
}

// A settingRow is a row of a setting, as it says it.
type settingRow struct {
	label, desc string
	avatar      string // optional circular avatar shown on account/source rows
	tip         string // said in full as the pointer is over the ⓘ
	detail      bool   // persistent description below the label, including narrow windows
	warn        bool   // its desc is a word of caution
	badge       string // a word on a capsule beside its label, as 未开放
	sub         bool   // it belongs to the row above it
	keep        bool   // its desc says how things stand: shown whatever the kit
	opens       *rowOpens
}

// rowOpens is a row that opens what is under it, all of it a button, as
// a disclosure's row in System Settings: its chevron turns as it opens.
type rowOpens struct {
	key, name string // name is what it is called, as 管理台历内容
	open      bool
	toggle    func()
	hovered   bool     // whether the pointer is over it
	lit       ui.Color // its light under the pointer
	at        ui.Rect  // where it is in the window, for what it opens to grow out of
}

func (k *settingsKit) match(texts ...string) bool {
	if k.query == "" {
		return true
	}
	for _, t := range texts {
		if strings.Contains(strings.ToLower(t), k.query) {
			return true
		}
	}
	return false
}

// count runs rows as a probe, saying how many match.
func (k *settingsKit) count(rows func()) int {
	probe, hits := k.probe, k.hits
	k.probe, k.hits = true, 0
	rows()
	n := k.hits
	k.probe, k.hits = probe, hits
	return n
}

// group is a titled card of rows. A search matching its title shows all of
// them.
func (k *settingsKit) group(title string, rows func()) {
	q := k.query
	defer func() { k.query = q }()
	if q != "" && k.match(title) {
		k.query = ""
	}
	if k.probe {
		if q != "" && k.query == "" {
			k.hits++
			return
		}
		rows()
		return
	}
	if k.query != "" && k.count(rows) == 0 {
		return
	}
	top := float32(18)
	if k.plain {
		top = 24
	}
	if k.searching {
		ui.Row(k.c).Gap(7).AlignItems(ui.Center).Margin(14, 0, 6, 4).Children(func() {
			ui.Text(k.c, k.category).FontSize(13).FontWeight(600)
			if title != "" && title != k.category {
				ui.Text(k.c, "›").FontSize(13).TextColor(k.ink.faint)
				ui.Text(k.c, title).FontSize(12.5).TextColor(k.ink.muted).SingleLine().Shrink(1)
			}
		})
	} else if title == "" {
		ui.Box(k.c).Height(top - 10) // the about card heads its page, untitled
	} else {
		ui.Text(k.c, title).FontSize(12.5).FontWeight(600).TextColor(k.ink.muted).Margin(top, 0, 8, 16)
	}
	k.card(rows)
}

// cardColors are the fill and edge of a card on the settings' pane.
func (a *app) cardColors() (fill, edge ui.Color) {
	if a.pal.dark {
		return white.Alpha(0.05), white.Alpha(0.09)
	}
	return white.Alpha(0.6), ui.RGBA(0, 0, 0, 0.07)
}

func (k *settingsKit) card(rows func()) {
	n := k.rows
	k.rows = 0
	fill, edge := k.a.cardColors()
	card := ui.Column(k.c).Background(fill)
	if k.plain {
		card.Radius(14)
	} else {
		card.Radius(20).Border(0.5, edge)
	}
	card.Children(rows)
	k.rows = n
}

// stateRow is a row whose desc says how things stand, not what it is.
func (k *settingsKit) stateRow(label, desc string, control func()) {
	k.rowOf(settingRow{label: label, desc: desc, keep: true}, control)
}

// row is a setting and its control.
func (k *settingsKit) row(label, desc string, control func()) {
	k.rowOf(settingRow{label: label, desc: desc}, control)
}

// sub is a setting of the one above it, shown while that one is on.
func (k *settingsKit) sub(label, desc string, on bool, control func()) {
	if !on && !k.searching {
		return
	}
	k.rowOf(settingRow{label: label, desc: desc, sub: true}, control)
}

func (k *settingsKit) rowOf(r settingRow, control func()) {
	if !k.match(r.label) {
		if !k.match(r.desc, r.tip) {
			return
		}
		k.hasDescriptions = true
		if !k.includeDescriptions {
			return
		}
	}
	if k.probe {
		k.hits++
		return
	}
	c, ink := k.c, k.ink
	first := k.rows == 0
	k.rows++
	left := float32(20)
	if r.sub {
		left = 48
	}
	line := ink.line.Alpha(0.75)
	sub := r.sub
	if k.plain {
		k.plainRow(r, first, control)
		return
	}
	row := k.rowOpening(r.opens)
	row.Padding(11, 20, 11, left).Gap(20).AlignItems(ui.Center).MinHeight(62).
		Draw(func(p *ui.Painter, b ui.Rect) {
			rowLit(p, b, r.opens)
			if !first {
				p.Fill(ui.Rect{X: b.X + 20, Y: b.Y, W: b.W - 40, H: 1}, line, 0)
			}
			if sub {
				p.Fill(ui.Rect{X: b.X + 30, Y: b.Y + 16, W: 2, H: b.H - 32}, line, 1)
			}
		}).
		Children(func() {
			if r.avatar != "" && k.a != nil {
				k.a.avatar(c, r.avatar, 34, ink.press)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, r.label).FontSize(14).FontWeight(500).Shrink(1).MinWidth(0)
					if r.badge != "" {
						ui.Box(c).Height(20).PaddingX(8).Radius(999).Center().Shrink(0).Background(ink.hover).Border(0.5, ink.line).Children(func() {
							ui.Text(c, r.badge).FontSize(11).FontWeight(600).TextColor(ink.muted)
						})
					}
					if r.tip != "" {
						infoTip(c, r.tip, ink)
					}
				})
				if r.desc != "" {
					if r.warn {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconWarn).Size(13, 13).Shrink(0).TextColor(warnColor)
							ui.Text(c, r.desc).FontSize(12.5).TextColor(warnColor).LineHeight(1.4).Shrink(1).MinWidth(0)
						})
					} else {
						ui.Text(c, r.desc).FontSize(12.5).TextColor(ink.muted).LineHeight(1.4)
					}
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(control)
		})
}

// subIndent is how far in a sub-row stands from the row it belongs to.
const subIndent = 18

// plainRow is a row as the settings have them: its name, and its
// control at the end of the line; under its name what it has to say
// only if that is a caution, a detail or a value.
func (k *settingsKit) plainRow(r settingRow, first bool, control func()) {
	c, ink := k.c, k.ink
	line := ink.line.Alpha(0.75)
	// A row of the one above it stands in from it, its hairline with it.
	left := float32(16)
	if r.sub && !k.searching {
		left += subIndent
	}
	// Preserve warnings and drawer summaries. A description-only hit
	// gets a short excerpt; the full explanation stays on the label.
	said := r.desc != "" && (r.detail || r.warn || (k.searching && r.opens != nil))
	excerpt := k.searching && !said && !r.keep && !k.match(r.label)
	state := r.keep && r.desc != "" && !said
	row := k.rowOpening(r.opens)
	row.Padding(4, 12, 4, left).Gap(16).AlignItems(ui.Center).MinHeight(48).
		Draw(func(p *ui.Painter, b ui.Rect) {
			rowLit(p, b, r.opens)
			if !first {
				p.Fill(ui.Rect{X: b.X + left, Y: b.Y, W: b.W - left, H: 1}, line, 0)
			}
		}).
		Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					label := ui.Text(c, r.label).FontSize(14).SingleLine().Shrink(1).MinWidth(0)
					// Said as the pointer rests on its name, not anywhere on
					// the row; its ⓘ's words too, which has no ⓘ any more.
					tip := r.tip
					if r.desc != "" && !said && !state {
						tip = strings.TrimSpace(r.desc + "\n" + r.tip)
					}
					if tip != "" {
						label.Tooltip(tip)
					}
					if r.badge != "" {
						ui.Box(c).Height(20).PaddingX(8).Radius(999).Center().Shrink(0).Background(ink.hover).Children(func() {
							ui.Text(c, r.badge).FontSize(11).FontWeight(600).TextColor(ink.muted)
						})
					}
				})
				if said {
					color := ink.muted
					if r.warn {
						color = warnColor
					}
					ui.Text(c, r.desc).FontSize(12).TextColor(color).LineHeight(1.4)
				} else if excerpt {
					text := r.desc
					if !k.match(text) {
						text = r.tip
					}
					ui.Text(c, settingsExcerpt(text, k.query)).FontSize(12).TextColor(ink.muted).SingleLine().Tooltip(text)
				}
			})
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
				if state {
					ui.Text(c, r.desc).FontSize(14).TextColor(ink.muted).SingleLine().Shrink(1).MinWidth(0).Margin(0, 6, 0, 0).Tooltip(r.desc)
				}
				control()
			})
		})
}

// infoTip is an ⓘ that says tip as the pointer is over it.
func infoTip(c *ui.Context, tip string, ink paneInk) {
	ui.Box(c.Key("tip")).Size(16, 16).Center().Shrink(0).Tooltip(tip).Label(tip).Children(func() {
		ui.Icon(c, iconInfo).Size(14, 14).TextColor(ink.faint)
	})
}

// block is a part of a card that is not a row, found by words.
func (k *settingsKit) block(words string, fn func()) {
	if !k.match(words) {
		return
	}
	if k.probe {
		k.hits++
		return
	}
	k.rows++
	fn()
}

// button is an action of the settings: its words, with no capsule round
// them, in the text's color, the accent kept for what is on or chosen;
// grey, red under the pointer, for one that takes
// something away (danger). A row has one control: a switch, a value with
// its ⌄ (choose, menu) or this.
func (k *settingsKit) button(key any, label string, icon *ui.SVG, disabled, danger bool) ui.Element {
	b := settingAction(k.c.Key(key), k.ink, k.ink.text, label, icon, disabled, danger)
	if b.Clicked() {
		k.a.pressedFrom(b, 14) // what it opens flies out of it
	}
	return b
}

// settingAction is an action of the settings' rows (settingsKit.button):
// in color, with a + before the words that add, and the arrow out after them.
func settingAction(c *ui.Context, ink paneInk, color ui.Color, label string, icon *ui.SVG, disabled, danger bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(8).Gap(5).Radius(8).AlignItems(ui.Center).Shrink(0).
		FocusRing(false).Label(label).Disabled(disabled)
	hot := b.Hovered() && !disabled
	bg, fg := ui.Transparent, color
	if danger {
		fg = ink.muted
		if hot {
			fg = dangerColor
		}
	}
	if hot {
		bg = ink.hover
	}
	b.Background(b.AnimateColor("bg", bg, motionHover)).TextColor(b.AnimateColor("fg", fg, motionHover))
	if disabled {
		b.Opacity(0.4)
	}
	b.Children(func() {
		if icon == iconPlus {
			ui.Icon(c, icon).Size(13, 13)
		}
		ui.Text(c, label).FontSize(14).FontWeight(500).SingleLine()
		if icon == iconExternal {
			ui.Icon(c, icon).Size(12, 12).Shrink(0)
		}
	})
	return b
}

// back is the way back from a page within a category, over its title.
func (k *settingsKit) back(key, to string, run func()) {
	c, ink := k.c, k.ink
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 10, 0, 6).Gap(4).Radius(999).AlignItems(ui.Center).
		AlignSelf(ui.Start).FocusRing(false).Label("返回"+to).Margin(0, 0, 6, -4)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ink.hover
	}
	b.Background(b.AnimateColor("bg", bg, motionHover)).TextColor(ink.muted).Children(func() {
		ui.Icon(c, iconBack).Size(14, 14)
		ui.Text(c, to).FontSize(13)
	})
	if b.Clicked() {
		run()
	}
}

// pick is a segmented control, for a choice of two or three short words
// (four characters at most, no membership tag): the rest are a value and
// its ⌄ (choose). It reports a change.
func (k *settingsKit) pick(key, label string, i *int, labels ...string) bool {
	return k.a.segmentedControl(k.c.Key(key), i, labels, true, nil)
}

// pickTips is pick with each of labels explained, as the pointer rests on
// it, by its tip.
func (k *settingsKit) pickTips(key string, i *int, tips []string, labels ...string) bool {
	return k.a.segmentedTips(k.c.Key(key), i, labels, tips)
}

// pickIcons is pick of icons, named by labels, as 外观's sun, moon and
// screen.
func (k *settingsKit) pickIcons(key string, i *int, icons []*ui.SVG, labels ...string) bool {
	return k.a.segmentedIcons(k.c.Key(key), i, icons, labels, nil)
}

// menu is a value with what can be done with it, as a folder's path: its
// ⌄ opens the actions, run with the one chosen.
func (k *settingsKit) menu(key, label, value string, actions []string, run func(i int)) {
	shown := value
	changed := k.a.valueSelect(k.c.Key(key), label, &shown, actions)
	if !changed {
		return
	}
	for i, act := range actions {
		if act == shown {
			run(i)
		}
	}
}

// confirm is an action that takes something away for good, as 清除: asked
// once, it asks again, red, for a few seconds, and does it only then.
func (k *settingsKit) confirm(key, label string, disabled bool, run func()) {
	v := &k.a.settingsView
	asking := v.confirming == key && time.Since(v.confirmAt) < 4*time.Second
	words, ink := label, k.ink
	if asking {
		words = "确认" + label
		ink.muted = dangerColor
	}
	b := settingAction(k.c.Key(key), ink, ink.text, words, nil, disabled, true)
	if !b.Clicked() {
		return
	}
	if asking {
		v.confirming = ""
		run()
		return
	}
	v.confirming, v.confirmAt = key, time.Now()
	a := k.a
	time.AfterFunc(4*time.Second, func() { a.post(a.redraw) })
}

// addRow is a row that adds to the list over it, all of it a button: a +
// and its words, at the start of the line.
func (k *settingsKit) addRow(key, label string, run func()) {
	if !k.match(label) {
		return
	}
	if k.probe {
		k.hits++
		return
	}
	c, ink := k.c, k.ink
	first := k.rows == 0
	k.rows++
	line := ink.line.Alpha(0.75)
	b := ui.ButtonBase(c.Key(key)).Padding(4, 12, 4, 16).Gap(8).MinHeight(48).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(label)
	hot := b.Hovered()
	b.Draw(func(p *ui.Painter, r ui.Rect) {
		if hot {
			p.Fill(ui.Rect{X: r.X + 4, Y: r.Y + 2, W: r.W - 8, H: r.H - 4}, ink.hover, 8)
		}
		if !first {
			p.Fill(ui.Rect{X: r.X + 16, Y: r.Y, W: r.W - 16, H: 1}, line, 0)
		}
	}).TextColor(ink.text).Children(func() {
		ui.Icon(c, iconPlus).Size(14, 14).Shrink(0)
		ui.Text(c, label).FontSize(14).FontWeight(500)
	})
	if b.Clicked() {
		run()
	}
}

func settingButton(c *ui.Context, ink paneInk, label string, icon *ui.SVG, disabled, danger bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).PaddingX(16).Gap(6).Radius(999).AlignItems(ui.Center).Shrink(0).
		FocusRing(false).Label(label).Disabled(disabled)
	bg, fg := ink.hover, ink.text
	if danger {
		fg = dangerColor
	}
	if b.Hovered() && !disabled {
		bg = ink.press
	}
	b.Background(b.AnimateColor("bg", bg, motionHover)).Border(0.5, ink.line).TextColor(fg)
	if disabled {
		b.Opacity(0.45)
	}
	pose := ui.Pose{}
	if b.Pressed() && !disabled {
		pose.Scale = 0.96
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(14, 14)
		}
		ui.Text(c, label).FontSize(13.5).FontWeight(500).SingleLine()
	})
	return b
}

// choose is a select of a setting among labels, calling pick with the one
// chosen.
func (k *settingsKit) choose(key, label, chosen string, labels []string, pick func(i int)) {
	changed := k.a.valueSelect(k.c.Key(key), label, &chosen, labels)
	if changed {
		for i, l := range labels {
			if l == chosen {
				pick(i)
			}
		}
	}
}

// toggle is the switch of a setting, calling then as it changes.
func (k *settingsKit) toggle(key, label string, on *bool, disabled bool, then func()) {
	if settingSwitch(k.c.Key(key), on).Label(label).Disabled(disabled).Changed() {
		if then != nil {
			then()
		}
		k.a.changed()
	}
}

// settingsBody shows one category, keeping its scroll position between
// visits, or while the listener searches, what matches in all of them.
func (a *app) settingsBody(c *ui.Context) {
	k := &settingsKit{a: a, c: c, ink: a.inkOn(false), plain: true, query: strings.ToLower(strings.TrimSpace(a.settingsView.query))}
	k.searching = k.query != ""
	key, scroll, label := any(a.settingsView.tab), &a.settingsView.scroll[a.settingsView.tab], settingsCategories[a.settingsView.tab].label
	if a.settingsView.tab == settingsPlugins && a.pluginUI.detail != "" {
		key = a.pluginUI.detail
		scroll = &a.pluginUI.scroll
	}
	if k.query != "" {
		key, scroll, label = "search", &a.settingsView.searchScroll, "搜索"
	}
	// It passes under the pane's own edges, not cut off short of them; its
	// scroll bar alone keeps clear of the round corners. 播放页's keeps
	// clear above, where its preview is pinned.
	const clear = 22
	top := float32(0)
	if a.settingsView.tab == settingsNowPlaying && !k.searching {
		top = clear
	}
	viewport := ui.Box(c.Key("settings-viewport")).Grow(1).Shrink(1).MinWidth(0).Margin(top, 0, 0, 0)
	viewport.Draw(func(p *ui.Painter, r ui.Rect) { a.settingsView.viewTop = r.Y })
	// Keep settings text on the final target. An edge Effect resamples the
	// entire viewport, softening even the text well outside its fade band.
	viewport.Children(func() {
		page := ui.Scroll(c.Key(key)).Label(label+"设置项").TrackScroll(scroll).Fill().Padding(4+clear-top, 30, 12+clear, 26).ScrollbarInsets(clear-top, 0, clear, 0)
		if a.motion != motionOff {
			// The category before goes at once, nearly: the next comes in
			// over where it was.
			page.Transition(ui.ElementTransition{Animation: &settingsLeave, Exit: &ui.Motion{}})
		}
		// Not as the settings open: they come in whole.
		swap := a.motion != motionOff && !a.dialogScaling
		if swap {
			// The scroll only fades, its clip where it is: moved, a clip
			// is drawn on the CPU, and the whole page with it.
			a.enterAfterPaint(page, ui.Pose{Fade: 1}, motionSwap)
		}
		body := func() {
			if k.query == "" {
				cat := settingsCategories[a.settingsView.tab]
				if a.settingsView.tab == settingsAbout && a.support.page {
					// 支持 Cloudy, in place of 关于's page, which it goes back to.
					col := ui.Column(c.Key("support"))
					if swap {
						a.enterAfterPaint(col, ui.Pose{Y: 8}, motionSwap)
					}
					col.Children(func() { a.supportPage(k) })
					return
				}
				if a.settingsView.tab == settingsPlugins {
					col := ui.Column(c.Key("plugins-studio")).Grow(1).MinHeight(0)
					if swap {
						a.enterAfterPaint(col, ui.Pose{Y: 8}, motionSwap)
					}
					col.Children(func() {
						a.settingsPluginsStudio(k)
					})
					return
				}
				col := ui.Column(c.Key(a.settingsView.tab))
				if swap {
					// What it holds rises, only moved: a move the renderer
					// folds into where it draws.
					a.enterAfterPaint(col, ui.Pose{Y: 8}, motionSwap)
				}
				col.Children(func() {
					ui.Text(c, cat.label).FontSize(26).FontWeight(700).Margin(0, 40, 0, 4)
					a.settingsPage(k, a.settingsView.tab)
				})
				return
			}
			var direct, related [settingsCategoryCount]bool
			found, more := false, false
			for cat := settingsCategory(0); cat < settingsCategoryCount; cat++ {
				k.hasDescriptions = false
				direct[cat] = k.count(func() { a.settingsPage(k, cat) }) > 0
				related[cat] = k.hasDescriptions
				more = more || related[cat]
				found = found || direct[cat]
			}
			ui.Row(c).AlignItems(ui.Center).Gap(12).Margin(0, 40, 2, 4).Children(func() {
				ui.Text(c, "搜索结果").FontSize(21).FontWeight(700).Grow(1)
				if found && more {
					label := "包含说明匹配"
					if a.settingsView.searchDescriptions {
						label = "仅看名称匹配"
					}
					if k.button("search-descriptions", label, nil, false, false).Clicked() {
						a.settingsView.searchDescriptions = !a.settingsView.searchDescriptions
						a.redraw()
					}
				}
			})
			k.includeDescriptions = more && (!found || a.settingsView.searchDescriptions)
			for cat := settingsCategory(0); cat < settingsCategoryCount; cat++ {
				if !direct[cat] && !(related[cat] && k.includeDescriptions) {
					continue
				}
				k.category = settingsCategories[cat].label
				ui.Column(c.Key(cat)).Children(func() { a.settingsPage(k, cat) })
			}
			if !found && !more {
				ui.Column(c).Padding(80, 0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconSearch).Size(28, 28).TextColor(k.ink.faint)
					ui.Text(c, "没有找到「"+strings.TrimSpace(a.settingsView.query)+"」相关的设置").FontSize(14).TextColor(k.ink.muted)
				})
			}
		}
		page.Children(func() {
			body()
			if a.previewPinned() {
				// Scrolled past, Now Playing in small stays at the top of
				// the view, where it stood as it reached it, over the
				// settings passing under it: a scroll's absolute child
				// stays where it is in it. In the scroll, not over it, so
				// that the wheel over it scrolls the page.
				ui.Column(c.Key("np-preview-pin")).Absolute().Top(0).Left(26).Right(30).Children(func() { a.nowPlayingPreview(c, true) })
			}
		})
	})
}

// settingsPage is the groups of a category.
func (a *app) settingsPage(k *settingsKit, category settingsCategory) {
	switch category {
	case settingsAccount:
		a.settingsAccountPage(k)
	case settingsPlayback:
		a.settingsPlaybackPage(k)
	case settingsNowPlaying:
		a.settingsNowPlayingPage(k)
	case settingsLyrics:
		a.settingsLyricsPage(k)
	case settingsAppearance:
		a.settingsAppearancePage(k)
	case settingsHome:
		a.settingsHomePage(k)
	case settingsStorage:
		a.settingsStoragePage(k)
	case settingsSystem:
		a.settingsSystemPage(k)
	case settingsPlugins:
		a.settingsPluginsPage(k)
	case settingsSources:
		a.settingsSourcesPage(k)
	case settingsAbout:
		a.settingsAboutPage(k)
	}
	a.pluginSettingsOn(k, category)
}

func (a *app) settingsAccountPage(k *settingsKit) {
	c, ink := k.c, k.ink
	if installedSource(accountSource) {
		// The account and what it is told of the plays: one card.
		k.group(accountSourceName()+"账号", func() {
			defer a.scrobbleRow(k)
			if a.profile == nil {
				k.row("未登录", "登录后，每日推荐与歌单将根据你的口味生成", func() {
					if ui.PrimaryButton(c.Key("login"), "扫码登录").Clicked() {
						a.settingsView.open = false
						a.openLogin()
					}
				})
				return
			}
			prof := a.profile
			k.block("账号 登录 头像 昵称 退出登录 "+prof.Name, func() {
				ui.Row(c).Padding(16, 20).Gap(14).AlignItems(ui.Center).Children(func() {
					a.avatar(c, prof.ImageURL, 52, ink.press)
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, prof.Name).FontSize(16).FontWeight(700).SingleLine()
						if len(a.vip) == 0 {
							ui.Text(c, "已登录"+accountSourceName()).FontSize(12.5).TextColor(ink.muted)
						}
						for i, m := range a.vip {
							ui.Row(c.Key(i)).Gap(8).AlignItems(ui.Center).Children(func() {
								memberTag(c, m, false)
								ui.Text(c, time.UnixMilli(m.Expires).Format("2006.01.02")+" 到期").FontSize(12).TextColor(ink.muted).SingleLine()
							})
						}
					})
					if b := k.button("logout", "退出登录", iconSignOut, false, true); b.Clicked() {
						a.growFrom("sign-out", b, 14)
						a.askSignOut()
					}
				})
			})
		})
	}
	a.settingsQQAccountGroup(k)
}

// scrobbleRow is whether the plays count on NetEase, under the account.
func (a *app) scrobbleRow(k *settingsKit) {
	if accountExtensions().Scrobble == nil {
		return
	}
	c, s := k.c, &a.settings
	if !scrobbleWorks {
		// Shown, but not to be turned on, while NetEase counts none of
		// the plays told it: off whatever 1.2.0 kept.
		k.rowOf(settingRow{label: "计入" + accountSourceName() + "听歌记录", badge: "未开放", desc: accountSourceName() + "目前不会计入第三方客户端发来的听歌记录，修好后再开放",
			tip: "把听完或听满 30 秒的歌计入账号的听歌时长和排行"}, func() {
			off := false
			settingSwitch(c.Key("scrobble"), &off).Label("计入" + accountSourceName() + "听歌记录（未开放）").Disabled(true)
		})
		return
	}
	row := settingRow{label: "计入" + accountSourceName() + "听歌记录", desc: "以" + accountSourceName() + " Mac 客户端的身份上报，理论上有账号风险，社区暂无封号案例",
		tip: "听完或听满 30 秒的歌会计入最近播放、听歌排行和累计听歌，" + accountSourceName() + "几分钟后才显示。这是" + accountSourceName() + "未公开的接口，以官方 Mac 客户端的身份发送：理论上存在账号风险，目前社区里还没有因此被封号的案例；" + accountSourceName() + "也可能随时不再计入。默认关闭", warn: true}
	if pairedScrobble() {
		row.desc = "以" + accountSourceName() + " Windows 客户端的身份上报，理论上有账号风险，社区暂无封号案例"
		row.tip = "每首歌开始和结束时，像官方 Windows 客户端一样上传加密的播放日志，计入最近播放、听歌足迹和累计听歌，不足 30 秒的由" + accountSourceName() + "自己标出。这是" + accountSourceName() + "未公开的接口：理论上存在账号风险，目前社区里还没有因此被封号的案例；" + accountSourceName() + "也可能随时不再计入。默认关闭"
	}
	k.rowOf(row, func() {
		k.toggle("scrobble", "计入"+accountSourceName()+"听歌记录", &s.Scrobble, a.profile == nil, nil)
	})
}

func settingsExcerpt(text, query string) string {
	text = strings.Join(strings.Fields(text), " ")
	lower := strings.ToLower(text)
	at := strings.Index(lower, query)
	if at < 0 {
		return text
	}
	r := []rune(text)
	start := max(0, len([]rune(lower[:at]))-6)
	end := min(len(r), start+max(30, len([]rune(query))+8))
	out := string(r[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(r) {
		out += "…"
	}
	return out
}

func (a *app) settingsPlaybackPage(k *settingsKit) {
	c, s := k.c, &a.settings
	a.soundChain(k)
	k.group("音质与声音", func() {
		if installedSource(accountSource) {
			k.rowOf(settingRow{label: "播放音质", desc: "无损与 Hi-Res 需要黑胶 VIP，超清母带需要黑胶 SVIP，切换后立即生效",
				tip: "会员不够时，播放所能播放的最高音质"}, func() {
				labels := make([]string, len(qualityLevels))
				chosen := qualityLevels[2].label
				for i, q := range qualityLevels {
					labels[i] = q.label
					if q.level == s.Quality {
						chosen = q.label
					}
				}
				k.choose("quality", "播放音质", chosen, labels, func(i int) {
					if why := a.levelLocked(qualityLevels[i].level); why != "" {
						a.toast = why
						return
					}
					a.setQuality(qualityLevels[i].level)
				})
			})
		}
		k.row("音量均衡", "按音源提供的响度调整音量，让每首歌听起来一样响", func() {
			k.toggle("normalize", "音量均衡", &s.Normalize, false, func() { a.pl.SetVolume(a.volume) })
		})
		// Smart, how far it goes is the row's value; otherwise what it is,
		// its tooltip.
		transitionRow, desc := k.row, "一首歌放完、接上下一首的方式，只对歌曲生效；开启后手动切歌也会短暂淡入淡出"
		if s.transition() == transitionSmart && a.smartLevel() != "" {
			transitionRow, desc = k.stateRow, a.smartLevel()
		}
		transitionRow("歌曲过渡", desc, func() {
			i := s.transition()
			if k.pickTips("transition", &i, []string{
				"一首放完再放下一首",
				"每首歌快结束时渐渐变轻，下一首渐渐响起",
				"像 DJ 一样接歌：先听两首歌的节奏和结尾，再自动决定是在鼓点上直接切过去，还是慢慢叠过去；两首速度接近时会对齐鼓点。不会盖住最后一句歌词，专辑里连着的歌照原样播放",
			}, "关闭", "淡入淡出", "智能混音") {
				s.setTransition(i)
				a.changed()
				a.useAutomix()
			}
		})
		a.automixRow(k, s.transition() == transitionSmart)
		k.sub("使用完全体", "打开后，换歌前后约两分钟，后台会额外占用 400 MB～1 GB 内存", s.transition() == transitionSmart && a.automixReady(), func() {
			k.toggle("automix-use", "使用完全体", &s.AutomixUse, false, a.useAutomix)
		})
		k.sub("鼓点加花", "换歌前，上一首的鼓越敲越密、越来越快，在下一首进来的那一刻落下", a.automixInUse(), func() {
			k.toggle("build-up", "鼓点加花", &s.BuildUp, false, nil)
		})
		if s.transition() == transitionFade {
			k.sub("淡入淡出时长", "两首歌最多重叠的时间；歌很短时会缩短，不超过一首的四分之一", true, func() {
				labels := make([]string, len(crossfadeChoices))
				chosen := ""
				for i, n := range crossfadeChoices {
					labels[i] = fmt.Sprintf("%d 秒", n)
					if n == a.crossfadeSec() {
						chosen = labels[i]
					}
				}
				k.choose("crossfade-sec", "淡入淡出时长", chosen, labels, func(i int) {
					s.CrossfadeSec = crossfadeChoices[i]
					a.changed()
				})
			})
		}
		// On, the preset is the row's value; off, what it is, its tooltip.
		effectsRow, desc := k.row, "均衡器与预设音效，对所有歌曲生效"
		if s.Effects.On {
			effectsRow, desc = k.stateRow, a.presetLabel()
		}
		effectsRow("音效", desc, func() {
			if settingSwitch(c.Key("effects-on"), &s.Effects.On).Label("开启音效").Changed() {
				a.effectsChanged()
			}
		})
		k.sub("均衡器与预设", "", true, func() {
			if b := k.button("effects-open", "调节…", nil, false, false); b.Clicked() {
				a.growFrom("effects", b, 14)
				a.openEffects()
			}
		})
		a.outputRow(c, k.row)
		a.exclusiveRow(k)
	})
	k.group("多源解析与缓冲", func() {
		k.row("跨源自动回退", "", func() {
			k.toggle("cross-source-fallback", "跨源自动回退", &s.CrossSourceFallback, false, nil)
		})
		k.sub("音质最佳匹配", "", s.CrossSourceFallback, func() {
			k.toggle("lx-quality-best", "音质最佳匹配", &s.LXQualityBestMatch, false, nil)
		})
	})
	k.group("播放方式", func() {
		k.row("私人 FM 推荐卡片", "登录对应音源后显示心动模式或 QQ 猜你喜欢；关闭后隐藏对应入口", func() {
			show := !s.HideHeartMode
			k.toggle("show-heart-mode", "显示心动模式", &show, false, func() {
				s.HideHeartMode = !show
			})
		})
		k.row("QQ 音乐猜你喜欢", "在私人 FM 页面显示 QQ 音乐猜你喜欢入口；登录 QQ 音乐后可使用个性化推荐", func() {
			show := !s.HideQQGuessMode
			k.toggle("show-qq-guess", "显示 QQ 音乐猜你喜欢", &show, false, func() {
				s.HideQQGuessMode = !show
			})
		})
		k.row("单击歌曲时", "替换列表：播放这首歌所在的整个列表；插播：这首歌插到正在播放的歌后面马上播放，原来的列表不变。搜索结果里的歌总是插播，页头的「播放全部」总是替换列表", func() {
			i := int(b2f(s.ClickAdds))
			if k.pick("click-adds", "单击歌曲时", &i, "替换列表", "插播") {
				s.ClickAdds = i == 1
				a.changed()
			}
		})
		// How long is left is the row's value; set none, what it does is
		// its description.
		sleepRow := k.row
		if a.sleep.minutes != 0 || !a.sleep.at.IsZero() {
			sleepRow = k.stateRow
		}
		a.sleepRow(c, sleepRow)
		k.row("播放时保持屏幕常亮", "播放期间阻止自动息屏和休眠，暂停或停止后恢复系统设置", func() {
			k.toggle("keep-screen-on", "播放时不自动息屏", &s.KeepScreenOn, false, a.syncPlaybackAwake)
		})
		a.podcastSpeedRow(c, k.row)
		k.row("标出副歌", "在进度条上用浅色标出副歌，鼠标停在上面显示时间。音源没有标的歌，按歌词里重复的段落推测", func() {
			k.toggle("chorus-marks", "在进度条上标出副歌", &s.ChorusMarks, false, nil)
		})
		k.row("无版权自动换源", "主音源无版权或取流失败时，自动从已挂载的 QQ、插件或洛雪音源匹配同曲并试播", func() {
			k.toggle("cross-source-fallback", "无版权自动换源", &s.CrossSourceFallback, false, nil)
		})
		k.row("VIP / 不可播曲目置灰", "开启后将无法直接播放的 VIP/无版权歌曲半透明置灰；关闭后仍可直接点击并尝试跨源匹配播放", func() {
			k.toggle("dim-vip-tracks", "VIP / 不可播曲目置灰", &s.DimVIPTracks, false, nil)
		})
		k.row("曲目 VIP 铭牌显示", "控制歌曲列表中 VIP 铭牌的显示范围", func() {
			labels := make([]string, 0, len(vipBadgeModes))
			chosen := vipBadgeModes[0].label
			mode := a.vipBadgeMode()
			for _, m := range vipBadgeModes {
				labels = append(labels, m.label)
				if m.mode == mode {
					chosen = m.label
				}
			}
			k.choose("vip-badge-mode", "曲目 VIP 铭牌显示", chosen, labels, func(i int) {
				s.VIPBadgeMode = vipBadgeModes[i].mode
				a.changed()
			})
		})
	})
	if a.captionsShown() {
		k.group("播客字幕", func() { a.captionSettings(k) })
	}
}

// scaleChoices are sizes of lyrics, from small to large, in tenths.
func scaleChoices(from, to int) (labels []string, values []float64) {
	for v := from; v <= to; v += 10 {
		labels = append(labels, fmt.Sprintf("%d%%", v))
		values = append(values, float64(v)/100)
	}
	return labels, values
}

// scaleLabel names a size of scaleChoices, 0 being 1.
func scaleLabel(v float64) string {
	if v <= 0 {
		v = 1
	}
	return fmt.Sprintf("%d%%", int(math.Round(v*10))*10)
}

// settingsThemeGroup chooses the theme and its colors.
func (a *app) settingsThemeGroup(k *settingsKit) {
	c, ink, s := k.c, k.ink, &a.settings
	k.group("主题", func() {
		k.row("外观", "浅色、深色，或跟着系统切换", func() {
			modes := []string{"light", "dark", "system"}
			i := 0
			for k, m := range modes {
				if m == s.Appearance {
					i = k
				}
			}
			if k.pickIcons("appearance", &i, []*ui.SVG{iconSun, iconMoon, iconMonitor}, "浅色", "深色", "跟随系统") {
				// The new theme grows out of the segment chosen: the choice
				// is the setting's at once, the theme the window's once the
				// window as it was is kept (applyAppearance, in changed).
				s.Appearance = modes[i]
				a.revealTheme(a.mk.segAt, a.changed)
			}
		})
		// One row for where the accent comes from: a color of ours, the
		// desktop's, the cover's or one of the listener's own, a swatch
		// each, the one chosen ringed.
		k.row("主题色", "窗口和侧栏的底色、按钮与高亮都跟着它；也可以"+onSystem("跟随", "主题色")+"、当前歌曲的封面，或自己调一个颜色", func() {
			dark := c.Theme().Dark
			base := paletteFor(c.Theme())
			cover := s.AccentCover
			ui.Row(c.Key("accents")).Gap(2).AlignItems(ui.Center).Children(func() {
				for _, ac := range accentColors {
					fill := base.accent
					if ac.hex != "" {
						fill = accentFor(ui.Hex(ac.hex), dark)
					}
					if a.accentSwatch(c.Key("accent-"+ac.id), ink, "主题色："+ac.label, !cover && s.Accent == ac.hex, func(b ui.Element) { b.Background(fill) }) {
						s.Accent, s.AccentCover = ac.hex, false
						a.changed()
					}
				}
				ui.Box(c.Key("accent-rule")).Size(1, 16).Margin(0, 6).Background(ink.line)
				if a.sysAccent != "" || s.Accent == accentSystem {
					sys := base.accent
					if a.sysAccent != "" {
						sys = accentFor(ui.Hex(a.sysAccent), dark)
					}
					if a.accentSwatch(c.Key("accent-system"), ink, onSystem("跟随", "主题色"), !cover && s.Accent == accentSystem, func(b ui.Element) {
						b.Background(sys).Center().Children(func() { ui.Icon(c, iconMonitor).Size(11, 11).TextColor(white) })
					}) {
						s.Accent, s.AccentCover = accentSystem, false
						a.changed()
					}
				}
				art := ""
				if tr := a.pl.Current(); tr != nil {
					art = tr.Album.ImageURL
				}
				if a.accentSwatch(c.Key("accent-cover"), ink, "跟随当前歌曲的封面", cover, func(b ui.Element) {
					if art == "" {
						b.Background(ink.hover).Center().Children(func() { ui.Icon(c, iconDisc).Size(12, 12).TextColor(ink.muted) })
						return
					}
					b.Children(func() { a.coverFill(c, art, 60, 11) })
				}) {
					s.AccentCover = !cover
					a.changed()
				}
				own := s.Accent != "" && s.Accent != accentSystem
				for _, ac := range accentColors {
					if ac.hex == s.Accent {
						own = false
					}
				}
				var at ui.Rect
				if a.accentSwatch(c.Key("accent-custom"), ink, "自定义主题色", !cover && own, func(b ui.Element) {
					at = b.Bounds()
					b.Draw(func(pt *ui.Painter, r ui.Rect) { colorWheel(pt, r) })
				}) {
					a.growFromRect("accent", at, at.H/2) // the picker flies out of the wheel
					draft := base.accent
					if hex := a.chosenAccent(); hex != "" {
						draft = ui.Hex(hex)
					}
					a.settingsView.accentDraft = accentPick{open: true, color: draft}
					a.redraw()
				}
			})
		})
		// The app's icon as it runs: a preview of each, the one chosen
		// ringed. The listener's own asks for a picture, and for another
		// once it is the one chosen.
		where := "任务栏"
		if runtime.GOOS == "darwin" {
			where = "程序坞"
		}
		k.row("应用图标", "Cloudy 开着时"+where+"里的图标，跟着浅色、深色换配色；桌面和开始菜单里的快捷方式不变", func() {
			dark := c.Theme().Dark
			ui.Row(c.Key("icons")).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, l := range iconLooks {
					on := s.IconLook == l.id
					var bmp *ui.Bitmap
					label := "应用图标：" + l.label
					tip := label
					if l.id == "custom" {
						_, bmp = readCustomIcon(a.customIconAt)
						switch {
						case bmp == nil:
							label = "选一张图片做应用图标"
						case on:
							label = "换一张图片做应用图标"
						}
						tip = label + "\n" + customIconTip
					} else {
						bmp = brandBitmap(l.id, dark)
					}
					if a.iconSwatch(c.Key("icon-"+l.id), ink, label, tip, on, bmp) {
						if l.id == "custom" && (bmp == nil || on) {
							a.pickCustomIcon()
							continue
						}
						s.IconLook = l.id
						a.changed()
					}
				}
			})
		})
	})
}

// accentSwatch is a swatch of the accent row: a round of 22, filled by
// fill, ringed 3 out while it is chosen and lifting a little under the
// pointer. It reports a click.
func (a *app) accentSwatch(c *ui.Context, ink paneInk, label string, on bool, fill func(dot ui.Element)) bool {
	// The ring is the swatch's outline, 2 wide, leaving 2 between it and
	// the round: both laid out in the swatch and moved by its pose, so
	// they stay on one center at any scale.
	const box, dot = 30, 22
	b := ui.ButtonBase(c).Size(box, box).Radius(999).Center().FocusRing(false).Label(label).Tooltip(label)
	ring := b.AnimateTo("ring", b2f(on), motionHover)
	pose := ui.Pose{}
	if b.Hovered() && !on {
		pose.Scale = 1.08
	}
	b.AnimatePose(a.pressedLift(b, pose), motionHover)
	b.Children(func() {
		if ring > 0.01 {
			ui.Box(c.Key("ring")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(999).Border(2, ink.text.Alpha(ring)).PassThrough()
		}
		d := ui.Box(c.Key("dot")).Size(dot, dot).Radius(999).Border(0.5, ink.line)
		fill(d)
	})
	return b.Clicked()
}

// iconSwatch is a preview of an app icon: the icon at 26, ringed while it
// is chosen and lifting a little under the pointer, or a plus where there
// is no picture yet. It reports a click.
func (a *app) iconSwatch(c *ui.Context, ink paneInk, label, tip string, on bool, bmp *ui.Bitmap) bool {
	const box, icon = 34, 26
	b := ui.ButtonBase(c).Size(box, box).Radius(8).Center().FocusRing(false).Label(label).Tooltip(tip)
	ring := b.AnimateTo("ring", b2f(on), motionHover)
	pose := ui.Pose{}
	if b.Hovered() && !on {
		pose.Scale = 1.08
	}
	b.AnimatePose(a.pressedLift(b, pose), motionHover)
	b.Children(func() {
		if ring > 0.01 {
			ui.Box(c.Key("ring")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(8).Border(2, ink.text.Alpha(ring)).PassThrough()
		}
		if bmp == nil {
			ui.Box(c.Key("none")).Size(icon-2, icon-2).Radius(8).Background(ink.hover).Center().Children(func() {
				ui.Icon(c, iconPlus).Size(12, 12).TextColor(ink.muted)
			})
			return
		}
		ui.Image(c.Key("icon"), bmp).Size(icon, icon).Fit(ui.Contain)
	})
	return b.Clicked()
}

func (a *app) settingsStoragePage(k *settingsKit) {
	s := &a.settings
	a.storagePreviewGroup(k)
	k.group("下载", func() {
		a.pathChips(k)
		if accountExtensions().Download != nil || (nativeQQRef != nil && nativeQQRef() != nil) {
			k.row("下载音质", "可以和播放音质不同；无损、Hi-Res 与超清母带占用的空间大得多", func() {
				labels := make([]string, len(downloadLevels))
				chosen := downloadLevels[0].label
				for i, d := range downloadLevels {
					labels[i] = d.label
					if d.level == s.DownloadQuality {
						chosen = d.label
					}
				}
				k.choose("download-quality", "下载音质", chosen, labels, func(i int) {
					s.DownloadQuality = downloadLevels[i].level
					a.changed()
				})
			})
		}
		folder := a.downloadFolder()
		k.row("存放位置", "下载文件夹："+folder+"\n歌名、歌手、封面和歌词会写进 MP3 和 FLAC；歌词另存一份同名的 .lrc", func() {
			k.menu("download-folder", "下载文件夹", shortPath(folder), []string{"在资源管理器中打开", "更改位置…"}, func(i int) {
				if i == 0 {
					a.openDownloadFolder()
				} else {
					a.pickDownloadFolder()
				}
			})
		})
		a.downloadLayoutRows(k)
	})
	k.group("本地音乐", func() {
		for _, dir := range s.LocalFolders {
			k.row(filepath.Base(dir), dir, func() {
				k.menu("local-"+dir, filepath.Base(dir), shortPath(dir), []string{"在资源管理器中打开", "从本地音乐移除"}, func(i int) {
					if i == 0 {
						mygo.Shell.OpenPath(dir)
					} else {
						a.removeLibraryFolder(dir)
					}
				})
			})
		}
		k.addRow("local-add", "添加文件夹", a.pickLibraryFolder)
		k.row("优先播放本地同名歌曲", "在线歌曲和本地音乐、下载文件夹里的文件歌名、歌手相同且时长相差 2 秒以内时，直接播放本地文件", func() {
			k.toggle("prefer-local", "优先播放本地同名歌曲", &s.PreferLocal, false, a.noteLocalFiles)
		})
		if canRegisterOpenWith {
			if a.openWithOn == nil {
				on := openWithRegistered()
				a.openWithOn = &on
			}
			k.row("用 Cloudy 打开音乐文件", "加入 MP3、FLAC 的「打开方式」；要设为默认播放器，请在系统的默认应用设置里选择 Cloudy", func() {
				value, first := "未加入", "加入打开方式"
				if *a.openWithOn {
					value, first = "已加入", "从打开方式移除"
				}
				k.menu("open-with", "用 Cloudy 打开音乐文件", value, []string{first, "系统默认应用设置"}, func(i int) {
					switch {
					case i == 1:
						mygo.Shell.OpenExternal("ms-settings:defaultapps")
						return
					case *a.openWithOn:
						if err := unregisterOpenWith(); err != nil {
							a.toast = "移除失败：" + err.Error()
						} else {
							a.toast = "已移除；如果 Cloudy 是默认播放器，请在系统的默认应用设置里换一个"
						}
					default:
						if err := registerOpenWith(); err != nil {
							a.toast = "添加失败：" + err.Error()
						} else {
							a.toast = "已添加：在音乐文件上右键「打开方式」就能选择 Cloudy"
						}
					}
					on := openWithRegistered()
					a.openWithOn = &on
				})
			})
		}
	})
	k.group("缓存", func() {
		k.cacheMeter("song-cache", "歌曲", a.cacheUsed, s.CacheMB, k.a.pal.accent, a.clearCache)
		if a.art.disk != nil {
			k.cacheMeter("other-cache", "图片", a.otherUsed, s.OtherCacheMB, k.ink.muted, a.clearOtherCache)
		}
		k.row("歌曲缓存上限", "听过的歌保存在本机，再听不用等也不耗流量；满了先删最久没听的，下载的歌不算在里面", func() {
			labels := make([]string, len(cacheLimits))
			chosen := cacheLimits[2].label
			for i, l := range cacheLimits {
				labels[i] = l.label
				if l.mb == s.CacheMB {
					chosen = l.label
				}
			}
			k.choose("cache", "歌曲缓存上限", chosen, labels, func(i int) {
				s.CacheMB = cacheLimits[i].mb
				a.changed()
				a.applyCacheLimit()
			})
		})
		if a.art.disk != nil {
			k.row("图片缓存上限", "专辑封面、头像等图片保存在本机，翻页和下次启动时不用重新下载", func() {
				labels := make([]string, len(otherCacheLimits))
				chosen := otherCacheLimits[2].label
				for i, l := range otherCacheLimits {
					labels[i] = l.label
					if l.mb == s.OtherCacheMB {
						chosen = l.label
					}
				}
				k.choose("other-cache", "图片缓存上限", chosen, labels, func(i int) {
					s.OtherCacheMB = otherCacheLimits[i].mb
					a.changed()
					a.applyOtherCacheLimit()
				})
			})
		}
		where := songCacheDir(s.CacheFolder)
		k.row("存放位置", "缓存文件夹："+where+"；换位置时原来的缓存会被清除", func() {
			actions := []string{"在资源管理器中打开", "更改位置…"}
			if s.CacheFolder != "" {
				actions = append(actions, "恢复默认位置")
			}
			k.menu("cache-folder", "缓存文件夹", shortPath(where), actions, func(i int) {
				switch i {
				case 0:
					a.openCacheFolder()
				case 1:
					a.pickCacheFolder()
				case 2:
					a.setCacheFolder("")
				}
			})
		})
	})
}

// shortPath is a folder as a row's value says it: its last two names, the
// whole of it in the row's tooltip and its menu.
func shortPath(dir string) string {
	var parts []string
	for _, p := range strings.FieldsFunc(filepath.Clean(dir), func(r rune) bool { return r == '\\' || r == '/' }) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if n := len(parts); n > 2 {
		parts = parts[n-2:]
	}
	return strings.Join(parts, " › ")
}

// cacheMeter is a cache's row: how much of its room it takes, lit as the
// segments of a level meter, what that comes to, and 清除, which asks again.
func (k *settingsKit) cacheMeter(key, label string, used int64, limitMB int, lit ui.Color, clear func()) {
	if !k.match(label+"缓存", "已用", "清除") {
		return
	}
	if k.probe {
		k.hits++
		return
	}
	c, ink := k.c, k.ink
	first := k.rows == 0
	k.rows++
	line := ink.line.Alpha(0.75)
	limitWords := "无限"
	if limitMB != cacheUnlimited {
		limitWords = cacheAmount(cacheLimitBytes(limitMB))
	}
	words := cacheAmount(used) + " / " + limitWords
	switch {
	case used < 0:
		words = "正在计算…"
	case limitMB == 0:
		words = cacheAmount(used) + "，已关闭"
	}
	ui.Row(c.Key(key)).Padding(4, 12, 4, 16).Gap(16).MinHeight(52).AlignItems(ui.Center).
		Draw(func(p *ui.Painter, b ui.Rect) {
			if !first {
				p.Fill(ui.Rect{X: b.X + 16, Y: b.Y, W: b.W - 16, H: 1}, line, 0)
			}
		}).
		Children(func() {
			ui.Text(c, label).FontSize(14).Width(44).Shrink(0)
			ui.Box(c.Key("meter")).Grow(1).Shrink(1).MinWidth(96).Height(14).Label(label + "缓存 " + words).
				Draw(func(p *ui.Painter, r ui.Rect) {
					const n, gap = 48, 2
					w := (r.W - gap*(n-1)) / n
					on := 0
					if used > 0 && limitMB > 0 {
						on = int(math.Ceil(float64(used) / float64(cacheLimitBytes(limitMB)) * n))
						on = max(1, min(on, n))
					}
					for i := range n {
						col := ink.press
						if i < on {
							col = lit
						}
						p.Fill(ui.Rect{X: r.X + float32(i)*(w+gap), Y: r.Y, W: w, H: r.H}, col, w/2)
					}
				})
			// As wide in each row, for the meters to be as long.
			ui.Row(c).Width(128).Shrink(0).Justify(ui.End).Children(func() {
				ui.Text(c, words).FontSize(13).FontFeatures("tnum").TextColor(ink.muted).SingleLine()
			})
			k.confirm(key+"-clear", "清除", used <= 0, clear)
		})
}

// cacheAmount says n bytes as the cache rows do: 76 MB, 1.2 GB, 2 GB.
func cacheAmount(n int64) string {
	if n >= 1<<30 {
		if g := float64(n) / (1 << 30); g == math.Trunc(g) {
			return fmt.Sprintf("%d GB", int(g))
		} else {
			return fmt.Sprintf("%.1f GB", g)
		}
	}
	return fmt.Sprintf("%d MB", max(n, 0)>>20)
}

func (a *app) settingsSystemPage(k *settingsKit) {
	s := &a.settings
	a.shortcutsGroup(k)
	k.group("启动", func() {
		login := a.openAtLogin()
		k.row("开机时启动", onSystem("登录", "后自动打开 Cloudy"), func() {
			on := login
			if settingSwitch(k.c.Key("open-at-login"), &on).Label("开机时启动").Changed() {
				a.setOpenAtLogin(on)
			}
		})
		k.sub("隐藏到托盘", "开机自动打开时不弹出窗口，从托盘图标打开", login, func() {
			k.toggle("start-hidden", "开机启动时隐藏到托盘", &s.StartHidden, false, nil)
		})
	})
	k.group("窗口", func() {
		if runtime.GOOS == "darwin" {
			k.row("在程序坞（Dock）中显示", "关掉后只留顶部菜单栏图标：窗口开着也不在程序坞和 Command-Tab 里，也没有 Cloudy 的菜单栏（⌘Q 不可用），从菜单栏图标打开窗口或退出", func() {
				showInDock := s.AppIcon != "menubar"
				k.toggle("show-in-dock", "在程序坞（Dock）中显示", &showInDock, false, func() {
					s.AppIcon = "menubar"
					if showInDock {
						s.AppIcon = "dock-and-menubar"
					}
					a.applyTray()
					a.syncDock()
				})
			})
		}
		k.row("点击关闭按钮时", "隐藏到托盘时音乐继续播放，从托盘图标打开", func() {
			i := int(b2f(s.CloseQuits))
			if k.pick("close-action", "点击关闭按钮时", &i, "隐藏到托盘", "退出") {
				s.CloseQuits = i == 1
				a.changed()
			}
		})
		winW, winH := k.c.Size()
		pw, ph := a.settingsPanelSize(winW, winH)
		k.row("设置面板尺寸", "也可直接拖动设置窗口右边缘、下边缘或右下角调整（双击重置）", func() {
			ui.Row(k.c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(k.c, fmt.Sprintf("%d × %d", int(pw), int(ph))).FontSize(12.5).FontFeatures("tnum").TextColor(k.ink.muted)
				if k.button("settings-w-dec", "宽-", nil, false, false).Clicked() {
					s.SettingsWidth = max(680, int(pw)-80)
					a.changed()
				}
				if k.button("settings-w-inc", "宽+", nil, false, false).Clicked() {
					s.SettingsWidth = int(min(winW-24, pw+80))
					a.changed()
				}
				if k.button("settings-h-dec", "高-", nil, false, false).Clicked() {
					s.SettingsHeight = max(460, int(ph)-60)
					a.changed()
				}
				if k.button("settings-h-inc", "高+", nil, false, false).Clicked() {
					s.SettingsHeight = int(min(winH-24, ph+60))
					a.changed()
				}
				if (s.SettingsWidth > 0 || s.SettingsHeight > 0) && k.button("settings-size-reset", "重置", nil, false, false).Clicked() {
					s.SettingsWidth = 0
					s.SettingsHeight = 0
					a.changed()
				}
			})
		})
		k.row("迷你窗口", "用一个置顶的小窗口代替主窗口；托盘菜单里也能打开", func() {
			if k.button("mini", "打开", nil, false, false).Clicked() {
				a.settingsView.open = false
				a.showMini()
			}
		})
		k.row("重置窗口位置", "桌面歌词和迷你窗口回到主屏幕的默认位置，找不到它们时用", func() {
			if k.button("reset-spots", "重置", nil, false, false).Clicked() {
				a.resetFloatSpots()
				a.say("reset-spots", "桌面歌词和迷你窗口已回到默认位置")
			}
		})
	})
	// Only on macOS, the one with a notch player (#375): its greeting turns
	// it on, and here it is turned off.
	if a.notch != nil {
		k.group("刘海播放器", func() {
			k.row("显示刘海播放器", "像灵动岛一样，指针在屏幕顶部的刘海处停一下，展开迷你播放器", func() {
				k.toggle("notch", "显示刘海播放器", &s.Notch, false, nil)
			})
			k.sub("播放时显示封面和波形", "显示在刘海两侧，可能遮挡刘海旁的菜单栏图标", s.Notch, func() {
				k.toggle("notch-activity", "播放时显示封面和波形", &s.NotchActivity, false, nil)
			})
			k.sub("在没有刘海的屏幕上常驻", "关闭时，把指针推到屏幕顶部中央才会出现，不遮挡菜单栏", s.Notch, func() {
				k.toggle("notch-virtual", "在没有刘海的屏幕上常驻", &s.NotchVirtual, false, nil)
			})
		})
	}
	k.group("任务栏与系统媒体", func() {
		k.row("任务栏播放进度", "在任务栏图标上显示当前歌曲播放到哪里，暂停时显示为黄色", func() {
			k.toggle("taskbar-progress", "任务栏播放进度", &s.TaskbarProgress, false, a.syncProgress)
		})
		choices := []string{"标准", "高清", "原图"}
		sizes := []int{600, 1080, -1}
		chosen := choices[0]
		for i, n := range sizes {
			if s.MediaCover == n {
				chosen = choices[i]
			}
		}
		k.row("系统媒体封面", "系统媒体控件和读取它的壁纸、小组件拿到的封面：标准 600 像素，高清 1080 像素；原图最清晰，但每首歌要多下载几 MB", func() {
			k.choose("media-cover", "系统媒体封面清晰度", chosen, choices, func(i int) {
				s.MediaCover = sizes[i]
				a.changed()
				a.useMediaCover(true)
			})
		})
	})
	k.group("网络代理", func() {
		proxyLabels := []string{"跟随系统", "直连（不使用代理）", "自定义代理"}
		proxyModes := []string{netproxy.ModeSystem, netproxy.ModeDirect, netproxy.ModeCustom}
		curMode := netproxy.NormalizeMode(s.ProxyMode)
		chosenProxy := proxyLabels[0]
		for i, pm := range proxyModes {
			if curMode == pm {
				chosenProxy = proxyLabels[i]
			}
		}
		k.row("代理模式", "统一作用于播放器、插件网络、图床与更新检查", func() {
			k.choose("proxy-mode", "代理模式", chosenProxy, proxyLabels, func(i int) {
				s.ProxyMode = proxyModes[i]
				a.v12UI.proxyErr = ""
				if s.ProxyMode != netproxy.ModeCustom {
					_ = netproxy.Apply(s.ProxyMode, s.ProxyURL)
				} else if a.v12UI.proxyURLDraft == "" {
					a.v12UI.proxyURLDraft = s.ProxyURL
				}
				a.changed()
			})
		})
		k.sub("自定义代理地址", a.v12UI.proxyErr, curMode == netproxy.ModeCustom, func() {
			ui.Row(k.c).Gap(6).AlignItems(ui.Center).Children(func() {
				if a.v12UI.proxyURLDraft == "" && s.ProxyURL != "" {
					a.v12UI.proxyURLDraft = s.ProxyURL
				}
				in := ui.TextInput(k.c.Key("proxy-url"), &a.v12UI.proxyURLDraft).
					Placeholder("http://127.0.0.1:7890 或 socks5://127.0.0.1:7890").
					Label("代理地址").FontSize(12.5).Width(220)
				applyProxy := func() {
					if err := netproxy.Apply(netproxy.ModeCustom, a.v12UI.proxyURLDraft); err != nil {
						a.v12UI.proxyErr = err.Error()
						a.redraw()
						return
					}
					a.v12UI.proxyErr = ""
					s.ProxyMode = netproxy.ModeCustom
					s.ProxyURL = strings.TrimSpace(a.v12UI.proxyURLDraft)
					a.changed()
					a.say("proxy", "代理设置已生效")
				}
				if in.Submitted() {
					applyProxy()
				}
				if k.button("proxy-apply", "应用", nil, false, false).Clicked() {
					applyProxy()
				}
			})
		})
		k.row("启用 IPv6", "默认关闭，仅使用 IPv4 连接，避免无公网 IPv6 网络下出现超时或双栈卡顿", func() {
			k.toggle("enable-ipv6", "启用 IPv6", &s.EnableIPv6, false, func() {
				netproxy.SetIPv6(s.EnableIPv6)
				a.changed()
			})
		})
	})
}

func (a *app) settingsAboutPage(k *settingsKit) {
	s := &a.settings
	k.group("", func() {
		k.block("软件信息 版本 当前版本 检查更新 源码 上游 原项目 开源 Cloudy Multi ysq-06 "+appMultiVersion+" "+mygo.App.Version(), func() { a.aboutCard(k) })
	})
	k.group("支持作者", func() {
		k.block(supportWords, func() { a.supportCard(k) })
	})
	a.talkGroup(k)
	if a.updates {
		k.group("更新", func() {
			// When it last looked is the row's value; what it does, its
			// tooltip.
			checks := settingRow{label: "提醒新版本", desc: "每天检查一次是否有新版本"}
			if s.UpdateChecked > 0 {
				checks = settingRow{label: "提醒新版本", desc: "上次检查：" + commentTime(time.Unix(s.UpdateChecked, 0), time.Now()), keep: true, tip: "每天检查一次是否有新版本"}
			}
			k.rowOf(checks, func() {
				k.toggle("update-checks", "提醒新版本", &s.UpdateChecks, false, nil)
			})
			// Installing in the background goes with the checks,
			// which find what it installs.
			k.sub("自动安装更新", "后台发现新版本时直接装好，下次打开软件时生效；手动检查仍会先问你", s.UpdateChecks, func() {
				k.toggle("update-downloads", "自动安装更新", &s.UpdateInstall, false, nil)
			})
			a.channelRow(k)
			k.row("更新公告", "这一版的更新内容", func() {
				if k.button("whats-new", "查看", nil, false, false).Clicked() {
					a.openWhatsNew()
				}
			})
			k.row("下载源", "自动：先连 GitHub，连不上再换镜像源；也可以固定用其中一个。无论从哪里下载，都会校验签名", func() {
				sources := updateSources()
				labels := make([]string, len(sources))
				chosen := sources[0].label
				for i, src := range sources {
					labels[i] = src.label
					if src.source == s.UpdateSource {
						chosen = src.label
					}
				}
				k.choose("update-source", "下载源", chosen, labels, func(i int) {
					s.UpdateSource = sources[i].source
					a.applyUpdateSource()
					a.changed()
				})
			})
		})
	}
}

// settingSlider is a slider of a setting, from 0 to 1, with how far it is
// said beside it. It keeps the settings as the pointer lets go, rather than
// at each step of a drag.
func (a *app) settingSlider(c *ui.Context, label string, v *float64, on bool, ink paneInk) {
	a.settingSliderWidth(c, label, v, on, ink, 200)
}

func (a *app) settingSliderWidth(c *ui.Context, label string, v *float64, on bool, ink paneInk, width float32) {
	opacity := float32(1)
	if !on {
		opacity = 0.4
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Opacity(opacity).Children(func() {
		s := ui.SliderBase(c.Key("slider"), v, 0, 1).Width(width).Height(22).Step(0.01).FocusRing(false).Label(label).Disabled(!on).Cursor(ui.CursorPointer)
		if s.Changed() {
			a.settingsView.dirty = true
			a.redraw()
		}
		held := s.Pressed()
		if a.settingsView.dirty && !held {
			a.settingsView.dirty = false
			a.settings.save()
		}
		thick := float32(4)
		if s.Hovered() || held {
			thick = 5
		}
		thick = s.AnimateTo("thick", thick, ui.Snappy)
		at, accent := float32(*v), a.pal.accent
		s.Draw(func(p *ui.Painter, r ui.Rect) {
			y := r.Y + (r.H-thick)/2
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: thick}, ink.press, thick/2)
			p.Fill(ui.Rect{X: r.X, Y: y, W: max(thick, r.W*at), H: thick}, accent, thick/2)
			const knob = 18
			k := ui.Rect{X: r.X + (r.W-knob)*at, Y: r.Y + (r.H-knob)/2, W: knob, H: knob}
			p.Shadow(k, knob/2, 0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.3))
			p.Fill(k, white, knob/2)
		})
		ui.Text(c, fmt.Sprintf("%d%%", int(*v*100+0.5))).FontSize(12).FontFeatures("tnum").TextColor(ink.muted).Width(36).TextAlign(ui.End)
	})
}

// searching reports whether the settings show what a search found.
func (v *settingsView) searching() bool { return strings.TrimSpace(v.query) != "" }

// qualityFor is the level to stream source's songs at: the account
// source's as 播放音质 says, another's as its own row says, or the middle
// of the levels it offers until the listener picks one.
func normalizeSourceQualityID(source, q string) string {
	q = strings.TrimSpace(q)
	if q == qualityBest {
		return qualityBest
	}
	if source == "qq" {
		if tier, ok := knownQualityTier(q); ok {
			return tier
		}
	}
	return q
}

// rawQualityPrefFor returns the listener's saved quality preference for source
// (preserving "best" so menus and dropdowns can show 可用最高音质 as selected).
func (a *app) rawQualityPrefFor(source string) string {
	if source == accountSource || source == music.Local || source == "" {
		return a.settings.Quality
	}
	if q := strings.TrimSpace(a.settings.SourceQuality[source]); q != "" {
		return normalizeSourceQualityID(source, q)
	}
	if source == "qq" {
		if q := strings.TrimSpace(a.settings.QQQuality); q != "" {
			return normalizeSourceQualityID("qq", q)
		}
	}
	src, err := sources.Of(music.Ref{Source: source})
	if err != nil {
		return ""
	}
	qs := src.Info().Qualities
	if len(qs) == 0 {
		return ""
	}
	return qs[len(qs)/2].ID
}

func (a *app) qualityFor(source string) string {
	q := a.rawQualityPrefFor(source)
	if q == qualityBest {
		return "jymaster"
	}
	return q
}

// sourceQualityRow is the level of another source's songs, from the levels
// its plugin names.
func (a *app) sourceQualityRow(k *settingsKit, info music.Info) {
	s := &a.settings
	labels := make([]string, len(info.Qualities))
	now, chosen := a.qualityFor(info.ID), ""
	for i, q := range info.Qualities {
		labels[i] = q.Label
		if q.ID == now {
			chosen = q.Label
		}
	}
	k.row(info.Name+"音质", "来自"+info.Name+"的歌按这个音质播放，选项由插件提供", func() {
		k.choose("quality-"+info.ID, info.Name+"音质", chosen, labels, func(i int) {
			if s.SourceQuality == nil {
				s.SourceQuality = map[string]string{}
			}
			s.SourceQuality[info.ID] = info.Qualities[i].ID
			a.changed()
			if t := a.pl.Current(); t != nil && t.Source == info.ID {
				a.pl.Requality()
			}
		})
	})
}
