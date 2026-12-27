package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/sourceplugin"
)

// The settings' 插件 page lists the plugins installed, each opening its
// own settings, and a row that adds one. Whatever adds a
// plugin, this page or a cloudy:// link, ends in one dialog over the app
// that says what it is and asks before it goes in.

var iconPuzzle = strokeIcon(`<path d="M9 4.5a2 2 0 0 1 4 0V6h3.5a1.5 1.5 0 0 1 1.5 1.5V11h-1.5a2 2 0 0 0 0 4H18v3.5a1.5 1.5 0 0 1-1.5 1.5H13v-1.5a2 2 0 0 0-4 0V20H5.5A1.5 1.5 0 0 1 4 18.5V15h1.5a2 2 0 0 0 0-4H4V7.5A1.5 1.5 0 0 1 5.5 6H9z"/>`)

// pluginActionResult keeps the last message returned by a plugin action button.
type pluginActionResult struct {
	text string
	err  bool
}

// pluginView is what the plugin dialogs show between frames.
type pluginView struct {
	removing, clearLogin bool
	removeTarget         *plugin.Plugin
	detail               string // the plugin whose page is open
	scroll               ui.ScrollState
	drafts               map[string]string // plugin settings being typed
	showSecret           map[string]bool   // password settings revealed temporarily
	adding               bool              // the dialog that adds a plugin is open
	repo                 string            // what is typed into it
	asked                bool              // it asked for something that hasn't answered yet
	confirm              bool              // the dialog that asks before installing is open
	// shown is the proposal the install dialog shows, kept while it fades
	// out after it was answered.
	shown *plugin.Pending
	said  error // the last error told, so it is told once
	// offer is the dialog that offers 1.x's listener the NetEase plugin;
	// oneClick, that the plugin fetched is to install without asking
	// again, as one click asked for it.
	offer, oneClick bool
	accounts        map[string]*pluginAccount // by plugin, who is signed in
	login           pluginLogin
	acting          map[string]bool               // the actions under way, by their rows' keys
	actionResults   map[string]pluginActionResult // last result text of each action button
}

// pluginServiceNames say what each of the host's services lets a plugin do.
var pluginServiceNames = map[string]string{
	"secrets":     "在系统钥匙串里保存登录信息",
	"files":       "读取你选给它的文件",
	"playerState": "读取正在播放的歌和进度",
	"emit":        "向 Cloudy 发送通知",
	"audioClip":   "使用听歌识曲录下的片段",
}

func (a *app) settingsPluginsPage(k *settingsKit) {
	m := &a.plugins
	if !k.searching && m.installed[a.pluginUI.detail] != nil {
		a.pluginDetails(k, a.pluginUI.detail)
		return
	}
	list := a.pluginList()
	k.group("", func() { // the page is named 插件 already
		for _, p := range list {
			a.pluginRow(k, p)
		}
		if m.installed == nil && m.busy {
			k.stateRow("插件", "正在加载…", func() {})
		}
		k.addRow("add-plugin", "添加插件…", func() {
			a.pluginUI.adding, a.pluginUI.asked = true, false
		})
	})
	if k.searching { // what plugins keep on their own pages is found too
		for _, item := range list {
			if p := m.installed[item.Info.ID]; p != nil && pluginActive(p) {
				a.pluginSettingGroup(k, p, item.Info.Name, ownPageSetting)
			}
		}
	}
	a.settingsV12PluginsGroups(k)
}

