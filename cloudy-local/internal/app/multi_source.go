package app

import (
	"context"
	"fmt"
	"strings"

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
	multiBridge.SetFastSearch(true)
	multiBridge.SetMergeDuplicates(true)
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

func formatLevelBadge(level, format string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "hires":
		return "Hi-Res"
	case "jymaster":
		return "超清母带"
	case "lossless":
		return "FLAC"
	case "exhigh":
		return "320k"
	case "higher":
		return "192k"
	case "standard":
		return "128k"
	default:
		if f := strings.TrimSpace(format); f != "" {
			return strings.ToUpper(f)
		}
		return "标准"
	}
}

// bindMultiFallback 在自动切换音源或手动切源播放时向用户展示明确来源与音质。
func (a *app) bindMultiFallback() {
	multiBridge.SetOnRoute(func(route multi.PlaybackRoute) {
		badge := formatLevelBadge(route.Level, route.Format)
		a.post(func() {
			a.currentRoute = route
			if route.Alternate {
				a.toast = fmt.Sprintf("已通过「%s」(%s) 播放", route.SourceName, badge)
				a.redraw()
			}
			if route.TrackID != 0 {
				a.ensureTrackQualityProbe(route.TrackID)
			}
		})
	})
}

func (a *app) ensureTrackQualityProbe(trackID int64) {
	if trackID == 0 || a.win == nil {
		return
	}
	if _, cached := multiBridge.CachedTrackQualities(trackID); cached {
		return
	}
	if a.probingTracks == nil {
		a.probingTracks = make(map[int64]bool)
	}
	if a.probingTracks[trackID] {
		return
	}
	a.probingTracks[trackID] = true
	target := a.settings.Quality
	go func(id int64, lvl string) {
		multiBridge.ProbeTrackQualities(context.Background(), id, lvl)
		a.post(func() {
			delete(a.probingTracks, id)
			a.redraw()
		})
	}(trackID, target)
}

// selectAggregatedQuality 锁定指定曲目使用聚合菜单选中的音源与音质档位并立即起播。
func (a *app) selectAggregatedQuality(tr netease.Track, opt multi.SourceQualityOption) {
	multiBridge.PinTrackSource(tr.ID, opt.SourceID, opt.Level)
	badge := formatLevelBadge(opt.Level, opt.Format)
	a.toast = fmt.Sprintf("已切换为「%s」(%s)", opt.SourceName, badge)
	if a.pl == nil {
		a.redraw()
		return
	}
	if a.pl.Cache != nil {
		a.pl.Cache.DropTrack(tr.ID)
	}
	a.redraw()

	order, at := a.pl.PlayOrder()
	q := a.pl.Queue()
	if at >= 0 && at < len(order) && order[at] >= 0 && order[at] < len(q) && q[order[at]].ID == tr.ID {
		a.pl.Jump(order[at])
		return
	}
	a.pl.PlayNow(tr)
}

// switchTrackSource 将指定曲目当前使用的音源加入跳过名单并立即重新按下一候选源起播。
func (a *app) switchTrackSource(song netease.Track) {
	skipped, _ := multiBridge.SkipCurrentSource(song.ID)
	if a.pl.Cache != nil {
		a.pl.Cache.DropTrack(song.ID)
	}
	if skipped != "" {
		a.toast = fmt.Sprintf("已跳过「%s」，正在切换下一音源…", skipped)
	} else {
		a.toast = "正在切换下一音源…"
	}
	a.redraw()

	order, at := a.pl.PlayOrder()
	q := a.pl.Queue()
	if at >= 0 && at < len(order) && order[at] >= 0 && order[at] < len(q) && q[order[at]].ID == song.ID {
		a.pl.Jump(order[at])
		return
	}
	a.pl.PlayNow(song)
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
