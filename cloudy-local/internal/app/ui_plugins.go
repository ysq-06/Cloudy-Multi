package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/qq"
)

var iconPlugins = strokeIcon(`<path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/>`)

type sourceOverviewCard struct {
	sourceID   string
	tag        string
	name       string
	desc       string
	status     string
	active     bool
	hasAuth    bool
	loggedIn   bool
	supportsQR bool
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
				permLbl := "权限"
				if a.pluginUI.expandedPermsID == info.Manifest.ID {
					permLbl = "收起权限"
				}
				if b := k.button("plugin-perm-"+info.Manifest.ID, permLbl, nil, false, false); b.Clicked() {
					if a.pluginUI.expandedPermsID == info.Manifest.ID {
						a.pluginUI.expandedPermsID = ""
					} else {
						a.pluginUI.expandedPermsID = info.Manifest.ID
					}
					a.redraw()
				}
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

			if a.pluginUI.expandedPermsID == info.Manifest.ID {
				a.renderPluginPermissionsRows(k, info)
			}

			if a.pluginUI.expandedConfigID == info.Manifest.ID && len(info.Manifest.ConfigSchema) > 0 {
				a.renderPluginConfigSchemaRows(k, info)
			}
		}
	})

	a.renderPluginRegistryGroup(k)

	if a.plugins != nil {
		if cmds := a.plugins.Commands(); len(cmds) > 0 {
			k.group("扩展命令", func() {
				for _, cmd := range cmds {
					fullID, title, desc, pid := cmd.FullID, cmd.Title, cmd.Description, cmd.PluginID
					if strings.TrimSpace(desc) == "" {
						desc = "来自插件 " + pid
					}
					k.rowOf(settingRow{
						label: title,
						desc:  desc,
						badge: pid,
						keep:  true,
					}, func() {
						if k.button("plugin-cmd-"+fullID, "运行", iconPlay, false, false).Clicked() {
							mgr := a.plugins
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
								defer cancel()
								if err := mgr.RunCommand(ctx, fullID); err != nil {
									a.post(func() {
										a.toast = fmt.Sprintf("命令「%s」执行失败：%v", title, err)
									})
								}
							}()
						}
					})
				}
			})
		}
	}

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
		k.row("解耦内置网易云音乐", "关闭随程序内置的网易云音乐源，将 Cloudy 作为纯本地播放器或完全交由第三方插件（如 plugin.json 网易云插件）提供", func() {
			decouple := a.settings.DecoupleBuiltinNetease
			if settingSwitch(c.Key("decouple-builtin-netease"), &decouple).
				Label("解耦内置网易云音乐").
				Changed() {
				a.setDecoupleBuiltinNetease(decouple)
			}
		})
		k.row("沙盒与错误隔离", "支持 API v1.0 / v1.1 / v1.2 与 plugin.json；插件运行于独立 JS 沙盒，网络受域名白名单与 DNS SSRF 防护，仅连续致命崩溃/超时隔离，不误伤限流或会员业务态", func() {
			ui.Box(c.Key("plugin-api-pill")).Height(22).PaddingX(10).Radius(999).Center().Background(ink.hover).Border(0.5, ink.line).Children(func() {
				ui.Text(c, "API v"+plugin.CurrentAPIVersion).FontSize(11.5).FontWeight(600).TextColor(ink.muted)
			})
		})
	})
}

func pluginProvenanceSummary(info plugin.PluginInfo) (label, desc string) {
	p := info.Provenance
	switch p.Basis {
	case plugin.ProvenanceBasisBundled:
		return "随安装包内置（宿主确认）", "由当前应用程序安装包自带并列入宿主内置清单（不依赖 manifest.kind 字段声明；仍受沙盒约束）"
	case plugin.ProvenanceBasisRegistryRecord:
		desc = "依据宿主在安装时记录的注册表数据（不信任包内自述文件）：" + p.RegistryURL
		if p.SHA256 != "" {
			short := p.SHA256
			if len(short) > 16 {
				short = short[:16] + "…"
			}
			desc += "\nSHA-256：" + short + "（仅证明安装包字节与索引记录一致，不构成安全或无害证明）"
		}
		if p.SignatureStatus == plugin.SignatureVerified && p.SignerID != "" {
			desc += "\n发布者公钥验签通过（" + p.SignerID + "；仅证明发布者身份与包完整性，插件仍运行于沙盒中）"
			return "远程插件源记录（已通过宿主公钥验签）", desc
		}
		if p.UnverifiedSignature != "" {
			sigPreview := p.UnverifiedSignature
			if len(sigPreview) > 24 {
				sigPreview = sigPreview[:24] + "…"
			}
			desc += "\n未验证签名数据（仅供展示，当前未通过或未配置对应公钥验签）：" + sigPreview
		}
		return "远程插件源记录（未验签）", desc
	default:
		desc = "按安装目录位置推断来源：" + info.Dir + "（缺乏可信安装记录；请勿仅凭 manifest.kind 判断是否为官方插件）"
		if strings.EqualFold(strings.TrimSpace(info.Manifest.Kind), "official") {
			desc += "\n提示：该插件包自称 kind=official，但不在宿主内置清单中，请谨慎确认实际文件来源。"
		}
		return "安装路径推断（本地/未知来源）", desc
	}
}

