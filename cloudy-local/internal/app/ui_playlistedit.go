package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/songmatch"
	"netease-music-mygo/internal/source/multi"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them or taking songs out.

// These edit playlists with NetEase; tests replace them.
var (
	createPlaylist     = netease.CreatePlaylist
	renamePlaylist     = netease.RenamePlaylist
	addToPlaylist      = netease.AddToPlaylist
	removeFromPlaylist = netease.RemoveFromPlaylist
	deletePlaylist     = netease.DeletePlaylist
	savePlaylist       = netease.SubscribePlaylist
	postPlaylistEdit   = (*app).post
)

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open   bool
	name   string
	rename int64           // the playlist renamed, or 0 to make one
	qq     bool            // create a QQ Music playlist instead of NetEase
	local  bool            // create a local aggregated playlist
	add    *netease.Track  // the song to add to the playlist made, if any
	addAll []netease.Track // or the songs, as the queue's 全部加入歌单
	busy   bool            // NetEase or QQ is making the playlist
}

// deleteDialog asks whether to delete a playlist or remove songs from it.
type deleteDialog struct {
	open  bool
	id    int64
	name  string
	songs []int64
	gen   int
	busy  bool
}

// editable returns the listener's playlist id if they may edit its songs
// and name, or nil: the liked songs' are their hearts'.
func (a *app) editable(id int64) *netease.Playlist {
	for i := range a.mine {
		if a.mine[i].ID == id && a.mine[i].SpecialType != 5 {
			return &a.mine[i]
		}
	}
	for i := range a.qqPlaylists {
		if a.qqPlaylists[i].ID == id && multiBridge.IsQQPlaylist(id) {
			return &a.qqPlaylists[i]
		}
	}
	if pl, ok := multiBridge.LocalPlaylist(id); ok {
		return &pl
	}
	return nil
}

// isSaved reports whether the listener saved playlist pl, as its page or
// the sidebar says.
func (a *app) isSaved(pl *netease.Playlist) bool {
	return pl.Subscribed || slices.ContainsFunc(a.saved, func(s netease.Playlist) bool { return s.ID == pl.ID })
}

// savable reports whether the listener may save playlist pl: anyone's but
// their own. Signed out, saving asks them to sign in.
func (a *app) savable(pl *netease.Playlist) bool {
	return a.profile == nil || pl.Creator.UserID != a.profile.UserID
}

// toggleSaved saves playlist pl for the listener, or unsaves it, at once
// in the app and then with NetEase, going back if NetEase refuses. Signed
// out, it asks the listener to sign in.
func (a *app) toggleSaved(pl netease.Playlist) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	id := pl.ID
	if a.savingPl[id] {
		return
	}
	if a.savingPl == nil {
		a.savingPl = map[int64]bool{}
	}
	a.savingPl[id] = true
	save := !a.isSaved(&pl)
	at := a.setSaved(pl, save, 0)
	uid := a.profile.UserID
	go func() {
		err := savePlaylist(id, save)
		a.post(func() {
			delete(a.savingPl, id)
			switch {
			case a.profile == nil || a.profile.UserID != uid:
				// Signed out or in as someone else meanwhile.
			case err != nil:
				a.setSaved(pl, !save, max(at, 0))
				a.toast = "操作失败，请稍后再试"
			case save:
				a.say("save-playlist", "已收藏")
			default:
				a.say("save-playlist", "已取消收藏")
			}
		})
	}()
}

// setSaved marks playlist pl saved or not, on its page and in the sidebar,
// where a saved one goes at index at, and returns where it was there, or
// -1.
func (a *app) setSaved(pl netease.Playlist, save bool, at int) int {
	if loaded := a.playlists[pl.ID]; loaded != nil {
		// Counted in among those who saved it, or out.
		if a.isSaved(loaded) != save {
			if save {
				loaded.SubscribedCount++
			} else if loaded.SubscribedCount > 0 {
				loaded.SubscribedCount--
			}
		}
		loaded.Subscribed = save
	}
	// A new slice, not shifting the one the sidebar may be listing.
	saved := slices.Clone(a.saved)
	was := slices.IndexFunc(saved, func(s netease.Playlist) bool { return s.ID == pl.ID })
	if was >= 0 {
		saved = slices.Delete(saved, was, was+1)
	}
	if save {
		pl.Subscribed = true
		pl.Tracks, pl.TrackIDs = nil, nil
		saved = slices.Insert(saved, min(at, len(saved)), pl)
	}
	a.saved = saved
	return was
}

