package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// The listener's own playlists: making them, renaming them, deleting them,
// and adding songs to them or taking songs out.

// These edit playlists with their source; tests replace them.
var (
	createPlaylist     = createAccountPlaylist
	renamePlaylist     = renameSourcePlaylist
	addToPlaylist      = addSourceTracks
	removeFromPlaylist = removeSourceTracks
	deletePlaylist     = deleteSourcePlaylist
	savePlaylist       = saveSourcePlaylist
)

// nameDialog asks for a playlist's name: a new one's, or one's new name.
type nameDialog struct {
	open   bool
	agg    bool // create/rename a local aggregated playlist instead of account playlist
	name   string
	rename music.Ref     // the playlist renamed, or none to make one
	add    *music.Track  // the song to add to the playlist made, if any
	addAll []music.Track // or the songs, as the queue's 全部加入歌单
	busy   bool          // the source is making the playlist
}

// deleteDialog asks whether to delete a playlist or remove songs from it.
type deleteDialog struct {
	open    bool
	id      music.Ref
	name    string
	songs   []music.Track
	aggKeys []music.TrackKey
	gen     int
	qqGen   int
	busy    bool
}

// myID is the listener's ID at their account's source; "" signed out.
func (a *app) myID() string {
	if a.profile == nil {
		return ""
	}
	return strconv.FormatInt(a.uid(), 10)
}

// editable returns the listener's playlist ref if they may edit its songs
// and name, or nil: the liked songs' are their hearts'.
func (a *app) editable(ref music.Ref) *music.Playlist {
	for i := range a.mine {
		if pl := &a.mine[i]; listRef(pl) == ref && !pl.Fixed {
			return pl
		}
	}
	return nil
}

// isSaved reports whether the listener saved playlist pl, at ref, as its
// page or the sidebar says.
func (a *app) isSaved(ref music.Ref, pl *music.Playlist) bool {
	return pl.Saved || slices.ContainsFunc(a.saved, func(s music.Playlist) bool { return listRef(&s) == ref })
}

// savable reports whether the listener may save playlist pl, at ref:
// anyone's of their account's source but their own. Signed out, saving
// asks them to sign in.
func (a *app) savable(ref music.Ref, pl *music.Playlist) bool {
	return ref.Source == accountRef("").Source && (a.profile == nil || pl.OwnerID != a.myID())
}

// toggleSaved saves playlist pl, at ref, for the listener, or unsaves it,
// at once in the app and then with its source, going back if the source
// refuses. Signed out, it asks the listener to sign in.
func (a *app) toggleSaved(ref music.Ref, pl music.Playlist) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	if a.savingPl[ref] {
		return
	}
	if a.savingPl == nil {
		a.savingPl = map[music.Ref]bool{}
	}
	a.savingPl[ref] = true
	save := !a.isSaved(ref, &pl)
	at := a.setSaved(ref, pl, save, 0)
	uid := a.uid()
	go func() {
		err := savePlaylist(ref, save)
		a.post(func() {
			delete(a.savingPl, ref)
			switch {
			case a.profile == nil || a.uid() != uid:
				// Signed out or in as someone else meanwhile.
			case err != nil:
				a.setSaved(ref, pl, !save, max(at, 0))
				a.toast = "操作失败，请稍后再试"
			case save:
				a.say("save-playlist", "已收藏")
			default:
				a.say("save-playlist", "已取消收藏")
			}
		})
	}()
}

// setSaved marks playlist pl, at ref, saved or not, on its page and in the
// sidebar, where a saved one goes at index at, and returns where it was
// there, or -1.
func (a *app) setSaved(ref music.Ref, pl music.Playlist, save bool, at int) int {
	if loaded := a.playlists[ref]; loaded != nil {
		// Counted in among those who saved it, or out.
		if a.isSaved(ref, loaded) != save {
			if save {
				loaded.SavedCount++
			} else if loaded.SavedCount > 0 {
				loaded.SavedCount--
			}
		}
		loaded.Saved = save
	}
	// A new slice, not shifting the one the sidebar may be listing.
	saved := slices.Clone(a.saved)
	was := slices.IndexFunc(saved, func(s music.Playlist) bool { return listRef(&s) == ref })
	if was >= 0 {
		saved = slices.Delete(saved, was, was+1)
	}
	if save {
		pl.Saved = true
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
			if err == nil && a.profile != nil && a.uid() == uid {
				a.mine, a.saved = made, saved
				a.scheduleStartupSnapshotSave()
			}
		})
	}()
}