func (a *app) settingsV12PluginsGroups(k *settingsKit) {
	c := k.c
	if a.v12Plugins == nil {
		return
	}
	infos := a.v12Plugins.List()
	k.group("扩展插件（API v1.2 · 多音源）", func() {
		k.row("插件目录", a.v12PluginsDir(), func() {
			if k.button("v12-open-dir", "打开目录", nil, false, false).Clicked() {
				mygo.Shell.ShowItemInFolder(a.v12PluginsDir())
			}
			if k.button("v12-rescan", "重新扫描", nil, false, false).Clicked() {
				go func() {
					_ = a.v12Plugins.ScanAndLoad()
					a.post(a.redraw)
				}()
			}
		})
		for _, info := range infos {
			info := info
			id := info.Manifest.ID
			desc, warn := v12StatusSummary(info)
			on := !a.isV12PluginDisabled(id) && info.Status != "incompatible" && info.Status != "quarantined" && info.Status != "disabled" && info.Status != "error"
			if a.isV12PluginBusy(id) {
				on = !a.isV12PluginDisabled(id)
			}
			name := info.Manifest.Name
			if name == "" {
				name = id
			}
			k.rowOf(settingRow{
				label: name,
				desc:  desc,
				badge: v12ProvenanceBadge(info),
				warn:  warn,
			}, func() {
				ui.Text(c, v12ShortStatus(info)).FontSize(12.5).TextColor(k.ink.muted).SingleLine().Shrink(0).Margin(0, 6, 0, 0)
				if k.button("v12-clear-"+id, "清除数据", nil, false, false).Clicked() {
					a.clearV12PluginData(id)
				}
				if k.button("v12-reload-"+id, "重载", nil, a.isV12PluginBusy(id), false).Clicked() {
					a.reloadV12Plugin(id)
				}
				if settingSwitch(c.Key("v12-switch-"+id), &on).
					Label("启用 " + name).
					Disabled(info.Status == "incompatible" || a.isV12PluginBusy(id)).
					Changed() {
					a.toggleV12Plugin(id, on)
				}
			})
			for _, field := range info.Manifest.ConfigSchema {
				field := field
				fLabel := field.Label
				if fLabel == "" {
					fLabel = field.Key
				}
				k.sub(fLabel, field.Description, on, func() {
					switch field.Type {
					case "boolean":
						if authID := pluginFieldAuthSourceID(field.Key); authID != "" && a.v12Plugins.HasAuth(authID) {
							a.refreshPluginAuthStatus(authID)
							st := a.sourcesUI.authCache[authID]
							srcTitle := strings.TrimPrefix(fLabel, "启用")
							if srcTitle == "" {
								srcTitle = authID
							}
							if st.loggedIn {
								if st.avatarURL != "" {
									a.avatar(c, st.avatarURL, 22, k.ink.press)
								}
								lbl := "已登录"
								if st.accountName != "" {
									lbl = "已登录：" + st.accountName
								}
								ui.Text(c, lbl).FontSize(12).TextColor(k.ink.muted).SingleLine().Shrink(0).Margin(0, 4, 0, 0)
								if k.button("v12-auth-out-"+id+"-"+authID, "退出", nil, false, true).Clicked() {
									a.logoutPluginAuth(authID)
								}
							}
							qrLbl := "扫码登录"
							if st.loggedIn {
								qrLbl = "重扫"
							}
							if k.button("v12-auth-qr-"+id+"-"+authID, qrLbl, nil, false, false).Clicked() {
								a.openPluginQRLogin(authID, srcTitle)
							}
						}
						val := a.v12PluginConfigBool(id, field)
						if settingSwitch(c.Key("v12-cfg-"+id+"-"+field.Key), &val).Label(fLabel).Changed() {
							a.setV12PluginConfig(id, field.Key, val)
						}
					case "select":
						if len(field.Options) == 0 {
							return
						}
						curVal := a.v12PluginConfigString(id, field)
						labels := make([]string, len(field.Options))
						chosen := field.Options[0].Label
						for idx, opt := range field.Options {
							labels[idx] = opt.Label
							if opt.Value == curVal {
								chosen = opt.Label
							}
						}
						k.choose("v12-cfg-"+id+"-"+field.Key, fLabel, chosen, labels, func(idx int) {
							a.setV12PluginConfig(id, field.Key, field.Options[idx].Value)
						})
					default:
						draftKey := id + ":" + field.Key
						if a.v12UI.fieldDrafts == nil {
							a.v12UI.fieldDrafts = make(map[string]string)
						}
						draft, ok := a.v12UI.fieldDrafts[draftKey]
						if !ok {
							draft = a.v12PluginConfigString(id, field)
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							in := ui.TextInput(c.Key("v12-cfg-in-"+draftKey), &draft).
								Placeholder(field.Placeholder).Label(fLabel).FontSize(12.5).Width(180)
							if field.Type == "secret" {
								in.Password()
							}
							a.v12UI.fieldDrafts[draftKey] = draft
							if in.Submitted() {
								a.setV12PluginConfig(id, field.Key, draft)
							}
							if k.button("v12-cfg-save-"+draftKey, "保存", nil, false, false).Clicked() {
								a.setV12PluginConfig(id, field.Key, draft)
							}
						})
					}
				})
			}
		}
	})
	_ = music.NetEase
	cmds := a.v12Plugins.Commands()
	for _, info := range infos {
		if info.Manifest.ID == wallpaperPluginID {
			cmds = a.wallpaperControls(k, cmds, a.runV12PluginCommand)
			break
		}
	}
	if len(cmds) > 0 {
		k.group("扩展命令（插件注册）", func() {
			for _, cmd := range cmds {
				cmd := cmd
				title := cmd.Title
				if title == "" {
					title = cmd.ID
				}
				k.row(title, cmd.Description, func() {
					if k.button("v12-cmd-"+cmd.FullID, "执行", nil, false, false).Clicked() {
						a.runV12PluginCommand(cmd.FullID, title)
					}
				})
			}
		})
	}
	k.group("插件市场与远程订阅", func() {
		k.rowOf(settingRow{label: "添加远程插件源（Registry JSON）", desc: "支持订阅远程 JSON 索引，列出并校验安全安装第三方扩展插件；名称留空将自动识别", keep: true}, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("v12-reg-name"), &a.v12UI.regNameDraft).
					Placeholder("名称（可选）").Label("插件源名称").FontSize(12.5).Width(106)
				in := ui.TextInput(c.Key("v12-reg-url"), &a.v12UI.regURLDraft).
					Placeholder("https://.../registry.json").Label("插件源地址").FontSize(12.5).Width(180)
				if in.Submitted() {
					a.addV12Registry(a.v12UI.regURLDraft)
				}
				if k.button("v12-reg-add", "订阅", nil, a.v12UI.regFetching, false).Clicked() {
					a.addV12Registry(a.v12UI.regURLDraft)
				}
				lbl := "刷新列表"
				if a.v12UI.regFetching {
					lbl = "拉取中…"
				}
				if k.button("v12-reg-refresh", lbl, nil, a.v12UI.regFetching || len(a.effectiveV12Registries()) == 0, false).Clicked() {
					a.refreshV12Registries()
				}
			})
		})
		if a.v12UI.regErr != "" {
			k.rowOf(settingRow{label: "订阅提示", desc: a.v12UI.regErr, keep: true, warn: true}, func() {})
		}
		for _, regURL := range a.effectiveV12Registries() {
			regURL := regURL
			isDefault := regURL == defaultOfficialPluginRegistry
			name := a.v12RegistryName(regURL)
			sub := regURL
			if isDefault {
				sub = "默认内置 · " + regURL
			}
			k.rowOf(settingRow{label: name, desc: sub, keep: true}, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if a.v12UI.regEditingURL == regURL {
						ein := ui.TextInput(c.Key("v12-reg-edit-"+regURL), &a.v12UI.regEditName).
							Placeholder("输入新名称").Label("重命名插件源").FontSize(12).Width(128)
						if ein.Submitted() {
							a.renameV12Registry(regURL, a.v12UI.regEditName)
						}
						if k.button("v12-reg-save-"+regURL, "保存", nil, false, false).Clicked() {
							a.renameV12Registry(regURL, a.v12UI.regEditName)
						}
						if k.button("v12-reg-cancel-"+regURL, "取消", nil, false, false).Clicked() {
							a.v12UI.regEditingURL = ""
							a.v12UI.regEditName = ""
						}
					} else {
						if k.button("v12-reg-ren-"+regURL, "重命名", nil, false, false).Clicked() {
							a.v12UI.regEditingURL = regURL
							a.v12UI.regEditName = name
						}
						if !isDefault && k.button("v12-reg-del-"+regURL, "移除", nil, false, true).Clicked() {
							a.removeV12Registry(regURL)
						}
					}
				})
			})
		}
		installedVers := make(map[string]string, len(infos))
		for _, info := range infos {
			installedVers[info.Manifest.ID] = info.Manifest.Version
		}
		for _, item := range a.v12UI.regEntries {
			item := item
			ent := item.Entry
			desc := "v" + ent.Version
			if ent.Description != "" {
				desc += " · " + ent.Description
			}
			btnLbl := "安装"
			disabled := a.v12UI.regInstalling != ""
			if curV, ok := installedVers[ent.ID]; ok {
				if curV == ent.Version {
					btnLbl = "已安装"
					disabled = true
				} else {
					btnLbl = "更新"
				}
			}
			if a.v12UI.regInstalling == ent.ID {
				btnLbl = "安装中…"
			}
			k.row(ent.Name, desc, func() {
				if k.button("v12-reg-inst-"+ent.ID, btnLbl, nil, disabled, false).Clicked() {
					a.installV12RegistryEntry(item)
				}
			})
		}
	})
}

