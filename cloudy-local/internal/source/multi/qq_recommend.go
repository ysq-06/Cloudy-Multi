package multi

import (
	"context"
	"strings"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

type qqRecommendProvider interface {
	DailySongs(ctx context.Context) ([]music.Track, error)
	RecommendedPlaylists(ctx context.Context, limit int) ([]music.Playlist, error)
}

func (b *Bridge) qqRecommendClient() (qqRecommendProvider, error) {
	p, ok := b.providerOf("qq").(qqRecommendProvider)
	if !ok || p == nil {
		return nil, music.ErrNotSupported
	}
	return p, nil
}

// QQDailySongs fetches the signed-in QQ account's daily recommended songs and
// adapts them into NetEase track shapes with synthetic bridge IDs.
func (b *Bridge) QQDailySongs(ctx context.Context) ([]ncm.Track, error) {
	client, err := b.qqRecommendClient()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	tracks, err := client.DailySongs(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]ncm.Track, 0, len(tracks))
	for _, tr := range tracks {
		out = append(out, b.convert(tr))
	}
	return out, nil
}

// QQRecommendedPlaylists fetches QQ Music's recommended playlists and registers
// each playlist in the bridge so opening any card routes through PlaylistDetail.
func (b *Bridge) QQRecommendedPlaylists(ctx context.Context, limit int) ([]ncm.Playlist, error) {
	client, err := b.qqRecommendClient()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pls, err := client.RecommendedPlaylists(ctx, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]ncm.Playlist, 0, len(pls))
	for _, mp := range pls {
		id := b.playlistID(mp)
		upd := strings.TrimSpace(mp.Update)
		if upd == "" {
			upd = "QQ 音乐"
		}
		out = append(out, ncm.Playlist{
			ID:         id,
			Name:       mp.Name,
			CoverURL:   mp.Cover,
			TrackCount: mp.Count,
			UpdateFreq: upd,
		})
	}
	return out, nil
}
