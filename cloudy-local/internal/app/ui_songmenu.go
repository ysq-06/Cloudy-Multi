package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/store/legacy"
)

// copyText puts text on the clipboard; tests replace it.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// songActions lists what can be done with tr, in groups: playing it next
// (or, playing, once more), copying its title, its title with its artists,
// or the link to its page, opening its artists' or album's, and, signed in,
// adding it to a playlist or taking it out of pid, the playlist it is
// listed in, if set.
func (a *app) songActions(tr *music.Track, pid music.Ref) [][]menuAction {
	return a.songActionsNext(tr, pid, true)
}

// songActionsNext is songActions with 下一首播放 or without it: the player
// bar's menu has it under 音质 instead.
func (a *app) songActionsNext(t *music.Track, pid music.Ref, withNext bool) [][]menuAction {
	// The list can move under the menu; the song it names cannot.
	var next []menuAction
	if withNext {
		next = a.nextActions(*t)
	}
	if !legacy.Storable(*t) {
		return a.withPluginTrackActions(a.sourceSongActions(*t, pid, next), t)
	}
	// A file put in the folder by hand is no NetEase song: only its file
	// can be acted on. A downloaded song is still one, with its file too.
	if t.Source == music.Local {
		groups := a.downloadedSongActions(t)
		if len(next) > 0 {
			groups = append([][]menuAction{next}, groups...)
		}
		return a.withPluginTrackActions(a.withCoverAction(groups, t), t)
	}
	song := *t
	if t.IsEpisode() {
		groups := a.programActions(t)
		if first := a.withComments(next, *t); len(first) > 0 {
			groups = append([][]menuAction{first}, groups...)
		}
		return a.withPluginTrackActions(a.withCoverAction(groups, t), t)
	}
	a.loadDownloads(false)
	save, _ := a.downloadMenuAction(t)
	if a.profile != nil && song.Source == accountSource && accountExtensions().Together != nil {
		next = append([]menuAction{a.togetherAction(*t)}, next...)
	}
	groups := [][]menuAction{
		next,
		{
			{label: "复制歌名", icon: iconCopy, do: func() { copyText(t.Name) }},
			{label: "复制歌名和歌手", icon: iconCopy, do: func() { copyText(t.Name + " - " + t.ArtistNames()) }},
			{label: "复制链接", icon: iconLink, do: func() { copyText(song.URL) }},
		},
	}
	// 查看评论 beside the first (#245).
	groups[0] = a.withComments(groups[0], *t)
	if t.LocalPath != "" {
		groups = append(groups, []menuAction{
			{label: "在文件夹中显示", icon: iconFolder, do: func() { mygo.Shell.ShowItemInFolder(song.LocalPath) }},
			{label: "复制文件路径", icon: iconCopy, do: func() { copyText(song.LocalPath) }},
		})
	}
	files := []menuAction{save, {label: "下载歌词", icon: iconLyrics, do: func() { a.openLyricDownload(song) }}}
	files = append(files, a.ownLyricsActions(song)...)
	if t.Album.ImageURL != "" {
		files = append(files, a.coverAction(t))
	}
	groups = append(groups, files)
	// Its artists' and album's pages, those NetEase has.
	var pages []menuAction
	for _, ar := range t.Artists {
		if ar.ID != "" {
			ref := music.Ref{Source: t.Source, ID: ar.ID}
			pages = append(pages, menuAction{label: "查看歌手：" + ar.Name, title: ar.Name, note: "歌手", icon: iconUser,
				do: func() { a.openArtist(ref) }})
		}
	}
	if ref := albumRef(t); !ref.IsZero() {
		pages = append(pages, menuAction{label: "查看专辑：" + t.Album.Name, title: t.Album.Name, note: "专辑", icon: iconAlbum,
			do: func() { a.openPage(route{page: pageAlbum, ref: ref}) }})
	}
	if len(pages) > 0 {
		groups = append(groups, pages)
	}
	if lists := a.playlistActions(t, pid); len(lists) > 0 {
		groups = append(groups, lists)
		if isAggRef(pid) {
			groups = append(groups, []menuAction{{
				label: "从聚合歌单移除",
				icon:  iconTrash,
				do:    func() { a.removeFromAggPlaylist(pid.ID, &song) },
			}})
		}
	} else if agg := a.aggPlaylistActions(t, pid); len(agg) > 0 {
		groups = append(groups, agg)
	}
	if label, do := a.dislikeKind(t); do != nil && (withNext || !a.radioFeedbackFor(t)) {
		groups = append(groups, []menuAction{{label: label, icon: iconTrash, do: do}})
	}
	// On the drive's page, a song of the drive can leave it (#75).
	if a.route.page == pageCloud {
		if _, ok := a.cloud.drive.File(*t); ok {
			song := *t
			groups = append(groups, []menuAction{{label: "从云盘删除", icon: iconTrash, danger: true, do: func() {
				a.confirmCloudDelete([]music.Track{song})
			}}})
		}
	}
	if !t.IsEpisode() && t.Source != music.Local && len(fallbackCandidateSources(t.Source)) > 0 {
		trCopy := *t
		groups = append(groups, []menuAction{{label: "换源播放", icon: iconRefresh, do: func() { a.switchTrackSource(trCopy) }}})
	}
	return a.withPluginTrackActions(groups, t)
}