// loadMine loads the playlists the listener uid made and saved.
func (a *app) loadMine(uid int64) {
	fetch := fetchPersonalPlaylists
	go func() {
		made, saved, err := fetch(uid)
		a.post(func() {
			if err == nil && a.profile != nil && a.profile.UserID == uid {
				a.mine, a.saved = made, saved
			}
		})
	}()
}

// playlistChanged forgets what was loaded of playlist id, which NetEase
// changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(id int64) {
	delete(a.playlists, id)
	if a.route.page == pagePlaylist && a.route.id == id {
		a.loadPlaylist(id, false)
	}
	if multiBridge.IsLocalPlaylist(id) {
		return
	}
	if multiBridge.IsQQPlaylist(id) {
		a.loadQQPlaylists()
		return
	}
	if a.profile != nil {
		a.loadMine(a.profile.UserID)
	}
}

// newPlaylist asks for the name of a playlist to make, then adds tr to it
// if set. Signed out, it asks the listener to sign in.
func (a *app) newPlaylist(tr *netease.Track) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	a.naming = nameDialog{open: true, add: tr}
}

// newQQPlaylist opens the dialog to create a new QQ Music playlist.
func (a *app) newQQPlaylist(tr *netease.Track) {
	a.naming = nameDialog{open: true, qq: true, add: tr}
}

// newQQPlaylistOf opens the dialog to create a new QQ Music playlist with tracks.
func (a *app) newQQPlaylistOf(tracks []netease.Track) {
	a.naming = nameDialog{open: true, qq: true, addAll: tracks}
}

// newLocalPlaylist opens the dialog to create a new local aggregated playlist.
func (a *app) newLocalPlaylist(tr *netease.Track) {
	a.naming = nameDialog{open: true, local: true, add: tr}
}

// newLocalPlaylistOf opens the dialog to create a new local aggregated playlist with tracks.
func (a *app) newLocalPlaylistOf(tracks []netease.Track) {
	a.naming = nameDialog{open: true, local: true, addAll: tracks}
}

// newPlaylistOf is newPlaylist for many songs: they are added to the
// playlist made.
func (a *app) newPlaylistOf(tracks []netease.Track) {
	a.newPlaylist(nil)
	if a.naming.open {
		a.naming.addAll = tracks
	}
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *netease.Playlist) {
	a.naming = nameDialog{open: true, name: pl.Name, rename: pl.ID}
}

// submitName makes the playlist named, or renames one: at once in the app,
// as NetEase may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name)
	if name == "" || d.busy {
		return
	}
	if d.rename != 0 {
		id := d.rename
		d.open = false
		pl := a.editable(id)
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		a.setPlaylistName(id, name)
		if multiBridge.IsLocalPlaylist(id) {
			if err := multiBridge.RenameLocalPlaylist(id, name); err != nil {
				a.setPlaylistName(id, old)
				a.toast = "重命名失败，请稍后再试"
			}
			return
		}
		if multiBridge.IsQQEditablePlaylist(id) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				err := multiBridge.RenameQQPlaylist(ctx, id, name)
				a.post(func() {
					if err != nil {
						a.setPlaylistName(id, old)
						a.toast = "重命名失败，请稍后再试"
					}
				})
			}()
			return
		}
		go func() {
			err := renamePlaylist(id, name)
			a.post(func() {
				if err != nil {
					a.setPlaylistName(id, old)
					a.toast = "重命名失败，请稍后再试"
				}
			})
		}()
		return
	}
	d.busy = true
	add, addAll := d.add, d.addAll
	if d.local {
		d.busy = false
		pl, err := multiBridge.CreateLocalPlaylist(name)
		if err != nil {
			a.toast = "创建聚合歌单失败：" + err.Error()
			return
		}
		d.open = false
		plCopy := pl
		a.playlists[pl.ID] = &plCopy
		a.open(route{page: pagePlaylist, id: pl.ID})
		if add != nil {
			a.addTo(pl.ID, add)
		}
		if len(addAll) > 0 {
			a.addAllTo(pl.ID, addAll)
		}
		a.toast = "已新建聚合歌单「" + pl.Name + "」"
		return
	}
	if d.qq {
		qqGen := a.qqPlGen
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			pl, err := multiBridge.CreateQQPlaylist(ctx, name)
			a.post(func() {
				a.naming.busy = false
				if qqGen != a.qqPlGen {
					a.naming.open = false
					return
				}
				if err != nil {
					a.toast = "创建 QQ 歌单失败，请稍后再试"
					return
				}
				a.naming.open = false
				at := 0
				if len(a.qqPlaylists) > 0 && a.qqPlaylists[0].SpecialType == 5 {
					at = 1
				}
				a.qqPlaylists = slices.Insert(a.qqPlaylists, at, pl)
				plCopy := pl
				a.playlists[pl.ID] = &plCopy
				a.open(route{page: pagePlaylist, id: pl.ID})
				if add != nil {
					a.addTo(pl.ID, add)
				}
				if len(addAll) > 0 {
					a.addAllTo(pl.ID, addAll)
				}
			})
		}()
		return
	}
	gen := a.accountGen
	go func() {
		pl, err := createPlaylist(name)
		a.post(func() { a.playlistCreated(gen, pl, err, add, addAll) })
	}()
}

