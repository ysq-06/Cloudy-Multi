package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/plugin"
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
	artistDetailOf = multiBridge.ArtistDetail
	artistLatestSongsOf = multiBridge.ArtistLatestSongs
	artistNeteaseIDOf = multiBridge.ArtistNeteaseID
	resolveArtistByName = multiBridge.ResolveArtistByName
	fetchPlaylist = multiBridge.PlaylistDetail
	chartsOf = multiBridge.Charts
	player.SetSourceResolvers(multiBridge.Stream, multiBridge.Lyrics)
	player.IsQQTrack = multiBridge.IsQQTrack
	player.IsExternalTrack = multiBridge.IsExternalTrack
	player.QQLevel = multiBridge.QQLevel
	player.OnDecodeError = func(trackID int64, _ *netease.Stream, _ error) bool {
		if trackID == 0 {
			return false
		}
		skipped, _ := multiBridge.SkipCurrentSource(trackID)
		return skipped != ""
	}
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
	player.OnStreamSlow = func(trackID int64) {
		a.post(func() {
			if a.pl == nil {
				return
			}
			cur := a.pl.Current()
			if cur == nil || cur.ID != trackID {
				return
			}
			if route, ok := multiBridge.LastRoute(trackID); ok && route.SourceID != "" {
				multiBridge.RecordSourceStall(route.SourceID)
			}
			skipped, _ := multiBridge.SkipCurrentSource(trackID)
			if skipped == "" {
				return
			}
			if a.pl.Cache != nil {
				a.pl.Cache.DropTrack(trackID)
			}
			a.toast = fmt.Sprintf("「%s」缓冲较慢，正在自动优选其他音源…", skipped)
			a.redraw()
			a.pl.Requality()
		})
	}
	multiBridge.SetOnRoute(func(route multi.PlaybackRoute) {
		badge := formatLevelBadge(route.Level, route.Format)
		a.post(func() {
			a.currentRoute = route
			suppress := a.suppressRouteToastID != 0 && a.suppressRouteToastID == route.TrackID
			if suppress {
				a.suppressRouteToastID = 0
			} else if route.Alternate {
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
	a.ensureTrackQualityProbeWithDelay(trackID, 1200*time.Millisecond)
}

func (a *app) ensureTrackQualityProbeNow(trackID int64) {
	a.ensureTrackQualityProbeWithDelay(trackID, 0)
}

func (a *app) ensureTrackQualityProbeWithDelay(trackID int64, delay time.Duration) {
	if trackID == 0 || (a.win == nil && a.probePost == nil) {
		return
	}
	if multiBridge.HasFullTrackQualityProbe(trackID) {
		return
	}
	if a.probingTracks == nil {
		a.probingTracks = make(map[int64]bool)
	}
	if a.probingTracks[trackID] {
		if delay == 0 && !a.probeImmediate && a.probeCancel != nil && a.probeTrackID == trackID {
			// Escalate delayed probe to immediate when menu opens.
			a.probeCancel()
			delete(a.probingTracks, trackID)
		} else {
			return
		}
	}
	if a.probeCancel != nil && a.probeTrackID != trackID {
		a.probeCancel()
		delete(a.probingTracks, a.probeTrackID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.probeSeq++
	seq := a.probeSeq
	a.probeCancel = cancel
	a.probeTrackID = trackID
	a.probeImmediate = delay == 0
	a.probingTracks[trackID] = true
	postFn := a.post
	if a.probePost != nil {
		postFn = a.probePost
	}
	go func(id int64, mySeq uint64, pCtx context.Context, d time.Duration) {
		if d > 0 {
			timer := time.NewTimer(d)
			select {
			case <-timer.C:
			case <-pCtx.Done():
				timer.Stop()
				return
			}
		}
		multiBridge.ProbeAllTrackQualitiesStream(pCtx, id, func() {
			postFn(func() {
				if a.probeSeq == mySeq {
					a.redraw()
				}
			})
		})
		postFn(func() {
			if a.probeSeq != mySeq {
				return
			}
			a.probeCancel = nil
			a.probeImmediate = false
			delete(a.probingTracks, id)
			a.redraw()
		})
	}(trackID, seq, ctx, delay)
}

// selectAggregatedQuality 锁定指定曲目使用聚合菜单选中的音源与音质档位并立即起播。
func (a *app) selectAggregatedQuality(tr netease.Track, opt multi.SourceQualityOption) {
	multiBridge.PinTrackSource(tr.ID, opt.SourceID, opt.Level)
	tier := normalizeQualityTier(opt.Level)
	qqLevel := "exhigh"
	if tier == "standard" {
		qqLevel = "standard"
	} else if (tier == "lossless" || tier == "hires" || tier == "jymaster") && qqSQEnabled() {
		qqLevel = player.QualitySQ
	}
	qqChanged := a.settings.QQQuality != qqLevel
	neChanged := a.settings.Quality != tier
	a.settings.Quality = tier
	if qqChanged {
		a.settings.QQQuality = qqLevel
		a.syncQQQuality()
	}
	if neChanged || qqChanged {
		a.changed()
	}

	badge := formatLevelBadge(opt.Level, opt.Format)
	a.suppressRouteToastID = tr.ID
	a.toast = fmt.Sprintf("已切换为「%s」(%s)", opt.SourceName, badge)
	if a.pl == nil {
		a.redraw()
		return
	}
	if a.pl.Cache != nil {
		a.pl.Cache.DropTrack(tr.ID)
	}
	a.redraw()

	if cur := a.pl.Current(); cur != nil && cur.ID == tr.ID {
		a.pl.Requality()
		return
	}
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

type searchSourceOption struct {
	value string
	label string
}

// searchSources 是搜索页默认提供的核心源选项，插件贡献的音源会在搜歌时动态追加。
var searchSources = []searchSourceOption{
	{multi.ModeAll, "聚合"},
	{multi.ModeNetease, "网易云"},
	{multi.ModeQQ, "QQ"},
}

func searchSourceShortLabel(id, name string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "kugou":
		return "酷狗"
	case "bodian":
		return "波点"
	case "bilibili":
		return "B站"
	}
	if n := strings.TrimSpace(name); n != "" {
		return n
	}
	return id
}

// activeSearchSources 返回当前搜索类型可用的音源标签页。
func (a *app) activeSearchSources(kind netease.SearchType) []searchSourceOption {
	out := append([]searchSourceOption(nil), searchSources...)
	if kind != netease.SearchSongs {
		return out
	}
	seen := map[string]bool{
		multi.ModeAll:     true,
		multi.ModeNetease: true,
		multi.ModeQQ:      true,
	}
	for _, sc := range a.pluginSourceCards() {
		id := strings.TrimSpace(sc.Source.ID)
		if id == "" || seen[id] {
			continue
		}
		if sc.PluginStatus != plugin.StatusEnabled && sc.PluginStatus != plugin.StatusLoaded {
			continue
		}
		seen[id] = true
		out = append(out, searchSourceOption{
			value: id,
			label: searchSourceShortLabel(id, sc.Source.Name),
		})
	}
	for _, src := range multiBridge.Sources() {
		id := string(src)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, searchSourceOption{
			value: id,
			label: searchSourceShortLabel(id, id),
		})
	}
	return out
}

// setSearchSource 应用搜索源的选择并存盘。
func (a *app) setSearchSource(value string) {
	if a.settings.SearchSource != value {
		a.dismissSuggestions()
		a.searches = map[route]*searchData{}
	}
	a.settings.SearchSource = value
	a.settings.save()
	multiBridge.SetSearchMode(value)
}