func (a *app) aggPlaylistActions(t *music.Track, pid music.Ref) []menuAction {
	if t == nil || t.ID == "" || t.IsEpisode() {
		return nil
	}
	song := *t
	lists := a.aggList()
	subLists := make([]menuAction, 0, len(lists))
	for i := range lists {
		pl := lists[i]
		ref := aggRef(pl.ID)
		if ref == pid {
			continue
		}
		subLists = append(subLists, menuAction{
			label:    pl.Name,
			icon:     iconNote,
			pictured: true,
			cover:    a.playlistCover(ref, &pl),
			key:      menuPlaylist(ref),
			do:       func() { a.addToAggPlaylist(pl.ID, song) },
		})
	}
	sub := [][]menuAction{{{label: "新建聚合歌单…", icon: iconPlus, do: func() { a.openNewAggPlaylist(&song) }}}}
	if len(subLists) > 0 {
		sub = append(sub, subLists)
	}
	a.markAdded(sub, []music.Track{song})
	acts := []menuAction{{label: "添加到聚合歌单", icon: iconNote, sub: sub}}
	if isAggRef(pid) {
		aggID := pid.ID
		acts = append(acts, menuAction{label: "从聚合歌单移除", icon: iconTrash, do: func() { a.removeFromAggPlaylist(aggID, &song) }})
	}
	return acts
}

func (a *app) withPluginTrackActions(groups [][]menuAction, t *music.Track) [][]menuAction {
	if a.v12Plugins == nil || t == nil {
		return groups
	}
	acts := a.v12Plugins.TrackActions()
	if len(acts) == 0 {
		return groups
	}
	ht := toHostTrack(*t)
	pluginGroup := make([]menuAction, 0, len(acts))
	for _, act := range acts {
		act := act
		label := act.Label
		if label == "" {
			label = act.ID
		}
		pluginGroup = append(pluginGroup, menuAction{
			label: label,
			icon:  iconPuzzle,
			do: func() {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					err := a.v12Plugins.RunTrackAction(ctx, act.FullID, ht)
					if err != nil {
						a.post(func() {
							a.say("v12-plugin", "插件动作执行失败："+err.Error())
							a.redraw()
						})
					}
				}()
			},
		})
	}
	return append(groups, pluginGroup)
}

func (a *app) downloadMenuAction(t *music.Track) (menuAction, bool) {
	if t == nil || t.IsEpisode() || t.Source == music.Local {
		return menuAction{}, false
	}
	song := *t
	a.loadDownloads(false)
	if t.LocalPath != "" && a.inDownloads(t.LocalPath) || t.LocalPath == "" && a.downloaded(t.Ref()) {
		return menuAction{label: "从本地删除", icon: iconTrash, danger: true, do: func() { a.confirmDeleteDownload(song) }}, true
	}
	if !a.canDownloadTrack(&song) {
		return menuAction{}, false
	}
	var startDL func()
	if t.LocalPath != "" {
		// A file of the listener's own music, which the source knows.
		startDL = func() {
			cp := song
			cp.LocalPath = ""
			a.startDownload(cp)
		}
	} else {
		startDL = func() { a.startDownload(song) }
	}
	act := menuAction{label: "下载到本机", icon: iconDownload, do: startDL}
	if a.settings.LXQualityBestMatch {
		sub, _ := a.downloadQualitySubGroups(&song)
		if len(sub) > 0 && len(sub[0]) > 0 {
			act.sub = sub
			act.liveSub = func() [][]menuAction {
				groups, _ := a.downloadQualitySubGroups(&song)
				return groups
			}
		}
	}
	return act, true
}

