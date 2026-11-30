package app

import (
	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/multi"
)

// multiBridge 把网易云与 QQ 音乐一起接到界面上。
//
// 界面暂时还认 netease.Track，所以桥做两头翻译：
// 搜索时把各源结果装成 netease.SearchResult，
// 播放与歌词再按 ID 找回原源。等视图逐步换到 music.Provider 之后，
// 这一层就可以删掉。
var multiBridge = multi.Default()

// chartsOf 是发现页的榜单来源，测试可以替换。
var chartsOf = netease.Charts

func init() {
	searchResults = multiBridge.SearchPage
	fetchPlaylist = multiBridge.PlaylistDetail
	chartsOf = multiBridge.Charts
	player.SetSourceResolvers(multiBridge.Stream, multiBridge.Lyrics)
	// 下载也走桥：否则 QQ 曲目会用负数 ID 去问网易云，必定失败。
	download.SetSourceResolver(multiBridge.Stream)
}
