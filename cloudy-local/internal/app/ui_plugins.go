package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/plugin"
)

var iconPlugins = strokeIcon(`<path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>`)

type sourceOverviewCard struct {
	sourceID string
	tag      string
	name     string
	desc     string
	status   string
	active   bool
	hasAuth  bool
	loggedIn bool
}

func (a *app) settingsPluginsPage(k *settingsKit) {
	c, ink := k.c, k.ink

	k.group("音源总览", func() {
		cards := a.buildSourceOverviewCards()
		words := "音源总览 QQ 音乐 本地音乐 登录 Cookie"
		for _, card := range cards {
			words += " " + card.tag + " " + card.name + " " + card.desc + " " + card.status
		}
		k.block(words, func() {
			ui.Column(c.Key("source-cards-wrap")).Gap(8).Children(func() {
				ui.Row(c.Key("source-cards")).Wrap().Gap(10).Padding(14, 16).Children(func() {
					for i, card := range cards {
						a.renderSourceOverviewCard(c.Key(i), ink, card)
					}
				})
				if a.pluginUI.authSourceID != "" {
					a.renderPluginAuthEditor(c, ink)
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
				if len(info.Manifest.ConfigSchema) > 0 {
					lbl := "配置"
					if a.pluginUI.expandedConfigID == info.Manifest.ID {
						lbl = "收起"
					}
					if b := k.button("plugin-cfg-"+info.Manifest.ID, lbl, iconSettings, false, false); b.Clicked() {
						if a.pluginUI.expandedConfigID == info.Manifest.ID {
							a.pluginUI.expandedConfigID = ""
						} else {
							a.pluginUI.expandedConfigID = info.Manifest.ID
						}
						a.redraw()
					}
				}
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

			if a.pluginUI.expandedConfigID == info.Manifest.ID && len(info.Manifest.ConfigSchema) > 0 {
				a.renderPluginConfigSchemaRows(k, info)
			}
		}
	})

	a.renderPluginRegistryGroup(k)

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
		k.row("沙盒与错误隔离", "支持 API v1.0 / v1.1；插件运行于独立 JS 沙盒，网络受域名白名单与 DNS SSRF 防护，仅连续致命崩溃/超时隔离，不误伤限流或会员业务态", func() {
			ui.Box(c.Key("plugin-api-pill")).Height(22).PaddingX(10).Radius(999).Center().Background(ink.hover).Border(0.5, ink.line).Children(func() {
				ui.Text(c, "API v"+plugin.CurrentAPIVersion).FontSize(11.5).FontWeight(600).TextColor(ink.muted)
			})
		})
	})
}

func (a *app) renderPluginConfigSchemaRows(k *settingsKit, info plugin.PluginInfo) {
	c, ink := k.c, k.ink
	pid := info.Manifest.ID
	for _, field := range info.Manifest.ConfigSchema {
		field := field
		switch field.Type {
		case "boolean":
			k.sub(field.Label, field.Description, true, func() {
				val := a.pluginConfigBool(pid, field)
				if settingSwitch(c.Key("cfg-"+pid+"-"+field.Key), &val).Label(field.Label).Changed() {
					a.savePluginConfigField(pid, field, val)
				}
			})
		case "select":
			k.sub(field.Label, field.Description, true, func() {
				labels := make([]string, len(field.Options))
				curVal := a.pluginConfigString(pid, field)
				chosen := curVal
				for i, opt := range field.Options {
					labels[i] = opt.Label
					if opt.Value == curVal {
						chosen = opt.Label
					}
				}
				if len(labels) > 0 {
					k.choose("cfg-"+pid+"-"+field.Key, field.Label, chosen, labels, func(i int) {
						a.savePluginConfigField(pid, field, field.Options[i].Value)
					})
				}
			})
		default:
			k.sub(field.Label, field.Description, true, func() {
				draft := a.pluginConfigDraftPtr(pid, field)
				ph := field.Placeholder
				if ph == "" {
					ph = "输入后点击保存"
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c.Key("cfg-"+pid+"-"+field.Key), draft).
						Placeholder(ph).
						Label(field.Label).FontSize(12.5).Width(180)
					if in.Submitted() {
						a.savePluginConfigField(pid, field, *draft)
					}
					if settingButton(c.Key("cfg-save-"+pid+"-"+field.Key), ink, "保存", nil, false, false).Clicked() {
						a.savePluginConfigField(pid, field, *draft)
					}
				})
			})
		}
	}
}

func (a *app) renderPluginAuthEditor(c *ui.Context, ink paneInk) {
	srcID := a.pluginUI.authSourceID
	ui.Row(c.Key("plugin-auth-editor")).Padding(10, 16, 14, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, strings.ToUpper(srcID)+" Cookie").FontSize(12.5).FontWeight(600).Shrink(0)
		in := ui.TextInput(c.Key("plugin-auth-cookie"), &a.pluginUI.authCookieDraft).
			Placeholder("粘贴该音源的完整 Cookie（使用本地加密凭据保存）…").
			Label(srcID + " Cookie").FontSize(12.5).Grow(1).MinWidth(0)
		if in.Submitted() {
			a.savePluginAuthCookie(srcID)
		}
		if settingButton(c.Key("plugin-auth-save"), ink, "保存凭据", nil, false, false).Clicked() {
			a.savePluginAuthCookie(srcID)
		}
		if settingButton(c.Key("plugin-auth-cancel"), ink, "取消", nil, false, false).Clicked() {
			a.pluginUI.authSourceID = ""
			a.pluginUI.authCookieDraft = ""
			a.redraw()
		}
	})
}