// sourceSongActions are what can be done with a song of a source other
// than NetEase's and the listener's files: playing it next, copying its
// title or link, downloading it when available, and opening its artists' and album's pages there.
func (a *app) sourceSongActions(song music.Track, pid music.Ref, next []menuAction) [][]menuAction {
	var groups [][]menuAction
	if first := a.withComments(next, song); len(first) > 0 {
		groups = append(groups, first)
	}
	copies := []menuAction{
		{label: "复制歌名", icon: iconCopy, do: func() { copyText(song.Name) }},
		{label: "复制歌名和歌手", icon: iconCopy, do: func() { copyText(song.Name + " - " + song.ArtistNames()) }},
	}
	if song.URL != "" {
		copies = append(copies, menuAction{label: "复制链接", icon: iconLink, do: func() { copyText(song.URL) }})
	}
	groups = append(groups, copies)
	if song.LocalPath != "" {
		groups = append(groups, []menuAction{
			{label: "在文件夹中显示", icon: iconFolder, do: func() { mygo.Shell.ShowItemInFolder(song.LocalPath) }},
			{label: "复制文件路径", icon: iconCopy, do: func() { copyText(song.LocalPath) }},
		})
	}
	var files []menuAction
	if save, ok := a.downloadMenuAction(&song); ok {
		files = append(files, save)
	}
	if !song.IsEpisode() && song.Source != music.Local {
		files = append(files, menuAction{label: "下载歌词", icon: iconLyrics, do: func() { a.openLyricDownload(song) }})
		files = append(files, a.ownLyricsActions(song)...)
	}
	if song.Album.ImageURL != "" {
		files = append(files, a.coverAction(&song))
	}
	if len(files) > 0 {
		groups = append(groups, files)
	}
	var pages []menuAction
	for _, ar := range song.Artists {
		if ar.ID != "" {
			ref := music.Ref{Source: song.Source, ID: ar.ID}
			pages = append(pages, menuAction{label: "查看歌手：" + ar.Name, title: ar.Name, note: "歌手", icon: iconUser,
				do: func() { a.openPage(route{page: pageArtist, ref: ref}) }})
		}
	}
	if ref := albumRef(&song); !ref.IsZero() {
		pages = append(pages, menuAction{label: "查看专辑：" + song.Album.Name, title: song.Album.Name, note: "专辑", icon: iconAlbum,
			do: func() { a.openPage(route{page: pageAlbum, ref: ref}) }})
	}
	if len(pages) > 0 {
		groups = append(groups, pages)
	}
	if agg := a.aggPlaylistActions(&song, pid); len(agg) > 0 {
		groups = append(groups, agg)
	}
	if !song.IsEpisode() && song.Source != music.Local && len(fallbackCandidateSources(song.Source)) > 0 {
		trCopy := song
		groups = append(groups, []menuAction{{label: "换源播放", icon: iconRefresh, do: func() { a.switchTrackSource(trCopy) }}})
	}
	return groups
}

// nextActions is 下一首播放 for song, under 一起听 (the user, 2026-12-03),
// or, for the song playing, 再听一遍: it plays once more as it ends, and a
// second press takes that back. In a room, where both hear the same, it
// does not play again for one of them.
func (a *app) nextActions(song music.Track) []menuAction {
	cur := a.pl.Current()
	if cur == nil || cur.Key() != song.Key() || cur.LocalPath != song.LocalPath {
		return []menuAction{{label: "下一首播放", icon: iconNext, do: func() { a.playNext([]music.Track{song}) }}}
	}
	if a.together.in {
		return nil
	}
	on := a.pl.Again()
	return []menuAction{{label: "再听一遍", icon: iconRepeat1, checked: on, do: a.toggleAgain}}
}

