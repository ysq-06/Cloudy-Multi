package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// dislikeKind is what not liking tr tells NetEase, if anything: the
// personal FM playing it, or the day's recommendation it is one of.
func (a *app) dislikeKind(tr *music.Track) (label string, do func()) {
	if a.profile == nil || tr == nil || tr.IsEpisode() || tr.Source != music.NetEase {
		return "", nil
	}
	if cur := a.pl.Current(); cur != nil && cur.Ref() == tr.Ref() && strings.HasPrefix(a.pl.Radio(), "fm:") {
		return "不喜欢", a.trashFM
	}
	match := func(d music.Track) bool { return d.Ref() == tr.Ref() }
	daily := slices.ContainsFunc(a.daily, match)
	style := slices.ContainsFunc(a.style.songs.Tracks, match)
	if daily || style {
		song := *tr
		// Capture the source before a menu action can change the page or queue.
		fromStyle := style && (!daily || a.route.page == pageStyle ||
			(a.route.page != pageDaily && (a.queueIs(a.style.songs.Tracks) || a.listen.src == "style")))
		gen := a.accountGen
		return "不感兴趣", func() {
			if a.profile != nil && gen == a.accountGen {
				a.dislikeRecommendation(song, fromStyle)
			}
		}
	}
	return "", nil
}

// npAddButton is, by the heart in Now Playing, 添加到歌单 for the song
// playing (#403): where 不感兴趣 stood for the FM and the day's songs, which
// the song's menu keeps.
func (a *app) npAddButton(c *ui.Context, tr *music.Track, size float32, color ui.Color) {
	if tr == nil || tr.IsEpisode() || (tr.Source != music.NetEase && tr.Source != "qq" && tr.Source != music.Local) {
		return
	}
	// In a slot as wide as the heart's and the comments', which it stands
	// by, at the same steps.
	ui.Box(c.Key("add-slot")).Width(countSlot(size, true)).Shrink(0).Children(func() {
		b := iconButton(c.Key("add-to-playlist"), iconBarAdd, size, color, "添加到歌单").Size(size+16, size+16)
		if b.Clicked() {
			a.addToPlaylistMenu(b, tr)
		}
	})
}

// Only change the recommendation list the listener acted on.
func (a *app) dislikeRecommendation(song music.Track, style bool) {
	list := &a.daily
	if style {
		list = &a.style.songs.Tracks
	}
	at := slices.IndexFunc(*list, func(d music.Track) bool { return d.Ref() == song.Ref() })
	if at < 0 {
		return
	}
	if cur := a.pl.Current(); cur != nil && cur.Ref() == song.Ref() {
		a.pl.Next()
	}
	*list = slices.Delete(slices.Clone(*list), at, at+1)
	gen, picked := a.accountGen, a.style.songs.Picked.ID
	a.scheduleStartupSnapshotSave()
	a.toast = "已减少推荐：" + song.Name
	a.redraw()
	go func() {
		next, err := dailyDislike(song.ID)
		a.post(func() {
			if gen != a.accountGen || (style && picked != a.style.songs.Picked.ID) {
				return
			}
			if next != nil && next.Ref() == song.Ref() {
				next = nil
			}
			a.recommendationReplaced(list, at, next, err)
		})
	}()
}

// Insert the replacement only when the source supplied a new song.
func (a *app) recommendationReplaced(list *[]music.Track, at int, next *music.Track, err error) {
	switch {
	case err != nil:
		a.toast = "没能告诉" + accountSourceName() + "：" + err.Error()
	case next != nil && !slices.ContainsFunc(*list, func(d music.Track) bool { return d.Ref() == next.Ref() }):
		*list = slices.Insert(slices.Clone(*list), min(at, len(*list)), *next)
		a.scheduleStartupSnapshotSave()
	}
	a.redraw()
}

// dailyDislike tells the account's source the listener does not care for
// its pick id, and returns the one it picks instead; tests replace it.
var dailyDislike = func(id string) (*music.Track, error) {
	d := accountExtensions().Discover
	if d == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := sourceContext()
	defer cancel()
	t, err := d.Dislike(ctx, id)
	if t == nil {
		return nil, err
	}
	picked := []music.Track{*t}
	music.FromSource(accountSource, picked)
	return &picked[0], err
}
