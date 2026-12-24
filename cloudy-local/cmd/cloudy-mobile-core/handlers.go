package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/source/qq"
)

type object map[string]any

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func badRequest(msg string) error { return apiError{http.StatusBadRequest, msg} }

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var e apiError
	var sizeErr *http.MaxBytesError
	switch {
	case errors.As(err, &e):
		status = e.status
	case errors.As(err, &sizeErr):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, netease.ErrBadCookie):
		status = http.StatusBadRequest
	case errors.Is(err, netease.ErrInPlaylist):
		status = http.StatusConflict
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(object{"error": err.Error()})
}

func decode(r *http.Request, dest any) error {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "{") || json.Unmarshal(data, dest) != nil {
		return badRequest("请求体必须是有效的 JSON 对象")
	}
	return nil
}

func (s *coreState) handler(token string) http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, fn func(*http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := fn(r)
			if err != nil {
				writeError(w, err)
				return
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	download := func(pattern, filename string, export func() ([]byte, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) {
			raw, err := export()
			if err != nil {
				writeError(w, err)
				return
			}
			w.Header().Set("Content-Disposition", "attachment; filename="+filename)
			w.Write(raw)
		})
	}
	handle("GET /api/health", func(*http.Request) (any, error) {
		return object{"ok": true, "version": version}, nil
	})
	handle("GET /api/session", s.readSession)
	handle("PUT /api/session", s.saveSession)
	handle("GET /api/search", s.search)
	handle("GET /api/suggest", s.suggest)
	handle("GET /api/artist", withID(s.artistDetail))
	handle("GET /api/artist/latest", withID(s.artistLatest))
	handle("GET /api/artist/resolve", s.resolveArtist)
	handle("GET /api/charts", func(*http.Request) (any, error) {
		lists, err := s.bridge.Charts()
		return object{"playlists": s.playlists(lists)}, err
	})
	handle("GET /api/featured", func(*http.Request) (any, error) {
		lists, err := netease.FeaturedPlaylists(30)
		notice := ""
		if err != nil {
			lists = nil
			notice = "暂时无法获取推荐歌单，请登录网易云音乐或稍后再试。"
		}
		return object{"playlists": s.playlists(lists), "guestNotice": notice}, nil
	})
	handle("GET /api/playlist", withID(func(_ *http.Request, id int64) (any, error) {
		pl, err := s.bridge.PlaylistDetail(id)
		if err != nil {
			return nil, err
		}
		if pl == nil {
			return nil, apiError{404, "歌单不存在"}
		}
		return s.playlist(*pl), nil
	}))
	handle("GET /api/stream", withID(s.stream))
	handle("GET /api/stream/qualities", withID(s.streamQualities))
	handle("POST /api/stream/pin", s.pinStream)
	handle("POST /api/stream/stall", s.stallStream)
	handle("POST /api/stream/skip", withID(func(_ *http.Request, id int64) (any, error) {
		name, reset := s.bridge.SkipCurrentSource(id)
		return object{"skippedName": name, "reset": reset}, nil
	}))
	handle("GET /api/lyrics", withID(s.lyrics))
	handle("GET /api/local-playlists", func(*http.Request) (any, error) {
		return object{"playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
	})
	handle("POST /api/local-playlists", s.createLocalPlaylist)
	handle("PUT /api/local-playlists/{id}", s.updateLocalPlaylist)
	handle("DELETE /api/local-playlists/{id}", s.deleteLocalPlaylist)
	handle("POST /api/local-playlists/resolve-link", s.resolvePlaylistLink)
	download("GET /api/local-playlists/export", "cloudy-aggregated-playlists.json", s.bridge.ExportLocalPlaylistsJSON)
	handle("POST /api/local-playlists/import", func(r *http.Request) (any, error) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var wrapper struct {
			Content *string `json:"content"`
		}
		if json.Unmarshal(data, &wrapper) == nil && wrapper.Content != nil {
			data = []byte(*wrapper.Content)
		}
		n, tracks, err := s.bridge.ImportLocalPlaylistsJSON(data)
		if err != nil {
			return nil, badRequest(err.Error())
		}
		return object{"importedPlaylists": n, "importedTracks": tracks, "playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
	})
	handle("POST /api/local-playlists/{id}/tracks", s.editPlaylist)
	handle("POST /api/local-playlists/{id}/tracks/batch", s.batchAddLocalPlaylist)
	handle("DELETE /api/local-playlists/{id}/tracks/{trackId}", s.editPlaylist)
	handle("GET /api/netease/playlists", s.getNeteasePlaylists)
	handle("GET /api/netease/playlist", withID(func(_ *http.Request, id int64) (any, error) {
		pl, err := neteasePlaylistDetail(id)
		if err != nil {
			return nil, err
		}
		if pl == nil {
			return nil, apiError{http.StatusNotFound, "歌单不存在"}
		}
		s.bridge.RememberTracks(pl.Tracks...)
		return s.playlist(*pl), nil
	}))
	handle("GET /api/daily", s.getDaily)
	handle("GET /api/like/status", s.getLikeStatus)
	handle("POST /api/like", s.setLike)
	handle("POST /api/heart-mode/start", s.startHeartMode)
	handle("POST /api/heart-mode/next", s.heartModeNext)
	handle("GET /api/comments", s.comments)
	handle("GET /api/qq/playlists", s.getQQPlaylists)
	handle("POST /api/qq/playlists", s.createQQPlaylist)
	handle("PUT /api/qq/playlists/{id}", s.renameQQPlaylist)
	handle("DELETE /api/qq/playlists/{id}", s.deleteQQPlaylist)
	handle("POST /api/qq/playlists/{id}/tracks", s.editQQPlaylistTracks)
	handle("DELETE /api/qq/playlists/{id}/tracks/{trackId}", s.editQQPlaylistTracks)
	handle("GET /api/settings", func(*http.Request) (any, error) { return s.snapshot().mobileSettings, nil })
	handle("PUT /api/settings", s.putSettings)
	handle("GET /api/lx/qualities", s.lxQualities)
	handle("GET /api/lx/sources", func(*http.Request) (any, error) {
		order, entries := s.sources()
		return object{"sourceOrder": order, "entries": entries, "mirrors": lx.DefaultMirrors}, nil
	})
	handle("POST /api/lx/import-file", s.importFile)
	handle("POST /api/lx/import-url", s.importURL)
	download("GET /api/lx/export", `"cloudy-lx.json"`, func() ([]byte, error) {
		c := s.snapshot()
		return lx.MarshalBundleWithQuality(c.SourceOrder, c.Entries, c.SourceQuality)
	})
	handle("POST /api/lx/reorder", s.reorder)
	handle("POST /api/lx/toggle", s.editSource)
	handle("DELETE /api/lx/sources/{id}", s.editSource)
	handle("POST /api/lx/health", s.lxHealth)
	handle("POST /api/lx/health/{id}", s.lxHealth)
	handle("GET /api/auth/status", func(r *http.Request) (any, error) {
		s.waitRestore(r.Context())
		return s.status(), nil
	})
	handle("POST /api/auth/netease/qr", func(*http.Request) (any, error) {
		key, err := netease.QRKey()
		return object{"key": key, "url": netease.LoginURL(key)}, err
	})
	handle("GET /api/auth/netease/qr/poll", s.qrPoll)
	handle("POST /api/auth/netease/password", s.neteasePassword)
	handle("POST /api/auth/netease/captcha/send", s.neteaseSendCaptcha)
	handle("POST /api/auth/netease/captcha/login", s.neteaseCaptchaLogin)
	handle("POST /api/auth/netease/cookie", s.neteaseCookie)
	handle("POST /api/auth/netease/logout", func(*http.Request) (any, error) {
		s.neteaseMu.Lock()
		defer s.neteaseMu.Unlock()
		netease.Logout()
		s.setProfile(nil)
		return s.status(), nil
	})
	handle("POST /api/auth/qq/cookie", s.qqCookie)
	handle("POST /api/auth/qq/logout", func(*http.Request) (any, error) {
		s.qqMu.Lock()
		defer s.qqMu.Unlock()
		if err := qq.ClearCookie(); err != nil {
			return nil, err
		}
		s.setQQ(qq.Session{})
		return s.status(), nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if token == "" || r.Header.Get("X-Auth-Token") != token {
			writeError(w, apiError{401, "unauthorized"})
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
				probe := *r
				probe.Method = method
				if _, p := mux.Handler(&probe); p != "" {
					writeError(w, apiError{405, "method not allowed"})
					return
				}
			}
			writeError(w, apiError{404, "not found"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		mux.ServeHTTP(w, r)
	})
}

func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, badRequest("无效的 ID")
	}
	return id, nil
}

func withID(fn func(*http.Request, int64) (any, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		id, err := parseID(r.URL.Query().Get("id"))
		if err != nil {
			return nil, err
		}
		return fn(r, id)
	}
}

type artistRefView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type trackView struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	Artists    string          `json:"artists"`
	ArtistList []artistRefView `json:"artistList,omitempty"`
	Album      string          `json:"album"`
	PicURL     string          `json:"picUrl"`
	DurationMS int64           `json:"durationMs"`
	Source     string          `json:"source"`
	Fee        int             `json:"fee"`
	Playable   bool            `json:"playable"`
}

