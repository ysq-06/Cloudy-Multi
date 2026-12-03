package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
)

const sidePlaylistGap = 4

type mineSidebar struct {
	expanded   *bool // nil follows the sidebar setting
	revealMore bool  // keep the footer in view when it moves up on collapse
	drag       int64 // playlist ID, 0 when idle
	released   bool
}

// orderedMine keeps the sidebar's local order independent of the main page.
func (a *app) orderedMine(lists []netease.Playlist) []netease.Playlist {
	if a.profile == nil {
		return lists
	}
	if a.settings.SidebarRecent {
		return a.recentMine(lists)
	}
	order := a.settings.SidebarPlaylistOrder[a.profile.UserID]
	if len(order) == 0 {
		return lists
	}
	byID := make(map[int64]netease.Playlist, len(lists))
	out := make([]netease.Playlist, 0, len(lists))
	for _, pl := range lists {
		if pl.SpecialType == 5 {
			out = append(out, pl)
		} else {
			byID[pl.ID] = pl
		}
	}
	for _, id := range order {
		if pl, ok := byID[id]; ok {
			out = append(out, pl)
			delete(byID, id)
		}
	}
	for _, pl := range lists {
		if _, ok := byID[pl.ID]; ok {
			out = append(out, pl)
		}
	}
	return out
}

func (a *app) minePlaylistRows(c *ui.Context, rows ui.Element, lists []netease.Playlist) {
	lists = a.orderedMine(lists)
	expanded := a.settings.SidebarAll
	if a.mineSidebar.expanded != nil {
		expanded = *a.mineSidebar.expanded
	}
	shown := len(lists)
	if !expanded {
		shown = min(shown, sidebarShown)
	}
	first := 0
	for first < shown && lists[first].SpecialType == 5 {
		first++
	}
	for i := range shown {
		sortable := a.profile != nil && shown-first > 1 && lists[i].SpecialType != 5 && !a.settings.SidebarRecent
		a.playlistRow(c, &lists[i], true, sortable)
	}
	if len(lists) > sidebarShown {
		a.minePlaylistFooter(c, len(lists), expanded)
	}
	a.finishMinePlaylistDrag(c, rows, lists, first, shown)
}

func (a *app) minePlaylistFooter(c *ui.Context, total int, expanded bool) {
	width, _ := c.Size()
	sideWidth := a.sideWidth(width)
	all := fmt.Sprintf("查看全部 %d 个", total)
	more := fmt.Sprintf("向下展开 %d 个", total)
	allWords, moreWords := all, more
	if sideWidth < 216 {
		allWords, moreWords = fmt.Sprintf("查看全部%d个", total), fmt.Sprintf("向下展开%d个", total)
	}
	forward, arrow := iconForward, iconDown
	if expanded {
		more, moreWords, arrow = "收起", "收起", iconUp
	}
	if sideWidth < 244 {
		forward, arrow = nil, nil
	}
	actions := ui.Row(c.Key("mine-actions"))
	if a.mineSidebar.revealMore {
		actions.ScrollIntoView()
		a.mineSidebar.revealMore = false
	}
	actions.Children(func() {
		if a.sideMoreButton(c, "more", all, allWords, forward).WidthPercent(50).PaddingX(6).Gap(4).Tooltip(all).Clicked() {
			a.openMine(mineMade)
		}
		toggle := a.sideMoreButton(c, "expand", more, moreWords, arrow).WidthPercent(50).PaddingX(6).Gap(4).
			Role(ui.RoleDisclosure).Expanded(expanded).Tooltip(more)
		if toggle.Clicked() {
			a.mineSidebar.expanded = new(!expanded)
			a.mineSidebar.revealMore = expanded
			a.mineSidebar.drag = 0
		}
		ui.Box(c.Key("divider")).Absolute().LeftPercent(50).Top(8).Bottom(8).Width(1).
			Background(a.pal.hairline).PassThrough()
	})
}