// pluginRow opens the settings of one installed plugin.
func (a *app) pluginRow(k *settingsKit, p installedPlugin) {
	id := p.Info.ID
	name := p.Info.Name
	if name == "" {
		name = id
	}
	r := settingRow{label: name, desc: pluginSummary(p)}
	if p.Info.Official {
		r.badge = "官方"
	}
	if !p.Active {
		r.desc, r.warn = "已安装，未启用", true
		if id == accountSource && !p.Info.Official {
			r.desc = "已安装，未启用：网易云只能由官方插件提供"
		}
	}
	value := "v" + strings.TrimPrefix(p.Info.Version, "v")
	if p.Update != nil {
		value = "有新版本 " + p.Update.Version
	}
	r.opens = &rowOpens{key: "plugin-" + id, name: name, toggle: func() { a.showPlugin(id) }}
	k.rowOf(r, func() { ui.Text(k.c, value).FontSize(13).TextColor(k.ink.muted) })
}

func (a *app) showPlugin(id string) {
	a.settingsView.tab = settingsPlugins
	a.settingsView.query = ""
	a.pluginUI.detail = id
	a.pluginUI.scroll = ui.ScrollState{}
}

func (a *app) pluginDetails(k *settingsKit, id string) {
	p := a.plugins.installed[id]
	info := p.Info()
	k.back("back-plugins", "插件", func() { a.showPlugin("") })
	repo := p.Repository()
	if repo == "" || strings.Contains(repo, ":") {
		repo = "本地安装"
	}
	k.group("", func() {
		if id != "qq" {
			a.pluginAccountRow(k, p)
		}
		k.stateRow("版本", info.Version, func() {})
		k.stateRow("来源仓库", repo, func() {})
		if pluginActive(p) && p.Can("signIn") && id == "qq" {
			a.refreshUpstreamPluginAccount(id)
			st := a.sourcesUI.upstreamAuthCache[id]
			acctDesc := "未登录"
			acctBadge := "未登录"
			acctAvatar := st.avatarURL
			if id == "qq" {
				if _, qName, qAvatar, qOk := a.qqAccountInfo(); qOk {
					st.loggedIn = true
					if qName != "" {
						st.accountName = qName
					}
					if qAvatar != "" {
						acctAvatar = qAvatar
					}
				}
			}
			if st.checking && !st.loaded && !st.loggedIn {
				acctDesc = "正在检查登录状态…"
			} else if st.loggedIn {
				acctBadge = "已登录"
				if st.accountName != "" {
					acctDesc = "已登录：" + st.accountName
				} else {
					acctDesc = "已登录"
				}
			}
			k.rowOf(settingRow{label: "账号状态", desc: acctDesc, badge: acctBadge, avatar: acctAvatar}, func() {
				if id == "qq" {
					if k.button(id+"-qq-qr", "QQ 扫码", nil, false, false).Clicked() {
						a.openQQUnifiedLogin("qq", true)
					}
					if k.button(id+"-wx-qr", "微信扫码", nil, false, false).Clicked() {
						a.openQQUnifiedLogin("wechat", true)
					}
					if st.loggedIn && p.Can("signOut") {
						if k.button(id+"-upstream-signout", "退出登录", nil, false, true).Clicked() {
							a.signOutQQ()
						}
					}
					return
				}
				lbl := "扫码登录"
				if st.loggedIn {
					lbl = "重新扫码"
				}
				if k.button(id+"-upstream-signin", lbl, nil, false, false).Clicked() {
					a.openUpstreamPluginLogin(id)
				}
				if st.loggedIn && p.Can("signOut") {
					if k.button(id+"-upstream-signout", "退出登录", nil, false, true).Clicked() {
						a.signOutUpstreamPlugin(id)
					}
				}
			})
		}
		action := func(title, label string, danger bool, run func() error) {
			k.row(title, "", func() {
				if k.button(id+label, label, nil, false, danger).Clicked() {
					if err := run(); err != nil {
						a.say("plugin", pluginError(err))
					}
				}
			})
		}
		if rel, checked := a.plugins.updates[id]; rel != nil {
			action("插件更新", "更新到 "+rel.Version, false, func() error { return a.preparePluginUpdate(id) })
		} else if repo != "本地安装" {
			label := "检查更新"
			if checked {
				label = "已是最新版本，重新检查"
			}
			action("插件更新", label, false, func() error { return a.checkPluginUpdate(id) })
		}
		if len(p.Permissions().Process) > 0 {
			on := !p.Granted()
			label := "允许运行程序"
			if !on {
				label = "不再允许运行程序"
			}
			action("程序权限", label, false, func() error { return a.grantPlugin(id, on) })
		}
		action("移除", "卸载插件", true, func() error {
			a.pluginUI.removing, a.pluginUI.clearLogin, a.pluginUI.removeTarget = true, false, p
			return nil
		})
	})
	a.pluginSettings(k, p)
}

