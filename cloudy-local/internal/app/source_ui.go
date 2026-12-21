package app

import (
	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/music"
)

func sourceName(id string) string {
	if id == aggSourceID {
		return "本地聚合歌单"
	}
	if src, err := sources.Of(music.Ref{Source: id}); err == nil && src.Info().Name != "" {
		return src.Info().Name
	}
	return music.SourceLabel(id)
}

func installedSource(id string) bool {
	_, err := sources.Of(music.Ref{Source: id})
	return err == nil
}

func qqFallbackSource(id string) music.Source {
	if id == "qq" && nativeQQRef != nil {
		return nativeQQRef()
	}
	return nil
}

func (a *app) missingPage(r route) string {
	if a.plugins.installed == nil {
		return ""
	}
	ext := accountExtensions()
	var action string
	var ok bool
	switch r.page {
	case pageSearch:
		if r.searchSource() == searchSourceAll {
			action, ok = "搜索", len(searchableSources()) > 0
			break
		}
		target := r.searchSource()
		src, err := sources.Of(music.Ref{Source: target})
		nat := qqFallbackSource(target)
		action, ok = "搜索", (err == nil && src.Can("search")) || (nat != nil && nat.Can("search"))
	case pageFM:
		// QQ's "猜你喜欢" is an independent radio source. It does not
		// implement the NetEase account Radio extension, so checking only
		// ext.Radio would incorrectly mark the page unavailable.
		action, ok = "收听私人 FM", ext.Radio != nil || a.qqLoggedInState()
	case pageCharts:
		action, ok = "查看排行榜", publicSource("charts") != ""
	case pageDaily, pageHistoryDaily, pageStyle:
		action, ok = "查看推荐", ext.Discover != nil
	case pageCloud:
		action, ok = "查看云盘", ext.Cloud != nil
	case pagePodcasts:
		action, ok = "收听播客", publicSource("podcasts") != ""
	case pagePlaylist, pageArtist, pageAlbum, pageUser, pagePodcast:
		if r.page == pagePlaylist && isAggRef(r.ref) {
			return ""
		}
		src, err := sources.Of(r.ref)
		nat := qqFallbackSource(r.ref.Source)
		if err != nil {
			if nat == nil {
				return "此内容来自" + sourceName(r.ref.Source) + "，它的插件还没有安装"
			}
			src = nat
		}
		hasCap := func(cap string) bool {
			return src.Can(cap) || (nat != nil && nat.Can(cap))
		}
		switch r.page {
		case pagePlaylist:
			action, ok = "查看歌单", hasCap("playlist")
		case pageArtist:
			action, ok = "查看歌手", hasCap("artist")
		case pageAlbum:
			action, ok = "查看专辑", hasCap("album")
		case pagePodcast:
			action, ok = "收听播客", src.Can("show") || sourceExtensions(r.ref).Podcasts != nil
		case pageUser:
			action, ok = "查看主页", sourceExtensions(r.ref).Social != nil
		}
	default:
		return ""
	}
	if ok {
		return ""
	}
	return "还没有可用音源，装一个插件才能" + action
}

func (a *app) addSourceButton(c *ui.Context) {
	if ui.Button(c, "添加音源").Clicked() {
		a.npComments, a.more.social.out = false, false
		a.open(route{page: pageHome})
	}
}

func accountSourceName() string {
	if !installedSource(accountSource) {
		return "音源"
	}
	return sourceName(accountSource)
}

// Public pages prefer the account source. Personal requests never fall back.
func publicSource(kind string) string {
	supports := func(s music.Source) bool {
		if kind == "search" {
			return s.Can("search")
		}
		e := s.Ext()
		return e != nil && (kind == "charts" && e.Discover != nil || kind == "podcasts" && e.Podcasts != nil)
	}
	if s, err := sources.Of(accountRef("")); err == nil && supports(s) {
		return accountSource
	}
	for _, s := range sources.All() {
		if supports(s) {
			return s.Info().ID
		}
	}
	return ""
}

func (a *app) sideAvailable(id string) bool {
	switch id {
	case "home", "local", "downloads", "recent":
		return true
	case "charts", "podcasts":
		return publicSource(id) != ""
	case "fm": // plays signed out too, as in 1.x
		return accountExtensions().Radio != nil || a.qqLoggedInState()
	case "qq":
		return a.qqSideAvailable()
	}
	if a.profile == nil {
		return false
	}
	src, err := sources.Of(accountRef(""))
	if err != nil {
		return false
	}
	switch id {
	case "cloud":
		return accountExtensions().Cloud != nil
	case "mine", "saved":
		return accountExtensions().Library != nil
	case "albums":
		return src.Can("savedAlbums")
	}
	return false
}
