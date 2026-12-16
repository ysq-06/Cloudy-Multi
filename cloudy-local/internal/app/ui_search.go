package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

// searchResults and searchSuggest search NetEase; tests replace them.
var (
	searchResults = netease.SearchPage
	searchSuggest = netease.SearchSuggestContext
)

// searchLimit is how many results load at a time.
const searchLimit = 60

// searchKinds are the kinds of search, as their tabs show them.
var searchKinds = []struct {
	kind        netease.SearchType
	label, unit string
}{
	{netease.SearchSongs, "单曲", "首单曲"},
	{netease.SearchArtists, "歌手", "位歌手"},
	{netease.SearchAlbums, "专辑", "张专辑"},
	{netease.SearchPlaylists, "歌单", "个歌单"},
	{netease.SearchUsers, "用户", "位用户"},
	{netease.SearchPodcasts, "播客", "个播客"},
}

// searchData is what a search found, as far as its pages have loaded.
type searchData struct {
	res  netease.SearchResult
	page paged
	// pages is how many pages have loaded, so the next page advances by
	// pages * searchLimit instead of the merged or deduplicated result len.
	pages int
	// extra is how many more results res holds than the search's pages
	// brought, which the next page starts after: the original, added,
	// is one more, and left out of a later page as already shown, one fewer.
	extra int
	// original is the song most of a song search's covers are of, put
	// first and marked 原唱.
	original int64
}

// search searches for q, of the kind last searched for.
func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	kind := a.searched.kind
	if kind == 0 {
		kind = netease.SearchSongs
	}
	a.searchFor(route{page: pageSearch, query: q, kind: kind})
}

// searchFor opens the page of a search, remembering its query. Searched
// for again, it loads anew.
func (a *app) searchFor(r route) {
	a.rememberSearch(r.query)
	a.dismissSuggestions()
	if r == a.route {
		a.nowPlaying = false
		a.loadSearch(r, true)
		return
	}
	a.open(r)
}

// loadSearch loads the first page of a search, unless it has, or again.
func (a *app) loadSearch(r route, again bool) {
	if a.searches[r] != nil && !again {
		return
	}
	d := &searchData{}
	a.searches[r] = d
	a.moreResults(r, d)
}

// moreResults loads the next page of a search. A search done again has
// new data, so the last one's pages land where nothing shows them.
func (a *app) moreResults(r route, d *searchData) {
	if d.page.loading {
		return
	}
	d.page.loading, d.page.err = true, ""
	offset := d.pages * searchLimit
	// Tests and restored pages may seed an already-loaded result without the
	// page counter. Recover that initial cursor once, then keep fixed page steps.
	if d.pages == 0 && d.res.Len() > 0 {
		offset = max(0, d.res.Len()-d.extra)
	}
	sourceMode := a.settings.SearchSource
	go func() {
		res, err := searchResults(r.query, r.kind, searchLimit, offset)
		n := res.Len()
		var original, needOriginalFetch int64
		if err == nil && offset == 0 && r.kind == netease.SearchSongs && sourceMode != multi.ModeQQ {
			if origID := detectOriginalID(res.Songs); origID > 0 {
				if i := slices.IndexFunc(res.Songs, func(t netease.Track) bool { return t.ID == origID }); i >= 0 {
					if originalMatchesQuery(r.query, res.Songs[i]) {
						tr := res.Songs[i]
						copy(res.Songs[1:i+1], res.Songs[:i])
						res.Songs[0] = tr
						original = origID
					}
				} else {
					needOriginalFetch = origID
				}
			}
		}
		a.post(func() {
			a.applySearchPage(d, offset, n, res, original, err)
		})
		if needOriginalFetch > 0 {
			found, err := trackDetails([]int64{needOriginalFetch})
			if err != nil || len(found) == 0 || found[0].ID <= 0 {
				return
			}
			origTrack := found[0]
			if !originalMatchesQuery(r.query, origTrack) {
				return
			}
			a.post(func() {
				if a.route != r || a.searches[r] != d || d.original != 0 {
					return
				}
				if slices.ContainsFunc(d.res.Songs, func(t netease.Track) bool { return t.ID == origTrack.ID }) {
					return
				}
				d.res.Songs = append([]netease.Track{origTrack}, d.res.Songs...)
				d.original = origTrack.ID
				d.extra++
				a.redraw()
			})
		}
	}()
}

