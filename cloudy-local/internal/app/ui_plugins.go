package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/plugin"
)

var iconPlugins = strokeIcon(`<path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>`)

type sourceOverviewCard struct {
	tag    string
	name   string
	desc   string
	status string
	active bool
}

func (a *app) settingsPluginsPage(k *settingsKit) {
	c, ink := k.c, k.ink

	k.group("音源总览", func() {
		cards := a.buildSourceOverviewCards()
		words := "音源总览 QQ 音乐 本地音乐"
		for _, card := range cards {
			words += " " + card.tag + " " + card.name + " " + card.desc + " " + card.status
		}
		k.block(words, func() {
			ui.Row(c.Key("source-cards")).Wrap().Gap(10).Padding(14, 16).Children(func() {
				for i, card := range cards {
					a.renderSourceOverviewCard(c.Key(i), ink, card)
				}
			})
		})
	})

	k.group("已安装插件", func() {
		infos := a.pluginInfos()
		if len(infos) == 0 {
			k.stateRow("暂无已发现插件", "点击「重新扫描」释放官方多音源插件或加载本地插件目录中的扩展", func() {
				if settingButton(c.Key("plugin-empty-rescan"), ink, "重新扫描", iconReload, false, false).Clicked() {
					a.rescanPlugins()
				}
			})
			return
		}
		for _, info := range infos {
			info := info
			badge, isWarn := pluginStatusLabel(info.Status)
			desc := formatPluginSummary(info)
			if info.LastError != "" {
				desc = desc + "\n最近状态：" + info.LastError
			}
			k.rowOf(settingRow{
				label: info.Manifest.Name,
				desc:  desc,
				badge: badge,
				warn:  isWarn,
				keep:  true,
			}, func() {
				if b := k.button("plugin-reload-"+info.Manifest.ID, "重载", iconReload, false, false); b.Clicked() {
					a.reloadPlugin(info.Manifest.ID)
				}
				enabled := isPluginToggleOn(info, a.isPluginDisabled(info.Manifest.ID))
				if settingSwitch(c.Key("plugin-switch-"+info.Manifest.ID), &enabled).
					Label("启用 " + info.Manifest.Name).
					Disabled(info.Status == plugin.StatusIncompatible).
					Changed() {
					a.togglePlugin(info.Manifest.ID, enabled)
				}
			})
		}
	})

	k.group("插件目录与隔离", func() {
		dir := a.pluginsRootDir()
		if a.plugins != nil && a.plugins.PluginsDir() != "" {
			dir = a.plugins.PluginsDir()
		}
		k.row("本地插件目录", dir, func() {
			k.menu("plugins-dir", "本地插件目录", shortPath(dir), []string{"在资源管理器中打开", "重新扫描插件"}, func(i int) {
				if i == 0 {
					a.openPluginsDir()
				} else {
					a.rescanPlugins()
				}
			})
		})
		k.row("重新扫描插件目录", "发现新放入的本地插件或重新校验官方内置多音源插件", func() {
			if settingButton(c.Key("plugins-rescan"), ink, "重新扫描", iconReload, false, false).Clicked() {
				a.rescanPlugins()
			}
		})
		k.row("沙盒与错误隔离", "插件运行于独立 JS 沙盒，仅通过公开契约通信；网络请求受白名单与超时保护，连续异常 3 次将自动隔离", func() {
			ui.Box(c.Key("plugin-api-pill")).Height(22).PaddingX(10).Radius(999).Center().Background(ink.hover).Border(0.5, ink.line).Children(func() {
				ui.Text(c, "API v1.0").FontSize(11.5).FontWeight(600).TextColor(ink.muted)
			})
		})
	})
}