func (a *app) renderPluginRegistryGroup(k *settingsKit) {
	c, ink := k.c, k.ink
	k.group("插件市场与远程订阅", func() {
		k.row("添加插件源 (Registry JSON)", "支持托管于 Git/HTTPS 的标准插件清单索引 JSON，安装时自动校验 SHA-256", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("plugin-reg-url"), &a.pluginUI.registryURLDraft).
					Placeholder("https://.../registry.json").
					Label("远程插件源 URL").FontSize(12.5).Width(220)
				if in.Submitted() {
					a.addPluginRegistry()
				}
				if settingButton(c.Key("plugin-reg-add"), ink, "订阅", iconPlus, false, false).Clicked() {
					a.addPluginRegistry()
				}
				refLabel := "刷新"
				if a.pluginUI.registryBusy {
					refLabel = "刷新中…"
				}
				if settingButton(c.Key("plugin-reg-refresh"), ink, refLabel, iconReload, a.pluginUI.registryBusy || len(a.settings.PluginRegistries) == 0, false).Clicked() {
					a.refreshPluginRegistries()
				}
			})
		})

		installedVers := make(map[string]string)
		for _, info := range a.pluginInfos() {
			installedVers[info.Manifest.ID] = info.Manifest.Version
		}

		for _, regURL := range a.settings.PluginRegistries {
			regURL := regURL
			desc := regURL
			badge := "未拉取"
			isWarn := false
			if errMsg := a.pluginUI.registryErrors[regURL]; errMsg != "" {
				desc = regURL + "\n拉取失败：" + errMsg
				badge = "异常"
				isWarn = true
			} else if idx := a.pluginUI.registryIndices[regURL]; idx != nil {
				desc = fmt.Sprintf("%s（%d 个插件）", regURL, len(idx.Plugins))
				badge = "已同步"
			}
			k.rowOf(settingRow{
				label: "已订阅源",
				desc:  desc,
				badge: badge,
				warn:  isWarn,
				keep:  true,
			}, func() {
				if b := k.button("reg-del-"+regURL, "移除", nil, false, true); b.Clicked() {
					a.removePluginRegistry(regURL)
				}
			})

			if idx := a.pluginUI.registryIndices[regURL]; idx != nil {
				for _, ent := range idx.Plugins {
					ent := ent
					installedVer := installedVers[ent.ID]
					btnLabel := "安装"
					disabled := a.pluginUI.installingID != ""
					if a.pluginUI.installingID == ent.ID {
						btnLabel = "安装中…"
					} else if installedVer != "" && installedVer == ent.Version {
						btnLabel = "已安装"
						disabled = true
					} else if installedVer != "" {
						btnLabel = "更新"
					}
					entDesc := fmt.Sprintf("v%s", ent.Version)
					if ent.Author != "" {
						entDesc += " · " + ent.Author
					}
					if ent.Description != "" {
						entDesc += " · " + ent.Description
					}
					k.sub(ent.Name, entDesc, true, func() {
						if settingButton(c.Key("install-"+ent.ID), ink, btnLabel, iconDownload, disabled, false).Clicked() {
							a.installPluginFromRegistry(ent)
						}
					})
				}
			}
		}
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
			sourceID: "qq",
			tag:      "QQ MUSIC",
			name:     "QQ 音乐",
			desc:     "全类搜索 · 每日推荐 · 歌单与跨源匹配",
			status:   qqStatus,
			active:   qqActive,
		},
		{
			sourceID: "local",
			tag:      "LOCAL",
			name:     "本地音乐",
			desc:     "文件夹管理 · 导入索引 · 本地优先播放",
			status:   "独立本地库 / 无需登录",
			active:   len(a.settings.LocalFolders) > 0,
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
		hasAuth := a.plugins != nil && sc.Active && a.plugins.HasAuth(sc.Source.ID)
		loggedIn := false
		if hasAuth && a.pluginUI.authStatuses != nil {
			loggedIn = a.pluginUI.authStatuses[sc.Source.ID].LoggedIn
		}
		status := "就绪 / 按需激活"
		switch sc.PluginStatus {
		case plugin.StatusEnabled:
			if hasAuth && loggedIn {
				status = "已登录 Cookie / 扩展可用"
			} else if sc.Active {
				status = "已激活 / 公开插件接口"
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
			sourceID: sc.Source.ID,
			tag:      tag,
			name:     name,
			desc:     desc,
			status:   status,
			active:   sc.Active,
			hasAuth:  hasAuth,
			loggedIn: loggedIn,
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
		ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, card.status).FontSize(11).TextColor(ink.faint).SingleLine().Shrink(1).MinWidth(0)
			if card.hasAuth {
				actLabel := "Cookie"
				if card.loggedIn {
					actLabel = "退出"
				}
				b := ui.ButtonBase(c.Key("auth-"+card.sourceID)).Height(20).PaddingX(7).Radius(6).
					Background(ink.press).Label(card.sourceID + " " + actLabel).FocusRing(false)
				b.Children(func() {
					ui.Text(c, actLabel).FontSize(10.5).FontWeight(600).TextColor(ink.text).SingleLine()
				})
				if b.Clicked() {
					if card.loggedIn {
						a.logoutPluginAuth(card.sourceID)
					} else {
						a.pluginUI.authSourceID = card.sourceID
						a.pluginUI.authCookieDraft = ""
						a.redraw()
					}
				}
			}
		})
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