// playlistChanged forgets what was loaded of playlist ref, which its
// source changed: loaded anew if shown, and the sidebar's covers with it.
func (a *app) playlistChanged(ref music.Ref) {
	delete(a.playlists, ref)
	if a.route.page == pagePlaylist && a.route.ref == ref {
		a.loadPlaylist(ref, false)
	}
	if a.profile != nil {
		a.loadMine(a.uid())
	}
}

// newPlaylist asks for the name of a playlist to make, then adds tr to it
// if set. Signed out, it asks the listener to sign in.
func (a *app) newPlaylist(tr *music.Track) {
	if a.profile == nil {
		a.showMain()
		a.openLogin()
		return
	}
	a.naming = nameDialog{open: true, add: tr}
}

// newPlaylistOf is newPlaylist for many songs: they are added to the
// playlist made.
func (a *app) newPlaylistOf(tracks []music.Track) {
	a.newPlaylist(nil)
	if a.naming.open {
		a.naming.addAll = tracks
	}
}

// startRename asks for a new name for the listener's playlist pl.
func (a *app) startRename(pl *music.Playlist) {
	a.startRenameRef(listRef(pl), pl)
}

func (a *app) startRenameRef(ref music.Ref, pl *music.Playlist) {
	a.naming = nameDialog{open: true, name: pl.Name, rename: ref}
}

func (a *app) openNewAggPlaylist(tr *music.Track, all ...music.Track) {
	a.naming = nameDialog{open: true, agg: true, add: tr, addAll: slices.Clone(all)}
}

func (a *app) openRenameAggPlaylist(id, name string) {
	a.naming = nameDialog{open: true, agg: true, name: name, rename: aggRef(id)}
}

// submitName makes the playlist named, or renames one: at once in the app,
// as the source may refuse, when renaming.
func (a *app) submitName() {
	d := &a.naming
	name := strings.TrimSpace(d.name)
	if name == "" || d.busy {
		return
	}
	if d.agg {
		if !d.rename.IsZero() {
			id := d.rename.ID
			d.open = false
			if err := a.aggStore().Rename(a.aggFallbackDir(), id, name); err != nil {
				a.toast = "重命名失败：" + err.Error()
				return
			}
			a.refreshAggPlaylistCache(id)
			a.toast = "已重命名聚合歌单"
			a.redraw()
			return
		}
		d.open = false
		pl, err := a.aggStore().Create(a.aggFallbackDir(), name)
		if err != nil {
			a.toast = "创建聚合歌单失败：" + err.Error()
			return
		}
		add, addAll := d.add, d.addAll
		a.refreshAggPlaylistCache(pl.ID)
		a.open(route{page: pagePlaylist, ref: aggRef(pl.ID)})
		if add != nil {
			a.addToAggPlaylist(pl.ID, *add)
		}
		if len(addAll) > 0 {
			a.addToAggPlaylist(pl.ID, addAll...)
		}
		return
	}
	if !d.rename.IsZero() {
		ref := d.rename
		d.open = false
		pl := a.editable(ref)
		if pl == nil {
			pl = a.editableQQPlaylist(ref)
		}
		if pl == nil || pl.Name == name {
			return
		}
		old := pl.Name
		qqGen := a.qqGen
		a.setPlaylistName(ref, name)
		go func() {
			err := renamePlaylist(ref, name)
			a.post(func() {
				if ref.Source == "qq" && qqGen != a.qqGen {
					return
				}
				if err != nil {
					a.setPlaylistName(ref, old)
					a.toast = "重命名失败，请稍后再试"
					return
				}
				if ref.Source == "qq" {
					a.scheduleStartupSnapshotSave()
				}
			})
		}()
		return
	}
	d.busy = true
	add, addAll := d.add, d.addAll
	gen := a.accountGen
	go func() {
		pl, err := createPlaylist(name)
		a.post(func() { a.playlistCreated(gen, pl, err, add, addAll) })
	}()
}

