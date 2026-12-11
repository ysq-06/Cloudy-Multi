package app

import (
	"context"
	"errors"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/player"
	"netease-music-mygo/internal/source/qq"
)

// 仅独立实验包打开入口，不给常规版本添加未经实播的档位。
var qqSQExperiment = "off"

func qqSQEnabled() bool { return qqSQExperiment == "on" }

type qqQualityOption struct{ level, label string }

func qqQualityOptions() []qqQualityOption {
	o := []qqQualityOption{{"standard", "标准（128k）"}, {"exhigh", "HQ 高品质（320k）"}}
	if qqSQEnabled() {
		o = append(o, qqQualityOption{player.QualitySQ, "SQ 无损（实验）"})
	}
	return o
}

func (a *app) qqChosenQuality() string {
	switch a.settings.QQQuality {
	case "standard":
		return "standard"
	case player.QualitySQ:
		if qqSQEnabled() {
			return player.QualitySQ
		}
	}
	return "exhigh"
}

func (a *app) tryQQSQ() {
	if !qqSQEnabled() {
		return
	}
	if a.pl == nil || a.pl.Current() == nil || !multiBridge.IsQQTrack(a.pl.Current().ID) {
		a.toast = sqQualityError(player.ErrSQNoTrack)
		return
	}
	a.toast = "正在验证当前 QQ 曲目的 SQ 音质…"
	a.pl.TrySQ(func(err error) {
		if err != nil {
			a.toast = sqQualityError(err)
			return
		}
		a.settings.QQQuality = player.QualitySQ
		a.syncQQQuality()
		a.changed()
		a.toast = "已切换为 SQ 无损 FLAC"
	})
}

func sqQualityError(err error) string {
	switch {
	case errors.Is(err, player.ErrSQNoTrack):
		return "请先播放一首 QQ 音乐曲目，再验证 SQ"
	case errors.Is(err, player.ErrSQStale), errors.Is(err, context.Canceled):
		return "SQ 验证已取消，原音质未改动"
	case errors.Is(err, netease.ErrNotSignedIn):
		return "未找到可用的 QQ 登录信息，请在设置中登录 QQ 音乐"
	case errors.Is(err, netease.ErrUnavailable), errors.Is(err, player.ErrSQUnavailable):
		return "QQ 未提供这首曲目的 SQ 播放地址，请检查曲目及账号权益"
	case errors.Is(err, qq.ErrSQFormat):
		return "QQ 返回的不是请求的 SQ FLAC 档，原音质未改动"
	case errors.Is(err, player.ErrSQInvalidAudio):
		return "返回的音频不是可解码的 FLAC，原音质未改动"
	case errors.Is(err, context.DeadlineExceeded):
		return "SQ 验证超时，原音质未改动"
	case errors.Is(err, qq.ErrSQNetwork), errors.Is(err, player.ErrSQNetwork):
		return "SQ 取流或网络请求失败，原音质未改动"
	default:
		return "暂无法确认 QQ 的 SQ 音质，原音质未改动"
	}
}
