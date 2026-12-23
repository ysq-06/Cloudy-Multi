package app

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// The home page's sections under the calendar are the listener's to
// order, and to hide (#228): 今日为你推荐, 私人雷达, 官方榜单 and 推荐歌单.
// They are changed in the settings (首页与侧栏 → 首页 → 首页模块), as the
// sidebar's contents are. One shows at least.

// A homeSection is a section of the home page.
type homeSection struct {
	id, label string
	icon      *ui.SVG
}

// homeSections are the sections, in the order the page has them unless the
// listener chose another.
var homeSections = []homeSection{
	{id: "daily", label: "今日为你推荐", icon: iconSparkles},
	{id: "radar", label: "私人雷达", icon: iconRadar},
	{id: "charts", label: "官方榜单", icon: iconCharts},
	{id: "playlists", label: "推荐歌单", icon: iconNote},
}

// homeSectionOf returns the section of id.
func homeSectionOf(id string) (homeSection, bool) {
	for _, s := range homeSections {
		if s.id == id {
			return s, true
		}
	}
	return homeSection{}, false
}

// homeOrder returns the ids of all the sections in the order the listener
// chose, those unknown dropped and those it never knew of (added since)
// where they come by default, after the one before them.
func (s settings) homeOrder() []string {
	var out []string
	for _, id := range s.HomeOrder {
		if _, ok := homeSectionOf(id); ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for i, sec := range homeSections {
		if slices.Contains(out, sec.id) {
			continue
		}
		at := 0
		if i > 0 {
			at = slices.Index(out, homeSections[i-1].id) + 1
		}
		out = slices.Insert(out, at, sec.id)
	}
	return out
}

// homeOn reports whether the home page shows id: all show when the
// settings would hide every one.
func (s settings) homeOn(id string) bool {
	if !slices.Contains(s.HomeHidden, id) {
		return true
	}
	for _, sec := range homeSections {
		if !slices.Contains(s.HomeHidden, sec.id) {
			return false
		}
	}
	return true
}

// homeShown is how many sections the page shows.
func (s settings) homeShown() int {
	n := 0
	for _, sec := range homeSections {
		if s.homeOn(sec.id) {
			n++
		}
	}
	return n
}

// homeDefault reports whether the sections are as they were at first.
func (s settings) homeDefault() bool {
	for i, id := range s.homeOrder() {
		if id != homeSections[i].id || !s.homeOn(id) {
			return false
		}
	}
	return true
}

// setHomeShown shows id on the home page, or hides it: never the last one.
func (a *app) setHomeShown(id string, on bool) {
	s := &a.settings
	if !on && s.homeOn(id) && s.homeShown() <= 1 {
		return
	}
	s.HomeHidden = slices.DeleteFunc(slices.Clone(s.HomeHidden), func(x string) bool { return x == id })
	if !on {
		s.HomeHidden = append(s.HomeHidden, id)
	}
	a.changed()
}

// homeReorder keeps shown, the ids of the sections shown, as their order,
// those hidden where they were.
func (a *app) homeReorder(shown []string) {
	order := a.settings.homeOrder()
	k := 0
	for i, id := range order {
		if a.settings.homeOn(id) && k < len(shown) {
			order[i] = shown[k]
			k++
		}
	}
	a.settings.HomeOrder = order
	a.changed()
}

// resetHome puts the sections back as they were at first.
func (a *app) resetHome() {
	a.settings.HomeOrder, a.settings.HomeHidden = nil, nil
	a.changed()
}

// homeSummary names what the home page shows: its sections in order, and
// how many are hidden.
func (a *app) homeSummary() string {
	var shown []string
	hidden := 0
	for _, id := range a.settings.homeOrder() {
		sec, _ := homeSectionOf(id)
		if a.settings.homeOn(id) {
			shown = append(shown, sec.label)
		} else {
			hidden++
		}
	}
	text := strings.Join(shown, "、")
	if hidden > 0 {
		text += "（隐藏了 " + strconv.Itoa(hidden) + " 个）"
	}
	return text
}

// homeSettings is the sections' row in the settings, whose button opens
// the list of them under it, as the sidebar's does.
func (a *app) homeSettings(k *settingsKit) {
	c := k.c
	open := a.homeDrawer
	label := "管理"
	if open {
		label = "收起"
	}
	k.opens("home-manage", label+"首页模块", "首页模块", a.homeSummary(), open, func() { a.homeDrawer = !open })
	if k.probe {
		return
	}
	drawer(c, "home-drawer", open, func() {
		ui.Box(c).Padding(0, 20, 16, 20).Children(func() { a.homeManager(c, k.ink) })
	})
}

// homeManager is the home page's sections: those shown, in their order,
// each dragged by its row to a new place, the others making room, each
// with a button that hides it but the last; those hidden after, each with
// a button that shows it again; and, changed, a button that puts them
// back as they were. As the sidebar's (sideManager).
func (a *app) homeManager(c *ui.Context, ink paneInk) {
	s := &a.settings
	var shown, hidden []string
	for _, id := range s.homeOrder() {
		if s.homeOn(id) {
			shown = append(shown, id)
		} else {
			hidden = append(hidden, id)
		}
	}
	caption := func(words string) ui.Element {
		return ui.Text(c, words).FontSize(12).FontWeight(600).TextColor(ink.muted).Margin(10, 0, 4, 4)
	}
	words := func(sec homeSection) {
		ui.Icon(c, sec.icon).Size(16, 16).TextColor(ink.muted).Shrink(0)
		ui.Text(c, sec.label).FontSize(13.5).FontWeight(600).TextColor(ink.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
	}
	const rowH, rowGap = float32(44), float32(6)
	const step = rowH + rowGap
	d := &a.homeSort
	if d.dragging && !slices.Contains(shown, d.id) {
		d.dragging = false
	}
	from, to := -1, -1
	if d.dragging {
		from = slices.Index(shown, d.id)
		to = max(0, min(len(shown)-1, from+int(math.Round(float64(d.dy/step)))))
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
	last := len(shown) <= 1
	row := func(i int, id string) {
		sec, _ := homeSectionOf(id)
		r := ui.Row(c.Key(id)).Absolute().Top(0).Left(0).Right(0).Height(rowH).Gap(10).Padding(6, 8, 6, 8).Radius(14).
			Background(ink.hover).AlignItems(ui.Center).Label("拖动排序 " + sec.label).Cursor(ui.CursorGrab)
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
				moved := slices.Delete(slices.Clone(shown), from, from+1)
				moved = slices.Insert(moved, to, id)
				a.homeReorder(moved)
			}
			d.dragging, dragged = false, false
		}
		pose := ui.Pose{Y: float32(slot(i)) * step}
		if dragged {
			lo, hi := -float32(i)*step-6, float32(len(shown)-1-i)*step+6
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
			words(sec)
			hide := iconButton(c.Key("hide"), iconEyeOff, 16, ink.muted, "隐藏 "+sec.label).Disabled(last)
			if last {
				hide.Tooltip("至少保留一个模块").Opacity(0.35)
			}
			if hide.Clicked() {
				a.setHomeShown(id, false)
			}
		})
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			caption("显示中 · 拖动调整顺序，从上到下就是首页的顺序").Grow(1).Shrink(1).MinWidth(0)
			if !s.homeDefault() {
				reset := ui.ButtonBase(c.Key("home-reset")).Padding(4, 8).Radius(8).FocusRing(false).Label("恢复默认")
				// A text action, in the accent as the settings' are (k.button).
				fg := a.pal.accent
				if reset.Hovered() {
					fg = fg.Mix(ink.text, 0.25)
				}
				reset.Margin(10, 0, 4, 0).Children(func() {
					ui.Text(c, "恢复默认").FontSize(12).FontWeight(600).TextColor(reset.AnimateColor("fg", fg, motionHover))
				})
				if reset.Clicked() {
					a.resetHome()
				}
			}
		})
		ui.Box(c.Key("shown")).Height(float32(len(shown))*step - rowGap).Children(func() {
			for i, id := range shown {
				if !(d.dragging && d.id == id) {
					row(i, id)
				}
			}
			if from >= 0 {
				row(from, d.id)
			}
		})
		if len(hidden) > 0 {
			caption("已隐藏")
			for _, id := range hidden {
				sec, _ := homeSectionOf(id)
				ui.Row(c.Key(id)).Height(rowH).Gap(10).Padding(6, 8, 6, 8).Radius(14).Background(ink.hover).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(14, 20).Shrink(0)
					words(sec)
					if settingButton(c.Key("show"), ink, "显示", iconPlus, false, false).Label("显示 " + sec.label).Clicked() {
						a.setHomeShown(id, true)
					}
				})
			}
		}
	})
}

