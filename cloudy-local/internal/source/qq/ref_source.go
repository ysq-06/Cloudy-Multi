package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	legacymusic "netease-music-mygo/internal/legacymusic"
	refmusic "netease-music-mygo/internal/music"
)

const maxCachedRefTracks = 2048

// RefSource adapts a qq.Client onto the upstream v1.5.5 refmusic.Source interface.
type RefSource struct {
	refmusic.Unsupported
	client *Client

	mu           sync.RWMutex
	tracks       map[string]legacymusic.Track
	artists      map[string]Artist
	albums       map[string]SearchAlbumItem
	playlistDirs map[string]int64
}

// NewRefSource wraps client as a native refmusic.Source.
func NewRefSource(client *Client) *RefSource {
	return &RefSource{
		client:       client,
		tracks:       make(map[string]legacymusic.Track),
		artists:      make(map[string]Artist),
		albums:       make(map[string]SearchAlbumItem),
		playlistDirs: make(map[string]int64),
	}
}

// AsMusicSource returns a refmusic.Source view backed by c.
func (c *Client) AsMusicSource() *RefSource {
	return NewRefSource(c)
}

func (r *RefSource) Info() refmusic.Info {
	return refmusic.Info{
		ID:   "qq",
		Name: "QQ 音乐",
		Qualities: []refmusic.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "exhigh", Label: "极高 320k"},
			{ID: "lossless", Label: "无损 FLAC"},
			{ID: "hires", Label: "Hi-Res"},
		},
	}
}

func (r *RefSource) Can(what string) bool {
	switch what {
	case "search", "stream", "lyrics", "playlists", "playlist", "artist", "album", "account", "signOut", "like", "addToPlaylist", "removeFromPlaylist":
		return true
	default:
		return false
	}
}

func (r *RefSource) Ext() *refmusic.Ext {
	return &refmusic.Ext{
		Threads:  &qqThreads{r: r},
		Download: r,
	}
}

func (r *RefSource) IsLiked(ctx context.Context, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = false
	}
	if len(ids) == 0 {
		return out, nil
	}
	liked, err := r.LikedIDs(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	for _, id := range ids {
		out[id] = liked[id]
	}
	return out, nil
}

