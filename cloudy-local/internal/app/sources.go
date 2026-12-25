package app

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
	upplugin "netease-music-mygo/internal/sourceplugin"
)

// sources are the plugins' sources, as startPlugins registers them.
var sources = &music.Sources{}

// accountUID is NetEase's number of the listener signed in, 0 for none,
// for the source to know whose library it reads.
var accountUID atomic.Int64

func isPluginBackedSource(src music.Source) bool {
	switch src.(type) {
	case *v12plugin.RefSourceAdapter, *upplugin.Plugin:
		return true
	default:
		return false
	}
}

func hasNonEmptyMusicLyrics(ly *music.Lyrics) bool {
	return ly != nil && (len(ly.Lines) > 0 || strings.TrimSpace(ly.LRC) != "")
}

// fetchLyricsForRef prefers Cloudy's native QQ Music source (which decodes QRC
// word-by-word lyrics, translations, and romanizations) when a JS/plugin QQ
// source has overridden sources["qq"], falling back to the plugin if native
// fails or returns empty lyrics.
func fetchLyricsForRef(ctx context.Context, ref music.Ref) (*music.Lyrics, error) {
	src, err := sources.Of(ref)
	if ref.Source == "qq" && nativeQQRef != nil {
		if native := nativeQQRef(); native != nil && native != src && (err != nil || src == nil || isPluginBackedSource(src)) {
			ly, nErr := native.Lyrics(ctx, ref.ID)
			if nErr == nil && hasNonEmptyMusicLyrics(ly) {
				return ly, nil
			}
			if src == nil {
				return ly, nErr
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return src.Lyrics(ctx, ref.ID)
}

// sourceLyrics asks t's source for its lyrics, giving it a while.
func sourceLyrics(t music.Track) (*music.Lyrics, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return fetchLyricsForRef(music.WithTracks(ctx, t), t.Ref())
}

// neteaseRef names a resource returned by the numeric NetEase APIs.
func neteaseRef(id int64) music.Ref {
	if id == 0 {
		return music.Ref{}
	}
	return music.Ref{Source: music.NetEase, ID: strconv.FormatInt(id, 10)}
}

// neteaseNum is NetEase's number in id, 0 for none: for the files and the
// automation protocol that keep NetEase's numbers.
func neteaseNum(id string) int64 {
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

// neteaseID is for pages still backed by numeric NetEase APIs and automation.
func (r route) neteaseID() int64 {
	if r.ref.Source != music.NetEase {
		return 0
	}
	return neteaseNum(r.ref.ID)
}

// sourceLike likes song, or no longer does, with its source.
func sourceLike(song music.Track, on bool) error {
	return sourceHeart(song.Ref(), func(ctx context.Context, src music.Source) error {
		return src.Like(music.WithTracks(ctx, song), song.ID, on)
	})
}

// sourceLikeEpisode takes the episode's own reference, not its sound's.
func sourceLikeEpisode(ref music.Ref, on bool) error {
	return sourceHeart(ref, func(ctx context.Context, src music.Source) error { return src.LikeEpisode(ctx, ref.ID, on) })
}

func sourceHeart(ref music.Ref, set func(context.Context, music.Source) error) error {
	src, err := sources.Of(ref)
	if ref.Source == "qq" && nativeQQRef != nil {
		native := nativeQQRef()
		chosen := sourceForLike(ref, src, native)
		if chosen != src {
			src = chosen
			err = nil
		}
	}
	if err != nil {
		return err
	}
	if ref.IsZero() {
		return music.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return set(ctx, src)
}

func sourceForLike(ref music.Ref, registered, native music.Source) music.Source {
	if ref.Source == "qq" && (registered == nil || !registered.Can("like")) && native != nil && native.Can("like") {
		return native
	}
	return registered
}

// sourceEditTracks checks the whole selection before handing any IDs to the playlist's source.
func sourceEditTracks(list music.Ref, tracks []music.Track, add bool) error {
	src, err := sources.Of(list)
	if err != nil {
		return err
	}
	if list.IsZero() {
		return music.ErrUnavailable
	}
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		r := t.Ref()
		if r.Source != list.Source {
			return music.ErrWrongSource
		}
		if r.IsZero() {
			return music.ErrUnavailable
		}
		ids[i] = r.ID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx = music.WithTracks(ctx, tracks...)
	if add {
		return src.AddToPlaylist(ctx, list.ID, ids)
	}
	return src.RemoveFromPlaylist(ctx, list.ID, ids)
}

func addSourceTracks(list music.Ref, tracks []music.Track) error {
	return sourceEditTracks(list, tracks, true)
}
func removeSourceTracks(list music.Ref, tracks []music.Track) error {
	return sourceEditTracks(list, tracks, false)
}

// sourceCall gives f ref's source, and a while.
func sourceCall(ref music.Ref, f func(ctx context.Context, src music.Source) error) error {
	src, err := sources.Of(ref)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return f(ctx, src)
}

func renameSourcePlaylist(ref music.Ref, name string) error {
	return sourceCall(ref, func(ctx context.Context, src music.Source) error { return src.RenamePlaylist(ctx, ref.ID, name) })
}

func deleteSourcePlaylist(ref music.Ref) error {
	return sourceCall(ref, func(ctx context.Context, src music.Source) error { return src.DeletePlaylist(ctx, ref.ID) })
}

func saveSourcePlaylist(ref music.Ref, on bool) error {
	return sourceCall(ref, func(ctx context.Context, src music.Source) error { return src.SavePlaylist(ctx, ref.ID, on) })
}

// createAccountPlaylist makes a playlist at the account's source.
func createAccountPlaylist(name string) (*music.Playlist, error) {
	var pl *music.Playlist
	err := sourceCall(accountRef(""), func(ctx context.Context, src music.Source) (err error) {
		pl, err = src.CreatePlaylist(ctx, name)
		return err
	})
	if err == nil && (pl == nil || pl.ID == "") {
		err = music.ErrUnavailable
	}
	return pl, err
}

// accountPlaylists are those the listener uid made and saved, at the
// account's source.
func accountPlaylists(uid int64) (made, saved []music.Playlist, err error) {
	lib := accountExtensions().Library
	if lib == nil {
		return nil, nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return lib.UserPlaylists(ctx, strconv.FormatInt(uid, 10))
}

// refusal is what a source said of why it refused what err is of, in its
// words for the listener, or "".
func refusal(err error) string {
	return music.Reason(err)
}

// sourceExtensions returns an empty set for a disabled or absent source.
func sourceExtensions(ref music.Ref) music.Ext {
	src, err := sources.Of(ref)
	if err == nil {
		if ext := src.Ext(); ext != nil {
			return *ext
		}
	}
	return music.Ext{}
}

// sourcePlaylist resolves the owner before sending its opaque playlist ID.
// Stamp the result at the boundary, even when a source returns foreign tags.
func sourcePlaylist(ref music.Ref) (*music.Playlist, error) {
	if ref.IsZero() {
		return nil, music.ErrUnavailable
	}
	src, err := sources.Of(ref)
	if err != nil {
		if ref.Source == "qq" && nativeQQRef != nil {
			if nat := nativeQQRef(); nat != nil {
				src, err = nat, nil
			}
		}
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pl, err := src.Playlist(ctx, ref.ID)
	if (err != nil || pl == nil || pl.ID != ref.ID) && ref.Source == "qq" && nativeQQRef != nil {
		if nat := nativeQQRef(); nat != nil && nat != src {
			if natPl, natErr := nat.Playlist(ctx, ref.ID); natErr == nil && natPl != nil && natPl.ID == ref.ID {
				pl, err = natPl, nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if pl == nil || pl.ID != ref.ID {
		return nil, music.ErrUnavailable
	}
	music.FromSource(ref.Source, pl.Tracks)
	return pl, nil
}

// albumRef is the album t is on, at t's source; zero where it knows none.
func albumRef(t *music.Track) music.Ref {
	if t.Album.ID == "" {
		return music.Ref{}
	}
	return music.Ref{Source: t.Source, ID: t.Album.ID}
}

// cmpID orders two IDs of a source as numbers where they are: by length,
// then as text, which orders NetEase's as their numbers did.
func cmpID(x, y string) int {
	if len(x) != len(y) {
		return cmp.Compare(len(x), len(y))
	}
	return strings.Compare(x, y)
}

// accountSource is the source the listener signs in to: NetEase's, until
// they can choose.
const accountSource = music.NetEase

// accountExtensions are the extensions of the account's source.
func accountExtensions() music.Ext {
	return sourceExtensions(music.Ref{Source: accountSource})
}

// sourceContext gives a source's answer a while.
func sourceContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// discoverPlaylists asks the account's source for playlists it picks, by
// pick, none where it picks none.
func discoverPlaylists(pick func(context.Context, music.Discover) ([]music.Playlist, error)) ([]music.Playlist, error) {
	d := accountExtensions().Discover
	if d == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := sourceContext()
	defer cancel()
	return pick(ctx, d)
}

// accountRef names id at the source the listener is signed in to, as their
// own playlists are.
func accountRef(id string) music.Ref {
	return music.Ref{Source: accountSource, ID: id}
}

// listRef is the reference of one of the listener's own playlists.
func listRef(pl *music.Playlist) music.Ref { return accountRef(pl.ID) }

func sourceAlbum(ref music.Ref) (*music.AlbumPage, error) {
	src, err := sources.Of(ref)
	if err != nil {
		if ref.Source == "qq" && nativeQQRef != nil {
			if nat := nativeQQRef(); nat != nil {
				src, err = nat, nil
			}
		}
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	page, err := src.Album(ctx, ref.ID)
	if err != nil && ref.Source == "qq" && nativeQQRef != nil {
		if nat := nativeQQRef(); nat != nil && nat != src {
			page, err = nat.Album(ctx, ref.ID)
		}
	}
	if err != nil {
		return nil, err
	}
	if page == nil || page.Album.ID != ref.ID {
		return nil, music.ErrUnavailable
	}
	music.FromSource(ref.Source, page.Tracks)
	return page, nil
}

// sourceDetails asks one library for the IDs in its own catalog.
func sourceDetails(source string, ids []string) ([]music.Track, error) {
	lib := sourceExtensions(music.Ref{Source: source}).Library
	if lib == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tracks, err := lib.Details(ctx, ids)
	music.FromSource(source, tracks)
	return tracks, err
}

// sourceArtist loads an artist's page from their source.
func sourceArtist(ref music.Ref) (*music.ArtistPage, error) {
	var page *music.ArtistPage
	err := sourceCall(ref, func(ctx context.Context, src music.Source) (err error) {
		page, err = src.Artist(ctx, ref.ID)
		if err != nil && ref.Source == "qq" && nativeQQRef != nil {
			if nat := nativeQQRef(); nat != nil && nat != src {
				if p2, err2 := nat.Artist(ctx, ref.ID); err2 == nil {
					page, err = p2, nil
				}
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if page == nil || page.Artist.ID != ref.ID {
		return nil, music.ErrUnavailable
	}
	music.FromSource(ref.Source, page.Tracks)
	return page, nil
}

// sourceArtistSongs are a page of an artist's newest songs, from the
// library of their source.
func sourceArtistSongs(ref music.Ref, limit, offset int) (*music.Page, error) {
	lib := sourceExtensions(ref).Library
	if lib == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	page, err := lib.ArtistSongs(ctx, ref.ID, limit, offset)
	if err != nil {
		return nil, err
	}
	music.FromSource(ref.Source, page.Tracks)
	return page, nil
}

// sourceArtistAlbums are a page of an artist's albums, from the library
// of their source.
func sourceArtistAlbums(ref music.Ref, limit, offset int) (*music.AlbumList, error) {
	lib := sourceExtensions(ref).Library
	if lib == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return lib.ArtistAlbums(ctx, ref.ID, limit, offset)
}

// sourceEvents are a page of what the user shared, before the time before
// (0 for the latest), at their source.
func sourceEvents(user music.Ref, limit int, before int64) (*music.EventPage, error) {
	social := sourceExtensions(user).Social
	if social == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	page, err := social.Events(ctx, user.ID, limit, before)
	if err != nil {
		return nil, err
	}
	for i := range page.Events {
		if t := page.Events[i].Track; t != nil {
			t.Source = user.Source
		}
	}
	return page, nil
}

func sourceFollowArtist(ref music.Ref, on bool) error {
	return sourceCall(ref, func(ctx context.Context, src music.Source) error { return src.FollowArtist(ctx, ref.ID, on) })
}

// sourceArtistIntro is an artist's whole introduction, from their source.
func sourceArtistIntro(ref music.Ref) (*music.ArtistIntro, error) {
	info := sourceExtensions(ref).SongInfo
	if info == nil {
		return nil, music.ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return info.ArtistIntro(ctx, ref.ID)
}