func pluginRiskLabel(risk plugin.PermissionRisk) string {
	switch risk {
	case plugin.RiskHigh:
		return "高风险"
	case plugin.RiskMedium:
		return "中风险"
	default:
		return "低风险"
	}
}

func (a *app) renderPluginPermissionsRows(k *settingsKit, info plugin.PluginInfo) {
	c, ink := k.c, k.ink
	pid := info.Manifest.ID
	originLabel, originDesc := pluginProvenanceSummary(info)
	k.sub("来源与溯源", originDesc, true, func() {
		ui.Text(c.Key("perm-origin-"+pid), originLabel).FontSize(12).TextColor(ink.muted)
	})

	perms := plugin.ManifestPermissions(info.Manifest)
	if len(perms) == 0 {
		k.sub("声明权限", "该插件未申请任何受控权限", true, func() {
			ui.Text(c.Key("perm-none-"+pid), "仅最小运行环境").FontSize(12).TextColor(ink.faint)
		})
	} else {
		for _, perm := range perms {
			perm := perm
			desc := perm.ID + "（API v" + perm.Since + "+）· " + perm.Description
			k.sub(perm.Title, desc, true, func() {
				color := ink.muted
				if perm.Risk == plugin.RiskHigh {
					color = dangerColor
				}
				ui.Text(c.Key("perm-risk-"+pid+"-"+perm.ID), pluginRiskLabel(perm.Risk)).FontSize(12).FontWeight(600).TextColor(color)
			})
		}
	}

	if len(info.Manifest.AllowedHosts) > 0 {
		hostsText := strings.Join(info.Manifest.AllowedHosts, ", ")
		k.sub("网络域名白名单", hostsText, true, func() {
			ui.Text(c.Key("perm-hosts-"+pid), fmt.Sprintf("%d 项规则", len(info.Manifest.AllowedHosts))).FontSize(12).TextColor(ink.muted)
		})
	}

	k.sub("权限控制范围", "权限随插件整体启用生效，当前暂不支持逐项单独撤销；如需收回任意权限请直接停用该插件", true, func() {
		ui.Text(c.Key("perm-scope-"+pid), "整体授权").FontSize(12).TextColor(ink.faint)
	})

	k.sub("本地存储与加密凭据", "清空该插件保存的 KV 数据、隔离凭据与内存缓存，不影响宿主及其他插件", true, func() {
		k.confirm("plugin-clear-data-"+pid, "清除数据", false, func() {
			a.clearPluginData(pid)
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
		k.row("从 GitHub 仓库安装", "输入 owner/repo 拉取最新 Release 压缩包，并自动使用宿主公钥校验 cloudy.sig", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("plugin-gh-repo"), &a.pluginUI.githubRepoDraft).
					Placeholder("例如 nya-owo/cloudy-netease").
					Label("GitHub 仓库").FontSize(12.5).Width(220)
				if in.Submitted() {
					a.installPluginFromGitHub(a.pluginUI.githubRepoDraft)
				}
				ghLabel := "安装"
				if a.pluginUI.githubInstallBusy {
					ghLabel = "安装中…"
				}
				if settingButton(c.Key("plugin-gh-install"), ink, ghLabel, iconDownload, a.pluginUI.githubInstallBusy, false).Clicked() {
					a.installPluginFromGitHub(a.pluginUI.githubRepoDraft)
				}
			})
		})
		k.row("添加插件源 (Registry JSON)", "支持标准插件清单 JSON 与 cloudy-plugins 无版本号数组索引，安装时校验 SHA-256 及 Ed25519 签名", func() {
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
					if ent.Revoked {
						btnLabel = "已撤销"
						disabled = true
					} else if a.pluginUI.installingID == ent.ID {
						btnLabel = "安装中…"
					} else if installedVer != "" && installedVer == ent.Version {
						btnLabel = "已安装"
						disabled = true
					} else if installedVer != "" {
						btnLabel = "更新"
					}
					entDesc := "最新版本"
					if strings.TrimSpace(ent.Version) != "" {
						entDesc = "v" + ent.Version
					}
					if repo := strings.TrimSpace(ent.Repo); repo != "" {
						entDesc += " · " + repo
					}
					if ent.Author != "" {
						entDesc += " · " + ent.Author
					}
					if len(ent.Permissions) > 0 {
						entDesc += fmt.Sprintf(" · 申请 %d 项权限 (%s)", len(ent.Permissions), strings.Join(ent.Permissions, ", "))
					}
					if strings.TrimSpace(ent.UnverifiedSignature) != "" {
						entDesc += " · 含未验证签名数据（当前未验签）"
					}
					if ent.Revoked {
						reason := strings.TrimSpace(ent.RevokedReason)
						if reason == "" {
							reason = "已被插件源撤销"
						}
						entDesc += "\n警告：" + reason
					} else if ent.Deprecated {
						reason := strings.TrimSpace(ent.DeprecatedReason)
						if reason == "" {
							reason = "作者已标记弃用"
						}
						entDesc += "\n提示：" + reason
					}
					if ent.Description != "" {
						entDesc += "\n" + ent.Description
					}
					k.sub(ent.Name, entDesc, true, func() {
						if settingButton(c.Key("install-"+ent.ID), ink, btnLabel, iconDownload, disabled, false).Clicked() {
							a.installPluginFromRegistry(regURL, ent)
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
			sourceID:   "qq",
			tag:        "QQ MUSIC",
			name:       "QQ 音乐",
			desc:       "全类搜索 · 每日推荐 · 歌单与跨源匹配",
			status:     qqStatus,
			active:     qqActive,
			hasAuth:    true,
			loggedIn:   qqActive,
			supportsQR: true,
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
		hasAuth := a.plugins != nil && sc.PluginStatus == plugin.StatusEnabled && a.plugins.HasAuth(sc.Source.ID)
		loggedIn := false
		supportsQR := false
		accountName := ""
		if hasAuth && a.pluginUI.authStatuses != nil {
			st := a.pluginUI.authStatuses[sc.Source.ID]
			loggedIn = st.LoggedIn
			supportsQR = st.SupportsQR
			accountName = strings.TrimSpace(st.AccountName)
		}
		status := "就绪 / 按需激活"
		switch sc.PluginStatus {
		case plugin.StatusEnabled:
			if hasAuth && loggedIn && sc.Active {
				if accountName != "" {
					status = "已登录 · " + accountName
				} else {
					status = "已登录 / 凭据有效"
				}
			} else if sc.Active {
				status = "已激活 / 已加入音源管理"
			} else if hasAuth && !loggedIn {
				status = "未登录 / 登录后可启用"
			} else {
				status = "已启用插件 / 未启用该音源"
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
			sourceID:   sc.Source.ID,
			tag:        tag,
			name:       name,
			desc:       desc,
			status:     status,
			active:     sc.Active,
			hasAuth:    hasAuth,
			loggedIn:   loggedIn,
			supportsQR: supportsQR,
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
				actLabel := "登录"
				if card.supportsQR {
					actLabel = "扫码登录"
				}
				if card.loggedIn {
					actLabel = "退出"
				}
				b := ui.ButtonBase(c.Key("auth-" + card.sourceID)).Height(20).PaddingX(7).Radius(6).
					Background(ink.press).Label(card.sourceID + " " + actLabel).FocusRing(false)
				b.Children(func() {
					ui.Text(c, actLabel).FontSize(10.5).FontWeight(600).TextColor(ink.text).SingleLine()
				})
				if b.Clicked() {
					if card.sourceID == "qq" {
						if card.loggedIn {
							a.signOutQQ()
						} else {
							a.openQQQRLogin(qq.QRChannelQQ)
						}
					} else if card.loggedIn {
						a.logoutPluginAuth(card.sourceID)
					} else {
						a.openPluginLogin(card.sourceID, card.name)
					}
				}
			}
		})
	})
}

// pluginQRDialog renders the unified QR/Cookie login modal for plugin-contributed music sources.
func (a *app) pluginQRDialog(c *ui.Context) {
	p := a.pal
	q := &a.pluginUI.qr
	a.dialog(c, "plugin-login", 0.35, &q.open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		panel.Width(340).Padding(28, 28, 26, 28).Gap(6).AlignItems(ui.Center)
		if q.cookieMode && !q.finished {
			panel.AlignItems(ui.Stretch)
			ui.Text(c, q.sourceName+" Cookie 登录").FontSize(20).FontWeight(700).TextAlign(ui.Center)
			ui.Text(c, "从官方网页或客户端抓取完整 Cookie 粘贴到下方，Cloudy 将使用本机系统加密凭据保存").
				FontSize(12.5).TextColor(p.muted).LineHeight(1.45).TextAlign(ui.Center).Margin(0, 0, 12, 0)
			in := ui.TextInput(c.Key("plugin-qr-cookie"), &q.cookieDraft).Placeholder("粘贴完整 Cookie…").Label("插件 Cookie").
				Password().FontSize(13).AutoFocus().Disabled(q.cookieBusy)
			if in.Submitted() {
				a.submitPluginQRCookie()
			}
			if q.cookieErr != "" {
				ui.Text(c, q.cookieErr).FontSize(12).TextColor(dangerColor).LineHeight(1.4).Margin(4, 0, 0, 0)
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Margin(16, 0, 0, 0).Children(func() {
				if textLink(c.Key("plugin-to-qr"), "返回扫码登录", p.muted).Clicked() {
					q.cookieMode, q.cookieErr = false, ""
					if q.code == nil && q.ticket == "" {
						a.openPluginLogin(q.sourceID, q.sourceName)
					}
				}
				ui.Box(c).Grow(1)
				label := "登录"
				if q.cookieBusy {
					label = "正在保存…"
				}
				if primaryButton(c.Key("plugin-cookie-ok"), label, nil, p, q.cookieBusy || strings.TrimSpace(q.cookieDraft) == "").Clicked() {
					a.submitPluginQRCookie()
				}
			})
			return
		}

		title := q.sourceName + " 扫码登录"
		sub := "请使用对应手机 App 扫一扫登录"
		switch {
		case q.finished:
			title = "登录成功"
			if q.scanner != "" {
				sub = "欢迎回来，" + q.scanner
			} else {
				sub = "已完成 " + q.sourceName + " 授权"
			}
		case q.err != "":
			sub = q.err
		case q.status == "scanned":
			title = "扫描成功"
			sub = "请在手机上确认登录"
		case q.status == "expired":
			sub = "二维码已失效，请刷新"
		}
		ui.Text(c, title).FontSize(20).FontWeight(700)
		ui.Text(c, sub).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).Margin(0, 0, 14, 0)

		ui.Box(c).Size(212, 212).Radius(14).Background(ui.RGB(255, 255, 255)).Border(1, p.hairline).Children(func() {
			if q.code != nil {
				code := q.code
				opacity := float32(1)
				if q.status == "scanned" || q.status == "expired" || q.finished || q.err != "" {
					opacity = 0.12
				}
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Opacity(opacity).
					Draw(func(pt *ui.Painter, r ui.Rect) { drawQR(pt, r, code, 14) })
			} else if q.err == "" {
				s := shimmer{base: ui.RGBA(0, 0, 0, 0.08), sheen: ui.RGBA(0, 0, 0, 0.03)}.in(c)
				qrSkeleton(c, s, 14).Absolute().Top(0).Left(0).Right(0).Bottom(0)
			}
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Children(func() {
				switch {
				case q.finished || q.status == "scanned":
					if q.avatar != "" {
						if bmp := bitmap(a.art.get(netease.Sized(q.avatar, 160), false)); bmp != nil {
							pic := ui.Box(c).Size(72, 72).Radius(36).Shadow(0, 6, 16, -4, ui.RGBA(0, 0, 0, 0.3))
							in := artIn(pic, bmp)
							pic.Children(func() { artImage(c, bmp, 36, in) })
						}
					}
					if q.scanner != "" {
						ui.Text(c, q.scanner).FontSize(14).FontWeight(600).TextColor(ui.Hex("#1d1d1f"))
					}
				case q.status == "expired" || q.err != "":
					if pillButton(c.Key("plugin-qr-refresh"), iconRefresh, "刷新二维码", p.accent, p.onAccent).Clicked() {
						a.openPluginLogin(q.sourceID, q.sourceName)
					}
				}
			})
		})
		ui.Text(c, "登录凭据仅保存在本机系统加密凭据中").FontSize(11.5).TextColor(p.faint).Margin(16, 0, 0, 0)
		if !q.finished && textLink(c.Key("plugin-to-cookie"), "没有手机 App？使用 Cookie 登录", p.muted).Clicked() {
			q.cookieMode, q.cookieErr = true, ""
		}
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