func (r *RefSource) LikedIDs(ctx context.Context) (map[string]bool, error) {
	playlists, err := r.client.UserPlaylists(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	var liked UserPlaylist
	for _, pl := range playlists {
		if pl.IsLiked {
			liked = pl
			break
		}
	}
	out := make(map[string]bool)
	if liked.TID <= 0 {
		return out, nil
	}
	const pageSize = 100
	for offset := 0; offset < liked.Count; offset += pageSize {
		_, tracks, err := r.client.playlistPage(ctx, strconv.FormatInt(liked.TID, 10), offset, min(pageSize, liked.Count-offset))
		if err != nil {
			return nil, mapQQRefError(err)
		}
		for _, tr := range tracks {
			out[tr.ID] = true
		}
		if len(tracks) == 0 {
			break
		}
	}
	return out, nil
}

func (r *RefSource) Like(ctx context.Context, id string, on bool) error {
	tr := r.lookupTrack(id)
	if tr.ID == "" {
		tr.ID = id
	}
	if on {
		return mapQQRefError(r.client.AddSongsToPlaylist(ctx, LikedDirID, []legacymusic.Track{tr}))
	}
	return mapQQRefError(r.client.RemoveSongsFromPlaylist(ctx, LikedDirID, []legacymusic.Track{tr}))
}

func (r *RefSource) Suggest(ctx context.Context, query string) ([]string, error) {
	items, err := r.client.Suggestions(ctx, query)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return items, nil
}

type qqCommentCursorKey struct {
	thread string
	limit  int
}

type qqCommentCursor struct {
	lastOffset int
	nextPage   int
	cursor     string
}

type qqThreads struct {
	r *RefSource

	mu      sync.Mutex
	cursors map[qqCommentCursorKey]qqCommentCursor
}

func (t *qqThreads) Comments(ctx context.Context, thread string, offset, limit int) (*refmusic.CommentPage, error) {
	if t == nil || t.r == nil || t.r.client == nil || strings.TrimSpace(thread) == "" {
		return nil, refmusic.ErrUnsupported
	}
	reqLimit := limit
	if reqLimit <= 0 || reqLimit > CommentPageSize {
		reqLimit = CommentPageSize
	}
	tr := t.r.lookupTrack(thread)
	if tr.Source == "" {
		tr.Source = "qq"
	}
	if tr.ID == "" {
		tr.ID = thread
	}

	key := qqCommentCursorKey{thread: thread, limit: reqLimit}
	apiOffset := 0
	apiPage := 1
	cursor := ""
	if offset > 0 {
		t.mu.Lock()
		st, ok := t.cursors[key]
		t.mu.Unlock()
		if !ok || st.cursor == "" || offset <= st.lastOffset {
			return &refmusic.CommentPage{More: false}, nil
		}
		apiOffset = st.nextPage * reqLimit
		apiPage = st.nextPage + 1
		cursor = st.cursor
	}

	res, err := t.r.client.CommentsPage(ctx, tr, apiOffset, reqLimit, cursor)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	if res == nil {
		return &refmusic.CommentPage{}, nil
	}

	more := res.More && res.Cursor != "" && res.Cursor != cursor && len(res.Latest) > 0
	t.mu.Lock()
	if t.cursors == nil {
		t.cursors = make(map[qqCommentCursorKey]qqCommentCursor)
	}
	if len(t.cursors) > 512 {
		clear(t.cursors)
	}
	if more {
		storedOffset := max(offset, 0)
		t.cursors[key] = qqCommentCursor{
			lastOffset: storedOffset,
			nextPage:   apiPage,
			cursor:     res.Cursor,
		}
	} else {
		delete(t.cursors, key)
	}
	t.mu.Unlock()

	conv := func(src []Comment) []refmusic.Comment {
		if len(src) == 0 {
			return nil
		}
		out := make([]refmusic.Comment, 0, len(src))
		for _, cm := range src {
			out = append(out, refmusic.Comment{
				ID:        cm.ID,
				Author:    cm.Nick,
				AvatarURL: cm.Avatar,
				Text:      cm.Content,
				Time:      cm.PubTime * 1000,
				Likes:     cm.Praise,
				Location:  cm.Location,
			})
		}
		return out
	}
	return &refmusic.CommentPage{
		Comments: conv(res.Latest),
		Hot:      conv(res.Hot),
		Total:    res.Total,
		More:     more,
	}, nil
}

func (t *qqThreads) Counts(ctx context.Context, thread string) (*refmusic.Counts, error) {
	if t == nil || t.r == nil || t.r.client == nil || strings.TrimSpace(thread) == "" {
		return nil, refmusic.ErrUnsupported
	}
	tr := t.r.lookupTrack(thread)
	if tr.Source == "" {
		tr.Source = "qq"
	}
	if tr.ID == "" {
		tr.ID = thread
	}
	n, err := t.r.client.CommentCount(ctx, tr)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return &refmusic.Counts{Comments: n}, nil
}

func (t *qqThreads) Post(context.Context, string, string) (*refmusic.Comment, error) {
	return nil, refmusic.ErrUnsupported
}

func (t *qqThreads) Delete(context.Context, string, string) error {
	return refmusic.ErrUnsupported
}

func (t *qqThreads) Like(context.Context, string, string, bool) error {
	return refmusic.ErrUnsupported
}

func (r *RefSource) rememberTracks(items []legacymusic.Track) {
	if len(items) == 0 {
		return
	}
	r.mu.Lock()
	if r.tracks == nil {
		r.tracks = make(map[string]legacymusic.Track)
	}
	if len(r.tracks)+len(items) > maxCachedRefTracks {
		clear(r.tracks)
	}
	for _, tr := range items {
		if tr.ID != "" {
			r.tracks[tr.ID] = tr
		}
	}
	r.mu.Unlock()
}

func splitQQRefID(raw string) (songMid, mediaMid string) {
	raw = strings.TrimSpace(raw)
	if s, m, ok := strings.Cut(raw, "|"); ok {
		return strings.TrimSpace(s), strings.TrimSpace(m)
	}
	return raw, ""
}

func (r *RefSource) lookupTrack(id string) legacymusic.Track {
	songMid, mediaMid := splitQQRefID(id)
	r.mu.RLock()
	tr, ok := r.tracks[id]
	if !ok && songMid != id {
		tr, ok = r.tracks[songMid]
	}
	r.mu.RUnlock()
	if ok {
		if mediaMid != "" && (tr.Extra == nil || tr.Extra["media_mid"] == "") {
			extra := make(map[string]string, len(tr.Extra)+1)
			for k, v := range tr.Extra {
				extra[k] = v
			}
			extra["media_mid"] = mediaMid
			tr.Extra = extra
		}
		if songMid != "" {
			tr.ID = songMid
		}
		return tr
	}
	tr = legacymusic.Track{Source: "qq", ID: songMid}
	if mediaMid != "" {
		tr.Extra = map[string]string{"media_mid": mediaMid}
	}
	return tr
}

func (r *RefSource) Search(ctx context.Context, query string, kind refmusic.SearchKind, limit, offset int) (*refmusic.SearchResult, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	switch kind {
	case refmusic.SearchTracks:
		_, _, haveLogin := r.client.credentials()
		reqLimit := limit
		if !haveLogin && reqLimit > 30 {
			reqLimit = 30
		}
		items, err := r.client.SearchPage(ctx, query, legacymusic.KindSong, reqLimit, offset)
		if err != nil {
			return nil, mapQQRefError(err)
		}
		r.rememberTracks(items)
		tracks := convertLegacyTracksToRef("qq", items)
		return &refmusic.SearchResult{
			Tracks: tracks,
			Total:  offset + len(tracks),
			More:   len(items) >= reqLimit,
		}, nil
	case refmusic.SearchArtists:
		capped := min(limit, maxSearchArtistsPerPage)
		items, err := r.client.SearchArtists(ctx, query, capped, offset)
		if err != nil {
			return nil, mapQQRefError(err)
		}
		r.rememberArtists(items)
		artists := make([]refmusic.Artist, 0, len(items))
		for _, a := range items {
			artists = append(artists, refmusic.Artist{
				ID:         a.Mid,
				Name:       a.Name,
				ImageURL:   a.PicURL,
				TrackCount: a.SongNum,
			})
		}
		return &refmusic.SearchResult{
			Artists: artists,
			Total:   offset + len(artists),
			More:    len(items) >= capped,
		}, nil
	case refmusic.SearchAlbums:
		capped := min(limit, maxSearchArtistsPerPage)
		items, err := r.client.SearchAlbums(ctx, query, capped, offset)
		if err != nil {
			return nil, mapQQRefError(err)
		}
		r.rememberAlbums(items)
		albums := make([]refmusic.Album, 0, len(items))
		for _, al := range items {
			var artists []refmusic.Artist
			if al.SingerName != "" {
				artists = []refmusic.Artist{{ID: al.SingerMid, Name: al.SingerName}}
			}
			albums = append(albums, refmusic.Album{
				ID:       al.Mid,
				Name:     al.Name,
				ImageURL: al.Cover,
				Artists:  artists,
				Released: al.PublicTime,
			})
		}
		return &refmusic.SearchResult{
			Albums: albums,
			Total:  offset + len(albums),
			More:   len(items) >= capped,
		}, nil
	case refmusic.SearchPlaylists:
		capped := min(limit, maxSearchArtistsPerPage)
		items, err := r.client.SearchPlaylists(ctx, query, capped, offset)
		if err != nil {
			return nil, mapQQRefError(err)
		}
		playlists := make([]refmusic.Playlist, 0, len(items))
		for _, pl := range items {
			playlists = append(playlists, refmusic.Playlist{
				ID:         pl.ID,
				Name:       pl.Name,
				ImageURL:   pl.Cover,
				Owner:      pl.Owner,
				TrackCount: pl.Count,
			})
		}
		return &refmusic.SearchResult{
			Playlists: playlists,
			Total:     offset + len(playlists),
			More:      len(items) >= capped,
		}, nil
	default:
		return nil, refmusic.ErrUnsupported
	}
}

func (r *RefSource) Stream(ctx context.Context, id, quality string) (*refmusic.Stream, error) {
	tr := r.lookupTrack(id)
	q := parseQQRefQuality(quality)
	st, err := r.client.Stream(ctx, tr, q)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return &refmusic.Stream{
		URL:     st.URL,
		Type:    st.Format,
		Quality: formatQQRefQuality(st.Quality, quality),
		BitRate: st.Bitrate,
		Size:    st.Size,
		Headers: st.Headers,
	}, nil
}

func (r *RefSource) Lyrics(ctx context.Context, id string) (*refmusic.Lyrics, error) {
	tr := r.lookupTrack(id)
	ly, err := r.client.Lyrics(ctx, tr)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	return convertLegacyLyricsToRef(ly), nil
}

func (r *RefSource) Playlists(ctx context.Context) ([]refmusic.Playlist, error) {
	pls, err := r.client.UserPlaylists(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	out := make([]refmusic.Playlist, 0, len(pls))
	r.mu.Lock()
	if r.playlistDirs == nil {
		r.playlistDirs = make(map[string]int64, len(pls))
	}
	for _, pl := range pls {
		tid := strconv.FormatInt(pl.TID, 10)
		if pl.DirID > 0 {
			r.playlistDirs[tid] = pl.DirID
		}
		out = append(out, refmusic.Playlist{
			ID:         tid,
			Name:       pl.Name,
			ImageURL:   pl.Cover,
			URL:        "https://y.qq.com/n/ryqq/playlist/" + tid,
			TrackCount: pl.Count,
			Mine:       true,
			Fixed:      pl.IsLiked,
		})
	}
	r.mu.Unlock()
	return out, nil
}

func (r *RefSource) resolvePlaylistDirID(ctx context.Context, playlistID string) (int64, error) {
	id := strings.TrimSpace(playlistID)
	if id == "" {
		return 0, refmusic.ErrUnavailable
	}
	r.mu.RLock()
	dirID := r.playlistDirs[id]
	r.mu.RUnlock()
	if dirID > 0 {
		return dirID, nil
	}
	pls, err := r.client.UserPlaylists(ctx)
	if err != nil {
		return 0, mapQQRefError(err)
	}
	r.mu.Lock()
	if r.playlistDirs == nil {
		r.playlistDirs = make(map[string]int64, len(pls))
	}
	for _, pl := range pls {
		tid := strconv.FormatInt(pl.TID, 10)
		if pl.DirID > 0 {
			r.playlistDirs[tid] = pl.DirID
		}
		if tid == id && pl.DirID > 0 {
			dirID = pl.DirID
		}
	}
	r.mu.Unlock()
	if dirID > 0 {
		return dirID, nil
	}
	if n, err := strconv.ParseInt(id, 10, 64); err == nil && n > 0 && n < 100000 {
		return n, nil
	}
	return 0, refmusic.ErrUnavailable
}

func (r *RefSource) AddToPlaylist(ctx context.Context, playlistID string, trackIDs []string) error {
	return refmusic.PlaylistAddError("qq", r.editRefPlaylist(ctx, playlistID, trackIDs, true))
}

func (r *RefSource) RemoveFromPlaylist(ctx context.Context, playlistID string, trackIDs []string) error {
	return r.editRefPlaylist(ctx, playlistID, trackIDs, false)
}

func (r *RefSource) RenamePlaylist(ctx context.Context, playlistID, name string) error {
	dirID, err := r.resolvePlaylistDirID(ctx, playlistID)
	if err != nil {
		return err
	}
	return mapQQRefError(r.client.RenamePlaylist(ctx, dirID, name))
}

func (r *RefSource) DeletePlaylist(ctx context.Context, playlistID string) error {
	dirID, err := r.resolvePlaylistDirID(ctx, playlistID)
	if err != nil {
		return err
	}
	return mapQQRefError(r.client.DeletePlaylist(ctx, dirID))
}

func (r *RefSource) editRefPlaylist(ctx context.Context, playlistID string, trackIDs []string, add bool) error {
	dirID, err := r.resolvePlaylistDirID(ctx, playlistID)
	if err != nil {
		return err
	}
	tracks := make([]legacymusic.Track, 0, len(trackIDs))
	for _, id := range trackIDs {
		tr := r.lookupTrack(id)
		if tr.ID == "" {
			tr.ID = id
		}
		tracks = append(tracks, tr)
	}
	if add {
		return mapQQRefError(r.client.AddSongsToPlaylist(ctx, dirID, tracks))
	}
	return mapQQRefError(r.client.RemoveSongsFromPlaylist(ctx, dirID, tracks))
}

func (r *RefSource) Playlist(ctx context.Context, id string) (*refmusic.Playlist, error) {
	pl, tracks, err := r.client.Playlist(ctx, id, 0)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(tracks)
	out := &refmusic.Playlist{
		ID:         id,
		TrackCount: len(tracks),
		Tracks:     convertLegacyTracksToRef("qq", tracks),
	}
	if pl != nil {
		out.Name = pl.Name
		out.ImageURL = pl.Cover
		out.Owner = pl.Owner
		if pl.Count > 0 {
			out.TrackCount = pl.Count
		}
		if pl.ID != "" {
			out.ID = pl.ID
		}
	}
	if disstid, err := strconv.ParseInt(out.ID, 10, 64); err == nil && disstid > 0 {
		if isChartID(int(disstid)) {
			out.URL = "https://y.qq.com/n/ryqq/toplist/" + out.ID
		} else {
			out.URL = "https://y.qq.com/n/ryqq/playlist/" + out.ID
		}
	}
	return out, nil
}

func (r *RefSource) rememberArtists(items []Artist) {
	if len(items) == 0 {
		return
	}
	r.mu.Lock()
	if r.artists == nil {
		r.artists = make(map[string]Artist)
	}
	if len(r.artists)+len(items) > maxCachedRefTracks {
		clear(r.artists)
	}
	for _, ar := range items {
		if ar.Mid != "" {
			r.artists[ar.Mid] = ar
		}
	}
	r.mu.Unlock()
}

func (r *RefSource) rememberAlbums(items []SearchAlbumItem) {
	if len(items) == 0 {
		return
	}
	r.mu.Lock()
	if r.albums == nil {
		r.albums = make(map[string]SearchAlbumItem)
	}
	if len(r.albums)+len(items) > maxCachedRefTracks {
		clear(r.albums)
	}
	for _, al := range items {
		if al.Mid != "" {
			r.albums[al.Mid] = al
		}
	}
	r.mu.Unlock()
}

func (r *RefSource) Artist(ctx context.Context, id string) (*refmusic.ArtistPage, error) {
	mid := strings.TrimSpace(id)
	if mid == "" {
		return nil, refmusic.ErrUnavailable
	}
	tracks, total, err := r.client.ArtistSongs(ctx, mid, 50, 0, false)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(tracks)
	r.mu.RLock()
	cached, hasCached := r.artists[mid]
	r.mu.RUnlock()
	ar := refmusic.Artist{
		ID:         mid,
		Name:       cached.Name,
		ImageURL:   cached.PicURL,
		TrackCount: total,
	}
	if ar.ImageURL == "" {
		ar.ImageURL = artistCover(mid)
	}
	if ar.Name == "" && len(tracks) > 0 && len(tracks[0].Artists) > 0 {
		ar.Name = tracks[0].Artists[0]
	}
	if !hasCached && ar.Name == "" {
		ar.Name = mid
	}
	return &refmusic.ArtistPage{
		Artist: ar,
		Tracks: convertLegacyTracksToRef("qq", tracks),
	}, nil
}

func (r *RefSource) Album(ctx context.Context, id string) (*refmusic.AlbumPage, error) {
	mid := strings.TrimSpace(id)
	if mid == "" {
		return nil, refmusic.ErrUnavailable
	}
	info, tracks, err := r.client.AlbumSongs(ctx, mid)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(tracks)
	r.mu.RLock()
	cached, hasCached := r.albums[mid]
	r.mu.RUnlock()
	name := firstNonEmpty(cached.Name, info.Name)
	if name == "" && !hasCached {
		name = mid
	}
	cover := firstNonEmpty(cached.Cover, info.Cover, albumCover(mid))
	sName := firstNonEmpty(cached.SingerName, info.SingerName)
	var artists []refmusic.Artist
	if sName != "" {
		artists = []refmusic.Artist{{ID: cached.SingerMid, Name: sName}}
	}
	return &refmusic.AlbumPage{
		Album: refmusic.Album{
			ID:         mid,
			Name:       name,
			ImageURL:   cover,
			Artists:    artists,
			Released:   cached.PublicTime,
			TrackCount: len(tracks),
		},
		Tracks: convertLegacyTracksToRef("qq", tracks),
	}, nil
}

func (r *RefSource) Account(context.Context) (*refmusic.Account, error) {
	uin, _, ok := r.client.credentials()
	if !ok || strings.TrimSpace(uin) == "" {
		return nil, refmusic.ErrSignIn
	}
	sess := r.client.Session()
	name := strings.TrimSpace(sess.Nick)
	if name == "" {
		name = uin
	}
	avatar := strings.TrimSpace(sess.AvatarURL)
	if avatar == "" {
		avatar = DefaultAvatarURL(uin)
	}
	return &refmusic.Account{ID: uin, Name: name, ImageURL: avatar}, nil
}

func (r *RefSource) SignOut(context.Context) error {
	r.client.SetSession(Session{})
	return nil
}

// DailyTracks returns QQ Music's daily recommended tracks adapted to refmusic.Track.
func (r *RefSource) DailyTracks(ctx context.Context) ([]refmusic.Track, error) {
	items, err := r.client.DailySongs(ctx)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(items)
	return convertLegacyTracksToRef("qq", items), nil
}

// GuessYouLike fetches one QQ radio page and caches the legacy track details
// needed by later stream requests.
func (r *RefSource) GuessYouLike(ctx context.Context, offset, limit int, seedSongIDs []string) ([]refmusic.Track, error) {
	if r == nil || r.client == nil {
		return nil, refmusic.ErrUnsupported
	}
	items, err := r.client.GuessYouLike(ctx, offset, limit, seedSongIDs)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	r.rememberTracks(items)
	tracks := convertLegacyTracksToRef("qq", items)
	for i := range tracks {
		if i >= len(items) {
			break
		}
		tracks[i].Extra, _ = json.Marshal(items[i].Extra)
	}
	return tracks, nil
}

// RecommendedPlaylists returns QQ Music's recommended playlists adapted to refmusic.Playlist.
func (r *RefSource) RecommendedPlaylists(ctx context.Context, limit int) ([]refmusic.Playlist, error) {
	pls, err := r.client.RecommendedPlaylists(ctx, limit)
	if err != nil {
		return nil, mapQQRefError(err)
	}
	out := make([]refmusic.Playlist, 0, len(pls))
	for _, pl := range pls {
		out = append(out, refmusic.Playlist{
			ID:         pl.ID,
			Name:       pl.Name,
			ImageURL:   pl.Cover,
			TrackCount: pl.Count,
			Owner:      pl.Owner,
			Updates:    pl.Update,
		})
	}
	return out, nil
}

func parseQQRefQuality(quality string) legacymusic.Quality {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "hires", "jymaster":
		return legacymusic.QualityHiRes
	case "lossless", "flac", "sq":
		return legacymusic.QualityLossless
	case "higher", "exhigh", "high":
		return legacymusic.QualityHigh
	default:
		return legacymusic.QualityStandard
	}
}

func formatQQRefQuality(q legacymusic.Quality, fallback string) string {
	switch q {
	case legacymusic.QualityHiRes:
		return "hires"
	case legacymusic.QualityLossless:
		return "lossless"
	case legacymusic.QualityHigh:
		return "exhigh"
	case legacymusic.QualityStandard:
		return "standard"
	default:
		return fallback
	}
}

func mapQQRefError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, legacymusic.ErrNeedLogin):
		return refmusic.ErrSignIn
	case errors.Is(err, legacymusic.ErrNoPermission):
		return refmusic.ErrNoCopyright
	case errors.Is(err, legacymusic.ErrNotSupported):
		return refmusic.ErrUnsupported
	default:
		return err
	}
}

