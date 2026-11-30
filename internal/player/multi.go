package player

import (
	"context"

	"netease-music-mygo/internal/netease"
)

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