func source(id int64) string {
	if id < 0 {
		return lx.SourceQQ
	}
	return lx.SourceNetease
}

func tracks(list []netease.Track) []trackView {
	out := make([]trackView, 0, len(list))
	for _, t := range list {
		var refs []artistRefView
		if len(t.Artists) > 0 {
			refs = make([]artistRefView, 0, len(t.Artists))
			for _, ar := range t.Artists {
				if ar.Name != "" {
					refs = append(refs, artistRefView{ID: ar.ID, Name: ar.Name})
				}
			}
		}
		out = append(out, trackView{
			ID: t.ID, Name: t.Name, Artists: t.ArtistNames(), ArtistList: refs, Album: t.Album.Name,
			PicURL: t.Album.PicURL, DurationMS: t.Duration, Source: source(t.ID), Fee: t.Fee, Playable: t.Playable(),
		})
	}
	return out
}

func (s *coreState) playlist(p netease.Playlist) object {
	src := source(p.ID)
	if s.bridge.IsLocalPlaylist(p.ID) {
		src = "local"
	} else if s.bridge.IsQQPlaylist(p.ID) {
		src = "qq"
	}
	return object{
		"id": p.ID, "name": p.Name, "coverUrl": p.Cover(), "trackCount": max(p.TrackCount, len(p.Tracks)),
		"playCount": int64(p.PlayCount), "source": src, "specialType": p.SpecialType,
		"description": p.Description, "tracks": tracks(p.Tracks),
	}
}

func (s *coreState) playlists(lists []netease.Playlist) []object {
	out := make([]object, 0, len(lists))
	for _, p := range lists {
		out = append(out, s.playlist(p))
	}
	return out
}

func trackFromView(v trackView) (netease.Track, error) {
	if v.ID == 0 || v.Source != "" && v.Source != source(v.ID) {
		return netease.Track{}, badRequest("歌曲 ID 与来源不匹配")
	}
	t := netease.Track{ID: v.ID, Name: v.Name, Album: netease.Album{Name: v.Album, PicURL: v.PicURL}, Duration: v.DurationMS, Fee: v.Fee}
	for _, name := range strings.Split(v.Artists, ", ") {
		if strings.TrimSpace(name) != "" {
			t.Artists = append(t.Artists, netease.Artist{Name: name})
		}
	}
	if t.Playable() != v.Playable {
		t.Privilege = &netease.Privilege{ID: v.ID}
		if v.Playable {
			t.Privilege.Pl = 1
		}
	}
	return t, nil
}

func (s *coreState) editPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if !s.bridge.IsLocalPlaylist(pid) {
		return nil, apiError{404, "本地歌单不存在"}
	}
	if r.Method == http.MethodDelete {
		id, err := parseID(r.PathValue("trackId"))
		if err != nil {
			return nil, err
		}
		return object{"ok": true}, s.bridge.RemoveFromLocalPlaylist(pid, id)
	}
	var v trackView
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	t, err := trackFromView(v)
	if err != nil {
		return nil, err
	}
	n, err := s.bridge.AddToLocalPlaylist(pid, t)
	return object{"added": n}, err
}