func (a *app) applySearchPage(d *searchData, offset, n int, res netease.SearchResult, original int64, err error) {
	d.page.loading = false
	if err != nil {
		d.page.err = "搜索失败，请稍后再试"
		return
	}
	d.pages++
	if offset == 0 {
		d.original = original
	} else if d.original != 0 {
		res.Songs = slices.DeleteFunc(res.Songs, func(t netease.Track) bool { return t.ID == d.original })
	}
	d.extra += res.Len() - n
	d.res.Append(res)
	// A server can claim more while sending none.
	more := n > 0 && (res.More || d.res.Len()-d.extra < d.res.Total)
	if d.res.Total < d.res.Len()-d.extra {
		d.res.Total = d.res.Len() - d.extra
	}
	d.page.loaded, d.page.more = true, more
}

// detectOriginalID returns the most frequently referenced original song ID
// among positive-ID NetEase cover tracks in songs when enough covers agree
// (2+ covers, or 3+ on full pages), preventing an isolated live cover from
// promoting an unrelated original track when searching by artist name.
func detectOriginalID(songs []netease.Track) (original int64) {
	covers := map[int64]int{}
	for _, tr := range songs {
		// 跳过负数合成 ID（QQ 曲目）与无效 Origin ID，避免污染原唱投票或反查网易云接口。
		if tr.ID <= 0 || tr.Origin == nil || tr.Origin.ID <= 0 {
			continue
		}
		id := tr.Origin.ID
		covers[id]++
		if covers[id] > covers[original] {
			original = id
		}
	}
	need := 2
	if len(songs) >= 12 {
		need = 3
	}
	if covers[original] < need {
		return 0
	}
	return original
}

func originalMatchesQuery(query string, tr netease.Track) bool {
	q := strings.ToLower(strings.Join(strings.Fields(query), ""))
	if q == "" {
		return true
	}
	match := func(s string) bool {
		c := strings.ToLower(strings.Join(strings.Fields(s), ""))
		return c != "" && (strings.Contains(c, q) || strings.Contains(q, c))
	}
	if match(tr.Name) {
		return true
	}
	for _, ar := range tr.Artists {
		if match(ar.Name) {
			return true
		}
	}
	return false
}

// originalFirst puts first among a search's songs the one most of the
// covers found are of, as NetEase says each is, the first named where
// as many are of two (#484): Jay Chou's 「晴天」 rather than the covers
// that fill the search. Not among those found, as his isn't to the signed
// out, it is added, unless it can't be had. It says which song it put
// first, if any.
func originalFirst(songs []netease.Track) (_ []netease.Track, original int64) {
	original = detectOriginalID(songs)
	if original <= 0 {
		return songs, 0
	}
	if i := slices.IndexFunc(songs, func(t netease.Track) bool { return t.ID == original }); i >= 0 {
		tr := songs[i]
		copy(songs[1:i+1], songs[:i])
		songs[0] = tr
		return songs, original
	}
	found, err := trackDetails([]int64{original})
	if err != nil || len(found) == 0 || found[0].ID <= 0 {
		return songs, 0
	}
	return append(found[:1], songs...), original
}

// isSearchOriginal reports whether tr is the original a song search put
// first.
func (a *app) isSearchOriginal(tr *netease.Track) bool {
	d := a.searches[a.route]
	return d != nil && d.original != 0 && tr.ID == d.original
}

// searchHistoryLimit is how many searches the history keeps.
const searchHistoryLimit = 20

// rememberSearch puts q first in the history of searches, once.
func (a *app) rememberSearch(q string) {
	history := []string{q}
	for _, s := range a.settings.SearchHistory {
		if s != q && len(history) < searchHistoryLimit {
			history = append(history, s)
		}
	}
	a.settings.SearchHistory = history
	a.settings.save()
}

func (a *app) clearSearchHistory() {
	a.settings.SearchHistory = nil
	a.settings.save()
}

func (a *app) searchPage(c *ui.Context) {
	r := a.route
	d := a.searches[r]
	header := func(c *ui.Context) { a.searchHeader(c, d) }
	more := func() { a.moreResults(r, d) }
	if r.kind == netease.SearchSongs {
		if !d.page.loaded && d.page.loading {
			a.trackSkeleton(c, a.pageShimmer(c), true, header)
			return
		}
		a.trackRows(c, d.res.Songs, true, header, func(c *ui.Context) {
			a.pageFoot(c, &d.page, more)
			a.searchEmpty(c, d)
		})
		return
	}
	a.scrollPage(c, func() {
		header(c)
		res := &d.res
		switch r.kind {
		case netease.SearchArtists:
			ui.Grid(c).Columns(a.columns(c, 132)).GapX(20).GapY(28).Children(func() {
				for i := range res.Artists {
					a.artistCard(c.Key(res.Artists[i].ID), &res.Artists[i])
				}
			})
		case netease.SearchAlbums:
			a.albumGrid(c, res.Albums)
		case netease.SearchPlaylists:
			ui.Grid(c).Columns(a.columns(c, 156)).GapX(20).GapY(28).Children(func() {
				for i := range res.Playlists {
					a.foundPlaylistCard(c.Key(res.Playlists[i].ID), &res.Playlists[i])
				}
			})
		case netease.SearchUsers:
			for i := range res.Users {
				a.userRow(c.Key(res.Users[i].UserID), &res.Users[i])
			}
		case netease.SearchPodcasts:
			for i := range res.Podcasts {
				a.podcastRow(c.Key(res.Podcasts[i].ID), &res.Podcasts[i])
			}
		}
		if !d.page.loaded && d.page.loading {
			a.playlistCardsSkeleton(c, a.pageShimmer(c), a.columns(c, 156), 156, false)
			return
		}
		a.pageFoot(c, &d.page, more)
		a.searchEmpty(c, d)
	})
}