// togetherAction is 一起听 in the menu of song: it opens the panel, to
// listen to song with a friend, or, in a room, to see it.
func (a *app) togetherAction(song music.Track) menuAction {
	act := menuAction{label: "一起听…", icon: iconTogether, do: func() { a.openTogether(&song) }}
	if t := &a.together; t.in {
		act.label, act.note = "一起听", "等对方加入"
		if t.room.Connected {
			act.note = a.togetherPartnerName()
		}
	}
	return act
}

// withCoverAction adds saving the cover, in a group of its own, to the
// menus that have no download row to put it beside.
func (a *app) withCoverAction(groups [][]menuAction, tr *music.Track) [][]menuAction {
	if tr.Album.ImageURL == "" {
		return groups
	}
	return append(groups, []menuAction{a.coverAction(tr)})
}

// playNext puts tracks right after the song playing, and says so.
func (a *app) playNext(tracks []music.Track) {
	n := a.pl.PlayNext(tracks)
	switch {
	case n == 0:
		a.toast = "已经是下一首了"
	case n == 1:
		a.toast = "下一首播放：" + tracks[0].Name
	default:
		a.toast = fmt.Sprintf("已安排 %d 首在下一首播放", n)
	}
	a.redraw()
}

// programActions lists what can be done with an episode: copying its title
// or the link to its page, or opening its podcast's.
func (a *app) programActions(tr *music.Track) [][]menuAction {
	return [][]menuAction{
		{
			{label: "复制节目名", icon: iconCopy, do: func() { copyText(tr.Name) }},
			{label: "复制链接", icon: iconLink, do: func() { copyText(tr.URL) }},
		},
		{{label: "查看播客", icon: iconPodcast, do: func() { a.openPage(route{page: pagePodcast, ref: music.Ref{Source: tr.Source, ID: tr.ShowID}}) }}},
	}
}

// songHead heads the menu of tr with what it is about.
func (a *app) songHead(tr *music.Track) func(c *ui.Context, ink paneInk) {
	return a.trackHead(tr.Name, tr.Album.ImageURL, tr.ArtistNames())
}

func (a *app) trackHead(name, cover, artists string) func(*ui.Context, paneInk) {
	return func(c *ui.Context, ink paneInk) {
		ui.Row(c).Height(58).Padding(0, 8, 0, 8).Gap(11).AlignItems(ui.Center).Children(func() {
			a.cover(c, cover, 96, 40, 8).Shrink(0)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13.5).FontWeight(600).SingleLine()
				ui.Text(c, artists).FontSize(12).TextColor(ink.muted).SingleLine()
			})
		})
	}
}

// songMenu is three dots that open the menu of tr, over Now Playing. Its
// menu takes the theme, as the player bar's does: a dark glass in a light
// theme stood out (the user, 1.3.7-test.6).
func (a *app) songMenu(c *ui.Context, tr *music.Track, size float32, color ui.Color) ui.Element {
	return a.songMenuLabeled(c, tr, false, size, color, "更多")
}

func (a *app) radioFeedbackFor(tr *music.Track) bool {
	cur, radio := a.pl.Current(), a.pl.Radio()
	return (radio == heartRadio || radio == qqGuessRadio) && cur != nil && cur.Key() == tr.Key() && cur.LocalPath == tr.LocalPath
}

func (a *app) moreSongActions(tr *music.Track, extra ...[]menuAction) [][]menuAction {
	fx := menuAction{label: "音效", icon: iconWave, note: a.effectsNote(), do: a.openEffects}
	first := append([]menuAction{fx, a.qualityAction(tr)}, a.nextActions(*tr)...)
	if a.radioFeedbackFor(tr) {
		song, radio := *tr, a.pl.Radio()
		first = append(first, menuAction{label: "不感兴趣", icon: iconTrash, do: func() {
			if a.pl.Radio() == radio && a.radioFeedbackFor(&song) {
				a.dislikeFM()
			}
		}})
	}
	groups := append([][]menuAction{first}, extra...)
	return append(groups, a.songActionsNext(tr, music.Ref{}, false)...)
}

// songMenuLabeled is songMenu with the name its button is known by: the
// player bar calls it details. onDark makes its menu dark whatever the
// theme; both take the theme now.
func (a *app) songMenuLabeled(c *ui.Context, tr *music.Track, onDark bool, size float32, color ui.Color, label string, extra ...[]menuAction) ui.Element {
	b := iconButton(c, iconMore, size, color, label)
	if b.Clicked() {
		a.menuBelow(b, onDark, a.moreSongActions(tr, extra...), a.songHead(tr))
	}
	return b
}

