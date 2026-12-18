package multi

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

type qqUserPlaylistProvider interface {
	UserPlaylists(ctx context.Context) ([]qq.UserPlaylist, error)
	CreatePlaylist(ctx context.Context, name string) (qq.UserPlaylist, error)
	RenamePlaylist(ctx context.Context, dirID int64, name string) error
	DeletePlaylist(ctx context.Context, dirID int64) error
	AddSongsToPlaylist(ctx context.Context, dirID int64, tracks []music.Track) error
	RemoveSongsFromPlaylist(ctx context.Context, dirID int64, tracks []music.Track) error
}

func (b *Bridge) qqUserPlaylistClient() (qqUserPlaylistProvider, error) {
	p, ok := b.providerOf("qq").(qqUserPlaylistProvider)
	if !ok || p == nil {
		return nil, music.ErrNotSupported
	}
	return p, nil
}

func (b *Bridge) registerQQUserPlaylist(up qq.UserPlaylist) ncm.Playlist {
	tidStr := strconv.FormatInt(up.TID, 10)
	mp := music.Playlist{
		Source: "qq",
		ID:     tidStr,
		Name:   up.Name,
		Cover:  up.Cover,
		Count:  up.Count,
	}
	id := b.playlistID(mp)
	b.mu.Lock()
	if b.qqPlaylistDirs == nil {
		b.qqPlaylistDirs = make(map[int64]int64)
	}
	b.qqPlaylistDirs[id] = up.DirID
	b.mu.Unlock()

	special := 0
	if up.IsLiked {
		special = 5
	}
	return ncm.Playlist{
		ID:          id,
		Name:        up.Name,
		CoverURL:    up.Cover,
		TrackCount:  up.Count,
		SpecialType: special,
	}
}

// QQUserPlaylists fetches the signed-in QQ Music user's personal playlists and
// registers them in the bridge so clicking any entry opens its playlist page.
func (b *Bridge) QQUserPlaylists(ctx context.Context) ([]ncm.Playlist, error) {
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	list, err := client.UserPlaylists(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]ncm.Playlist, 0, len(list))
	for _, item := range list {
		out = append(out, b.registerQQUserPlaylist(item))
	}
	return out, nil
}

// QQPlaylistDirID returns the QQ directory ID for a registered QQ user playlist.
func (b *Bridge) QQPlaylistDirID(id int64) (int64, bool) {
	b.mu.RLock()
	dirID, ok := b.qqPlaylistDirs[id]
	b.mu.RUnlock()
	return dirID, ok && dirID > 0
}

// IsQQPlaylist reports whether id belongs to a registered QQ user playlist.
func (b *Bridge) IsQQPlaylist(id int64) bool {
	_, ok := b.QQPlaylistDirID(id)
	return ok
}

// IsQQEditablePlaylist reports whether id is a QQ user playlist whose name or
// existence can be edited (excludes the built-in "我喜欢" dirId=201).
func (b *Bridge) IsQQEditablePlaylist(id int64) bool {
	dirID, ok := b.QQPlaylistDirID(id)
	return ok && dirID != qq.LikedDirID
}

// CreateQQPlaylist creates a new QQ Music playlist and registers it.
func (b *Bridge) CreateQQPlaylist(ctx context.Context, name string) (ncm.Playlist, error) {
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return ncm.Playlist{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	created, err := client.CreatePlaylist(ctx, name)
	if err != nil {
		return ncm.Playlist{}, mapErr(err)
	}
	return b.registerQQUserPlaylist(created), nil
}

// RenameQQPlaylist renames an owned QQ Music playlist.
func (b *Bridge) RenameQQPlaylist(ctx context.Context, id int64, name string) error {
	dirID, ok := b.QQPlaylistDirID(id)
	if !ok {
		return fmt.Errorf("multi: 未知的 QQ 歌单")
	}
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := client.RenamePlaylist(ctx, dirID, name); err != nil {
		return mapErr(err)
	}
	b.mu.Lock()
	if p, exists := b.playlists[id]; exists {
		p.Name = strings.TrimSpace(name)
		b.playlists[id] = p
	}
	b.mu.Unlock()
	return nil
}

// DeleteQQPlaylist deletes an owned QQ Music playlist.
func (b *Bridge) DeleteQQPlaylist(ctx context.Context, id int64) error {
	dirID, ok := b.QQPlaylistDirID(id)
	if !ok {
		return fmt.Errorf("multi: 未知的 QQ 歌单")
	}
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := client.DeletePlaylist(ctx, dirID); err != nil {
		return mapErr(err)
	}
	b.mu.Lock()
	delete(b.qqPlaylistDirs, id)
	delete(b.playlists, id)
	b.mu.Unlock()
	return nil
}

// AddTracksToQQPlaylist adds tracks to a QQ user playlist. NetEase tracks are
// automatically matched to their QQ equivalent via FindAlternative.
func (b *Bridge) AddTracksToQQPlaylist(ctx context.Context, playlistID int64, tracks []ncm.Track) error {
	dirID, ok := b.QQPlaylistDirID(playlistID)
	if !ok {
		return fmt.Errorf("multi: 未知的 QQ 歌单")
	}
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	qqTracks := make([]music.Track, 0, len(tracks))
	for _, tr := range tracks {
		if mt, found := b.lookup(tr.ID); found && mt.Source == "qq" {
			qqTracks = append(qqTracks, mt)
			continue
		}
		if peerID, ok := b.MergedPeerFor(tr.ID, "qq"); ok {
			if mt, found := b.lookup(peerID); found && mt.Source == "qq" {
				qqTracks = append(qqTracks, mt)
				continue
			}
		}
		if alt, found := b.FindAlternative(ctx, tr); found {
			if mt, ok := b.lookup(alt.ID); ok && mt.Source == "qq" {
				qqTracks = append(qqTracks, mt)
			}
		}
	}
	if len(qqTracks) == 0 {
		return fmt.Errorf("multi: 未在 QQ 音乐找到可添加的对应歌曲")
	}
	if err := client.AddSongsToPlaylist(ctx, dirID, qqTracks); err != nil {
		return mapErr(err)
	}
	return nil
}

// RemoveTracksFromQQPlaylist removes tracks from a QQ user playlist.
func (b *Bridge) RemoveTracksFromQQPlaylist(ctx context.Context, playlistID int64, trackIDs []int64) error {
	dirID, ok := b.QQPlaylistDirID(playlistID)
	if !ok {
		return fmt.Errorf("multi: 未知的 QQ 歌单")
	}
	client, err := b.qqUserPlaylistClient()
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	qqTracks := make([]music.Track, 0, len(trackIDs))
	for _, id := range trackIDs {
		if mt, found := b.lookup(id); found && mt.Source == "qq" {
			qqTracks = append(qqTracks, mt)
		}
	}
	if len(qqTracks) == 0 {
		return fmt.Errorf("multi: 未找到可移除的 QQ 歌曲")
	}
	if err := client.RemoveSongsFromPlaylist(ctx, dirID, qqTracks); err != nil {
		return mapErr(err)
	}
	return nil
}