// playlistCreated shows a playlist just made, and adds the songs it was made
// for, unless another login took the place of the one that made it.
func (a *app) playlistCreated(gen int, pl *netease.Playlist, err error, add *netease.Track, addAll []netease.Track) {
	a.naming.busy = false
	if gen != a.accountGen {
		a.naming.open = false
		return
	}
	if err != nil {
		a.toast = "创建歌单失败，请稍后再试"
		return
	}
	a.naming.open = false
	// Under the liked songs, as NetEase lists the newest.
	at := 0
	if len(a.mine) > 0 && a.mine[0].SpecialType == 5 {
		at = 1
	}
	a.mine = slices.Insert(a.mine, at, *pl)
	pl.Tracks = nil
	a.playlists[pl.ID] = pl
	a.open(route{page: pagePlaylist, id: pl.ID})
	if add != nil {
		a.addTo(pl.ID, add)
	}
	if len(addAll) > 0 {
		a.addAllTo(pl.ID, addAll)
	}
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *netease.Playlist) {
	a.deleting = deleteDialog{open: true, id: pl.ID, name: pl.Name}
}

// deleteChosen deletes the playlist the dialog asked about: at once from
// the sidebar, leaving its page, and then with NetEase, which may refuse:
// it comes back then.
func (a *app) deleteChosen() {
	id := a.deleting.id
	a.deleting.open = false
	if multiBridge.IsLocalPlaylist(id) {
		if err := multiBridge.DeleteLocalPlaylist(id); err != nil {
			a.toast = err.Error()
			return
		}
		a.resetOwnCover(ownPlaylistKey(id), "")
		delete(a.playlists, id)
		gone := func(r route) bool { return r.page == pagePlaylist && r.id == id }
		a.history = slices.DeleteFunc(a.history, gone)
		a.forward = slices.DeleteFunc(a.forward, gone)
		if gone(a.route) {
			r := route{page: pageHome}
			if n := len(a.history); n > 0 {
				r, a.history = a.history[n-1], a.history[:n-1]
			}
			a.show(r)
		}
		a.toast = "已删除聚合歌单"
		return
	}
	if multiBridge.IsQQEditablePlaylist(id) {
		i := slices.IndexFunc(a.qqPlaylists, func(pl netease.Playlist) bool { return pl.ID == id })
		if i < 0 || a.qqPlaylists[i].SpecialType == 5 {
			return
		}
		pl := a.qqPlaylists[i]
		a.qqPlaylists = slices.Delete(slices.Clone(a.qqPlaylists), i, i+1)
		gone := func(r route) bool { return r.page == pagePlaylist && r.id == id }
		a.history = slices.DeleteFunc(a.history, gone)
		a.forward = slices.DeleteFunc(a.forward, gone)
		if gone(a.route) {
			r := route{page: pageHome}
			if n := len(a.history); n > 0 {
				r, a.history = a.history[n-1], a.history[:n-1]
			}
			a.show(r)
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := multiBridge.DeleteQQPlaylist(ctx, id)
			a.post(func() {
				if err != nil {
					a.qqPlaylists = slices.Insert(a.qqPlaylists, min(i, len(a.qqPlaylists)), pl)
					a.toast = "删除 QQ 歌单失败，请稍后再试"
					return
				}
				delete(a.playlists, id)
				a.toast = "已删除 QQ 歌单"
			})
		}()
		return
	}
	i := slices.IndexFunc(a.mine, func(pl netease.Playlist) bool { return pl.ID == id })
	if i < 0 || a.mine[i].SpecialType == 5 {
		return
	}
	pl := a.mine[i]
	a.mine = slices.Delete(slices.Clone(a.mine), i, i+1)
	// Leave no way back to its page, and leave it for the page before.
	gone := func(r route) bool { return r.page == pagePlaylist && r.id == id }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	if gone(a.route) {
		r := route{page: pageHome}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
		}
		a.show(r)
	}
	go func() {
		err := deletePlaylist(id)
		a.post(func() {
			if err != nil {
				a.mine = slices.Insert(a.mine, min(i, len(a.mine)), pl)
				a.toast = "删除失败，请稍后再试"
				return
			}
			delete(a.playlists, id)
			a.toast = "已删除歌单"
		})
	}()
}