// settingsPages are the pages of Cloudy's settings a plugin's setting may
// name to show on. The account's is not one: it is NetEase's own.
var settingsPages = map[string]settingsCategory{
	"playback": settingsPlayback, "nowPlaying": settingsNowPlaying, "lyrics": settingsLyrics,
	"appearance": settingsAppearance, "home": settingsHome, "storage": settingsStorage,
	"shortcuts": settingsSystem, "sources": settingsSources,
}

// pluginSettings are the settings a plugin declares in plugin.json for its
// own page: those that name none of Cloudy's.
func (a *app) pluginSettings(k *settingsKit, p *plugin.Plugin) {
	a.pluginSettingGroup(k, p, "插件设置", ownPageSetting)
}

func ownPageSetting(st plugin.Setting) bool {
	_, elsewhere := settingsPages[st.Page]
	return !elsewhere
}

// pluginSettingsOn are those plugins put on one of Cloudy's pages, below
// Cloudy's own, each plugin's under its name.
func (a *app) pluginSettingsOn(k *settingsKit, page settingsCategory) {
	for _, item := range a.pluginList() {
		p := a.plugins.installed[item.Info.ID]
		if p == nil || !pluginActive(p) {
			continue
		}
		a.pluginSettingGroup(k, p, item.Info.Name, func(st plugin.Setting) bool {
			on, ok := settingsPages[st.Page]
			return ok && on == page
		})
	}
}