// playlistCreated shows a playlist just made, and adds the songs it was made
// for, unless another login took the place of the one that made it.
func (a *app) playlistCreated(gen int, pl *music.Playlist, err error, add *music.Track, addAll []music.Track) {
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
	if len(a.mine) > 0 && a.mine[0].Fixed {
		at = 1
	}
	a.mine = slices.Insert(a.mine, at, *pl)
	pl.Tracks = nil
	ref := listRef(pl)
	a.playlists[ref] = pl
	a.open(route{page: pagePlaylist, ref: ref})
	if add != nil {
		a.addTo(ref, add)
	}
	if len(addAll) > 0 {
		a.addAllTo(ref, addAll)
	}
}

// confirmDelete asks whether to delete the listener's playlist pl.
func (a *app) confirmDelete(pl *music.Playlist) {
	a.confirmDeleteRef(listRef(pl), pl)
}

func (a *app) confirmDeleteRef(ref music.Ref, pl *music.Playlist) {
	a.deleting = deleteDialog{open: true, id: ref, name: pl.Name}
}

// deleteChosen deletes the playlist the dialog asked about: at once from
// the sidebar, leaving its page, and then with its source, which may
// refuse: it comes back then.
func (a *app) deleteChosen() {
	ref := a.deleting.id
	a.deleting.open = false
	isQQ := ref.Source == "qq"
	var i int
	var pl music.Playlist
	if isQQ {
		i = slices.IndexFunc(a.qqPlaylists, func(p music.Playlist) bool { return p.ID == ref.ID })
		if i < 0 || a.qqPlaylists[i].Fixed {
			return
		}
		pl = a.qqPlaylists[i]
		a.qqPlaylists = slices.Delete(slices.Clone(a.qqPlaylists), i, i+1)
	} else {
		i = slices.IndexFunc(a.mine, func(p music.Playlist) bool { return listRef(&p) == ref })
		if i < 0 || a.mine[i].Fixed {
			return
		}
		pl = a.mine[i]
		a.mine = slices.Delete(slices.Clone(a.mine), i, i+1)
	}
	// Leave no way back to its page, and leave it for the page before.
	gone := func(r route) bool { return r.page == pagePlaylist && r.ref == ref }
	a.history = slices.DeleteFunc(a.history, gone)
	a.forward = slices.DeleteFunc(a.forward, gone)
	if gone(a.route) {
		r := route{page: pageHome}
		if n := len(a.history); n > 0 {
			r, a.history = a.history[n-1], a.history[:n-1]
		}
		a.show(r)
	}
	qqGen := a.qqGen
	go func() {
		err := deletePlaylist(ref)
		a.post(func() {
			if isQQ && qqGen != a.qqGen {
				return
			}
			if err != nil {
				if isQQ {
					a.qqPlaylists = slices.Insert(a.qqPlaylists, min(i, len(a.qqPlaylists)), pl)
				} else {
					a.mine = slices.Insert(a.mine, min(i, len(a.mine)), pl)
				}
				a.toast = "删除失败，请稍后再试"
				return
			}
			delete(a.playlists, ref)
			if isQQ {
				a.scheduleStartupSnapshotSave()
			}
			a.toast = "已删除歌单"
		})
	}()
}

func (a *app) setPlaylistName(ref music.Ref, name string) {
	if pl := a.editable(ref); pl != nil {
		pl.Name = name
	}
	if pl := a.editableQQPlaylist(ref); pl != nil {
		pl.Name = name
	}
	if pl := a.playlists[ref]; pl != nil {
		pl.Name = name
	}
}