// compactPlayerActions keeps the tools omitted from a narrow bar in its
// existing menu, including the playback mode and floating windows.
func (a *app) compactPlayerActions(tr *music.Track) []menuAction {
	var modes []menuAction
	for _, mode := range []player.PlayMode{player.ModeOrder, player.ModeLoop, player.ModeOne, player.ModeShuffle} {
		modes = append(modes, menuAction{label: mode.Name(), icon: modeIcon(mode), checked: a.pl.Mode() == mode, do: func() {
			a.pl.SetMode(mode)
			a.say("mode", mode.Name())
		}})
	}
	actions := []menuAction{
		{label: "播放模式", icon: modeIcon(a.pl.Mode()), note: a.pl.Mode().Name(), sub: [][]menuAction{modes}},
		{label: "桌面歌词", icon: iconSubtitles, checked: a.settings.DeskLyrics, do: a.toggleDeskLyrics},
		{label: "迷你窗口", icon: iconMiniWin, do: a.showMini},
	}
	if mode := a.transportMode(); mode.icon == iconHeart {
		mode.label = "退出" + mode.label
		actions[0] = mode
	}
	// Signed in, the song actions already have the playlist submenu.
	if a.profile == nil && tr.Source == music.NetEase && !tr.IsEpisode() {
		actions = append(actions, menuAction{label: "添加到歌单", icon: iconListPlus, do: func() {
			a.toast = "登录后才能添加到歌单"
			a.openLogin()
		}})
	}
	return actions
}

// songContext opens the menu of tr, listed in pid if set, on a right click
// on el, what shows it.
func (a *app) songContext(el ui.Element, tr *music.Track, pid music.Ref) {
	a.contextMenu(el, false, func() [][]menuAction { return a.songActions(tr, pid) }, a.songHead(tr))
}

// qualityAction is 音质 in the menu of tr, what plays: its levels, the one
// chosen checked, each taking at once (#60). A song of the listener's cloud
// drive streams as uploaded whatever their membership, so nothing of it is
// locked or tagged (#253).
func (a *app) qualitySubGroups(tr *music.Track) ([][]menuAction, string) {
	return a.qualityTierSubGroups(tr, func(t music.Track, opt sourceQualityOption) {
		a.selectTrackSourceOption(t, opt)
	}, true)
}

func (a *app) downloadQualitySubGroups(tr *music.Track) ([][]menuAction, string) {
	return a.qualityTierSubGroups(tr, func(t music.Track, opt sourceQualityOption) {
		cp := t
		cp.LocalPath = ""
		a.startDownloadWithOption(cp, opt)
	}, false)
}