// pluginSettingGroup shows those of p's settings keep picks, as a group
// called title. Each value goes back through the plugin, which may refuse it.
func (a *app) pluginSettingGroup(k *settingsKit, p *plugin.Plugin, title string, keep func(plugin.Setting) bool) {
	var regular, actions []plugin.Setting
	for _, st := range p.Manifest().Settings {
		if st.Key == "webLogin" {
			continue
		}
		if !keep(st) {
			continue
		}
		if title == "插件设置" && st.Type == "action" {
			actions = append(actions, st)
		} else {
			regular = append(regular, st)
		}
	}
	if len(regular) == 0 && len(actions) == 0 {
		return
	}
	id := p.Info().ID
	set := func(key, value string) {
		if err := a.setPluginSetting(id, key, value); err != nil {
			a.say("plugin", pluginError(err))
			return
		}
		if stIdx := slices.IndexFunc(p.Manifest().Settings, func(s plugin.Setting) bool { return s.Key == key }); stIdx >= 0 {
			lbl := p.Manifest().Settings[stIdx].Label
			if lbl != "" {
				a.toast = "已保存：" + lbl
				a.redraw()
			}
		}
	}
	renderRow := func(st plugin.Setting) {
		value := p.Setting(st.Key)
		key := "plugin-setting-" + id + "-" + st.Key
		desc := st.Help
		warn := false
		if st.Type == "action" {
			if res, ok := a.pluginUI.actionResults[key]; ok && res.text != "" {
				desc = res.text
				warn = res.err
			}
		}
		// Stacked full-width layout for text/password inputs so descriptions and
		// long URLs/tokens have plenty of horizontal breathing room.
		if st.Type == "" || st.Type == "text" || st.Type == "password" {
			if !k.match(st.Label, desc) {
				return
			}
			if k.probe {
				k.hits++
				return
			}
			first := k.rows == 0
			k.rows++
			line := k.ink.line.Alpha(0.75)
			ui.Column(k.c.Key(key+"-stacked")).Padding(10, 16, 12, 16).Gap(6).
				Draw(func(pt *ui.Painter, b ui.Rect) {
					if !first {
						pt.Fill(ui.Rect{X: b.X + 16, Y: b.Y, W: b.W - 16, H: 1}, line, 0)
					}
				}).Children(func() {
				ui.Row(k.c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(k.c, st.Label).FontSize(14).FontWeight(500).TextColor(k.ink.text).Grow(1).Shrink(1).MinWidth(0)
					if st.Link != "" && k.button(key+"-link", "去获取", nil, false, false).Clicked() {
						openURL(st.Link)
					}
				})
				if desc != "" {
					ui.Text(k.c, desc).FontSize(12).TextColor(k.ink.muted).LineHeight(1.35)
				}
				a.pluginTextSetting(k, key, st, value, set, true)
			})
			return
		}
		k.rowOf(settingRow{label: st.Label, desc: desc, detail: desc != "", warn: warn}, func() {
			if st.Link != "" && k.button(key+"-link", "去获取", nil, false, false).Clicked() {
				openURL(st.Link)
			}
			switch st.Type {
			case "boolean":
				on := value == "true"
				k.toggle(key, st.Label, &on, false, func() { set(st.Key, strconv.FormatBool(on)) })
			case "select":
				labels := make([]string, len(st.Options))
				chosen := "未设置"
				for i, o := range st.Options {
					labels[i] = o.Label
					if o.Value == value {
						chosen = o.Label
					}
				}
				k.choose(key, st.Label, chosen, labels, func(i int) { set(st.Key, st.Options[i].Value) })
			case "action":
				a.pluginAction(k, key, p, st)
			case "file":
				a.pluginFileSetting(k, key, p, st, value, set)
			default: // unknown future types
				a.pluginTextSetting(k, key, st, value, set, false)
			}
		})
	}
	if len(regular) > 0 {
		k.group(title, func() {
			for _, st := range regular {
				renderRow(st)
			}
		})
	}
	if len(actions) > 0 {
		k.group("操作与诊断", func() {
			for _, st := range actions {
				renderRow(st)
			}
		})
	}
}

// pluginAction is a button of the plugin's own, which says what came of it.
func (a *app) pluginAction(k *settingsKit, key string, p *plugin.Plugin, st plugin.Setting) {
	label := st.Button
	if label == "" {
		label = "执行"
	}
	busy := a.pluginUI.acting[key]
	if busy {
		label = "正在处理…"
	}
	if !k.button(key, label, nil, busy || !p.Can("action"), false).Clicked() {
		return
	}
	if a.pluginUI.acting == nil {
		a.pluginUI.acting = map[string]bool{}
	}
	if a.pluginUI.actionResults == nil {
		a.pluginUI.actionResults = map[string]pluginActionResult{}
	}
	a.pluginUI.acting[key] = true
	delete(a.pluginUI.actionResults, key)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginActionTime)
		defer cancel()
		said, err := p.Act(ctx, st.Key)
		a.post(func() {
			delete(a.pluginUI.acting, key)
			if err != nil {
				msg := pluginError(err)
				a.pluginUI.actionResults[key] = pluginActionResult{text: msg, err: true}
				a.say("plugin", msg)
			} else if said != "" {
				msg := clampText(said, 200)
				a.pluginUI.actionResults[key] = pluginActionResult{text: msg, err: false}
				a.say("plugin", msg)
			}
			a.redraw()
		})
	}()
}

// pluginActionTime is how long an action may take, as a speed test does.
const pluginActionTime = 2 * time.Minute

// chooseSettingFile asks for the file of a setting; tests replace it.
var chooseSettingFile = func(parent *mygo.Window, st plugin.Setting) (string, error) {
	o := mygo.OpenDialogOptions{Parent: parent, Title: st.Label}
	var exts []string
	for _, e := range st.Accept {
		if e = strings.TrimPrefix(strings.TrimSpace(e), "."); e != "" {
			exts = append(exts, e)
		}
	}
	if len(exts) == 0 {
		for _, opt := range st.Options {
			if e := strings.TrimPrefix(strings.TrimSpace(opt.Value), "."); e != "" {
				exts = append(exts, e)
			}
		}
	}
	if len(exts) > 0 {
		o.Filters = []mygo.FileFilter{{Name: st.Label, Extensions: exts}}
	}
	paths, err := mygo.Dialog.Open(o)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// pluginTextSetting is typed into a draft and written on Enter, Save, or on
// leaving the field, so the plugin isn't asked about every keystroke.
func (a *app) pluginTextSetting(k *settingsKit, key string, st plugin.Setting, value string, set func(key, value string), expand bool) {
	v := &a.pluginUI
	draft, typing := v.drafts[key]
	if !typing {
		draft = value
	}
	isSecret := st.Type == "password"
	revealed := isSecret && v.showSecret[key]
	placeholder := "输入后按回车保存"
	if isSecret {
		if value != "" {
			placeholder = "已保存（清空或点清除可移除）"
		} else {
			placeholder = "粘贴凭据或密码"
		}
	}
	dirty := typing && draft != value
	row := ui.Row(k.c.Key(key)).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		box := ui.Row(k.c.Key("box")).Height(34).Padding(0, 10).Radius(8).AlignItems(ui.Center).Background(k.ink.press)
		if expand {
			box.Grow(1).Shrink(1).MinWidth(0)
		} else {
			box.Width(250)
		}
		box.Children(func() {
			in := ui.TextInputBase(k.c.Key("in"), &draft).Grow(1).MinWidth(0).FontSize(13).TextColor(k.ink.text).
				Placeholder(placeholder).Label(st.Label)
			if isSecret && !revealed {
				in.Password()
			}
			switch {
			case in.Submitted() || typing && !in.Focused():
				delete(v.drafts, key)
				if draft != value {
					set(st.Key, draft)
				}
			case in.Focused():
				if v.drafts == nil {
					v.drafts = map[string]string{}
				}
				v.drafts[key] = draft
			}
		})
		if dirty {
			if k.button(key+"-save", "保存", nil, false, false).Clicked() {
				delete(v.drafts, key)
				set(st.Key, draft)
			}
		}
		if isSecret && (value != "" || draft != "") {
			lbl := "显示"
			if revealed {
				lbl = "隐藏"
			}
			if k.button(key+"-eye", lbl, nil, false, false).Clicked() {
				if v.showSecret == nil {
					v.showSecret = map[string]bool{}
				}
				v.showSecret[key] = !revealed
			}
		}
		if isSecret && value != "" && !dirty {
			if k.button(key+"-clear", "清除", nil, false, true).Clicked() {
				delete(v.drafts, key)
				set(st.Key, "")
			}
		}
	})
}