// addTo adds tr to the listener's playlist list; cross-source songs are
// matched via search on list.Source first so aggregated tracks can be saved.
func (a *app) addTo(list music.Ref, tr *music.Track) {
	if tr == nil {
		return
	}
	if a.playlistContainsAll(list, []music.Track{*tr}) {
		a.toast = "歌曲已在歌单中"
		return
	}
	song := *tr
	if song.Source == list.Source {
		go func() {
			err := addToPlaylist(list, []music.Track{song})
			a.post(func() {
				switch {
				case errors.Is(err, music.ErrInPlaylist):
					a.toast = "歌曲已在歌单中"
				case err != nil:
					a.toast = "添加失败，请稍后再试"
				default:
					a.toast = "已添加到歌单"
					a.playlistChanged(list)
				}
			})
		}()
		return
	}
	targetName := playlistSourceName(list.Source)
	a.say("playlist-add", "正在匹配"+targetName+"对应歌曲…")
	post := postPlaylistAdd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		matched, ok := resolveTrackForPlaylist(a, ctx, song, list.Source)
		if !ok {
			post(a, func() {
				a.say("playlist-add", "在"+targetName+"未找到对应歌曲，可添加到聚合歌单")
			})
			return
		}
		if matched.Source == "" {
			matched.Source = list.Source
		}
		err := addToPlaylist(list, []music.Track{matched})
		post(a, func() {
			switch {
			case errors.Is(err, music.ErrInPlaylist):
				a.rememberPeerTrack(song, list.Source, matched)
				a.say("playlist-add", "歌曲已在歌单中")
			case err != nil:
				a.say("playlist-add", "添加失败，请稍后再试")
			default:
				a.rememberPeerTrack(song, list.Source, matched)
				a.say("playlist-add", "已匹配并添加到歌单")
				a.playlistChanged(list)
			}
		})
	}()
}

// Check only known entries. Opening a menu must never fetch every playlist.
func (a *app) playlistContainsAll(ref music.Ref, songs []music.Track) bool {
	if isAggRef(ref) {
		store := a.aggStore()
		store.mu.Lock()
		defer store.mu.Unlock()
		store.ensureLoadedLocked(a.aggFallbackDir())
		for _, pl := range store.playlists {
			if pl.ID == ref.ID {
				return containsAllSongs(pl.Tracks, songs)
			}
		}
		return false
	}
	pl := a.playlists[ref]
	if pl == nil || len(songs) == 0 {
		return false
	}
	mapped := make([]music.Track, 0, len(songs))
	for i := range songs {
		s := songs[i]
		if s.Source != ref.Source {
			peer, ok := a.cachedPeerTrack(s, ref.Source)
			if !ok {
				return false
			}
			s = peer
		}
		mapped = append(mapped, s)
	}
	return containsAllSongs(pl.Tracks, mapped)
}

func containsAllSongs(existing, songs []music.Track) bool {
	if len(existing) == 0 || len(songs) == 0 {
		return false
	}
	if len(songs) == 1 {
		key := songs[0].Key()
		for i := range existing {
			if existing[i].Key() == key {
				return true
			}
		}
		return false
	}
	missing := make(map[music.TrackKey]bool, len(songs))
	for i := range songs {
		missing[songs[i].Key()] = true
	}
	for i := range existing {
		delete(missing, existing[i].Key())
		if len(missing) == 0 {
			return true
		}
	}
	return false
}

func (a *app) markAdded(groups [][]menuAction, tracks []music.Track) {
	for _, group := range groups {
		for i := range group {
			item := &group[i]
			if item.locked != "" {
				continue
			}
			if item.sub != nil {
				a.markAdded(item.sub, tracks)
			}
			dest, ok := item.key.(menuPlaylist)
			if !ok {
				continue
			}
			ref := music.Ref(dest)
			songs := tracks
			if !isAggRef(ref) && len(tracks) > 1 {
				if cands := candidatePlaylistTracks(tracks); len(cands) > 0 {
					songs = cands
				}
			}
			if a.playlistContainsAll(ref, songs) {
				item.locked = "歌曲已在歌单中"
				if len(songs) > 1 {
					item.locked = "这些歌曲已在歌单中"
				}
				item.note = "已添加"
			}
		}
	}
}