func (a *app) setPlaylistName(id int64, name string) {
	if pl := a.editable(id); pl != nil {
		pl.Name = name
	}
	if pl := a.playlists[id]; pl != nil {
		pl.Name = name
	}
}

// addTo adds tr to the listener's playlist pid; a toast says how it went.
func (a *app) addTo(pid int64, tr *netease.Track) {
	if tr == nil {
		return
	}
	song := *tr
	if multiBridge.IsLocalPlaylist(pid) {
		_, err := multiBridge.AddToLocalPlaylist(pid, song)
		switch {
		case errors.Is(err, netease.ErrInPlaylist):
			a.toast = "歌曲已在歌单中"
		case err != nil:
			a.toast = "添加失败，请稍后再试"
		default:
			a.toast = "已添加到聚合歌单"
			a.playlistChanged(pid)
		}
		return
	}
	if multiBridge.IsQQPlaylist(pid) {
		post := postPlaylistEdit
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := multiBridge.AddTracksToQQPlaylist(ctx, pid, []netease.Track{song})
			post(a, func() {
				if err != nil {
					a.toast = "添加到 QQ 歌单失败：" + err.Error()
					return
				}
				a.toast = "已添加到 QQ 歌单"
				a.playlistChanged(pid)
			})
		}()
		return
	}
	if multiBridge.IsQQTrack(song.ID) {
		post := postPlaylistEdit
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			m, err := multiBridge.MatchOnSource(ctx, multi.QueryFromTrack(song), "netease")
			if err != nil || m.Confidence != songmatch.Sure || m.Track == nil || m.Track.ID <= 0 {
				post(a, func() {
					a.toast = "网易云未找到同名曲，建议添加到「聚合收藏」"
				})
				return
			}
			err = addToPlaylist(pid, m.Track.ID)
			post(a, func() {
				switch {
				case errors.Is(err, netease.ErrInPlaylist):
					a.toast = "网易云同名曲已在歌单中"
				case err != nil:
					a.toast = "添加失败，请稍后再试"
				default:
					a.toast = "已匹配网易云同名曲并加入歌单"
					a.playlistChanged(pid)
				}
			})
		}()
		return
	}
	id := song.ID
	go func() {
		err := addToPlaylist(pid, id)
		a.post(func() {
			switch {
			case errors.Is(err, netease.ErrInPlaylist):
				a.toast = "歌曲已在歌单中"
			case err != nil:
				a.toast = "添加失败，请稍后再试"
			default:
				a.toast = "已添加到歌单"
				a.playlistChanged(pid)
			}
		})
	}()
}

// addableSongs are those of tracks a playlist can hold, once each: songs
// of NetEase, not episodes or files of the computer.
func addableSongs(tracks []netease.Track) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, t := range tracks {
		if t.ID > 0 && t.ProgramID == 0 && !seen[t.ID] {
			seen[t.ID] = true
			ids = append(ids, t.ID)
		}
	}
	return ids
}

// addAllTo adds tracks to the listener's playlist pid at once; a toast
// says how it went.
func (a *app) addAllTo(pid int64, tracks []netease.Track) {
	if multiBridge.IsLocalPlaylist(pid) {
		var chosen []netease.Track
		for _, t := range tracks {
			if t.ProgramID == 0 && (t.ID > 0 || multiBridge.IsQQTrack(t.ID)) {
				chosen = append(chosen, t)
			}
		}
		if len(chosen) == 0 {
			a.toast = "没有可以加入歌单的歌曲"
			return
		}
		added, err := multiBridge.AddToLocalPlaylist(pid, chosen...)
		switch {
		case errors.Is(err, netease.ErrInPlaylist) || (err == nil && added == 0):
			a.toast = "这些歌曲已在歌单中"
		case err != nil:
			a.toast = "添加失败，请稍后再试"
		default:
			a.toast = fmt.Sprintf("已添加 %d 首到聚合歌单", added)
			a.playlistChanged(pid)
		}
		return
	}
	if multiBridge.IsQQPlaylist(pid) {
		chosen := make([]netease.Track, 0, len(tracks))
		for _, t := range tracks {
			if t.ProgramID == 0 && (t.ID > 0 || multiBridge.IsQQTrack(t.ID)) {
				chosen = append(chosen, t)
			}
		}
		if len(chosen) == 0 {
			a.toast = "没有可以加入 QQ 歌单的歌曲"
			return
		}
		post := postPlaylistEdit
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := multiBridge.AddTracksToQQPlaylist(ctx, pid, chosen)
			post(a, func() {
				if err != nil {
					a.toast = "添加到 QQ 歌单失败：" + err.Error()
					return
				}
				a.toast = fmt.Sprintf("已添加 %d 首到 QQ 歌单", len(chosen))
				a.playlistChanged(pid)
			})
		}()
		return
	}
	ids := addableSongs(tracks)
	if len(ids) == 0 {
		a.toast = "没有可以加入歌单的歌曲"
		return
	}
	go func() {
		err := addToPlaylist(pid, ids...)
		a.post(func() {
			switch {
			case errors.Is(err, netease.ErrInPlaylist):
				a.toast = "这些歌曲已在歌单中"
			case err != nil:
				a.toast = "添加失败，请稍后再试"
			default:
				a.toast = fmt.Sprintf("已添加 %d 首到歌单", len(ids))
				a.playlistChanged(pid)
			}
		})
	}()
}

