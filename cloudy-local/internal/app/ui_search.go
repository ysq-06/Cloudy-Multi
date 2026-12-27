package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// Tests replace the search request.
var searchResults = sourceSearch

func (r route) searchSource() string {
	if r.ref.Source != "" {
		return r.ref.Source
	}
	return accountSource
}

func sourceSearchWithFallback(ctx context.Context, src music.Source, id, query string, kind music.SearchKind, limit, offset int) (*music.SearchResult, error) {
	res, err := src.Search(ctx, query, kind, limit, offset)
	needQQFallback := id == "qq" && nativeQQRef != nil && (err != nil || res == nil ||
		(kind == music.SearchArtists && len(res.Artists) == 0) ||
		(kind == music.SearchAlbums && len(res.Albums) == 0) ||
		(kind == music.SearchPlaylists && len(res.Playlists) == 0))
	if needQQFallback {
		if nat := nativeQQRef(); nat != nil && nat != src {
			if natRes, natErr := nat.Search(ctx, query, kind, limit, offset); natErr == nil && natRes != nil &&
				(natRes.Len() > 0 || err != nil || res == nil) {
				res, err = natRes, nil
			}
		}
	}
	return res, err
}

func sourceSearch(r route, limit, offset int) (music.SearchResult, error) {
	id := r.searchSource()
	src, err := sources.Of(music.Ref{Source: id})
	if err != nil {
		if id == "qq" && nativeQQRef != nil {
			if nat := nativeQQRef(); nat != nil {
				src, err = nat, nil
			}
		}
		if err != nil {
			return music.SearchResult{}, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := sourceSearchWithFallback(ctx, src, id, r.query, r.kind, limit, offset)
	if err != nil {
		return music.SearchResult{}, err
	}
	music.FromSource(id, res.Tracks)
	return *res, nil
}

// searchLimit is how many results load at a time.
const searchLimit = 60

// searchKinds are the kinds of search, as their tabs show them.
var searchKinds = []struct {
	kind        music.SearchKind
	label, unit string
}{
	{music.SearchTracks, "单曲", "首单曲"},
	{music.SearchArtists, "歌手", "位歌手"},
	{music.SearchAlbums, "专辑", "张专辑"},
	{music.SearchPlaylists, "歌单", "个歌单"},
	{music.SearchUsers, "用户", "位用户"},
	{music.SearchShows, "播客", "个播客"},
}

// searchData is what a search found, as far as its pages have loaded.
type searchData struct {
	aggregate   aggCursor
	res         music.SearchResult
	itemSources searchItemSources
	page        paged
	// extra is how many more results res holds than the search's pages
	// brought, which the next page starts after: the original, added,
	// is one more, and left out of a later page as already shown, one fewer.
	extra int
	// original is the song most of a song search's covers are of, put
	// first and marked 原唱.
	original music.Ref
}

// search searches for q, of the kind last searched for.
func (a *app) search(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	kind := a.searched.kind
	if kind == "" {
		kind = music.SearchTracks
	}
	srcs := searchableSourcesOrdered(a.settings.SourceOrder)
	ref := a.searched.ref
	validRef := (ref.Source == searchSourceAll && len(srcs) > 1) || (ref.Source != "" && installedSource(ref.Source))
	if !validRef {
		saved := strings.TrimSpace(a.settings.SearchSource)
		switch {
		case len(srcs) > 1 && (saved == "" || saved == searchSourceAll):
			ref = music.Ref{Source: searchSourceAll}
		case saved != "" && installedSource(saved):
			if saved == accountSource {
				ref = music.Ref{}
			} else {
				ref = music.Ref{Source: saved}
			}
		case len(srcs) > 1:
			ref = music.Ref{Source: searchSourceAll}
		default:
			ref = music.Ref{}
			if id := publicSource("search"); id != accountSource {
				ref.Source = id
			}
		}
	}
	a.searchFor(route{page: pageSearch, ref: ref, query: q, kind: kind})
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
	offset := d.res.Len() - d.extra
	isAgg := r.searchSource() == searchSourceAll
	orderCopy := slices.Clone(a.settings.SourceOrder)
	var skipUnconfigured map[string]bool
	if isAgg {
		m := a.ensureMediaBridge()
		for _, s := range searchableSourcesOrdered(orderCopy) {
			id := s.Info().ID
			if m.isSourceUnconfigured(id) {
				if skipUnconfigured == nil {
					skipUnconfigured = make(map[string]bool)
				}
				skipUnconfigured[id] = true
			}
		}
	}
	go func() {
		var (
			res     music.SearchResult
			srcMeta searchItemSources
			err     error
		)
		if isAgg {
			res, srcMeta, err = d.aggregate.search(r, searchLimit, orderCopy, skipUnconfigured, func(sid string) {
				a.ensureMediaBridge().markSourceNeedsSetup(sid)
				clearAggSearchCache()
			})
		} else {
			res, err = searchResults(r, searchLimit, offset)
		}
		n := res.Len()
		var original music.Ref
		if err == nil && offset == 0 && r.kind == music.SearchTracks {
			res.Tracks, original = originalFirstForQuery(res.Tracks, r.query)
		}
		a.post(func() {
			d.page.loading = false
			if err != nil {
				d.page.err = "搜索失败，请稍后再试"
				return
			}
			if offset == 0 {
				d.original = original
			} else if !d.original.IsZero() {
				res.Tracks = slices.DeleteFunc(res.Tracks, func(t music.Track) bool { return t.Ref() == d.original })
			}
			d.extra += res.Len() - n
			if offset == 0 {
				d.res = res
				d.itemSources = srcMeta
			} else if isAgg {
				d.res, d.itemSources = mergeAggregatedPage(d.res, d.itemSources, res, srcMeta)
			} else {
				d.res.Tracks = append(d.res.Tracks, res.Tracks...)
				d.res.Artists = append(d.res.Artists, res.Artists...)
				d.res.Albums = append(d.res.Albums, res.Albums...)
				d.res.Playlists = append(d.res.Playlists, res.Playlists...)
				d.res.Users = append(d.res.Users, res.Users...)
				d.res.Shows = append(d.res.Shows, res.Shows...)
				d.res.Total = res.Total
			}
			// A server can claim more while sending none.
			d.page.loaded, d.page.more = true, n > 0 && res.More
		})
	}()
}

// isLikelyNonOriginalTitle reports whether a song title indicates a cover,
// remix, live, instrumental, or derivative version rather than a studio original.
func isLikelyNonOriginalTitle(name string) bool {
	t := aggSongTitle(name)
	if t == "" {
		return false
	}
	// Check parenthetical suffixes (without rejecting plain bilingual subtitles like "(Sunny Day)").
	scan := t
	for {
		open, closeChar := -1, byte(')')
		if idx := strings.LastIndexByte(scan, '('); idx > 0 && strings.HasSuffix(scan, ")") {
			open, closeChar = idx, ')'
		} else if idx := strings.LastIndex(scan, "（"); idx > 0 && strings.HasSuffix(scan, "）") {
			open, closeChar = idx, 0
		}
		if open <= 0 {
			break
		}
		var inner string
		if closeChar == ')' {
			inner = scan[open+1 : len(scan)-1]
		} else {
			inner = strings.TrimPrefix(scan[open:], "（")
			inner = strings.TrimSuffix(inner, "）")
		}
		if aggIsVersionTag(inner) || strings.Contains(inner, "钢琴") || strings.Contains(inner, "吉他") || strings.Contains(inner, "氛围") {
			return true
		}
		trimmed := strings.TrimSpace(scan[:open])
		if trimmed == "" {
			break
		}
		scan = trimmed
	}
	// Check trailing non-parenthetical version tokens (e.g. "愿与愁 钢琴", "晴天 DJ版").
	fields := strings.Fields(scan)
	if len(fields) >= 2 {
		last := fields[len(fields)-1]
		for _, kw := range []string{
			"钢琴", "吉他", "dj", "remix", "live", "cover",
			"翻唱", "伴奏", "纯音乐", "氛围版", "慢放", "加速",
		} {
			if last == kw || strings.Contains(last, kw) {
				return true
			}
		}
	}
	return false
}

func isLikelyNonOriginalTrack(tr music.Track) bool {
	return (tr.CoverOf != nil && !tr.CoverOf.IsZero()) || isLikelyNonOriginalTitle(tr.Name)
}

func medianPositiveDuration(durs []int64) int64 {
	if len(durs) == 0 {
		return 0
	}
	cp := slices.Clone(durs)
	slices.Sort(cp)
	return cp[len(cp)/2]
}

// originalFirst puts first among a search's songs the one most of the
// covers found are of, as NetEase says each is, the first named where
// as many are of two (#484): Jay Chou's 「晴天」 rather than the covers
// that fill the search. Not among those found, as his isn't to the signed
// out, it is added, unless it can't be had. It says which song it put
// first, if any.
func originalFirst(songs []music.Track) (_ []music.Track, original music.Ref) {
	return originalFirstForQuery(songs, "")
}

func originalFirstForQuery(songs []music.Track, query string) (_ []music.Track, original music.Ref) {
	covers := map[music.Ref]int{}
	coverDurs := map[music.Ref][]int64{}
	for _, tr := range songs {
		if tr.CoverOf == nil || tr.CoverOf.IsZero() || tr.CoverOf.Source != tr.Source || *tr.CoverOf == tr.Ref() {
			continue
		}
		id := *tr.CoverOf
		covers[id]++
		if tr.Duration > 0 {
			coverDurs[id] = append(coverDurs[id], tr.Duration)
		}
		if covers[id] > covers[original] {
			original = id
		}
	}
	if original.IsZero() || covers[original] < 2 {
		return songs, music.Ref{}
	}

	rejectCandidate := func(cand music.Track) bool {
		if isLikelyNonOriginalTrack(cand) {
			return true
		}
		// Short-snippet guard: a <2m track whose pointing covers (or the top clean track)
		// are >=45s longer is likely a short cover/excerpt rather than the full original.
		if cand.Duration > 0 && cand.Duration < 120_000 {
			if med := medianPositiveDuration(coverDurs[original]); med >= cand.Duration+45_000 {
				return true
			}
			if len(songs) > 0 && songs[0].Ref() != cand.Ref() && !isLikelyNonOriginalTrack(songs[0]) && songs[0].Duration >= cand.Duration+45_000 {
				return true
			}
		}
		// Cross-source top exact-title guard: avoid letting a mislinked CoverOf target
		// from one source demote a clean, playable full-length exact-title track from another.
		if len(songs) > 0 && songs[0].Ref() != cand.Ref() && !sameTrackAcrossSources(songs[0], cand) &&
			!isLikelyNonOriginalTrack(songs[0]) && songs[0].Source != cand.Source {
			topBase := aggBaseTitle(songs[0].Name)
			if query != "" && topBase != "" && topBase == aggBaseTitle(query) {
				return true
			}
			candBase := aggBaseTitle(cand.Name)
			if topBase != "" && candBase != "" && topBase == candBase && songs[0].Duration >= 120_000 && covers[original] < 4 {
				return true
			}
		}
		return false
	}

	if i := slices.IndexFunc(songs, func(t music.Track) bool { return t.Ref() == original }); i >= 0 {
		if rejectCandidate(songs[i]) {
			return songs, music.Ref{}
		}
		tr := songs[i]
		copy(songs[1:i+1], songs[:i])
		songs[0] = tr
		return songs, original
	}
	lib := sourceExtensions(original).Library
	if lib != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		found, err := lib.Details(ctx, []string{original.ID})
		if err == nil && len(found) > 0 && found[0].ID == original.ID {
			music.FromSource(original.Source, found)
			orig := found[0]
			if rejectCandidate(orig) {
				return songs, music.Ref{}
			}
			for j := range songs {
				if !isLikelyNonOriginalTrack(songs[j]) && sameTrackAcrossSources(songs[j], orig) {
					picked := songs[j]
					if preferAggTrack(picked, orig) {
						picked = orig
					}
					reordered := make([]music.Track, 0, len(songs))
					reordered = append(reordered, picked)
					reordered = append(reordered, songs[:j]...)
					reordered = append(reordered, songs[j+1:]...)
					return reordered, picked.Ref()
				}
			}
			return append(found[:1], songs...), original
		}
	}
	return songs, music.Ref{}
}

// isSearchOriginal reports whether tr is the original a song search put
// first.
func (a *app) isSearchOriginal(tr *music.Track) bool {
	d := a.searches[a.route]
	return d != nil && !d.original.IsZero() && tr.Ref() == d.original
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
	if d == nil {
		d = &searchData{}
		d.page.loading = true
		a.post(func() {
			if a.route == r && a.searches[r] == nil {
				a.load(r)
			}
		})
	}
	header := func(c *ui.Context) { a.searchHeader(c, d) }
	more := func() { a.moreResults(r, d) }
	if r.kind == music.SearchTracks {
		if !d.page.loaded && d.page.loading {
			a.trackSkeleton(c, a.pageShimmer(c), true, header)
			return
		}
		a.trackRows(c, d.res.Tracks, true, header, func(c *ui.Context) {
			a.pageFoot(c, &d.page, more)
			a.searchEmpty(c, d)
		})
		return
	}
	a.scrollPage(c, func() {
		header(c)
		res := &d.res
		baseSrc := r.searchSource()
		refAt := func(idx int, id string) music.Ref {
			return music.Ref{Source: d.sourceAt(r.kind, idx, baseSrc), ID: id}
		}
		switch r.kind {
		case music.SearchArtists:
			ui.Grid(c).Columns(a.columns(c, 132)).GapX(20).GapY(28).Children(func() {
				for i := range res.Artists {
					ar := &res.Artists[i]
					rf := refAt(i, ar.ID)
					a.artistTile(c.Key(rf), rf, ar.Name, ar.ImageURL)
				}
			})
		case music.SearchAlbums:
			ui.Grid(c).Columns(a.columns(c, 156)).GapX(20).GapY(28).Children(func() {
				for i := range res.Albums {
					al := &res.Albums[i]
					rf := refAt(i, al.ID)
					a.albumTile(c.Key(rf), rf, al.Name, al.ImageURL, music.Track{Artists: al.Artists}.ArtistNames(), al.ReleasedAt, al.Explicit)
				}
			})
		case music.SearchPlaylists:
			ui.Grid(c).Columns(a.columns(c, 156)).GapX(20).GapY(28).Children(func() {
				for i := range res.Playlists {
					rf := refAt(i, res.Playlists[i].ID)
					a.foundPlaylistCard(c.Key(rf), rf, &res.Playlists[i])
				}
			})
		case music.SearchUsers:
			for i := range res.Users {
				u := &res.Users[i]
				rf := refAt(i, u.ID)
				a.userTile(c.Key(rf), rf, u.Name, u.ImageURL, u.Signature)
			}
		case music.SearchShows:
			for i := range res.Shows {
				p := &res.Shows[i]
				rf := refAt(i, p.ID)
				a.showTile(c.Key(rf), rf, p.Name, p.ImageURL, p.Publisher, p.Description, p.EpisodeCount)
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

func searchableSources() []music.Source {
	return searchableSourcesOrdered(nil)
}

func searchableSourcesOrdered(sourceOrder []string) []music.Source {
	all := sources.All()
	var out []music.Source
	for _, s := range all {
		id := s.Info().ID
		if id == "" || id == music.Local || !s.Can("search") {
			continue
		}
		out = append(out, s)
	}
	orderIdx := make(map[string]int, len(sourceOrder))
	for i, id := range sourceOrder {
		if _, exists := orderIdx[id]; !exists {
			orderIdx[id] = i
		}
	}
	order := func(id string) int {
		if idx, ok := orderIdx[id]; ok {
			return idx
		}
		switch id {
		case accountSource:
			return len(orderIdx) + 0
		case "qq":
			return len(orderIdx) + 1
		default:
			return len(orderIdx) + 2
		}
	}
	slices.SortFunc(out, func(a, b music.Source) int {
		if c := cmp.Compare(order(a.Info().ID), order(b.Info().ID)); c != 0 {
			return c
		}
		return cmp.Compare(a.Info().ID, b.Info().ID)
	})
	return out
}

func (a *app) activeSearchableSources() []music.Source {
	all := searchableSourcesOrdered(a.settings.SourceOrder)
	m := a.ensureMediaBridge()
	out := make([]music.Source, 0, len(all))
	for _, s := range all {
		if m.isSourceUnconfigured(s.Info().ID) {
			continue
		}
		out = append(out, s)
	}
	return out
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
	if srcs := a.activeSearchableSources(); len(srcs) > 1 {
		srcLabels := make([]string, 0, 1+len(srcs))
		srcIDs := make([]string, 0, 1+len(srcs))
		srcLabels = append(srcLabels, "聚合")
		srcIDs = append(srcIDs, searchSourceAll)
		srcAt := 0
		cur := r.searchSource()
		for _, s := range srcs {
			id := s.Info().ID
			name := s.Info().Name
			if name == "" {
				name = id
			}
			srcLabels = append(srcLabels, name)
			srcIDs = append(srcIDs, id)
			if id == cur {
				srcAt = len(srcIDs) - 1
			}
		}
		ui.Row(c).Margin(0, 0, 10, 0).AlignItems(ui.Center).Children(func() {
			if a.segmented(c.Key("search-source"), &srcAt, srcLabels...) {
				nextID := srcIDs[srcAt]
				a.settings.SearchSource = nextID
				a.changed()
				if nextID == accountSource {
					r.ref = music.Ref{}
				} else {
					r.ref = music.Ref{Source: nextID}
				}
				if nextID != searchSourceAll && nextID != accountSource && nextID != "qq" && r.kind != music.SearchTracks {
					picked := srcs[srcAt-1]
					if !picked.Info().Official {
						r.kind = music.SearchTracks
					}
				}
				a.show(r)
			}
		})
	}
	ui.Row(c).Margin(0, 0, 18, 0).AlignItems(ui.Center).Children(func() {
		labels := make([]string, len(searchKinds))
		for i, k := range searchKinds {
			labels[i] = k.label
		}
		if a.segmented(c.Key("kind"), &at, labels...) {
			r.kind = searchKinds[at].kind
			a.show(r)
		}
		if r.kind == music.SearchTracks && len(d.res.Tracks) > 0 {
			ui.Spacer(c)
			a.batchEntry(c)
		}
	})
}

func (a *app) artistTile(c *ui.Context, ref music.Ref, name, photo string) {
	p := a.pal
	card := ui.ButtonBase(c).Column().Gap(10).AlignItems(ui.Stretch).FocusRing(false).Label(name)
	hovered := card.Hovered()
	card.Children(func() {
		art := ui.Box(c).AspectRatio(1).Radius(999)
		if hovered {
			art.Shadow(0, 12, 28, -6, p.cardShade)
		} else {
			art.Shadow(0, 2, 8, -2, p.cardShade)
		}
		art.Children(func() { a.coverFill(c, photo, 400, 999) })
		ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine().AlignSelf(ui.Center)
	})
	if card.Clicked() {
		a.open(route{page: pageArtist, ref: ref})
	}
}

// foundPlaylistCard is a playlist a search found: its card, with how many
// songs it has and who made it under its name, as strangers' playlists
// are told apart by their makers.
func (a *app) foundPlaylistCard(c *ui.Context, ref music.Ref, pl *music.Playlist) {
	sub := fmt.Sprintf("%d 首", pl.TrackCount)
	if pl.Owner != "" {
		sub += " · " + pl.Owner
	}
	if a.coverCard(c, pl.Name, a.playlistCover(ref, pl), pl.PlayCount, sub, func() { a.loadPlaylist(ref, true) }) {
		a.open(route{page: pagePlaylist, ref: ref})
	}
}