// addableSongs are those of tracks playlist list can hold, once each:
// songs of its source, not episodes or files of the computer.
func addableSongs(list music.Ref, tracks []music.Track) []music.Track {
	var songs []music.Track
	seen := map[music.Ref]bool{}
	for i := range tracks {
		t := &tracks[i]
		r := t.Ref()
		if t.Source == list.Source && t.ID != "" && !t.IsEpisode() && !seen[r] {
			seen[r] = true
			songs = append(songs, *t)
		}
	}
	return songs
}

// addAllTo adds tracks to the listener's playlist list at once, resolving
// cross-source tracks when needed; a toast reports the outcome.
func (a *app) addAllTo(list music.Ref, tracks []music.Track) {
	candidates := candidatePlaylistTracks(tracks)
	if len(candidates) == 0 {
		a.toast = "没有可以加入歌单的歌曲"
		return
	}
	needResolve := false
	for i := range candidates {
		if candidates[i].Source != list.Source {
			needResolve = true
			break
		}
	}
	if !needResolve {
		songs := addableSongs(list, tracks)
		if len(songs) == 0 {
			a.toast = "没有可以加入歌单的歌曲"
			return
		}
		go func() {
			err := addToPlaylist(list, songs)
			a.post(func() {
				switch {
				case errors.Is(err, music.ErrInPlaylist):
					a.toast = "这些歌曲已在歌单中"
				case err != nil:
					a.toast = "添加失败，请稍后再试"
				default:
					a.toast = fmt.Sprintf("已添加 %d 首到歌单", len(songs))
					a.playlistChanged(list)
				}
			})
		}()
		return
	}
	targetName := playlistSourceName(list.Source)
	a.say("playlist-add", "正在匹配"+targetName+"对应歌曲…")
	post := postPlaylistAdd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		songs, missed := a.resolveBatchForSource(ctx, candidates, list.Source)
		if len(songs) == 0 {
			post(a, func() {
				a.say("playlist-add", "未在"+targetName+"找到可添加的对应歌曲，可添加到聚合歌单")
			})
			return
		}
		err := addToPlaylist(list, songs)
		post(a, func() {
			switch {
			case errors.Is(err, music.ErrInPlaylist):
				a.say("playlist-add", "这些歌曲已在歌单中")
			case err != nil:
				a.say("playlist-add", "添加失败，请稍后再试")
			case missed > 0:
				a.say("playlist-add", fmt.Sprintf("已添加 %d 首到歌单（%d 首未找到对应歌曲）", len(songs), missed))
				a.playlistChanged(list)
			default:
				a.say("playlist-add", fmt.Sprintf("已添加 %d 首到歌单", len(songs)))
				a.playlistChanged(list)
			}
		})
	}()
}

func (a *app) addAllToQQ(playlistID, playlistName string, tracks []music.Track) {
	if a.qqRef == nil || !a.qqLoggedInState() {
		a.say("playlist-add", "请先登录 QQ 音乐")
		return
	}
	candidates := candidatePlaylistTracks(tracks)
	if len(candidates) == 0 {
		a.say("playlist-add", "没有可以加入歌单的歌曲")
		return
	}
	src := a.qqRef
	gen := a.qqGen
	post := postPlaylistAdd
	a.say("playlist-add", "正在匹配 QQ 音乐对应歌曲…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		songs, missed := a.resolveBatchForSource(ctx, candidates, "qq")
		if len(songs) == 0 {
			post(a, func() {
				if gen == a.qqGen {
					a.say("playlist-add", "未在 QQ 音乐找到可添加的对应歌曲，可添加到聚合歌单")
				}
			})
			return
		}
		ids := make([]string, len(songs))
		for i := range songs {
			ids[i] = songs[i].ID
		}
		err := src.AddToPlaylist(music.WithTracks(ctx, songs...), playlistID, ids)
		post(a, func() {
			if gen != a.qqGen {
				return
			}
			switch {
			case errors.Is(err, music.ErrInPlaylist):
				a.say("playlist-add", "这些歌曲已在歌单中")
			case err != nil:
				a.say("playlist-add", "添加到 QQ 歌单失败，请稍后重试")
			case missed > 0:
				a.say("playlist-add", fmt.Sprintf("已添加 %d 首到 QQ 歌单「%s」（%d 首未找到对应歌曲）", len(songs), playlistName, missed))
				a.loadQQPlaylists()
			default:
				a.say("playlist-add", fmt.Sprintf("已添加 %d 首到 QQ 歌单「%s」", len(songs), playlistName))
				a.loadQQPlaylists()
			}
		})
	}()
}