func (a *app) qualityTierSubGroups(tr *music.Track, onPick func(music.Track, sourceQualityOption), showPref bool) ([][]menuAction, string) {
	cloud := tr != nil && tr.HasBadge(music.BadgeCloud)
	trSource := ""
	if tr != nil {
		trSource = tr.Source
	}
	isNetEaseTrack := trSource == "" || trSource == accountSource || trSource == music.Local

	var probed []sourceQualityOption
	var activeSrc string
	var probing bool
	activeTier := a.settings.Quality
	if !isNetEaseTrack {
		if q := a.qualityFor(trSource); q != "" {
			activeTier = normalizeQualityTier(q)
		}
	}
	if tr != nil {
		if a.settings.LXQualityBestMatch {
			a.ensureTrackQualityProbe(tr)
		}
		m := a.ensureMediaBridge()
		probed = m.probeOptionsFor(tr.Ref())
		probing = m.isProbingFor(tr.Ref())
		activeSrc = m.activeSourceFor(tr.Ref())
		if cr, hasCR := m.getCachedRoute(tr.Ref()); hasCR && cr.level != "" {
			activeTier = normalizeQualityTier(cr.level)
		}
		if ov, hasOv := m.getOverride(tr.Ref()); hasOv && ov.level != "" {
			activeTier = normalizeQualityTier(ov.level)
		}
		if a.pl != nil {
			if cur := a.pl.Current(); cur != nil && cur.Ref() == tr.Ref() {
				if st := a.pl.Stream(); st != nil && strings.TrimSpace(st.Level) != "" {
					activeTier = normalizeQualityTier(st.Level)
				}
			}
		}
	}

	buildPrefRowsFor := func(targetSource string, includeAllTiers bool) ([]menuAction, string) {
		isTargetNetEase := targetSource == "" || targetSource == accountSource || targetSource == music.Local
		selectedPref := a.rawQualityPrefFor(targetSource)
		if targetSource == trSource && !includeAllTiers && !isNetEaseTrack && activeTier != "" && selectedPref != qualityBest {
			selectedPref = activeTier
		}
		if includeAllTiers && selectedPref != qualityBest {
			selectedPref = normalizeQualityTier(selectedPref)
		}
		targetDeclared := map[string]bool{}
		targetNeeds := map[string]*music.Needs{}
		if !isTargetNetEase {
			if src, err := sources.Of(music.Ref{Source: targetSource}); err == nil && src != nil {
				for _, dq := range src.Info().Qualities {
					if dq.Needs != nil && dq.Needs.Label != "" {
						targetNeeds[dq.ID] = dq.Needs
						targetNeeds[normalizeQualityTier(dq.ID)] = dq.Needs
					}
				}
				if !includeAllTiers {
					for _, spec := range declaredTiersForSource(src) {
						targetDeclared[spec.tier] = true
					}
				}
			}
		}
		// Present 可用最高音质 first when showing all tiers.
		ordered := make([]struct{ level, label string }, 0, len(qualityLevels))
		for _, q := range qualityLevels {
			if q.level == qualityBest {
				ordered = append(ordered, q)
			}
		}
		for _, q := range qualityLevels {
			if q.level != qualityBest {
				ordered = append(ordered, q)
			}
		}
		if !includeAllTiers {
			ordered = qualityLevels
		}
		var rows []menuAction
		prefNote := ""
		for _, q := range ordered {
			q := q
			if !includeAllTiers && !isTargetNetEase && q.level != qualityBest && len(targetDeclared) > 0 && !targetDeclared[q.level] {
				continue
			}
			on := q.level == selectedPref
			if on {
				prefNote = qualityShort(q.label)
			}
			tag, tagColor, locked := "", "", ""
			if isTargetNetEase && !cloud {
				if n := neteaseNeeds(q.level); n != nil {
					tag, tagColor = n.Label, n.Color
				}
				locked = a.levelLocked(q.level)
			} else if n := targetNeeds[q.level]; n != nil {
				// A11: display-only badge & color from plugin; never lock third-party tiers.
				tag, tagColor = n.Label, n.Color
			}
			srcID := targetSource
			rows = append(rows, menuAction{label: q.label, checked: on, tag: tag, tagColor: tagColor, locked: locked, do: func() { a.setQualityFor(srcID, q.level) }})
		}
		return rows, prefNote
	}
	buildPrefRows := func() ([]menuAction, string) {
		return buildPrefRowsFor(trSource, false)
	}
	buildAllSourcePrefRows := func() []menuAction {
		orderIdx := a.sourceOrderIndexMap()
		all := sources.All()
		type srcItem struct {
			id   string
			name string
		}
		items := make([]srcItem, 0, len(all))
		seen := make(map[string]bool, len(all))
		for _, src := range all {
			if src == nil || !src.Can("stream") {
				continue
			}
			info := src.Info()
			if info.ID == "" || info.ID == music.Local || seen[info.ID] {
				continue
			}
			seen[info.ID] = true
			name := sourceName(info.ID)
			if name == "" {
				name = info.Name
			}
			items = append(items, srcItem{id: info.ID, name: name})
		}
		slices.SortStableFunc(items, func(x, y srcItem) int {
			xo, xHas := orderIdx[x.id]
			yo, yHas := orderIdx[y.id]
			if xHas && yHas && xo != yo {
				return cmp.Compare(xo, yo)
			}
			if xHas != yHas {
				if xHas {
					return -1
				}
				return 1
			}
			if c := cmp.Compare(fallbackSourcePriority(x.id), fallbackSourcePriority(y.id)); c != 0 {
				return c
			}
			return cmp.Compare(x.name, y.name)
		})
		rows := make([]menuAction, 0, len(items))
		for _, it := range items {
			subRows, prefNote := buildPrefRowsFor(it.id, true)
			if len(subRows) == 0 {
				continue
			}
			rows = append(rows, menuAction{
				label: it.name,
				note:  prefNote,
				sub:   [][]menuAction{subRows},
			})
		}
		return rows
	}

	if tr != nil && a.settings.LXQualityBestMatch && len(probed) > 0 {
		// Merge available sources by normalized quality tier and show ONLY tiers
		// that have at least one available source, sorted highest to lowest.
		type tierBucket struct {
			tier string
			opts []sourceQualityOption
			seen map[string]bool
		}
		orderIdx := a.sourceOrderIndexMap()
		byTier := make(map[string]*tierBucket)
		for _, opt := range probed {
			tier := normalizeQualityTier(opt.Level)
			if tier == "" || opt.SourceID == "" {
				continue
			}
			b := byTier[tier]
			if b == nil {
				b = &tierBucket{tier: tier, seen: make(map[string]bool)}
				byTier[tier] = b
			}
			if b.seen[opt.SourceID] {
				continue
			}
			b.seen[opt.SourceID] = true
			b.opts = append(b.opts, opt)
		}
		buckets := make([]*tierBucket, 0, len(byTier))
		for _, b := range byTier {
			slices.SortStableFunc(b.opts, func(x, y sourceQualityOption) int {
				if x.Verified != y.Verified {
					if x.Verified {
						return -1
					}
					return 1
				}
				if c := cmp.Compare(y.BitRate, x.BitRate); c != 0 {
					return c
				}
				xo, xHas := orderIdx[x.SourceID]
				yo, yHas := orderIdx[y.SourceID]
				if xHas && yHas && xo != yo {
					return cmp.Compare(xo, yo)
				}
				if xHas != yHas {
					if xHas {
						return -1
					}
					return 1
				}
				return cmp.Compare(fallbackSourcePriority(x.SourceID), fallbackSourcePriority(y.SourceID))
			})
			buckets = append(buckets, b)
		}
		slices.SortFunc(buckets, func(a, b *tierBucket) int {
			return cmp.Compare(tierRank(b.tier), tierRank(a.tier))
		})

		trCopy := *tr
		rows := make([]menuAction, 0, len(buckets))
		note := ""
		for _, b := range buckets {
			if len(b.opts) == 0 {
				continue
			}
			tierLabel := formatFlatQualitySpec(b.tier, b.opts[0].Format)
			tierChecked := showPref && b.tier == activeTier
			if tierChecked {
				note = tierLabel
			}
			firstOpt := b.opts[0]
			if len(b.opts) == 1 {
				opt := firstOpt
				rowNote := opt.SourceName
				if rowNote == "" {
					rowNote = sourceName(opt.SourceID)
				}
				on := tierChecked && (activeSrc == "" || activeSrc == opt.SourceID)
				if on {
					note = tierLabel
				}
				rows = append(rows, menuAction{
					label:     tierLabel,
					note:      rowNote,
					keepTitle: true,
					checked:   on,
					do:        func() { onPick(trCopy, opt) },
				})
				continue
			}
			flyRows := make([]menuAction, 0, len(b.opts))
			anyChecked := false
			for _, opt := range b.opts {
				opt := opt
				on := tierChecked && activeSrc == opt.SourceID
				if on {
					anyChecked = true
				}
				flyNote := formatFlatQualitySpec(opt.Level, opt.Format)
				if on {
					flyNote = "当前"
				}
				flyRows = append(flyRows, menuAction{
					label:   opt.SourceName,
					note:    flyNote,
					checked: on,
					do:      func() { onPick(trCopy, opt) },
				})
			}
			rows = append(rows, menuAction{
				label:       tierLabel,
				note:        fmt.Sprintf("%d个源", len(b.opts)),
				keepTitle:   true,
				checked:     anyChecked || tierChecked,
				flyoutLeft:  flyRows,
				flyoutTitle: tierLabel + " · 可用音源",
				do:          func() { onPick(trCopy, firstOpt) },
			})
		}
		if showPref && note == "" && len(buckets) > 0 {
			note = formatFlatQualitySpec(activeTier, "")
		}
		groups := [][]menuAction{rows}
		var metaGroup []menuAction
		if probing {
			metaGroup = append(metaGroup, menuAction{label: "正在探测更多音源…", locked: "正在探测更多音源…"})
		}
		if showPref {
			prefRows, prefNote := buildPrefRowsFor(trSource, true)
			if len(prefRows) > 0 {
				prefGroups := [][]menuAction{prefRows}
				if srcPrefRows := buildAllSourcePrefRows(); len(srcPrefRows) > 0 {
					prefGroups = append(prefGroups, srcPrefRows)
				}
				metaGroup = append(metaGroup, menuAction{
					label: "默认音质偏好",
					note:  prefNote,
					sub:   prefGroups,
				})
			}
		} else {
			metaGroup = append(metaGroup, menuAction{
				label: "自动（最高可用）",
				do: func() {
					cp := trCopy
					cp.LocalPath = ""
					a.startDownload(cp)
				},
			})
		}
		if len(metaGroup) > 0 {
			groups = append(groups, metaGroup)
		}
		return groups, note
	}

	if !showPref {
		return nil, ""
	}
	levels, note := buildPrefRows()
	groups := [][]menuAction{levels}
	if probing && tr != nil && a.settings.LXQualityBestMatch {
		groups = append(groups, []menuAction{{label: "正在探测可用音源…", locked: "正在探测可用音源…"}})
	}
	return groups, note
}