func (a *app) searchEmpty(c *ui.Context, d *searchData) {
	if d.page.loaded && d.res.Len() == 0 {
		a.empty(c, "没有找到相关结果")
	}
}

// searchHeader is what was searched for, how many it found, and the tabs
// of what it may look for instead.
func (a *app) searchHeader(c *ui.Context, d *searchData) {
	r := a.route
	sub := "搜索"
	at := 0
	for i, k := range searchKinds {
		if k.kind == r.kind {
			at = i
			if d.page.loaded {
				sub = fmt.Sprintf("搜索 · 找到 %d %s", d.res.Total, k.unit)
			}
		}
	}
	a.heading(c, "“"+r.query+"”", sub)
	ui.Row(c).Margin(0, 0, 18, 0).AlignItems(ui.Center).Children(func() {
		labels := make([]string, len(searchKinds))
		for i, k := range searchKinds {
			labels[i] = k.label
		}
		if a.segmented(c.Key("kind"), &at, labels...) {
			r.kind = searchKinds[at].kind
			a.show(r)
		}
		if r.kind == netease.SearchSongs && len(d.res.Songs) > 0 {
			ui.Spacer(c)
			a.batchEntry(c)
		}
	})
	// 源开关在搜歌和搜歌手时出现：聚合 / 网易云 / QQ 及插件贡献音源。
	if r.kind == netease.SearchSongs || r.kind == netease.SearchArtists {
		sources := a.activeSearchSources(r.kind)
		ui.Row(c).Margin(0, 0, 14, 0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "来源").FontSize(12).TextColor(a.pal.muted)
			picked := a.searchSourceIndex(sources)
			labels := make([]string, len(sources))
			for i, s := range sources {
				labels[i] = s.label
			}
			if a.segmented(c.Key("source"), &picked, labels...) {
				a.setSearchSource(sources[picked].value)
				a.loadSearch(r, true)
			}
		})
	}
}

// searchSourceIndex is where the saved search source sits in sources.
func (a *app) searchSourceIndex(sources []searchSourceOption) int {
	for i, s := range sources {
		if s.value == a.settings.SearchSource {
			return i
		}
	}
	return 0
}

// artistCard is an artist's round photo over their name, opening their page.
func (a *app) artistCard(c *ui.Context, ar *netease.ArtistProfile) {
	p := a.pal
	card := ui.ButtonBase(c).Column().Gap(10).AlignItems(ui.Stretch).FocusRing(false).Label(ar.Name)
	hovered := card.Hovered()
	card.Children(func() {
		photo := ar.Avatar
		if photo == "" {
			photo = ar.PicURL
		}
		art := ui.Box(c).AspectRatio(1).Radius(999)
		if hovered {
			art.Shadow(0, 12, 28, -6, p.cardShade)
		} else {
			art.Shadow(0, 2, 8, -2, p.cardShade)
		}
		art.Children(func() { a.coverFill(c, photo, 400, 999) })
		ui.Text(c, ar.Name).FontSize(13).FontWeight(500).SingleLine().AlignSelf(ui.Center)
	})
	if card.Clicked() {
		a.open(route{page: pageArtist, id: ar.ID})
	}
}

// foundPlaylistCard is a playlist a search found: its card, with how many
// songs it has and who made it under its name, as strangers' playlists
// are told apart by their makers.
func (a *app) foundPlaylistCard(c *ui.Context, pl *netease.Playlist) {
	sub := fmt.Sprintf("%d 首", pl.TrackCount)
	if pl.Creator.Nickname != "" {
		sub += " · " + pl.Creator.Nickname
	}
	if a.coverCard(c, pl.Name, pl.Cover(), pl.PlayCount, sub, func() { a.loadPlaylist(pl.ID, true) }) {
		a.open(route{page: pagePlaylist, id: pl.ID})
	}
}