type pluginFileSettingPayload struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

func formatPluginFileSetting(name, content string) string {
	b, err := json.Marshal(pluginFileSettingPayload{
		Name:    strings.TrimSpace(name),
		Content: content,
	})
	if err != nil {
		return ""
	}
	return string(b)
}

func parsePluginFileSetting(raw string) (name, content string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	var p pluginFileSettingPayload
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &p) == nil && p.Content != "" {
		n := strings.TrimSpace(p.Name)
		if n == "" {
			n = "已导入文件"
		}
		return n, p.Content, true
	}
	return trimmed, raw, true
}

func (a *app) pluginFileSetting(k *settingsKit, key string, p *plugin.Plugin, st plugin.Setting, value string, set func(key, value string)) {
	fileName, _, hasFile := parsePluginFileSetting(value)
	ui.Row(k.c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
		if hasFile {
			ui.Text(k.c, fileName).FontSize(12.5).FontWeight(500).TextColor(k.ink.text).SingleLine()
		} else {
			ui.Text(k.c, "未选择文件").FontSize(12.5).TextColor(k.ink.muted).SingleLine()
		}
		if k.button(key+"-pick", "选择文件…", iconFolder, false, false).Clicked() {
			useNative := len(st.Accept) > 0 || p.Info().ID != "lx"
			win := a.win
			id := p.Info().ID
			go func() {
				path, err := chooseSettingFile(win, st)
				if err != nil || path == "" {
					if err != nil {
						a.post(func() { a.say("plugin", "选择文件失败："+err.Error()) })
					}
					return
				}
				base := filepath.Base(path)
				if useNative {
					err = p.SetFile(st.Key, path)
					a.post(func() {
						if err != nil {
							switch {
							case errors.Is(err, plugin.ErrFileTooBig):
								a.say("plugin", "文件过大（超过 4MB 限制）")
							case errors.Is(err, plugin.ErrFileNotText):
								a.say("plugin", "请选择 UTF-8 文本文件")
							default:
								a.say("plugin", pluginError(err))
							}
							return
						}
						a.toast = "已导入：" + base
						a.redraw()
					})
					return
				}
				const maxPluginFileBytes = 2 << 20
				info, statErr := os.Stat(path)
				if statErr != nil {
					a.post(func() { a.say("plugin", "读取文件失败："+statErr.Error()) })
					return
				}
				if info.Size() > maxPluginFileBytes {
					a.post(func() { a.say("plugin", "文件过大（超过 2MB 限制）") })
					return
				}
				data, rErr := os.ReadFile(path)
				if rErr != nil {
					a.post(func() { a.say("plugin", "读取文件失败："+rErr.Error()) })
					return
				}
				payload := formatPluginFileSetting(base, string(data))
				a.post(func() {
					if err := a.setPluginSetting(id, st.Key, payload); err != nil {
						a.say("plugin", pluginError(err))
						return
					}
					a.toast = "已导入：" + base
					a.redraw()
				})
			}()
		}
		if hasFile && k.button(key+"-clear", "清除", nil, false, true).Clicked() {
			set(st.Key, "")
		}
	})
}

// pluginSummary is what a plugin's row says as the pointer rests on its
// name: what it reaches and where it came from.
func pluginSummary(p installedPlugin) string {
	var parts []string
	if hosts := pluginHosts(p.Manifest); len(hosts) > 0 {
		parts = append(parts, "联网："+shortList(hosts, 3))
	}
	if progs := p.Permissions.Process; len(progs) > 0 {
		parts = append(parts, "运行程序："+shortList(progs, 2))
	}
	if len(parts) == 0 {
		return "不联网，也不运行程序"
	}
	return strings.Join(parts, "；")
}

// pluginHosts are the hosts m reaches, those of a setting by its name.
func pluginHosts(m plugin.Manifest) []string {
	hosts := slices.Clone(m.Permissions.Network)
	for i, h := range hosts {
		key, ok := plugin.SettingOf(h)
		if !ok {
			continue
		}
		for _, st := range m.Settings {
			if st.Key == key && st.Label != "" {
				key = st.Label
			}
		}
		hosts[i] = "你在“" + key + "”里填写的地址"
	}
	return hosts
}