func (a *app) qualityAction(tr *music.Track) menuAction {
	sub, note := a.qualitySubGroups(tr)
	return menuAction{
		label: "音质",
		icon:  iconHeadset,
		note:  note,
		sub:   sub,
		liveSub: func() [][]menuAction {
			groups, _ := a.qualitySubGroups(tr)
			return groups
		},
	}
}

// qualityShort is a level's label without what is in brackets: 极高 for
// 极高（320k）.
func qualityShort(label string) string {
	if i := strings.Index(label, "（"); i > 0 {
		return label[:i]
	}
	return label
}

func (a *app) saveQualityPref(source, level string) bool {
	if source == "" || source == accountSource || source == music.Local {
		if a.settings.Quality == level {
			return false
		}
		a.settings.Quality = level
		a.changed()
		return true
	}
	norm := normalizeSourceQualityID(source, level)
	cur := a.settings.SourceQuality[source]
	if source == "qq" && cur == "" {
		cur = normalizeSourceQualityID("qq", a.settings.QQQuality)
	}
	changed := cur != norm || (source == "qq" && a.settings.QQQuality != norm)
	if !changed {
		return false
	}
	if a.settings.SourceQuality == nil {
		a.settings.SourceQuality = map[string]string{}
	}
	a.settings.SourceQuality[source] = norm
	if source == "qq" {
		a.settings.QQQuality = norm
	}
	a.changed()
	return true
}

