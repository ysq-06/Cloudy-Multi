package app

import (
	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/music"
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
	player.IsQQTrack = multiBridge.IsQQTrack
	player.QQLevel = multiBridge.QQLevel
	if qqSQEnabled() {
		player.ResolveSQStream = multiBridge.SQStream
	}
	downloadLyricsOf = multiBridge.Lyrics
	// 下载也走桥：否则 QQ 曲目会用负数 ID 去问网易云，必定失败。
	download.SetSourceResolver(multiBridge.Stream)
}

// syncQQQuality 传递设置快照，后台取流不直接读取界面状态。
func (a *app) syncQQQuality() {
	level := a.settings.QQQuality
	if level == player.QualitySQ && !qqSQEnabled() {
		level = "exhigh"
	}
	multiBridge.SetQQLevel(func() string { return level })
}

// syncCrossSourceFallback 同步跨源无版权自动换源开关。
func (a *app) syncCrossSourceFallback() {
	enabled := a.settings.CrossSourceFallback
	multiBridge.SetCrossSourceFallback(func() bool { return enabled })
}

// bindMultiFallback 在自动切换音源播放时给用户温和提示。
func (a *app) bindMultiFallback() {
	multiBridge.SetOnFallback(func(_, to music.Source, _ netease.Track) {
		msg := "已自动切换至网易云完整版"
		switch to {
		case "qq":
			msg = "已自动切换至 QQ 音乐完整版"
		case "lx":
			msg = "已通过洛雪实验音源播放"
		}
		a.post(func() {
			a.toast = msg
			a.redraw()
		})
	})
}

// searchSources 是搜索页提供的源选项，顺序就是分段控件的显示顺序。
// 取值与 multi 包里的模式常量一致。
var searchSources = []struct {
	value string
	label string
}{
	{multi.ModeAll, "聚合"},
	{multi.ModeNetease, "网易云"},
	{multi.ModeQQ, "QQ"},
}

// setSearchSource 应用搜索源的选择并存盘。
func (a *app) setSearchSource(value string) {
	if a.settings.SearchSource != value {
		a.dismissSuggestions()
	}
	a.settings.SearchSource = value
	a.settings.save()
	multiBridge.SetSearchMode(value)
}