func (a *app) addAllToAgg(id string, tracks []music.Track) {
	if len(tracks) == 0 {
		return
	}
	a.addToAggPlaylist(id, tracks...)
}

// addAllMenu opens, under b, the listener's playlists tracks can all be
// added to, and 新建歌单 / 聚合歌单.
func (a *app) addAllMenu(b ui.Element, onDark bool, tracks []music.Track) {
	tracks = slices.Clone(tracks)
	if len(tracks) == 0 {
		return
	}
	curRef := a.openPlaylist()
	curAgg := ""
	if isAggRef(curRef) {
		curAgg = curRef.ID
	}
	aggGroup := []menuAction{{
		label: "新建聚合歌单…",
		icon:  iconPlus,
		do:    func() { a.openNewAggPlaylist(nil, tracks...) },
	}}
	for _, apl := range a.aggList() {
		id := apl.ID
		if id == "" || id == curAgg {
			continue
		}
		apl := apl
		ref := aggRef(id)
		aggGroup = append(aggGroup, menuAction{
			label:    apl.Name,
			icon:     iconNote,
			pictured: true,
			cover:    a.playlistCover(ref, &apl),
			key:      menuPlaylist(ref),
			do:       func() { a.addAllToAgg(id, tracks) },
		})
	}

	var groups [][]menuAction
	if a.profile != nil && len(candidatePlaylistTracks(tracks)) > 0 {
		var to []menuAction
		for i := range a.mine {
			if pl := &a.mine[i]; !pl.Fixed && listRef(pl) != curRef {
				ref := listRef(pl)
				to = append(to, menuAction{label: pl.Name, icon: iconNote, pictured: true, cover: a.playlistCover(ref, pl), key: menuPlaylist(ref), do: func() { a.addAllTo(ref, tracks) }})
			}
		}
		groups = append(groups, []menuAction{{label: "新建歌单…", icon: iconPlus, do: func() { a.newPlaylistOf(tracks) }}})
		if len(to) > 0 {
			groups = append(groups, to)
		}
	}
	if len(a.qqPlaylists) > 0 && len(candidatePlaylistTracks(tracks)) > 0 {
		var qqTo []menuAction
		for i := range a.qqPlaylists {
			pl := a.qqPlaylists[i]
			if pl.Fixed {
				continue
			}
			ref := music.Ref{Source: "qq", ID: pl.ID}
			if ref == curRef {
				continue
			}
			qqID, qqName := pl.ID, pl.Name
			qqTo = append(qqTo, menuAction{label: qqName, icon: iconNote, pictured: true, cover: a.playlistCover(ref, &pl), key: menuPlaylist(ref), do: func() { a.addAllToQQ(qqID, qqName, tracks) }})
		}
		if len(qqTo) > 0 {
			groups = append(groups, qqTo)
		}
	}
	if len(groups) > 0 {
		groups = append(groups, []menuAction{{label: "添加到聚合歌单", icon: iconPlus, sub: [][]menuAction{aggGroup}}})
	} else {
		groups = append(groups, []menuAction{aggGroup[0]})
		if len(aggGroup) > 1 {
			groups = append(groups, aggGroup[1:])
		}
	}
	a.markAdded(groups, tracks)
	a.menuBelow(b, onDark, groups, nil)
}