func convertLegacyTracksToRef(sourceID string, items []legacymusic.Track) []refmusic.Track {
	out := make([]refmusic.Track, 0, len(items))
	for _, t := range items {
		var mids []string
		if raw := t.Extra["artist_mids"]; raw != "" {
			mids = strings.Split(raw, "\x1f")
		}
		artists := make([]refmusic.Artist, 0, len(t.Artists))
		for i, a := range t.Artists {
			if strings.TrimSpace(a) == "" {
				continue
			}
			var id string
			if i < len(mids) {
				id = strings.TrimSpace(mids[i])
			}
			artists = append(artists, refmusic.Artist{ID: id, Name: a})
		}
		out = append(out, refmusic.Track{
			Source:   sourceID,
			ID:       t.ID,
			Name:     t.Name,
			Artists:  artists,
			Album:    refmusic.Album{ID: strings.TrimSpace(t.Extra["album_mid"]), Name: t.Album, ImageURL: t.Cover},
			Duration: t.Duration.Milliseconds(),
			Thread:   t.ID,
		})
	}
	return out
}

func convertLegacyLyricsToRef(ly *legacymusic.Lyrics) *refmusic.Lyrics {
	if ly == nil {
		return &refmusic.Lyrics{}
	}
	lines := make([]refmusic.LyricLine, 0, len(ly.Lines))
	var romaBuf strings.Builder
	for i, ln := range ly.Lines {
		var words []refmusic.LyricWord
		for _, w := range ln.Words {
			start := w.At.Milliseconds()
			end := start + w.Duration.Milliseconds()
			words = append(words, refmusic.LyricWord{
				Start: start,
				End:   end,
				Text:  w.Text,
			})
		}
		startMs := ln.At.Milliseconds()
		endMs := startMs
		if n := len(words); n > 0 && words[n-1].End > startMs {
			endMs = words[n-1].End
		} else {
			end := ln.At + 6*time.Second
			if i+1 < len(ly.Lines) && ly.Lines[i+1].At > ln.At {
				end = min(end, ly.Lines[i+1].At)
			}
			endMs = end.Milliseconds()
		}
		if roma := strings.TrimSpace(ln.Roma); roma != "" {
			ms := max(int64(0), startMs)
			fmt.Fprintf(&romaBuf, "[%02d:%02d.%03d]%s\n", ms/60000, (ms%60000)/1000, ms%1000, roma)
		}
		lines = append(lines, refmusic.LyricLine{
			Start:       startMs,
			End:         endMs,
			Text:        ln.Text,
			Translation: ln.Trans,
			Words:       words,
		})
	}
	return &refmusic.Lyrics{Lines: lines, Roman: romaBuf.String()}
}

var _ refmusic.Source = (*RefSource)(nil)