// addAllMenu opens, under b, the listener's playlists tracks can all be
// added to, and 新建歌单; signed out, it asks the listener to sign in.
func (a *app) addAllMenu(b ui.Element, onDark bool, tracks []netease.Track) {
	localPls := multiBridge.LocalPlaylists()
	if a.profile == nil && len(a.qqPlaylists) == 0 && len(localPls) == 0 {
		a.toast = "登录后才能添加到歌单"
		a.openLogin()
		return
	}
	tracks = slices.Clone(tracks)
	var to []menuAction
	for _, pl := range localPls {
		id := pl.ID
		to = append(to, menuAction{label: pl.Name, icon: iconNote, pictured: true, cover: pl.Cover(), key: menuPlaylist(id), do: func() { a.addAllTo(id, tracks) }})
	}
	if a.profile != nil {
		for i := range a.mine {
			if pl := &a.mine[i]; pl.SpecialType != 5 {
				id := pl.ID
				to = append(to, menuAction{label: pl.Name, icon: iconNote, pictured: true, cover: pl.Cover(), key: menuPlaylist(id), do: func() { a.addAllTo(id, tracks) }})
			}
		}
	}
	for i := range a.qqPlaylists {
		pl := &a.qqPlaylists[i]
		id := pl.ID
		to = append(to, menuAction{label: pl.Name, note: "QQ", icon: iconNote, pictured: true, cover: pl.Cover(), key: menuPlaylist(id), do: func() { a.addAllTo(id, tracks) }})
	}
	var groups [][]menuAction
	var createGroup []menuAction
	if a.profile != nil {
		createGroup = append(createGroup, menuAction{label: "新建歌单…", icon: iconPlus, do: func() { a.newPlaylistOf(tracks) }})
	}
	if len(a.qqPlaylists) > 0 {
		createGroup = append(createGroup, menuAction{label: "新建 QQ 歌单…", icon: iconPlus, do: func() { a.newQQPlaylistOf(tracks) }})
	}
	createGroup = append(createGroup, menuAction{label: "新建聚合歌单…", icon: iconPlus, do: func() { a.newLocalPlaylistOf(tracks) }})
	if len(createGroup) > 0 {
		groups = append(groups, createGroup)
	}
	if len(to) > 0 {
		groups = append(groups, to)
	}
	a.menuBelow(b, onDark, groups, nil)
}

// removeFrom takes tr out of the listener's playlist pid, at once in the
// app and then with NetEase, which may refuse: the song comes back then.
func (a *app) removeFrom(pid int64, tr *netease.Track) {
	id := tr.ID
	pl := a.playlists[pid]
	var before []netease.Track
	if pl != nil {
		// A new list: the player may be playing the old one.
		before = pl.Tracks
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t netease.Track) bool { return t.ID == id })
	}
	if multiBridge.IsLocalPlaylist(pid) {
		if err := multiBridge.RemoveFromLocalPlaylist(pid, id); err != nil {
			if pl != nil && a.playlists[pid] == pl {
				pl.Tracks = before
			}
			a.toast = "移除失败，请稍后再试"
		}
		return
	}
	if multiBridge.IsQQPlaylist(pid) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := multiBridge.RemoveTracksFromQQPlaylist(ctx, pid, []int64{id})
			a.post(func() {
				if err != nil {
					if pl != nil && a.playlists[pid] == pl {
						pl.Tracks = before
					}
					a.toast = "移除失败，请稍后再试"
					return
				}
				a.loadQQPlaylists()
			})
		}()
		return
	}
	go func() {
		err := removeFromPlaylist(pid, id)
		a.post(func() {
			if err != nil {
				if pl != nil && a.playlists[pid] == pl {
					pl.Tracks = before
				}
				a.toast = "移除失败，请稍后再试"
				return
			}
			// The songs listed are right: only the sidebar's covers may
			// have changed.
			if a.profile != nil {
				a.loadMine(a.profile.UserID)
			}
		})
	}()
}