func (s *coreState) createLocalPlaylist(r *http.Request) (any, error) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	pl, err := s.bridge.CreateLocalPlaylist(body.Name)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return object{"playlist": s.playlist(pl), "playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
}

func (s *coreState) updateLocalPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if !s.bridge.IsLocalPlaylist(pid) {
		return nil, apiError{404, "本地歌单不存在"}
	}
	var body struct {
		Name     *string `json:"name"`
		CoverURL *string `json:"coverUrl"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.Name != nil {
		name := strings.TrimSpace(*body.Name)
		if name == "" {
			return nil, badRequest("歌单名称不能为空")
		}
		if err := s.bridge.RenameLocalPlaylist(pid, name); err != nil {
			return nil, err
		}
	}
	if body.CoverURL != nil {
		if err := s.bridge.SetLocalPlaylistCover(pid, *body.CoverURL); err != nil {
			return nil, err
		}
	}
	return object{"ok": true, "playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
}

func (s *coreState) deleteLocalPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if err := s.bridge.DeleteLocalPlaylist(pid); err != nil {
		return nil, badRequest(err.Error())
	}
	return object{"ok": true, "playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
}

func (s *coreState) resolvePlaylistLink(r *http.Request) (any, error) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	res, err := s.bridge.ResolvePlaylistLink(ctx, body.URL)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return object{
		"source":      res.Source,
		"sourceLabel": res.SourceLabel,
		"playlistId":  res.PlaylistID,
		"name":        res.Name,
		"coverUrl":    res.CoverURL,
		"tracks":      tracks(res.Tracks),
	}, nil
}

func (s *coreState) batchAddLocalPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if !s.bridge.IsLocalPlaylist(pid) {
		return nil, apiError{404, "本地歌单不存在"}
	}
	var body struct {
		Tracks []trackView `json:"tracks"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	items := make([]netease.Track, 0, len(body.Tracks))
	for _, v := range body.Tracks {
		t, err := trackFromView(v)
		if err != nil {
			continue
		}
		items = append(items, t)
	}
	if len(items) == 0 {
		return nil, badRequest("没有可添加的有效歌曲")
	}
	added, err := s.bridge.AddToLocalPlaylist(pid, items...)
	if err != nil && !errors.Is(err, netease.ErrInPlaylist) {
		return nil, err
	}
	return object{"added": added, "playlists": s.playlists(s.bridge.LocalPlaylists())}, nil
}

// getNeteasePlaylists returns the signed-in listener's own NetEase playlists:
// the ones they made (liked songs first) and the ones they saved.
func (s *coreState) getNeteasePlaylists(r *http.Request) (any, error) {
	s.waitRestore(r.Context())
	st := s.status()
	if !st.NeteaseSignedIn {
		return object{"made": []object{}, "saved": []object{}, "playlists": []object{}}, nil
	}
	if st.NeteaseUID == 0 {
		return nil, apiError{http.StatusServiceUnavailable, "网易云账号信息尚未就绪，请稍后重试"}
	}
	made, saved, err := neteaseUserPlaylists(st.NeteaseUID)
	if err != nil {
		return nil, err
	}
	m, sv := s.playlists(made), s.playlists(saved)
	return object{"made": m, "saved": sv, "playlists": append(append([]object{}, m...), sv...)}, nil
}

var neteaseUserPlaylists = netease.UserPlaylists

// getDaily returns the day's recommended songs for the signed-in listener.
func (s *coreState) getDaily(r *http.Request) (any, error) {
	s.waitRestore(r.Context())
	if !s.status().NeteaseSignedIn {
		return object{"tracks": []object{}}, nil
	}
	list, err := neteaseDailySongs()
	if err != nil {
		return nil, err
	}
	s.bridge.RememberTracks(list...)
	return object{"tracks": tracks(list)}, nil
}

var neteaseDailySongs = netease.DailySongs

// getLikeStatus returns the IDs of the songs the signed-in listener likes.
func (s *coreState) getLikeStatus(r *http.Request) (any, error) {
	s.waitRestore(r.Context())
	st := s.status()
	if !st.NeteaseSignedIn {
		return object{"ids": []int64{}}, nil
	}
	if st.NeteaseUID == 0 {
		return nil, apiError{http.StatusServiceUnavailable, "网易云账号信息尚未就绪，请稍后重试"}
	}
	ids, err := neteaseLikedIDs(st.NeteaseUID)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int64{}
	}
	return object{"ids": ids}, nil
}

var neteaseLikedIDs = netease.LikedIDs

