package player

import (
	"context"

	"netease-music-mygo/internal/netease"
)

// IsQQTrack 由多源桥接入，避免把任意负数 ID 当作线上歌曲。
var IsQQTrack func(int64) bool

// IsExternalTrack 由多源桥接入，识别任意非网易云在线音源（QQ 及扩展插件音源）。
var IsExternalTrack func(int64) bool

// QQLevel 是 QQ 请求档位，独立于播放器的网易云默认档位。
var QQLevel func() string

// OnDecodeError lets the bridge skip an unplayable/corrupted source when stream
// opening fails so playback immediately falls back to the next candidate source.
var OnDecodeError func(trackID int64, st *netease.Stream, err error) bool

// OnStreamSlow notifies the app when an active download sustains slow
// buffering despite reconnections so the player can seamlessly switch sources.
var OnStreamSlow func(trackID int64)

func isQQTrack(id int64) bool { return IsQQTrack != nil && IsQQTrack(id) }

func isExternalTrack(id int64) bool {
	return isQQTrack(id) || (IsExternalTrack != nil && IsExternalTrack(id))
}

// QQQualityChanged 丢掉可能按旧档位准备的下一首，并重取当前 QQ 曲目。
func (p *Player) QQQualityChanged() {
	if n := p.pre; n != nil && isQQTrack(n.id) {
		p.pre = nil
		n.discard()
	}
	if tr := p.Current(); tr != nil && isQQTrack(tr.ID) {
		p.Requality()
	}
}

// SetSourceResolvers lets the player take streams and lyrics from sources
// other than NetEase. A nil argument leaves that resolver as it is.
//
// This is how the multi-source bridge serves QQ Music tracks: the player
// still works in netease.Track, the bridge turns those back into the
// track's own source.
func SetSourceResolvers(
	stream func(context.Context, int64, string) (*netease.Stream, error),
	lyric func(int64) (netease.LyricTexts, error),
) {
	if stream != nil {
		songURL = stream
	}
	if lyric != nil {
		lyricsOf = lyric
	}
}