// postPlaylistRemoval hands the result back to the view; headless tests
// take the callback themselves.
var postPlaylistRemoval = (*app).post

// removeChosen removes all the songs named in the dialog in one request.
func (a *app) removeChosen() {
	d := &a.deleting
	id, ids, gen := d.id, d.songs, d.gen
	if multiBridge.IsLocalPlaylist(id) {
		d.busy = false
		if err := multiBridge.RemoveFromLocalPlaylist(id, ids...); err != nil {
			a.toast = "移除失败，请稍后再试"
			return
		}
		d.open = false
		if pl := a.playlists[id]; pl != nil {
			removed := make(map[int64]bool, len(ids))
			for _, song := range ids {
				removed[song] = true
			}
			pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(t netease.Track) bool { return removed[t.ID] })
		}
		if a.batchActive(id) {
			a.cancelBatch()
		}
		a.say("playlist-remove", fmt.Sprintf("已从歌单移除 %d 首", len(ids)))
		return
	}
	if multiBridge.IsQQPlaylist(id) {
		d.busy = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := multiBridge.RemoveTracksFromQQPlaylist(ctx, id, ids)
			a.post(func() {
				d.busy = false
				if err != nil {
					a.toast = "移除失败，请稍后再试"
					return
				}
				d.open = false
				if pl := a.playlists[id]; pl != nil {
					removed := make(map[int64]bool, len(ids))
					for _, song := range ids {
						removed[song] = true
					}
					pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(t netease.Track) bool { return removed[t.ID] })
				}
				if a.batchActive(id) {
					a.cancelBatch()
				}
				a.say("playlist-remove", fmt.Sprintf("已从 QQ 歌单移除 %d 首", len(ids)))
				a.loadQQPlaylists()
			})
		}()
		return
	}
	d.busy = true
	remove, post := removeFromPlaylist, postPlaylistRemoval
	go func() {
		err := remove(id, ids...)
		post(a, func() {
			if gen != a.accountGen {
				return
			}
			d.busy = false
			if err != nil {
				a.toast = "移除失败，请稍后再试"
				return
			}
			d.open = false
			if pl := a.playlists[id]; pl != nil {
				removed := make(map[int64]bool, len(ids))
				for _, song := range ids {
					removed[song] = true
				}
				// A new list: the player may be playing the old one.
				pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(t netease.Track) bool { return removed[t.ID] })
			}
			if a.batchActive(id) {
				a.cancelBatch()
			}
			a.say("playlist-remove", fmt.Sprintf("已从歌单移除 %d 首", len(ids)))
			if a.profile != nil {
				a.loadMine(a.profile.UserID)
			}
		})
	}()
}

// playlistActions are the actions of a song's menu that put it in the
// listener's playlists, or take it out of pid, the one it is listed in, if
// set.
func (a *app) playlistActions(tr *netease.Track, pid int64) []menuAction {
	localPls := multiBridge.LocalPlaylists()
	if a.profile == nil && len(a.qqPlaylists) == 0 && len(localPls) == 0 {
		return nil
	}
	var to []menuAction
	for _, pl := range localPls {
		if pl.ID != pid {
			p := pl
			to = append(to, menuAction{label: p.Name, icon: iconNote, pictured: true, cover: p.Cover(), key: menuPlaylist(p.ID), do: func() { a.addTo(p.ID, tr) }})
		}
	}
	if a.profile != nil {
		for i := range a.mine {
			if pl := &a.mine[i]; pl.SpecialType != 5 && pl.ID != pid {
				to = append(to, menuAction{label: pl.Name, icon: iconNote, pictured: true, cover: pl.Cover(), key: menuPlaylist(pl.ID), do: func() { a.addTo(pl.ID, tr) }})
			}
		}
	}
	for i := range a.qqPlaylists {
		pl := &a.qqPlaylists[i]
		if pl.ID != pid {
			id := pl.ID
			to = append(to, menuAction{label: pl.Name, note: "QQ", icon: iconNote, pictured: true, cover: pl.Cover(), key: menuPlaylist(id), do: func() { a.addTo(id, tr) }})
		}
	}
	var sub [][]menuAction
	var createGroup []menuAction
	if a.profile != nil {
		createGroup = append(createGroup, menuAction{label: "新建歌单…", icon: iconPlus, do: func() { a.newPlaylist(tr) }})
	}
	if len(a.qqPlaylists) > 0 {
		createGroup = append(createGroup, menuAction{label: "新建 QQ 歌单…", icon: iconPlus, do: func() { a.newQQPlaylist(tr) }})
	}
	createGroup = append(createGroup, menuAction{label: "新建聚合歌单…", icon: iconPlus, do: func() { a.newLocalPlaylist(tr) }})
	if len(createGroup) > 0 {
		sub = append(sub, createGroup)
	}
	if len(to) > 0 {
		sub = append(sub, to)
	}
	if len(sub) == 0 {
		return nil
	}
	acts := []menuAction{{label: "添加到歌单", icon: iconPlus, sub: sub}}
	if multiBridge.IsLocalPlaylist(pid) && tr != nil && strings.TrimSpace(tr.Album.PicURL) != "" {
		pic := tr.Album.PicURL
		acts = append(acts, menuAction{label: "设为歌单封面", icon: iconAlbum, do: func() { a.setLocalPlaylistSongCover(pid, pic) }})
	}
	if a.editable(pid) != nil {
		acts = append(acts, menuAction{label: "从歌单中移除", icon: iconTrash, do: func() { a.removeFrom(pid, tr) }})
	}
	return acts
}