func (a *app) buildSourceOverviewCards() []sourceOverviewCard {
	qqStatus := "未登录 / 限流可用"
	qqActive := false
	a.refreshQQLogin()
	if a.qqLogin.uin != "" && !a.qqLogin.expired {
		qqStatus = "已登录 / 可搜可播"
		qqActive = true
	} else if a.qqLogin.expired {
		qqStatus = "登录已过期 / 需重登"
	}

	cards := []sourceOverviewCard{
		{
			tag:    "QQ MUSIC",
			name:   "QQ 音乐",
			desc:   "全类搜索 · 每日推荐 · 歌单与跨源匹配",
			status: qqStatus,
			active: qqActive,
		},
		{
			tag:    "LOCAL",
			name:   "本地音乐",
			desc:   "文件夹管理 · 导入索引 · 本地优先播放",
			status: "独立本地库 / 无需登录",
			active: len(a.settings.LocalFolders) > 0,
		},
	}

	for _, sc := range a.pluginSourceCards() {
		tag := strings.ToUpper(strings.TrimSpace(sc.Source.Label))
		if tag == "" {
			tag = strings.ToUpper(strings.TrimSpace(sc.Source.ID))
		}
		if tag == "" {
			tag = "PLUGIN"
		}
		name := strings.TrimSpace(sc.Source.Name)
		if name == "" {
			name = sc.PluginID
		}
		desc := strings.TrimSpace(sc.Source.Detail)
		if desc == "" {
			desc = "搜索 · 播放流解析 · 歌词与封面"
		}
		status := "就绪 / 按需激活"
		switch sc.PluginStatus {
		case plugin.StatusEnabled:
			if sc.Active {
				status = "已激活 / 官方扩展可用"
			} else {
				status = "已启用 / 公开插件接口"
			}
		case plugin.StatusDisabled:
			status = "已停用 / 可在下方重新开启"
		case plugin.StatusQuarantined:
			status = "已自动隔离 / 请检查日志"
		case plugin.StatusError:
			status = "加载异常 / 请查看错误"
		case plugin.StatusIncompatible:
			status = "宿主版本不兼容"
		}
		cards = append(cards, sourceOverviewCard{
			tag:    tag,
			name:   name,
			desc:   desc,
			status: status,
			active: sc.Active,
		})
	}
	return cards
}

func (a *app) renderSourceOverviewCard(c *ui.Context, ink paneInk, card sourceOverviewCard) {
	border := ink.line
	if card.active {
		border = a.pal.accent.Alpha(0.42)
	}
	ui.Column(c).MinWidth(168).MaxWidth(220).Grow(1).Padding(12, 14).Gap(6).Radius(12).
		Background(ink.hover).Border(0.75, border).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, card.tag).FontSize(10.5).FontWeight(700).TextColor(ink.muted).SingleLine()
			dotColor := ink.faint
			if card.active {
				dotColor = a.pal.accent
			}
			ui.Box(c).Size(7, 7).Radius(4).Background(dotColor).Shrink(0)
		})
		ui.Text(c, card.name).FontSize(15.5).FontWeight(700).SingleLine()
		ui.Text(c, card.desc).FontSize(12).TextColor(ink.muted).LineHeight(1.35)
		ui.Box(c).Height(2)
		ui.Text(c, card.status).FontSize(11).TextColor(ink.faint).SingleLine()
	})
}

func pluginStatusLabel(st plugin.PluginStatus) (string, bool) {
	switch st {
	case plugin.StatusEnabled:
		return "已启用", false
	case plugin.StatusLoaded:
		return "待激活", false
	case plugin.StatusDisabled:
		return "已停用", false
	case plugin.StatusQuarantined:
		return "已隔离", true
	case plugin.StatusIncompatible:
		return "不兼容", true
	case plugin.StatusError:
		return "异常", true
	default:
		return string(st), false
	}
}

func isPluginToggleOn(info plugin.PluginInfo, disabledSetting bool) bool {
	if disabledSetting {
		return false
	}
	switch info.Status {
	case plugin.StatusDisabled, plugin.StatusQuarantined, plugin.StatusError, plugin.StatusIncompatible:
		return false
	default:
		return true
	}
}

func formatPluginSummary(info plugin.PluginInfo) string {
	parts := []string{fmt.Sprintf("v%s", info.Manifest.Version)}
	if info.Manifest.Author != "" {
		parts = append(parts, info.Manifest.Author)
	}
	if len(info.Sources) > 0 {
		names := make([]string, 0, len(info.Sources))
		for _, s := range info.Sources {
			if s.Name != "" {
				names = append(names, s.Name)
			} else if s.ID != "" {
				names = append(names, s.ID)
			}
		}
		if len(names) > 0 {
			parts = append(parts, "扩展音源："+strings.Join(names, "、"))
		}
	}
	if info.Manifest.Description != "" {
		parts = append(parts, info.Manifest.Description)
	}
	return strings.Join(parts, " · ")
}