// removeFrom takes tr out of the listener's playlist list, at once in the
// app and then with its source, which may refuse: the song comes back
// then.
func (a *app) removeFrom(list music.Ref, tr *music.Track) {
	gone, song := *tr, tr.Ref()
	qqGen := a.qqGen
	pl := a.playlists[list]
	var before []music.Track
	if pl != nil {
		// A new list: the player may be playing the old one.
		before = pl.Tracks
		pl.Tracks = slices.DeleteFunc(slices.Clone(before), func(t music.Track) bool { return t.Ref() == song && !t.IsEpisode() })
	}
	go func() {
		err := removeFromPlaylist(list, []music.Track{gone})
		a.post(func() {
			if list.Source == "qq" && qqGen != a.qqGen {
				return
			}
			if err != nil {
				if pl != nil && a.playlists[list] == pl {
					pl.Tracks = before
				}
				a.toast = "移除失败，请稍后再试"
				return
			}
			// The songs listed are right: only the sidebar's covers may
			// have changed.
			if list.Source == "qq" {
				a.loadQQPlaylists()
			} else if a.profile != nil {
				a.loadMine(a.uid())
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
	list, songs, aggKeys, gen, qqGen := d.id, d.songs, d.aggKeys, d.gen, d.qqGen
	if isAggRef(list) {
		if err := a.aggStore().RemoveTracks(a.aggFallbackDir(), list.ID, aggKeys...); err != nil {
			a.toast = "移除失败：" + err.Error()
			return
		}
		d.busy = false
		d.open = false
		a.refreshAggPlaylistCache(list.ID)
		if a.batchActive(list) {
			a.cancelBatch()
		}
		a.say("playlist-remove", fmt.Sprintf("已从聚合歌单移除 %d 首", len(aggKeys)))
		return
	}
	d.busy = true
	remove, post := removeFromPlaylist, postPlaylistRemoval
	go func() {
		err := remove(list, songs)
		post(a, func() {
			if list.Source == "qq" {
				if qqGen != a.qqGen {
					return
				}
			} else if gen != a.accountGen {
				return
			}
			d.busy = false
			if err != nil {
				a.toast = "移除失败，请稍后再试"
				return
			}
			d.open = false
			if pl := a.playlists[list]; pl != nil {
				removed := make(map[music.Ref]bool, len(songs))
				for _, song := range songs {
					removed[song.Ref()] = true
				}
				// A new list: the player may be playing the old one.
				pl.Tracks = slices.DeleteFunc(slices.Clone(pl.Tracks), func(t music.Track) bool { return !t.IsEpisode() && removed[t.Ref()] })
			}
			if a.batchActive(list) {
				a.cancelBatch()
			}
			a.say("playlist-remove", fmt.Sprintf("已从歌单移除 %d 首", len(songs)))
			if list.Source == "qq" {
				a.loadQQPlaylists()
			} else {
				a.loadMine(a.uid())
			}
		})
	}()
}

// playlistActions are the actions of a song's menu that put it in the
// listener's playlists, or take it out of list, the one it is listed in,
// if set.
func (a *app) playlistActions(t *music.Track, list music.Ref) []menuAction {
	if t == nil {
		return nil
	}
	// The list can move under the menu; the song it names cannot.
	song := *t
	tr := &song
	neLocked := ""
	if t.IsEpisode() {
		neLocked = "播客节目暂不可添加到歌单"
	} else if strings.TrimSpace(t.Name) == "" {
		neLocked = "歌曲信息不完整，暂不可添加到网易云歌单"
	}
	var sub [][]menuAction
	if a.profile != nil {
		var to []menuAction
		for i := range a.mine {
			if pl := &a.mine[i]; !pl.Fixed && listRef(pl) != list {
				ref := listRef(pl)
				to = append(to, menuAction{
					label:    pl.Name,
					icon:     iconNote,
					pictured: true,
					cover:    a.playlistCover(ref, pl),
					key:      menuPlaylist(ref),
					locked:   neLocked,
					do:       func() { a.addTo(ref, tr) },
				})
			}
		}
		sub = append(sub, []menuAction{{label: "新建歌单…", icon: iconPlus, locked: neLocked, do: func() { a.newPlaylist(tr) }}})
		if len(to) > 0 {
			sub = append(sub, to)
		}
	}
	if len(a.qqPlaylists) > 0 && !t.IsEpisode() {
		qqLocked := ""
		if strings.TrimSpace(t.Name) == "" {
			qqLocked = "歌曲信息不完整，暂不可添加到 QQ 音乐歌单"
		}
		qqSub := make([]menuAction, 0, len(a.qqPlaylists))
		for i := range a.qqPlaylists {
			pl := a.qqPlaylists[i]
			if pl.Fixed {
				continue
			}
			ref := music.Ref{Source: "qq", ID: pl.ID}
			if ref == list {
				continue
			}
			qqID, qqName := pl.ID, pl.Name
			qqSub = append(qqSub, menuAction{
				label:    qqName,
				icon:     iconNote,
				pictured: true,
				cover:    a.playlistCover(ref, &pl),
				key:      menuPlaylist(ref),
				locked:   qqLocked,
				do:       func() { a.addToQQPlaylist(qqID, qqName, song) },
			})
		}
		if len(qqSub) > 0 {
			sub = append(sub, qqSub)
		}
	}
	if !t.IsEpisode() {
		aggLists := a.aggList()
		aggSub := make([]menuAction, 0, len(aggLists)+1)
		aggSub = append(aggSub, menuAction{label: "新建聚合歌单…", icon: iconPlus, pictured: true, do: func() { a.openNewAggPlaylist(&song) }})
		for i := range aggLists {
			pl := aggLists[i]
			ref := aggRef(pl.ID)
			if ref == list {
				continue
			}
			aggSub = append(aggSub, menuAction{
				label:    pl.Name,
				icon:     iconNote,
				pictured: true,
				cover:    a.playlistCover(ref, &pl),
				key:      menuPlaylist(ref),
				do:       func() { a.addToAggPlaylist(pl.ID, song) },
			})
		}
		sub = append(sub, aggSub)
	}
	if len(sub) == 0 {
		return nil
	}
	a.markAdded(sub, []music.Track{song})
	acts := []menuAction{{label: "添加到歌单", icon: iconPlus, sub: sub}}
	if a.editable(list) != nil || (t.Source == "qq" && a.editableQQPlaylist(list) != nil) {
		acts = append(acts, menuAction{label: "从歌单中移除", icon: iconTrash, do: func() { a.removeFrom(list, tr) }})
	}
	return acts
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
		if d.agg {
			title = "新建聚合歌单"
		}
		if !d.rename.IsZero() {
			title, action = "重命名歌单", "保存"
			if d.agg {
				title = "重命名聚合歌单"
			}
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
	count := max(len(d.songs), len(d.aggKeys))
	removing := count > 0
	if removing && (d.id.Source == "qq" && d.qqGen != a.qqGen || d.id.Source != "qq" && d.gen != a.accountGen) {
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
			title, body, label = "从歌单移除", fmt.Sprintf("确定从歌单移除选中的 %d 首吗？", count), "确认移除"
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
func (a *app) playlistMenu(pl *music.Playlist) [][]menuAction {
	return a.playlistMenuFor(listRef(pl), pl)
}

func (a *app) playlistMenuFor(ref music.Ref, pl *music.Playlist) [][]menuAction {
	look := append([]menuAction{{label: "重命名…", icon: iconRename, do: func() { a.startRenameRef(ref, pl) }}},
		a.ownCoverActions(ownPlaylistKey(ref), "")...)
	groups := [][]menuAction{look}
	if !pl.Private && (pl.URL != "" || ref.Source != "qq") {
		groups = append(groups, []menuAction{a.shareAction(pl)})
	}
	groups = append(groups, []menuAction{{label: "删除歌单…", icon: iconTrash, danger: true, do: func() { a.confirmDeleteRef(ref, pl) }}})
	return groups
}