func (a *app) setLocalPlaylistSongCover(pid int64, picURL string) {
	if err := multiBridge.SetLocalPlaylistCover(pid, picURL); err != nil {
		a.toast = "设置歌单封面失败：" + err.Error()
		return
	}
	// Clear custom local image override so the chosen song cover displays immediately.
	a.resetOwnCover(ownPlaylistKey(pid), "")
	if pl := a.playlists[pid]; pl != nil {
		pl.CoverURL = picURL
	}
	if picURL == "" {
		a.toast = "已恢复默认歌单封面"
	} else {
		a.toast = "已将该歌曲封面设为歌单封面"
	}
	a.redraw()
}

// playlistNameDialog asks for the name of a playlist to make, or a new
// name for one.
func (a *app) playlistNameDialog(c *ui.Context) {
	p := a.pal
	d := &a.naming
	a.dialog(c, "playlist-name", 0.35, &d.open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		panel.Width(400).TextColor(a.inkOn(false).text)
		title, action := "新建歌单", "创建"
		if d.qq {
			title = "新建 QQ 歌单"
		} else if d.local {
			title = "新建聚合歌单"
		}
		if d.rename != 0 {
			title, action = "重命名歌单", "保存"
		}
		if d.busy {
			action = "正在创建…"
		}
		ink := a.inkOn(false)
		dialogHeader(c, ink, title, "", func() { d.open = false })
		ui.Column(c).Padding(0, 28).Children(func() {
			in := ui.TextInput(c.Key("name"), &d.name).Placeholder("歌单名称").Label("歌单名称").FontSize(14).AutoFocus()
			if in.Submitted() {
				a.submitName()
			}
		})
		dialogFooter(c, func() {
			if settingButton(c.Key("cancel"), ink, "取消", nil, false, false).Clicked() {
				d.open = false
			}
			if primaryButton(c.Key("ok"), action, nil, p, strings.TrimSpace(d.name) == "" || d.busy).Clicked() {
				a.submitName()
			}
		})
	})
}

// deletePlaylistDialog asks before a playlist or its songs are removed.
func (a *app) deletePlaylistDialog(c *ui.Context) {
	d := &a.deleting
	removing := len(d.songs) > 0
	if removing && d.gen != a.accountGen {
		d.open, d.busy = false, false
	}
	open := d.open
	a.dialog(c, "playlist-delete", 0.35, &open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		ink := a.inkOn(false)
		width := float32(400)
		title, body, label := "删除歌单", "确定删除歌单“"+d.name+"”吗？删除后无法恢复。", "删除"
		if removing {
			width = 420
			title, body, label = "从歌单移除", fmt.Sprintf("确定从歌单移除选中的 %d 首吗？", len(d.songs)), "确认移除"
		}
		if d.busy {
			label = "正在移除…"
		}
		panel.Width(width).TextColor(ink.text)
		dialogHeader(c, ink, title, body, func() {
			if !d.busy {
				d.open = false
			}
		})
		dialogFooter(c, func() {
			if settingButton(c.Key("cancel"), ink, "取消", nil, d.busy, false).Clicked() {
				d.open = false
			}
			if dangerButton(c.Key("ok"), label, iconTrash, !d.open || d.busy).Clicked() {
				if removing {
					a.removeChosen()
				} else {
					a.deleteChosen()
				}
			}
		})
	})
	if !open && !d.busy {
		d.open = false
	}
}