// shortList names the first n of items, and how many more there are.
func shortList(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, "、")
	}
	return fmt.Sprintf("%s 等 %d 个", strings.Join(items[:n], "、"), len(items))
}

// pluginError is err as the listener reads it.
func pluginError(err error) string {
	switch {
	case errors.Is(err, plugin.ErrNoRepo):
		return "GitHub 上没有这个公开仓库"
	case errors.Is(err, plugin.ErrLimited):
		return "GitHub 暂时限制了当前网络的访问，请过一小时再试，或换个网络"
	case errors.Is(err, fs.ErrNotExist):
		// A repository with no release has its source, not a plugin built
		// to install.
		return "没有找到可安装的插件：仓库需要发布一个带 plugin.json 和 index.js 的版本"
	case errors.Is(err, errPluginBusy):
		return "插件正在处理上一件事，请稍后再试"
	case errors.Is(err, plugin.ErrFileTooBig):
		return "文件太大，最多 4 MB"
	case errors.Is(err, plugin.ErrFileNotText):
		return "这不是文本文件，插件读不了"
	}
	msg := err.Error()
	if msg == "" {
		return "插件操作失败"
	}
	return "插件操作失败：" + msg
}

// pluginDialogs are the plugins' dialogs over the app: adding one and the
// question before installing it, and the word on what went wrong.
func (a *app) pluginDialogs(c *ui.Context) {
	v, m := &a.pluginUI, &a.plugins
	if m.err != nil && m.err != v.said && !m.busy {
		v.said = m.err
		if !v.adding {
			a.say("plugin", pluginError(m.err))
		}
	}
	if v.oneClick && !m.busy && (m.pending != nil || m.err != nil) {
		v.oneClick = false
		if p := m.pending; p != nil && p.Official && p.Manifest.ID == accountSource {
			a.answerPlugin(p, true)
		}
	}
	if m.pending != nil && v.shown != m.pending {
		v.shown, v.confirm, v.adding = m.pending, true, false
	}
	if v.confirm && m.pending != v.shown {
		v.confirm = false // answered, or taken away
	}
	a.pluginRemoveDialog(c)
	a.pluginAddDialog(c)
	a.pluginInstallDialog(c)
	a.netEaseOfferDialog(c)
	a.qqQRDialog(c)
	a.pluginQRDialog(c)
}

// pluginAddDialog asks where the plugin is: a GitHub repository, or a zip
// or folder on this machine.
func (a *app) pluginAddDialog(c *ui.Context) {
	v, m := &a.pluginUI, &a.plugins
	a.dialog(c, "plugin-add", 0.25, &v.adding, func(panel ui.Element) {
		ink := a.inkOn(false)
		panel.Width(440).TextColor(ink.text)
		a.dialogPane(panel, 26, false)
		panel.Children(func() {
			dialogHeader(c, ink, "添加插件", "", func() { v.adding = false })
			busy := m.busy && v.asked
			ui.Column(c).Padding(0, 28, 0, 28).Gap(6).Children(func() {
				in := ui.TextInput(c.Key("repo"), &v.repo).Placeholder("owner/name 或 GitHub 链接").Label("GitHub 仓库").
					FontSize(13).AutoFocus().Disabled(busy)
				if in.Submitted() {
					a.addPluginRepo()
				}
				if v.asked && !m.busy && m.err != nil {
					ui.Text(c, pluginError(m.err)).FontSize(12).TextColor(dangerColor).LineHeight(1.4)
				}
			})
			dialogFooter(c, func() {
				if settingButton(c.Key("zip"), ink, "选择 zip", nil, busy, false).Clicked() {
					a.addPluginFrom(false)
				}
				if settingButton(c.Key("folder"), ink, "选择文件夹", nil, busy, false).Clicked() {
					a.addPluginFrom(true)
				}
				ui.Box(c).Grow(1)
				label := "获取"
				if busy {
					label = "正在获取…"
				}
				if primaryButton(c.Key("fetch"), label, nil, a.pal, busy || strings.TrimSpace(v.repo) == "").Clicked() {
					a.addPluginRepo()
				}
			})
		})
	})
}

func (a *app) addPluginRepo() {
	v := &a.pluginUI
	if strings.TrimSpace(v.repo) == "" {
		return
	}
	if err := a.preparePluginRepo(strings.TrimSpace(v.repo)); err != nil {
		a.plugins.err, v.asked = err, true
		return
	}
	v.asked = true
}

