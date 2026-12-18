package app

import (
	"slices"
	"sort"
	"strings"

	"netease-music-mygo/internal/source/qq"
)

const sidebarAccountAuto = "auto"

type sidebarAccountOption struct {
	id    string
	label string
}

type sidebarAccountEntry struct {
	sourceID    string
	sourceLabel string
	loggedIn    bool
	accountName string
	avatarURL   string
	isNetease   bool
}

var builtinSidebarSources = []sidebarAccountOption{
	{id: accountSource, label: "网易云音乐"},
	{id: "qq", label: "QQ 音乐"},
	{id: "kugou", label: "酷狗音乐"},
	{id: "bodian", label: "波点音乐"},
	{id: "bilibili", label: "哔哩哔哩"},
}

func normalizeSidebarAccountSource(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" || s == sidebarAccountAuto {
		return sidebarAccountAuto
	}
	return s
}

func (a *app) sidebarAccountSourceLabel(id string) string {
	norm := normalizeSidebarAccountSource(id)
	for _, opt := range builtinSidebarSources {
		if opt.id == norm {
			return opt.label
		}
	}
	if p := a.plugins.installed[norm]; p != nil {
		if name := strings.TrimSpace(p.Info().Name); name != "" {
			return name
		}
	}
	if a.v12Plugins != nil {
		for _, info := range a.v12Plugins.List() {
			if strings.EqualFold(info.Manifest.ID, norm) && strings.TrimSpace(info.Manifest.Name) != "" {
				return strings.TrimSpace(info.Manifest.Name)
			}
		}
	}
	return strings.ToUpper(norm)
}

func (a *app) extraSidebarAccountOptions() []sidebarAccountOption {
	known := make(map[string]bool, len(builtinSidebarSources))
	for _, b := range builtinSidebarSources {
		known[b.id] = true
	}
	var extraIDs []string
	for id, p := range a.plugins.installed {
		norm := strings.ToLower(strings.TrimSpace(id))
		if norm == "" || known[norm] || p == nil || !pluginActive(p) {
			continue
		}
		if p.Can("account") || p.Can("signIn") {
			extraIDs = append(extraIDs, norm)
		}
	}
	sort.Strings(extraIDs)
	out := make([]sidebarAccountOption, 0, len(extraIDs))
	for _, id := range extraIDs {
		out = append(out, sidebarAccountOption{id: id, label: a.sidebarAccountSourceLabel(id)})
	}
	return out
}

func (a *app) sidebarAccountOptions() []sidebarAccountOption {
	opts := make([]sidebarAccountOption, 0, 1+len(builtinSidebarSources)+4)
	opts = append(opts, sidebarAccountOption{id: sidebarAccountAuto, label: "自动（优先已登录）"})
	opts = append(opts, builtinSidebarSources...)
	opts = append(opts, a.extraSidebarAccountOptions()...)
	return opts
}