// playlistMenu is what can be done with a playlist of the listener's.
func (a *app) playlistMenu(pl *netease.Playlist) [][]menuAction {
	if multiBridge.IsLocalPlaylist(pl.ID) {
		pid := pl.ID
		look := []menuAction{
			{label: "新建聚合歌单…", icon: iconPlus, do: func() { a.newLocalPlaylist(nil) }},
			{label: "重命名…", icon: iconRename, do: func() { a.startRename(pl) }},
		}
		look = append(look, a.ownCoverActions(ownPlaylistKey(pid), "")...)

		// Offer picking a song's cover from tracks inside this aggregated playlist.
		var tracks []netease.Track
		if cached := a.playlists[pid]; cached != nil && len(cached.Tracks) > 0 {
			tracks = cached.Tracks
		} else if detail, err := multiBridge.PlaylistDetail(pid); err == nil && detail != nil {
			tracks = detail.Tracks
		}
		if len(tracks) > 0 {
			var songCovers []menuAction
			seenPic := make(map[string]bool)
			for _, t := range tracks {
				pic := strings.TrimSpace(t.Album.PicURL)
				if pic == "" || seenPic[pic] {
					continue
				}
				seenPic[pic] = true
				pURL := pic
				songCovers = append(songCovers, menuAction{
					label:    t.Name,
					pictured: true,
					cover:    pURL,
					icon:     iconAlbum,
					do:       func() { a.setLocalPlaylistSongCover(pid, pURL) },
				})
				if len(songCovers) >= 30 {
					break
				}
			}
			if len(songCovers) > 0 {
				look = append(look, menuAction{
					label: "选用歌曲封面",
					icon:  iconAlbum,
					sub:   [][]menuAction{songCovers},
				})
			}
		}

		groups := [][]menuAction{
			look,
			{
				{label: "从链接导入歌单…", icon: iconLink, do: func() { a.openPlaylistLinkImport(pid) }},
				{label: "导入聚合歌单…", icon: iconUpload, do: a.importAggregatedPlaylists},
				{label: "导出聚合歌单…", icon: iconDownload, do: a.exportAggregatedPlaylists},
			},
		}
		if !multiBridge.IsDefaultLocalPlaylist(pid) {
			groups = append(groups, []menuAction{{label: "删除歌单…", icon: iconTrash, danger: true, do: func() { a.confirmDelete(pl) }}})
		}
		return groups
	}
	if multiBridge.IsQQPlaylist(pl.ID) {
		return [][]menuAction{
			{{label: "重命名…", icon: iconRename, do: func() { a.startRename(pl) }}},
			{{label: "删除歌单…", icon: iconTrash, danger: true, do: func() { a.confirmDelete(pl) }}},
		}
	}
	look := append([]menuAction{{label: "重命名…", icon: iconRename, do: func() { a.startRename(pl) }}},
		a.ownCoverActions(ownPlaylistKey(pl.ID), "")...)
	return [][]menuAction{
		look,
		{a.shareAction(pl)},
		{{label: "删除歌单…", icon: iconTrash, danger: true, do: func() { a.confirmDelete(pl) }}},
	}
}

// importAggregatedPlaylists reads a JSON backup and refreshes the visible local playlist.
func (a *app) importAggregatedPlaylists() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   "导入聚合歌单",
			Filters: []mygo.FileFilter{{Name: "JSON 配置文件", Extensions: []string{"json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.post(func() { a.toast = "导入失败：" + err.Error(); a.redraw() })
			return
		}
		playlists, tracks, err := multiBridge.ImportLocalPlaylistsJSON(data)
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
			} else {
				a.toast = fmt.Sprintf("已导入 %d 个聚合歌单、%d 首歌曲", playlists, tracks)
				if a.route.page == pagePlaylist && multiBridge.IsLocalPlaylist(a.route.id) {
					delete(a.playlists, a.route.id)
					a.loadPlaylist(a.route.id, false)
				}
			}
			a.redraw()
		})
	}()
}

// exportAggregatedPlaylists writes all local aggregated playlists as JSON.
func (a *app) exportAggregatedPlaylists() {
	data, err := multiBridge.ExportLocalPlaylistsJSON()
	if err != nil {
		a.toast = "导出失败：" + err.Error()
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
			Parent: win, Title: "导出聚合歌单", ButtonLabel: "导出",
			DefaultPath: filepath.Join(dir, "cloudy-aggregated-playlists.json"),
			Filters:     []mygo.FileFilter{{Name: "JSON 配置文件", Extensions: []string{"json"}}},
		})
		if err != nil || path == "" {
			return
		}
		if strings.ToLower(filepath.Ext(path)) != ".json" {
			path += ".json"
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			a.post(func() { a.toast = "导出失败：" + err.Error(); a.redraw() })
			return
		}
		a.post(func() {
			a.toast = "已导出聚合歌单"
			a.redraw()
		})
	}()
}
