package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
	"netease-music-mygo/internal/sourceplugin"
)

// The settings' 插件 page lists the plugins installed, each opening its
// own settings, and a row that adds one. Whatever adds a
// plugin, this page or a cloudy:// link, ends in one dialog over the app
// that says what it is and asks before it goes in.

var iconPuzzle = strokeIcon(`<path d="M9 4.5a2 2 0 0 1 4 0V6h3.5a1.5 1.5 0 0 1 1.5 1.5V11h-1.5a2 2 0 0 0 0 4H18v3.5a1.5 1.5 0 0 1-1.5 1.5H13v-1.5a2 2 0 0 0-4 0V20H5.5A1.5 1.5 0 0 1 4 18.5V15h1.5a2 2 0 0 0 0-4H4V7.5A1.5 1.5 0 0 1 5.5 6H9z"/>`)

// pluginView is what the plugin dialogs show between frames.
type pluginView struct {
	removing, clearLogin bool
	removeTarget         *plugin.Plugin
	detail               string // the plugin whose page is open
	scroll               ui.ScrollState
	drafts               map[string]string // plugin settings being typed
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
			on := !a.isV12PluginDisabled(id) && info.Status != "incompatible" && info.Status != "quarantined" && info.Status != "disabled"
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
				if k.button("v12-reload-"+id, "重载", nil, false, false).Clicked() {
					a.reloadV12Plugin(id)
				}
				if settingSwitch(c.Key("v12-switch-"+id), &on).
					Label("启用 " + name).
					Disabled(info.Status == "incompatible").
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
	if cmds := a.v12Plugins.Commands(); len(cmds) > 0 {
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
	ui.Row(k.c.Key("back-row")).Children(func() {
		if k.button("back-plugins", "全部插件", iconBack, false, false).Clicked() {
			a.showPlugin("")
		}
	})
	repo := p.Repository()
	if repo == "" || strings.Contains(repo, ":") {
		repo = "本地安装"
	}
	k.group(info.Name, func() {
		k.stateRow("版本", info.Version, func() {})
		k.stateRow("来源仓库", repo, func() {})
		if pluginActive(p) && p.Can("signIn") {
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
						a.openQQQRLogin(qq.QRChannelQQ)
					}
					if k.button(id+"-wx-qr", "微信扫码", nil, false, false).Clicked() {
						a.openQQQRLogin(qq.QRChannelWeChat)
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
	var settings []plugin.Setting
	for _, st := range p.Manifest().Settings {
		if st.Key == "webLogin" {
			continue
		}
		if keep(st) {
			settings = append(settings, st)
		}
	}
	if len(settings) == 0 {
		return
	}
	id := p.Info().ID
	set := func(key, value string) {
		if err := a.setPluginSetting(id, key, value); err != nil {
			a.say("plugin", pluginError(err))
		}
	}
	k.group(title, func() {
		for _, st := range settings {
			value := p.Setting(st.Key)
			key := "plugin-setting-" + id + "-" + st.Key
			k.row(st.Label, st.Help, func() {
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
				case "file":
					a.pluginFileSetting(k, key, st, value, set)
				default: // text, password, and types this Cloudy doesn't know
					a.pluginTextSetting(k, key, st, value, set)
				}
			})
		}
	})
}

// pluginTextSetting is typed into a draft and written on Enter or on
// leaving the field, so the plugin isn't asked about every keystroke.
func (a *app) pluginTextSetting(k *settingsKit, key string, st plugin.Setting, value string, set func(key, value string)) {
	v := &a.pluginUI
	draft, typing := v.drafts[key]
	if !typing {
		draft = value
	}
	box := ui.Row(k.c.Key(key)).Width(220).Height(32).Padding(0, 10).Radius(8).AlignItems(ui.Center).Background(k.ink.press)
	box.Children(func() {
		in := ui.TextInputBase(k.c.Key("in"), &draft).Grow(1).MinWidth(0).FontSize(13).TextColor(k.ink.text).Label(st.Label)
		if st.Type == "password" {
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
	return "已导入内容", raw, true
}

func (a *app) pluginFileSetting(k *settingsKit, key string, st plugin.Setting, value string, set func(key, value string)) {
	fileName, _, hasFile := parsePluginFileSetting(value)
	ui.Row(k.c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
		if hasFile {
			ui.Text(k.c, fileName).FontSize(12.5).FontWeight(500).TextColor(k.ink.text).SingleLine()
		} else {
			ui.Text(k.c, "未导入文件").FontSize(12.5).TextColor(k.ink.muted).SingleLine()
		}
		if k.button(key+"-pick", "选择文件…", iconFolder, false, false).Clicked() {
			exts := make([]string, 0, len(st.Options))
			for _, o := range st.Options {
				v := strings.TrimPrefix(strings.TrimSpace(o.Value), ".")
				if v != "" {
					exts = append(exts, v)
				}
			}
			if len(exts) == 0 {
				exts = []string{"js", "json"}
			}
			win := a.win
			label := st.Label
			if label == "" {
				label = "选择文件"
			}
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent:   win,
					Title:    label,
					Multiple: false,
					Filters:  []mygo.FileFilter{{Name: "支持的脚本或配置文件", Extensions: exts}},
				})
				if err != nil || len(paths) == 0 {
					return
				}
				const maxPluginFileBytes = 2 << 20
				info, statErr := os.Stat(paths[0])
				if statErr != nil {
					a.post(func() {
						a.toast = "读取文件失败：" + statErr.Error()
						a.redraw()
					})
					return
				}
				if info.Size() > maxPluginFileBytes {
					a.post(func() {
						a.toast = "文件过大（超过 2MB 限制）"
						a.redraw()
					})
					return
				}
				data, rErr := os.ReadFile(paths[0])
				if rErr != nil {
					a.post(func() {
						a.toast = "读取文件失败：" + rErr.Error()
						a.redraw()
					})
					return
				}
				base := filepath.Base(paths[0])
				payload := formatPluginFileSetting(base, string(data))
				a.post(func() {
					if err := a.setPluginSetting(a.pluginSettingOwnerID(st.Key, key), st.Key, payload); err != nil {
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

func (a *app) pluginSettingOwnerID(stKey, fullKey string) string {
	const prefix = "plugin-setting-"
	rest := strings.TrimPrefix(fullKey, prefix)
	suffix := "-" + stKey
	return strings.TrimSuffix(rest, suffix)
}

// pluginSummary is what a plugin's row says as the pointer rests on its
// name: what it reaches and where it came from.
func pluginSummary(p installedPlugin) string {
	var parts []string
	if hosts := p.Permissions.Network; len(hosts) > 0 {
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
	case errors.Is(err, fs.ErrNotExist):
		// A repository with no release has its source, not a plugin built
		// to install.
		return "没有找到可安装的插件：仓库需要发布一个带 plugin.json 和 index.js 的版本"
	case errors.Is(err, errPluginBusy):
		return "插件正在处理上一件事，请稍后再试"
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
	if hosts := p.Manifest.Permissions.Network; len(hosts) > 0 {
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