func (a *app) setQualityFor(source, level string) {
	if source == "" || source == accountSource || source == music.Local {
		a.setQuality(level)
		return
	}
	cleared := a.clearQualityOverride()
	if !a.saveQualityPref(source, level) && !cleared {
		return
	}
	a.pl.Requality()
	norm := normalizeSourceQualityID(source, level)
	for _, q := range qualityLevels {
		if q.level == norm {
			short := qualityShort(q.label)
			suffix := "音质"
			if strings.HasSuffix(short, "音质") {
				suffix = ""
			}
			a.toast = "已切换为" + sourceName(source) + " · " + short + suffix
			break
		}
	}
}

// setQuality streams at level from now on, what plays too, again from
// where it is.
func (a *app) setQuality(level string) {
	cleared := a.clearQualityOverride()
	if level == a.settings.Quality && !cleared {
		return
	}
	a.settings.Quality = level
	a.changed()
	a.pl.Requality()
	for _, q := range qualityLevels {
		if q.level == level {
			short := qualityShort(q.label)
			suffix := "音质"
			if strings.HasSuffix(short, "音质") {
				suffix = ""
			}
			a.toast = "已切换为" + short + suffix
		}
	}
}

func (a *app) clearQualityOverride() bool {
	if a.multiMedia == nil || a.pl == nil || a.pl.Current() == nil {
		return false
	}
	ref := a.pl.Current().Ref()
	_, picked := a.multiMedia.getOverride(ref)
	a.multiMedia.clearOverride(ref)
	a.multiMedia.deleteCachedRoute(ref)
	return picked
}