func (a *app) minePlaylistGrip(c *ui.Context, pl *netease.Playlist, button ui.Element) {
	drag := &a.mineSidebar
	grip := ui.Box(c.Key("grip")).Absolute().Right(2).Top(0).Bottom(0).Width(24).
		Label("拖动排序 " + pl.Name).Cursor(ui.CursorGrab)
	dx, dy, pressed := grip.Dragged()
	if pressed && (dx != 0 || dy != 0) {
		drag.drag = pl.ID
	}
	active := drag.drag == pl.ID
	if active {
		_, _, drag.released = grip.DragEnded()
		if !pressed && !drag.released {
			drag.drag = 0
			return
		}
		grip.Cursor(ui.CursorGrabbing)
	}
	if active || button.Hovered() || grip.Hovered() {
		grip.Draw(func(p *ui.Painter, r ui.Rect) {
			for x := range 2 {
				for y := range 3 {
					p.Fill(ui.Rect{X: r.X + r.W/2 - 4 + float32(x)*5, Y: r.Y + r.H/2 - 6 + float32(y)*5, W: 2.5, H: 2.5}, a.pal.muted, 1.25)
				}
			}
		})
	}
}

func (a *app) finishMinePlaylistDrag(c *ui.Context, rows ui.Element, lists []netease.Playlist, first, shown int) {
	drag := &a.mineSidebar
	if drag.drag == 0 {
		return
	}
	from := slices.IndexFunc(lists[:shown], func(pl netease.Playlist) bool { return pl.ID == drag.drag })
	if a.profile == nil || from < first || shown-first < 2 {
		drag.drag, drag.released = 0, false
		return
	}
	x, y, _ := rows.PointerPosition()
	box, view := rows.Bounds(), a.navScroll.Bounds(c)
	step := a.side().row + sidePlaylistGap
	to := max(first, min(shown-1, int((y+sidePlaylistGap/2)/step)))
	pointerY := box.Y + y
	inside := box.X+x >= view.X && box.X+x < view.X+view.W && pointerY >= view.Y && pointerY < view.Y+view.H
	if drag.released {
		drag.drag, drag.released = 0, false
		if inside && from != to {
			a.keepMinePlaylistOrder(lists, from, to)
		}
		return
	}
	if from != to {
		boundary := to
		if to > from {
			boundary++
		}
		ui.Box(c.Key("playlist-drop")).Absolute().Top(float32(boundary)*step - 3).
			Left(8).Right(8).Height(2).Radius(999).Background(a.pal.accent).PassThrough()
	}
	// Continue scrolling while the pointer stays against an edge, stopping
	// once the start or end of this playlist group can be reached.
	const edge = 32
	if view.H <= 2*edge || box.X+x < view.X || box.X+x >= view.X+view.W {
		return
	}
	yScroll := a.navScroll.Y
	lo := min(yScroll, max(0, yScroll+box.Y-view.Y-edge))
	hi := max(yScroll, min(a.navScroll.MaxY, yScroll+box.Y+float32(shown)*step-view.Y-view.H+edge))
	switch {
	case pointerY < view.Y+edge:
		a.navScroll.Y = max(lo, yScroll-min(16, (view.Y+edge-pointerY)/2))
	case pointerY > view.Y+view.H-edge:
		a.navScroll.Y = min(hi, yScroll+min(16, (pointerY-(view.Y+view.H-edge))/2))
	}
	if a.navScroll.Y != yScroll {
		c.After(16 * time.Millisecond)
	}
}

func (a *app) keepMinePlaylistOrder(lists []netease.Playlist, from, to int) {
	order := make([]int64, len(lists))
	for i, pl := range lists {
		order[i] = pl.ID
	}
	id := order[from]
	order = slices.Insert(slices.Delete(order, from, from+1), to, id)
	if a.settings.SidebarPlaylistOrder == nil {
		a.settings.SidebarPlaylistOrder = make(map[int64][]int64)
	}
	a.settings.SidebarPlaylistOrder[a.profile.UserID] = order
	if a.settings.save() != nil {
		a.say("sidebar-playlist-order", "未能保存侧栏歌单顺序")
	}
}

// recentMine is lists by when each was last played on this computer, the
// latest first (#195): the one the queue plays now, then those left, as
// where each was left says (resume.go); those never played after, in their
// own order. 我喜欢的音乐 stays at the top.
func (a *app) recentMine(lists []netease.Playlist) []netease.Playlist {
	a.loadResume()
	r := &a.resume
	when := func(pl netease.Playlist) int64 {
		if pl.ID == r.from && r.from != 0 {
			return math.MaxInt64
		}
		return r.spots[pl.ID].When
	}
	out := slices.Clone(lists)
	slices.SortStableFunc(out, func(x, y netease.Playlist) int {
		if lx, ly := x.SpecialType == 5, y.SpecialType == 5; lx != ly {
			if lx {
				return -1
			}
			return 1
		}
		return cmp.Compare(when(y), when(x))
	})
	return out
}