const (
	homeDailyAll     = "all"
	homeDailyQQ      = "qq"
	homeDailyNetease = "netease"
	homeDailyNone    = "none"
)

var homeDailyModes = []struct{ mode, label string }{
	{mode: homeDailyAll, label: "同时展示 QQ + 网易云"},
	{mode: homeDailyQQ, label: "仅 QQ 音乐"},
	{mode: homeDailyNetease, label: "仅网易云音乐"},
	{mode: homeDailyNone, label: "都不展示"},
}

func normalizeHomeDailyMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case homeDailyQQ, homeDailyNetease, homeDailyNone:
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return homeDailyAll
	}
}

func (a *app) homeDailyMode() string {
	return normalizeHomeDailyMode(a.settings.HomeDailyMode)
}

func (a *app) showNeteaseDaily() bool {
	m := a.homeDailyMode()
	return m == homeDailyAll || m == homeDailyNetease
}

func (a *app) showQQDaily() bool {
	m := a.homeDailyMode()
	return m == homeDailyAll || m == homeDailyQQ
}

// dailyRecommendedPlaylists returns the playlists shown in "今日为你推荐"
// according to HomeDailyMode, keeping radars in their dedicated section.
// The result slice is cached across frames until inputs change.
func (a *app) dailyRecommendedPlaylists() []music.Playlist {
	mode := a.homeDailyMode()
	var ncmHead, qqHead *music.Playlist
	var ncmFirst, qqFirst string
	if len(a.recPlaylists) > 0 {
		ncmHead = &a.recPlaylists[0]
		ncmFirst = a.recPlaylists[0].ID
	}
	if len(a.qqRecPlaylists) > 0 {
		qqHead = &a.qqRecPlaylists[0]
		qqFirst = a.qqRecPlaylists[0].ID
	}
	cache := &a.dailyRecCache
	if cache.mode == mode &&
		cache.ncmLen == len(a.recPlaylists) &&
		cache.qqLen == len(a.qqRecPlaylists) &&
		cache.ncmHead == ncmHead &&
		cache.qqHead == qqHead &&
		cache.ncmFirst == ncmFirst &&
		cache.qqFirst == qqFirst {
		return cache.playlists
	}
	var out []music.Playlist
	switch mode {
	case homeDailyNone:
		out = nil
	case homeDailyNetease:
		out = make([]music.Playlist, 0, len(a.recPlaylists))
		for _, pl := range a.recPlaylists {
			if !isRadar(pl.ID) {
				out = append(out, pl)
			}
		}
	case homeDailyQQ:
		out = slices.Clone(a.qqRecPlaylists)
	default:
		ncmRecs := make([]music.Playlist, 0, len(a.recPlaylists))
		for _, pl := range a.recPlaylists {
			if !isRadar(pl.ID) {
				ncmRecs = append(ncmRecs, pl)
			}
		}
		if len(a.qqRecPlaylists) == 0 {
			out = ncmRecs
		} else if len(ncmRecs) == 0 {
			out = slices.Clone(a.qqRecPlaylists)
		} else {
			out = make([]music.Playlist, 0, len(ncmRecs)+len(a.qqRecPlaylists))
			n := max(len(ncmRecs), len(a.qqRecPlaylists))
			for i := range n {
				if i < len(ncmRecs) {
					out = append(out, ncmRecs[i])
				}
				if i < len(a.qqRecPlaylists) {
					out = append(out, a.qqRecPlaylists[i])
				}
			}
		}
	}
	cache.mode = mode
	cache.ncmLen = len(a.recPlaylists)
	cache.qqLen = len(a.qqRecPlaylists)
	cache.ncmHead = ncmHead
	cache.qqHead = qqHead
	cache.ncmFirst = ncmFirst
	cache.qqFirst = qqFirst
	cache.playlists = out
	return out
}