// choosePluginPath asks for a plugin's zip, or its folder; tests replace it.
var choosePluginPath = func(parent *mygo.Window, folder bool) (string, error) {
	o := mygo.OpenDialogOptions{Parent: parent, Title: "选择插件", ButtonLabel: "安装", Directory: folder}
	if !folder {
		o.Filters = []mygo.FileFilter{{Name: "插件", Extensions: []string{"zip"}}}
	}
	paths, err := mygo.Dialog.Open(o)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (a *app) addPluginFrom(folder bool) {
	path, err := choosePluginPath(a.win, folder)
	if err != nil || path == "" {
		return
	}
	v := &a.pluginUI
	if err := a.preparePluginPath(filepath.Clean(path)); err != nil {
		a.plugins.err = err
	}
	v.asked = true
}

// pluginInstallDialog says what the plugin downloaded is, where from, what
// it may reach, and installs it only when asked to.
func (a *app) pluginInstallDialog(c *ui.Context) {
	v, m := &a.pluginUI, &a.plugins
	p := v.shown
	if p == nil {
		return
	}
	open := v.confirm
	a.dialog(c, "plugin-install", 0.35, &open, func(panel ui.Element) {
		ink := a.inkOn(false)
		panel.Width(460).TextColor(ink.text)
		a.dialogPane(panel, 26, false)
		panel.Children(func() {
			name := p.Manifest.Name
			if name == "" {
				name = p.Manifest.ID
			}
			title := "安装插件"
			if m.installed[p.Manifest.ID] != nil {
				title = "更新插件"
			}
			dialogHeader(c, ink, title, name+" "+pluginVersion(p), func() { a.answerPlugin(p, false) })
			ui.Column(c).Padding(0, 28, 0, 28).Gap(8).Children(func() {
				for _, f := range pluginFacts(p) {
					ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
						ui.Text(c, f[0]).FontSize(13).TextColor(ink.muted).Width(64).Shrink(0)
						ui.Text(c, f[1]).FontSize(13).LineHeight(1.45).Grow(1).Shrink(1).MinWidth(0)
					})
				}
				if !p.Official {
					ui.Row(c).Gap(6).AlignItems(ui.Start).Margin(6, 0, 0, 0).Children(func() {
						ui.Icon(c, iconWarn).Size(13, 13).Shrink(0).TextColor(warnColor).Margin(2, 0, 0, 0)
						ui.Text(c, "它没有 Cloudy 的官方签名。只安装你信任的来源。").FontSize(12.5).TextColor(warnColor).LineHeight(1.4).Shrink(1).MinWidth(0)
					})
				}
			})
			dialogFooter(c, func() {
				if settingButton(c.Key("cancel"), ink, "取消", nil, false, false).Clicked() {
					a.answerPlugin(p, false)
				}
				label := "安装"
				if title == "更新插件" {
					label = "更新"
				}
				if primaryButton(c.Key("install"), label, nil, a.pal, m.busy).Clicked() {
					a.answerPlugin(p, true)
				}
			})
		})
	})
	if v.confirm && !open { // the backdrop or Esc dismissed it
		a.answerPlugin(p, false)
	}
}

func (a *app) answerPlugin(p *plugin.Pending, accept bool) {
	a.pluginUI.confirm = false
	if err := a.confirmPlugin(p, accept); err != nil {
		a.say("plugin", pluginError(err))
	}
}

func pluginVersion(p *plugin.Pending) string {
	v := p.Manifest.Version
	if v == "" {
		v = p.Version
	}
	if v == "" {
		return ""
	}
	return "v" + strings.TrimPrefix(v, "v")
}

// pluginFacts are the install dialog's lines: what each says, and its
// value.
func pluginFacts(p *plugin.Pending) [][2]string {
	from := p.Path
	if p.Repo != "" {
		from = "github.com/" + p.Repo
	}
	sig := "官方签名"
	if !p.Official {
		sig = "未签名"
	}
	facts := [][2]string{{"来源", from}, {"大小", sizeText(p.Size)}, {"签名", sig}}
	net := "不联网"
	if hosts := pluginHosts(p.Manifest); len(hosts) > 0 {
		net = strings.Join(hosts, "、")
	}
	facts = append(facts, [2]string{"联网", net})
	if progs := p.Manifest.Permissions.Process; len(progs) > 0 {
		facts = append(facts, [2]string{"运行程序", strings.Join(progs, "、") + "（要你另外允许）"})
	}
	var can []string
	for _, s := range p.Manifest.Cloudy.Services {
		if n := pluginServiceNames[s]; n != "" {
			can = append(can, n)
		}
	}
	if len(can) > 0 {
		facts = append(facts, [2]string{"还可以", strings.Join(can, "；")})
	}
	return facts
}

func (a *app) pluginRemoveDialog(c *ui.Context) {
	v := &a.pluginUI
	a.dialog(c, "plugin-remove", 0.25, &v.removing, func(panel ui.Element) {
		p := v.removeTarget
		ink := a.inkOn(false)
		a.dialogPane(panel.Width(440).TextColor(ink.text), 26, false)
		panel.Children(func() {
			dialogHeader(c, ink, "卸载"+p.Info().Name, "默认保留登录和插件数据，重新安装后照常使用。勾选后，登录和这个插件存在本机的数据一起删掉。", func() { v.removing = false })
			ui.CheckboxBase(c.Key("clear-login"), &v.clearLogin).Label("同时清除登录").PaddingX(28).Height(48).Gap(10).AlignItems(ui.Center).Children(func() {
				a.batchCheck(c, v.clearLogin)
				ui.Text(c, "同时清除登录").FontSize(14)
			})
			dialogFooter(c, func() {
				if ui.Button(c.Key("cancel"), "取消").Clicked() {
					v.removing = false
				}
				if dangerButton(c.Key("remove"), "卸载", nil, a.plugins.busy).Clicked() {
					v.removing = false
					id := p.Info().ID
					if a.plugins.installed[id] != p {
						a.say("plugin", "插件已变更，请重新选择")
						return
					}
					if err := a.removePlugin(id, v.clearLogin); err != nil {
						a.say("plugin", pluginError(err))
					}
				}
			})
		})
	})
}