// setLike likes or unlikes a NetEase song for the signed-in listener.
func (s *coreState) setLike(r *http.Request) (any, error) {
	s.waitRestore(r.Context())
	if !s.status().NeteaseSignedIn {
		return nil, apiError{http.StatusUnauthorized, "请先登录网易云音乐"}
	}
	var body struct {
		ID   int64 `json:"id"`
		Like bool  `json:"like"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.ID <= 0 {
		return nil, badRequest("只能对网易云音乐歌曲执行喜欢操作")
	}
	if err := neteaseSetLike(body.ID, body.Like); err != nil {
		return nil, err
	}
	return object{"id": body.ID, "liked": body.Like}, nil
}

var neteaseSetLike = netease.Like

var (
	neteaseHeartMode      = netease.HeartMode
	neteasePlaylistDetail = netease.PlaylistDetail
)

// startHeartMode starts NetEase's heart mode from a liked song: the seed the
// listener is playing when they like it, otherwise a random playable liked song.
func (s *coreState) startHeartMode(r *http.Request) (any, error) {
	s.waitRestore(r.Context())
	st := s.status()
	if !st.NeteaseSignedIn || st.NeteaseUID == 0 {
		return nil, apiError{http.StatusUnauthorized, "请先登录网易云音乐"}
	}
	var body struct {
		Seed       *trackView `json:"seed"`
		PlaylistID int64      `json:"playlistId"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	pid := body.PlaylistID
	if pid <= 0 {
		made, _, err := neteaseUserPlaylists(st.NeteaseUID)
		if err != nil {
			return nil, err
		}
		for _, pl := range made {
			if pl.SpecialType == 5 {
				pid = pl.ID
				break
			}
		}
	}
	if pid <= 0 {
		return nil, apiError{http.StatusBadRequest, "喜欢一些歌曲后，即可开启心动模式"}
	}
	var seed *netease.Track
	if body.Seed != nil && body.Seed.ID > 0 && (body.Seed.Source == "" || body.Seed.Source == "netease") {
		liked, err := neteaseLikedIDs(st.NeteaseUID)
		if err != nil {
			return nil, err
		}
		if slices.Contains(liked, body.Seed.ID) {
			if t, err := trackFromView(*body.Seed); err == nil {
				seed = &t
			}
		}
	}
	if seed == nil {
		pl, err := neteasePlaylistDetail(pid)
		if err != nil {
			return nil, err
		}
		if pl != nil {
			playable := make([]netease.Track, 0, len(pl.Tracks))
			for i := range pl.Tracks {
				if pl.Tracks[i].Playable() {
					playable = append(playable, pl.Tracks[i])
				}
			}
			if len(playable) > 0 {
				pick := playable[rand.IntN(len(playable))]
				seed = &pick
			}
		}
	}
	if seed == nil {
		return nil, apiError{http.StatusBadRequest, "喜欢一些歌曲后，即可开启心动模式"}
	}
	more, err := neteaseHeartMode(seed.ID, seed.ID, pid)
	if err != nil {
		return nil, err
	}
	s.bridge.RememberTracks(append([]netease.Track{*seed}, more...)...)
	return object{
		"seed":       tracks([]netease.Track{*seed})[0],
		"tracks":     tracks(more),
		"startId":    seed.ID,
		"playlistId": pid,
	}, nil
}

// heartModeNext asks heart mode for more songs like the last queued one,
// keeping the song the mode began with as its start.
func (s *coreState) heartModeNext(r *http.Request) (any, error) {
	if !s.status().NeteaseSignedIn {
		return nil, apiError{http.StatusUnauthorized, "请先登录网易云音乐"}
	}
	var body struct {
		StartID    int64 `json:"startId"`
		LastID     int64 `json:"lastId"`
		PlaylistID int64 `json:"playlistId"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.StartID <= 0 || body.LastID <= 0 || body.PlaylistID <= 0 {
		return nil, badRequest("无效的心动模式参数")
	}
	more, err := neteaseHeartMode(body.LastID, body.StartID, body.PlaylistID)
	if err != nil {
		return nil, err
	}
	s.bridge.RememberTracks(more...)
	return object{"tracks": tracks(more)}, nil
}

// comments returns a page of a song's comments. NetEase songs use their thread;
// QQ songs are read-only through the bridge's registered track metadata.
func (s *coreState) comments(r *http.Request) (any, error) {
	params := r.URL.Query()
	id, err := strconv.ParseInt(strings.TrimSpace(params.Get("id")), 10, 64)
	if err != nil || id == 0 {
		return nil, badRequest("无效的歌曲 ID")
	}
	offset, offsetErr := strconv.Atoi(cmp.Or(params.Get("offset"), "0"))
	limit, limitErr := strconv.Atoi(cmp.Or(params.Get("limit"), "20"))
	if offsetErr != nil || limitErr != nil || offset < 0 || limit < 1 || limit > 50 {
		return nil, badRequest("无效的评论分页参数")
	}
	cursor := strings.TrimSpace(params.Get("cursor"))
	var page *netease.Comments
	var nextCursor string
	if id < 0 {
		page, nextCursor, err = s.bridge.QQCommentsPage(r.Context(), id, offset, limit, cursor)
	} else {
		t := netease.Track{ID: id}
		page, err = neteaseThreadComments(t.Thread(), offset, limit)
	}
	if err != nil {
		if errors.Is(err, music.ErrNotSupported) {
			return nil, apiError{http.StatusNotFound, "该曲目暂不支持评论"}
		}
		return nil, err
	}
	if page == nil {
		return object{"hot": []object{}, "comments": []object{}, "total": 0, "more": false, "nextCursor": ""}, nil
	}
	return object{
		"hot":        commentViews(page.Hot),
		"comments":   commentViews(page.Latest),
		"total":      page.Total,
		"more":       page.More,
		"nextCursor": nextCursor,
	}, nil
}

var neteaseThreadComments = netease.ThreadComments

func commentViews(list []netease.Comment) []object {
	out := make([]object, 0, len(list))
	for _, c := range list {
		replyTo, replyContent := "", ""
		if len(c.BeReplied) > 0 {
			replyTo = c.BeReplied[0].User.Nickname
			replyContent = c.BeReplied[0].Content
		}
		out = append(out, object{
			"id":           c.ID,
			"nickname":     c.User.Nickname,
			"avatar":       c.User.AvatarURL,
			"content":      c.Content,
			"timeMs":       c.Time,
			"likedCount":   c.LikedCount,
			"liked":        c.Liked,
			"ipLocation":   c.IPLocation.Location,
			"replyTo":      replyTo,
			"replyContent": replyContent,
		})
	}
	return out
}

func (s *coreState) getQQPlaylists(r *http.Request) (any, error) {
	if !s.status().QQSignedIn {
		return object{"playlists": []object{}}, nil
	}
	pls, err := s.bridge.QQUserPlaylists(r.Context())
	if err != nil {
		if errors.Is(err, music.ErrNoPermission) {
			return object{"playlists": []object{}}, nil
		}
		return nil, err
	}
	return object{"playlists": s.playlists(pls)}, nil
}

func (s *coreState) createQQPlaylist(r *http.Request) (any, error) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	pl, err := s.bridge.CreateQQPlaylist(r.Context(), body.Name)
	if err != nil {
		return nil, err
	}
	pls, _ := s.bridge.QQUserPlaylists(r.Context())
	return object{"playlist": s.playlist(pl), "playlists": s.playlists(pls)}, nil
}

func (s *coreState) renameQQPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if err := s.bridge.RenameQQPlaylist(r.Context(), pid, body.Name); err != nil {
		return nil, err
	}
	pls, _ := s.bridge.QQUserPlaylists(r.Context())
	return object{"ok": true, "playlists": s.playlists(pls)}, nil
}

func (s *coreState) deleteQQPlaylist(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if err := s.bridge.DeleteQQPlaylist(r.Context(), pid); err != nil {
		return nil, err
	}
	pls, _ := s.bridge.QQUserPlaylists(r.Context())
	return object{"ok": true, "playlists": s.playlists(pls)}, nil
}

func (s *coreState) editQQPlaylistTracks(r *http.Request) (any, error) {
	pid, err := parseID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if !s.bridge.IsQQPlaylist(pid) {
		return nil, apiError{404, "QQ 歌单不存在"}
	}
	if r.Method == http.MethodDelete {
		tid, err := parseID(r.PathValue("trackId"))
		if err != nil {
			return nil, err
		}
		if err := s.bridge.RemoveTracksFromQQPlaylist(r.Context(), pid, []int64{tid}); err != nil {
			return nil, err
		}
		return object{"ok": true}, nil
	}
	var v trackView
	if err := decode(r, &v); err != nil {
		return nil, err
	}
	t, err := trackFromView(v)
	if err != nil {
		return nil, err
	}
	if err := s.bridge.AddTracksToQQPlaylist(r.Context(), pid, []netease.Track{t}); err != nil {
		return nil, err
	}
	return object{"added": 1}, nil
}

type artistSummaryView struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Avatar    string `json:"avatar"`
	MusicSize int    `json:"musicSize"`
	AlbumSize int    `json:"albumSize"`
	Source    string `json:"source"`
}

func artistViews(list []netease.ArtistProfile) []artistSummaryView {
	out := make([]artistSummaryView, 0, len(list))
	for _, a := range list {
		avatar := a.Avatar
		if avatar == "" {
			avatar = a.PicURL
		}
		out = append(out, artistSummaryView{
			ID:        a.ID,
			Name:      a.Name,
			Avatar:    avatar,
			MusicSize: a.MusicSize,
			AlbumSize: a.AlbumSize,
			Source:    source(a.ID),
		})
	}
	return out
}

func (s *coreState) search(r *http.Request) (any, error) {
	params := r.URL.Query()
	q := strings.TrimSpace(params.Get("q"))
	mode := cmp.Or(params.Get("mode"), s.snapshot().SearchSource)
	kindStr := cmp.Or(params.Get("kind"), "songs")
	limit, err := strconv.Atoi(cmp.Or(params.Get("limit"), "30"))
	offset, offsetErr := strconv.Atoi(cmp.Or(params.Get("offset"), "0"))
	if q == "" || !validMode(mode) || (kindStr != "songs" && kindStr != "artists") || err != nil || limit < 1 || limit > 500 || offsetErr != nil || offset < 0 {
		return nil, badRequest("无效的搜索参数")
	}
	s.searchMu.Lock()
	defer s.searchMu.Unlock()
	if mode != s.mode {
		s.bridge.SetSearchMode(mode)
		s.mode = mode
	}
	if kindStr == "artists" {
		page, err := s.bridge.SearchPage(q, netease.SearchArtists, limit, offset)
		if err != nil {
			return nil, err
		}
		return object{"artists": artistViews(page.Artists), "total": page.Total, "more": page.More}, nil
	}
	page, err := s.bridge.SearchPage(q, netease.SearchSongs, limit, offset)
	if err != nil {
		return nil, err
	}
	s.bridge.RememberTracks(page.Songs...)
	return object{"tracks": tracks(page.Songs), "total": page.Total, "more": page.More}, nil
}

func (s *coreState) artistDetail(_ *http.Request, id int64) (any, error) {
	ar, err := s.bridge.ArtistDetail(id)
	if err != nil {
		return nil, err
	}
	if ar == nil {
		return nil, apiError{404, "歌手不存在"}
	}
	s.bridge.RememberTracks(ar.Songs...)
	avatar := ar.Avatar
	if avatar == "" {
		avatar = ar.PicURL
	}
	return object{
		"id":        ar.ID,
		"name":      ar.Name,
		"avatar":    avatar,
		"briefDesc": ar.BriefDesc,
		"musicSize": ar.MusicSize,
		"albumSize": ar.AlbumSize,
		"source":    source(ar.ID),
		"neteaseId": s.bridge.ArtistNeteaseID(id),
		"songs":     tracks(ar.Songs),
	}, nil
}

func (s *coreState) artistLatest(r *http.Request, id int64) (any, error) {
	params := r.URL.Query()
	limit, err := strconv.Atoi(cmp.Or(params.Get("limit"), "50"))
	offset, offsetErr := strconv.Atoi(cmp.Or(params.Get("offset"), "0"))
	if err != nil || limit < 1 || limit > 100 || offsetErr != nil || offset < 0 {
		return nil, badRequest("无效的歌手歌曲分页参数")
	}
	list, more, total, err := s.bridge.ArtistLatestSongs(id, limit, offset)
	if err != nil {
		return nil, err
	}
	s.bridge.RememberTracks(list...)
	return object{"tracks": tracks(list), "more": more, "total": total}, nil
}

func (s *coreState) resolveArtist(r *http.Request) (any, error) {
	params := r.URL.Query()
	name := strings.TrimSpace(params.Get("name"))
	if name == "" {
		return nil, badRequest("歌手名为空")
	}
	preferQQ := params.Get("preferQQ") != "false" && params.Get("preferQQ") != "0"
	id := s.bridge.ResolveArtistByName(name, preferQQ)
	return object{"id": id}, nil
}

func (s *coreState) suggest(r *http.Request) (any, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		return object{"queries": []string{}}, nil
	}
	mode := s.snapshot().SearchSource
	var ne, tx []string
	var neErr, txErr error
	var wg sync.WaitGroup
	if mode != multi.ModeQQ {
		wg.Go(func() {
			res, err := netease.SearchSuggestContext(r.Context(), q)
			neErr = err
			for _, song := range res.Songs {
				ne = append(ne, song.Name, song.Name+" "+song.ArtistNames())
			}
			for _, artist := range res.Artists {
				ne = append(ne, artist.Name)
			}
			for _, album := range res.Albums {
				ne = append(ne, album.Name)
			}
			for _, pl := range res.Playlists {
				ne = append(ne, pl.Name)
			}
		})
	}
	if mode != multi.ModeNetease {
		wg.Go(func() { tx, txErr = s.bridge.QQSuggestions(r.Context(), q) })
	}
	wg.Wait()
	if (mode == multi.ModeQQ || neErr != nil) && (mode == multi.ModeNetease || txErr != nil) {
		return nil, errors.Join(neErr, txErr)
	}
	queries := []string{}
	seen := map[string]bool{}
	for i := range max(len(ne), len(tx)) {
		for _, list := range [][]string{ne, tx} {
			if i < len(list) {
				v := strings.TrimSpace(list[i])
				if v != "" && !seen[v] {
					queries = append(queries, v)
					seen[v] = true
				}
			}
		}
	}
	return object{"queries": queries}, nil
}

func (s *coreState) stream(r *http.Request, id int64) (any, error) {
	level := r.URL.Query().Get("level")
	if level != "" && !validQuality(level) {
		return nil, badRequest("无效的音质")
	}
	lock := &s.streamMu[uint64(id)%uint64(len(s.streamMu))]
	lock.Lock()
	defer lock.Unlock()
	return s.resolveStream(r.Context(), id, level)
}

func (s *coreState) resolveStream(ctx context.Context, id int64, level string) (any, error) {
	c := s.snapshot()
	prefs := map[string]string{lx.SourceNetease: c.Quality, lx.SourceQQ: c.QQQuality}
	for _, e := range c.Entries {
		prefs[e.ID] = c.SourceQuality[e.ID]
	}
	if prefs[lx.SourceQQ] == "best" {
		prefs[lx.SourceQQ] = "lossless"
	}
	st, err := s.bridge.MobileStream(ctx, id, level, prefs)
	if err != nil {
		return nil, err
	}
	v, _ := s.routes.LoadAndDelete(id)
	route, _ := v.(multi.PlaybackRoute)
	if st == nil || st.URL == "" {
		return nil, netease.ErrUnavailable
	}
	return object{
		"url": st.URL, "format": cmp.Or(route.Format, st.Type), "level": cmp.Or(route.Level, st.Level, level),
		"sourceId": route.SourceID, "sourceName": route.SourceName, "alternate": route.Alternate,
	}, nil
}

type qualityOptionView struct {
	SourceID   string `json:"sourceId"`
	SourceName string `json:"sourceName"`
	Level      string `json:"level"`
	Format     string `json:"format"`
	Available  bool   `json:"available"`
	Active     bool   `json:"active"`
}

func (s *coreState) streamQualities(r *http.Request, id int64) (any, error) {
	var opts []multi.SourceQualityOption
	if r.URL.Query().Get("refresh") != "1" && s.bridge.HasFullTrackQualityProbe(id) {
		opts, _ = s.bridge.CachedTrackQualities(id)
	}
	if len(opts) == 0 {
		opts = s.bridge.ProbeAllTrackQualities(r.Context(), id)
	}
	policy := s.sourcePolicy()
	enabled := map[string]bool{lx.SourceQQ: true, lx.SourceNetease: true}
	for _, e := range policy.LXSources {
		enabled[e.ID] = policy.LXEnabled && e.Enabled
	}
	out := make([]qualityOptionView, 0, len(opts))
	for _, o := range opts {
		if !o.Available || !enabled[o.SourceID] || policy.Unavailable[o.SourceID] || s.bridge.MobileCooldownSeconds(o.SourceID) > 0 {
			continue
		}
		out = append(out, qualityOptionView{
			SourceID:   o.SourceID,
			SourceName: o.SourceName,
			Level:      o.Level,
			Format:     o.Format,
			Available:  o.Available,
			Active:     o.Active,
		})
	}
	priority := make(map[string]int)
	for i, id := range policy.Order {
		priority[id] = i
	}
	slices.SortStableFunc(out, func(a, b qualityOptionView) int {
		if diff := multi.QualityRank(b.Level) - multi.QualityRank(a.Level); diff != 0 {
			return diff
		}
		return priority[a.SourceID] - priority[b.SourceID]
	})
	return object{"options": out, "sourceOrder": policy.Order}, nil
}

func (s *coreState) stallStream(r *http.Request) (any, error) {
	var body struct {
		ID       int64  `json:"id"`
		SourceID string `json:"sourceId"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.ID == 0 {
		return nil, badRequest("无效的 ID")
	}
	sid := strings.TrimSpace(body.SourceID)
	if sid == "" {
		if route, ok := s.bridge.LastRoute(body.ID); ok {
			sid = strings.TrimSpace(route.SourceID)
		}
	}
	if sid != "" {
		s.bridge.RecordSourceStall(sid)
		s.bridge.MobileFailure(sid, netease.ErrUnavailable)
	}
	name, reset := "", false
	if sid != "" {
		s.bridge.SkipMobileSource(body.ID, sid)
		name = sid
	} else {
		name, reset = s.bridge.SkipCurrentSource(body.ID)
	}
	return object{
		"skippedName":     name,
		"reset":           reset,
		"stalledSourceId": sid,
	}, nil
}

func (s *coreState) pinStream(r *http.Request) (any, error) {
	var body struct {
		ID       int64  `json:"id"`
		SourceID string `json:"sourceId"`
		Level    string `json:"level"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.ID == 0 {
		return nil, badRequest("无效的 ID")
	}
	level := cmp.Or(strings.TrimSpace(body.Level), s.snapshot().Quality)
	if !validQuality(level) {
		return nil, badRequest("无效的音质")
	}
	lock := &s.streamMu[uint64(body.ID)%uint64(len(s.streamMu))]
	lock.Lock()
	defer lock.Unlock()
	sid := strings.TrimSpace(body.SourceID)
	if sid != "" && sid != lx.SourceQQ && sid != lx.SourceNetease && s.snapshot().index(sid) < 0 {
		return nil, badRequest("音源不存在")
	}
	s.bridge.ClearSkippedSources(body.ID)
	s.bridge.ClearPinnedSource(body.ID)
	if sid != "" {
		s.bridge.PinTrackSource(body.ID, sid, level)
	}
	result, err := s.resolveStream(r.Context(), body.ID, level)
	if err != nil {
		s.bridge.ClearPinnedSource(body.ID)
	}
	return result, err
}

func (s *coreState) lxQualities(r *http.Request) (any, error) {
	c := s.snapshot()
	id := r.URL.Query().Get("id")
	idx := c.index(id)
	if idx < 0 {
		return nil, apiError{404, "音源不存在"}
	}
	entry := c.Entries[idx]
	entry.Enabled = true
	levels := lx.NewRefSource(entry).Levels(r.Context(), "")
	out := []string{}
	for _, q := range levels {
		level := q.ID
		if level == "high" {
			level = "exhigh"
		}
		if validQuality(level) {
			out = append(out, level)
		}
	}
	return object{"levels": out, "cooldownSeconds": s.bridge.MobileCooldownSeconds(id)}, nil
}

func (s *coreState) lyrics(_ *http.Request, id int64) (any, error) {
	texts, err := s.bridge.Lyrics(id)
	if err != nil {
		return nil, err
	}
	built := lyrics.AddRoman(lyrics.Build(texts.LRC, texts.Translation, texts.YRC), texts.Roman)
	lines := make([]object, 0, len(built))
	for _, line := range built {
		words := make([]object, 0, len(line.Words))
		for _, w := range line.Words {
			words = append(words, object{
				"text":    w.Text,
				"startMs": w.Start.Milliseconds(),
				"endMs":   w.End.Milliseconds(),
			})
		}
		lines = append(lines, object{
			"timeMs": line.At.Milliseconds(),
			"endMs":  line.End.Milliseconds(),
			"text":   line.Text,
			"trans":  line.Translation,
			"roman":  line.Roman,
			"timed":  line.Timed,
			"words":  words,
		})
	}
	return object{"lines": lines}, nil
}

func (s *coreState) putSettings(r *http.Request) (any, error) {
	var raw json.RawMessage
	if err := decode(r, &raw); err != nil {
		return nil, err
	}
	c, err := s.update(func(c *config) error {
		var patch map[string]json.RawMessage
		if json.Unmarshal(raw, &patch) != nil || patch == nil {
			return badRequest("无效的设置")
		}
		if _, exists := patch["sourceQuality"]; exists {
			c.SourceQuality = nil
		}
		if json.Unmarshal(raw, &c.mobileSettings) != nil || !c.valid() {
			return badRequest("无效的设置")
		}
		for id := range c.SourceQuality {
			if c.index(id) < 0 {
				return badRequest("音源不存在")
			}
		}
		c.LXMirrorURL = strings.TrimSpace(c.LXMirrorURL)
		return nil
	})
	return c.mobileSettings, err
}

func (s *coreState) reorder(r *http.Request) (any, error) {
	var body struct {
		SourceOrder []string `json:"sourceOrder"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.SourceOrder == nil {
		return nil, badRequest("缺少 sourceOrder")
	}
	c, err := s.update(func(c *config) error {
		c.SourceOrder = body.SourceOrder
		return nil
	})
	return object{"sourceOrder": c.SourceOrder}, err
}

func (s *coreState) editSource(r *http.Request) (any, error) {
	var body struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
	}
	if r.Method == http.MethodDelete {
		body.ID = r.PathValue("id")
	} else {
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		if body.ID == "" || body.Enabled == nil {
			return nil, badRequest("缺少 id 或 enabled")
		}
	}
	if r.Method != http.MethodDelete && (body.ID == lx.SourceNetease || body.ID == lx.SourceQQ) && body.Enabled != nil {
		if *body.Enabled {
			st := s.status()
			if body.ID == lx.SourceNetease && !st.NeteaseSignedIn {
				return nil, badRequest("请先登录网易云音乐后启用")
			}
			if body.ID == lx.SourceQQ && !st.QQSignedIn {
				return nil, badRequest("请先登录 QQ 音乐后启用")
			}
		}
		_, err := s.update(func(c *config) error {
			if body.ID == lx.SourceNetease {
				c.NeteaseSourceEnabled = *body.Enabled
			} else {
				c.QQSourceEnabled = *body.Enabled
			}
			return nil
		})
		return object{"ok": true}, err
	}
	_, err := s.update(func(c *config) error {
		i := c.index(body.ID)
		if i < 0 {
			return apiError{404, "音源不存在"}
		}
		if body.Enabled == nil {
			delete(c.SourceQuality, body.ID)
			c.Entries = slices.Delete(c.Entries, i, i+1)
		} else {
			c.Entries[i].Enabled = *body.Enabled
		}
		return nil
	})
	return object{"ok": true}, err
}

func (s *coreState) importFile(r *http.Request) (any, error) {
	var body struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return s.importContent(body.Name, body.Content, "")
}

func (s *coreState) importURL(r *http.Request) (any, error) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	u, err := url.Parse(strings.TrimSpace(body.URL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, badRequest("请输入有效的 HTTP(S) 链接")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	content, used, err := lx.FetchImportContent(ctx, u.String(), s.snapshot().LXMirrorURL)
	if err != nil {
		return nil, err
	}
	return s.importContent(u.Path, content, used)
}

func (s *coreState) importContent(name, content, usedURL string) (any, error) {
	content = strings.TrimPrefix(content, "\ufeff")
	var bundle lx.ExportBundle
	if strings.EqualFold(filepath.Ext(name), ".json") || strings.HasPrefix(strings.TrimSpace(content), "{") {
		b, err := lx.ParseBundle([]byte(content))
		if err != nil {
			return nil, badRequest(err.Error())
		}
		bundle = b
	} else {
		p, err := lx.ParseScript(content)
		if err != nil {
			return nil, badRequest(err.Error())
		}
		if name != "" {
			name = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
		}
		name = cmp.Or(p.Name, name, "洛雪脚本")
		if p.Version != "" {
			name += " v" + p.Version
		}
		bundle.LXSources = []lx.Entry{{Name: name, BaseURL: p.BaseURL, APIKey: p.APIKey, Script: p.RawScript, Enabled: true}}
	}
	var importedIDs []string
	_, err := s.update(func(c *config) error {
		ids := make(map[string]string)
		for _, e := range bundle.LXSources {
			if e.ID == lx.SourceNetease || e.ID == lx.SourceQQ || e.ID == "." || e.ID == ".." || strings.Contains(e.ID, "/") {
				return badRequest("无效的音源 ID")
			}
			resolved := c.upsert(e)
			ids[e.ID] = resolved
			if level := bundle.SourceQuality[e.ID]; validQuality(level) {
				if c.SourceQuality == nil {
					c.SourceQuality = make(map[string]string)
				}
				c.SourceQuality[resolved] = level
			}
			importedIDs = append(importedIDs, resolved)
		}
		if len(bundle.SourceOrder) > 0 {
			c.SourceOrder = nil
			for _, id := range bundle.SourceOrder {
				c.SourceOrder = append(c.SourceOrder, cmp.Or(ids[id], id))
			}
		}
		c.LXSourceEnabled = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	for _, id := range importedIDs {
		delete(s.health, id)
	}
	s.mu.Unlock()
	_, entries := s.sources()
	res := object{"imported": len(bundle.LXSources), "entries": entries}
	if usedURL != "" {
		res["usedUrl"] = usedURL
	}
	return res, nil
}

func (s *coreState) lxHealth(r *http.Request) (any, error) {
	id := r.PathValue("id")
	if err := s.checkHealth(r.Context(), id, false); err != nil {
		return nil, err
	}
	_, entries := s.sources()
	ok := 0
	for _, e := range entries {
		if id == e.ID {
			return object{"entry": e}, nil
		}
		if e.Health.OK {
			ok++
		}
	}
	if id != "" {
		return nil, apiError{404, "音源不存在"}
	}
	return object{"okCount": ok, "total": len(entries), "entries": entries}, nil
}

func (s *coreState) qrPoll(r *http.Request) (any, error) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		return nil, badRequest("缺少二维码 key")
	}
	s.neteaseMu.Lock()
	defer s.neteaseMu.Unlock()
	code, msg, _, _, err := netease.QRCheck(key)
	if err != nil {
		return nil, err
	}
	if code == netease.QRConfirmed {
		p, err := netease.Account()
		if err != nil {
			return nil, err
		}
		s.setProfile(p)
		if p == nil {
			return nil, netease.ErrNotSignedIn
		}
		if err := netease.SaveSession(); err != nil {
			return nil, err
		}
	}
	return object{"code": code, "message": msg, "status": s.status()}, nil
}

func cookieBody(r *http.Request) (string, error) {
	var body struct {
		Cookie string `json:"cookie"`
	}
	if err := decode(r, &body); err != nil {
		return "", err
	}
	cookie := strings.TrimSpace(body.Cookie)
	if cookie == "" {
		return "", badRequest("Cookie 不能为空")
	}
	return cookie, nil
}

var (
	neteaseLoginPassword = netease.LoginPassword
	neteaseSendCaptcha   = netease.SendLoginCaptcha
	neteaseLoginCaptcha  = netease.LoginCaptcha
	neteaseSaveSession   = netease.SaveSession
)

// neteasePassword signs in with a NetEase account and password and keeps the
// session cookie, like the cookie import and QR login paths do.
func (s *coreState) neteasePassword(r *http.Request) (any, error) {
	var body struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	account := strings.TrimSpace(body.Account)
	if account == "" || body.Password == "" {
		return nil, badRequest("请输入账号和密码")
	}
	s.neteaseMu.Lock()
	defer s.neteaseMu.Unlock()
	prof, err := neteaseLoginPassword(account, body.Password)
	if err != nil {
		return nil, err
	}
	if prof == nil {
		return nil, netease.ErrNotSignedIn
	}
	s.setProfile(prof)
	if err := neteaseSaveSession(); err != nil {
		return nil, err
	}
	return s.status(), nil
}

// neteaseSendCaptcha texts a login code to a NetEase phone account.
func (s *coreState) neteaseSendCaptcha(r *http.Request) (any, error) {
	var body struct {
		Phone string `json:"phone"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	phone := strings.TrimSpace(body.Phone)
	if phone == "" {
		return nil, badRequest("请输入手机号")
	}
	if err := neteaseSendCaptcha(phone); err != nil {
		return nil, err
	}
	return object{"ok": true}, nil
}

// neteaseCaptchaLogin signs in with the login code NetEase texted and keeps
// the session cookie, like the password login does.
func (s *coreState) neteaseCaptchaLogin(r *http.Request) (any, error) {
	var body struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	phone := strings.TrimSpace(body.Phone)
	code := strings.TrimSpace(body.Code)
	if phone == "" || code == "" {
		return nil, badRequest("请输入手机号和验证码")
	}
	s.neteaseMu.Lock()
	defer s.neteaseMu.Unlock()
	prof, err := neteaseLoginCaptcha(phone, code)
	if err != nil {
		return nil, err
	}
	if prof == nil {
		return nil, netease.ErrNotSignedIn
	}
	s.setProfile(prof)
	if err := neteaseSaveSession(); err != nil {
		return nil, err
	}
	return s.status(), nil
}

func (s *coreState) neteaseCookie(r *http.Request) (any, error) {
	cookie, err := cookieBody(r)
	if err != nil {
		return nil, err
	}
	s.neteaseMu.Lock()
	defer s.neteaseMu.Unlock()
	p, err := netease.ImportCookie(cookie)
	s.setProfile(p)
	return s.status(), err
}

func (s *coreState) qqCookie(r *http.Request) (any, error) {
	cookie, err := cookieBody(r)
	if err != nil {
		return nil, err
	}
	parts, err := http.ParseCookie(cookie)
	if err != nil || qq.UIN(cookie) == "" || !slices.ContainsFunc(parts, func(c *http.Cookie) bool {
		return (c.Name == "qm_keyst" || c.Name == "qqmusic_key") && c.Value != ""
	}) {
		return nil, badRequest("QQ Cookie 缺少有效的 uin 或音乐密钥")
	}
	s.qqMu.Lock()
	defer s.qqMu.Unlock()
	if err := qq.SaveCookie(cookie); err != nil {
		return nil, err
	}
	s.setQQ(qq.Session{Cookie: cookie})
	return s.status(), nil
}