func (a *app) sidebarAccountEntryFor(id string) sidebarAccountEntry {
	norm := normalizeSidebarAccountSource(id)
	switch norm {
	case sidebarAccountAuto:
		return a.resolveSidebarAccount()
	case accountSource:
		ent := sidebarAccountEntry{
			sourceID:    accountSource,
			sourceLabel: "网易云音乐",
			isNetease:   true,
		}
		if a.profile != nil {
			ent.loggedIn = true
			ent.accountName = strings.TrimSpace(a.profile.Name)
			if ent.accountName == "" {
				ent.accountName = strings.TrimSpace(a.profile.ID)
			}
			ent.avatarURL = strings.TrimSpace(a.profile.ImageURL)
		}
		return ent
	case "qq":
		ent := sidebarAccountEntry{
			sourceID:    "qq",
			sourceLabel: "QQ 音乐",
		}
		if qqID, ok := a.qqLoggedIn(); ok {
			ent.loggedIn = true
			ent.accountName = "QQ " + strings.TrimSpace(qqID)
		}
		if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) && p.Can("account") {
			a.refreshUpstreamPluginAccount("qq")
			if st, ok := a.sourcesUI.upstreamAuthCache["qq"]; ok && st.loggedIn {
				ent.loggedIn = true
				if st.accountName != "" {
					ent.accountName = st.accountName
				}
			}
		}
		if ent.loggedIn && ent.accountName == "" {
			ent.accountName = "QQ 音乐"
		}
		return ent
	default:
		label := a.sidebarAccountSourceLabel(norm)
		ent := sidebarAccountEntry{
			sourceID:    norm,
			sourceLabel: label,
		}
		if p := a.plugins.installed[norm]; p != nil && pluginActive(p) && p.Can("account") {
			a.refreshUpstreamPluginAccount(norm)
			if st, ok := a.sourcesUI.upstreamAuthCache[norm]; ok && st.loggedIn {
				ent.loggedIn = true
				ent.accountName = st.accountName
			}
		}
		if !ent.loggedIn && a.v12Plugins != nil && a.v12Plugins.HasAuth(norm) {
			a.refreshPluginAuthStatus(norm)
			if st, ok := a.sourcesUI.authCache[norm]; ok && st.loggedIn {
				ent.loggedIn = true
				ent.accountName = st.accountName
			}
		}
		if ent.loggedIn && ent.accountName == "" {
			ent.accountName = label
		}
		return ent
	}
}

func (a *app) resolveSidebarAccount() sidebarAccountEntry {
	mode := normalizeSidebarAccountSource(a.settings.SidebarAccountSource)
	if mode != sidebarAccountAuto {
		return a.sidebarAccountEntryFor(mode)
	}

	candidates := make([]string, 0, len(builtinSidebarSources)+4)
	for _, b := range builtinSidebarSources {
		candidates = append(candidates, b.id)
	}
	for _, ext := range a.extraSidebarAccountOptions() {
		if !slices.Contains(candidates, ext.id) {
			candidates = append(candidates, ext.id)
		}
	}

	for _, id := range candidates {
		ent := a.sidebarAccountEntryFor(id)
		if ent.loggedIn {
			return ent
		}
	}

	if installedSource(accountSource) {
		return a.sidebarAccountEntryFor(accountSource)
	}
	if a.qqRef != nil {
		return a.sidebarAccountEntryFor("qq")
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) {
		return a.sidebarAccountEntryFor("qq")
	}
	for _, id := range candidates {
		if id == accountSource {
			continue
		}
		if p := a.plugins.installed[id]; p != nil && pluginActive(p) {
			return a.sidebarAccountEntryFor(id)
		}
		if a.v12Plugins != nil && a.v12Plugins.HasAuth(id) {
			return a.sidebarAccountEntryFor(id)
		}
	}
	return a.sidebarAccountEntryFor(accountSource)
}

func (a *app) openSidebarAccountAction(ent sidebarAccountEntry) {
	if ent.isNetease {
		a.openLogin()
		return
	}
	if !ent.loggedIn {
		switch ent.sourceID {
		case "qq":
			a.openQQQRLogin(qq.QRChannelQQ)
			return
		default:
			if p := a.plugins.installed[ent.sourceID]; p != nil && pluginActive(p) && p.Can("signIn") {
				a.openUpstreamPluginLogin(ent.sourceID)
				return
			}
			if a.v12Plugins != nil && a.v12Plugins.HasAuth(ent.sourceID) {
				a.openPluginQRLogin(ent.sourceID, ent.sourceLabel)
				return
			}
			a.openSettingsAt(settingsSources)
			return
		}
	}
	if ent.sourceID == "qq" {
		a.openSettingsAt(settingsAccount)
		return
	}
	if p := a.plugins.installed[ent.sourceID]; p != nil {
		a.openSettingsAt(settingsPlugins)
		a.showPlugin(ent.sourceID)
		return
	}
	a.openSettingsAt(settingsPlugins)
	a.showPlugin("")
}
