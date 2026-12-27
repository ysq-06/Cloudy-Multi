package app

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
	plugin "netease-music-mygo/internal/sourceplugin"
)

// The login window signs in to every source that has an account, after
// Folia's (#655): the sources down the left, each with who is signed in,
// and on the right the one picked, its code to scan or its account.
// Decoupled from upstream A6/A8: NetEase stays Cloudy Multi's accountSource,
// and built-in/official plugins share this unified entry point without
// introducing main-source switching or 3-state plugin switches.

// loginSource is a source in the login window.
type loginSource struct {
	id, name string
	p        *plugin.Plugin // nil for NetEase (accountSource) or v12 mygo-compat plugins
	v12      bool           // true for v12 mygo-compat plugins installed from the market
	prof     *music.Account
	status   string
}

// loginSources are those the listener may sign in to: NetEase first, then
// active source plugins that support signIn (deduped by source id).
func (a *app) loginSources() []loginSource {
	var list []loginSource
	seen := map[string]bool{}
	if installedSource(accountSource) {
		seen[accountSource] = true
		s := loginSource{id: accountSource, name: accountSourceName(), prof: a.profile, status: "未登录"}
		if a.profile != nil {
			s.status = cmp.Or(a.profile.Name, "已登录")
		}
		list = append(list, s)
	}
	for _, item := range a.pluginList() {
		id := item.Info.ID
		if seen[id] {
			continue
		}
		p := a.plugins.installed[id]
		if p == nil || !hasPluginAccount(p) {
			continue
		}
		seen[id] = true
		acc := a.pluginAccountOf(p)
		if !acc.asked {
			a.askPluginAccount(p, nil)
		}
		prof := acc.prof
		if id == "qq" && prof == nil {
			if qid, qName, qAvatar, qOk := a.qqAccountInfo(); qOk {
				prof = &music.Account{ID: qid, Name: cmp.Or(qName, "QQ 音乐账号"), ImageURL: qAvatar}
			}
		}
		s := loginSource{id: id, name: cmp.Or(item.Info.Name, id), p: p, prof: prof}
		switch {
		case prof != nil:
			s.status = cmp.Or(prof.Name, "已登录")
		case acc.failed:
			s.status = "读取失败"
		case !acc.known:
			s.status = "正在读取…"
		default:
			s.status = "未登录"
		}
		list = append(list, s)
	}
	if a.v12Plugins != nil {
		for _, info := range a.v12Plugins.List() {
			id := info.Manifest.ID
			if seen[id] || info.Status != v12plugin.StatusEnabled || info.Manifest.CompatFormat != "mygo" || !a.v12Plugins.HasMyGoExport(id, "signIn") {
				continue
			}
			seen[id] = true
			st := a.sourcesUI.authCache[id]
			var prof *music.Account
			if st.loggedIn {
				prof = &music.Account{ID: id, Name: cmp.Or(st.accountName, info.Manifest.Name), ImageURL: st.avatarURL}
			} else if id == "qq" {
				if qid, qName, qAvatar, qOk := a.qqAccountInfo(); qOk {
					prof = &music.Account{ID: qid, Name: cmp.Or(qName, "QQ 音乐账号"), ImageURL: qAvatar}
				}
			}
			s := loginSource{id: id, name: cmp.Or(info.Manifest.Name, id), v12: true, prof: prof}
			switch {
			case prof != nil:
				s.status = cmp.Or(prof.Name, "已登录")
			case st.err != "":
				s.status = "读取失败"
			case st.checking && !st.loaded:
				s.status = "正在读取…"
			default:
				s.status = "未登录"
			}
			list = append(list, s)
		}
	}
	// Built-in QQ is available even with no sign-in plugin. Keep its row
	// visible when the window opens on NetEase or switches back to it.
	if !seen["qq"] && (a.qqRef != nil || a.login.pick == "qq") {
		s := loginSource{id: "qq", name: "QQ 音乐", v12: true, status: "未登录"}
		if id, name, pic, ok := a.qqAccountInfo(); ok {
			s.prof = &music.Account{ID: id, Name: name, ImageURL: pic}
			s.status = name
		}
		list = append(list, s)
	}
	return list
}

// openLoginFor opens the login window on the source of id. Nobody signed in
// to it, its sign-in starts at once.
func (a *app) openLoginFor(id string) {
	if id == accountSource {
		if a.profile == nil {
			a.openLogin()
			return
		}
		a.cancelLogin()
		a.closePrivateMessages()
		a.login = loginState{open: true, gen: a.login.gen + 1, pick: id}
		return
	}
	if p := a.plugins.installed[id]; p != nil && hasPluginAccount(p) {
		a.cancelLogin()
		a.closePrivateMessages()
		a.login = loginState{open: true, gen: a.login.gen + 1, pick: id}
		a.askPluginAccount(p, func(s *pluginAccount) {
			l := &a.pluginUI.login
			if a.login.open && a.login.pick == id && s.prof == nil && !s.failed && !(l.open && l.p == p) {
				if id == "qq" {
					if _, _, _, qOk := a.qqAccountInfo(); qOk {
						return
					}
				}
				a.openPluginLogin(p)
			}
		})
		return
	}
	if _, ok := a.v12MyGoInfo(id); ok && a.v12Plugins.HasMyGoExport(id, "signIn") {
		a.cancelLogin()
		a.closePrivateMessages()
		a.login = loginState{open: true, gen: a.login.gen + 1, pick: id}
		st := a.refreshV12MyGoAccount(id)
		if !st.loggedIn {
			if id == "qq" {
				if _, _, _, qOk := a.qqAccountInfo(); qOk {
					return
				}
			}
			a.openV12MyGoLoginByID(id)
		}
	} else if id == "qq" {
		a.cancelLogin()
		a.closePrivateMessages()
		a.login = loginState{open: true, gen: a.login.gen + 1, pick: id}
		if _, _, _, signed := a.qqAccountInfo(); !signed {
			a.openV12MyGoLoginByID(id)
		}
	}
}

// loginDialog is the unified login window.
func (a *app) loginDialog(c *ui.Context) {
	a.stopPluginLogin()
	l, m := &a.login, &a.lm
	if !l.open && l.cancel != nil {
		a.cancelLogin()
	}
	switch {
	case l.open:
		m.through = false
	case m.through:
		// It left as the account flew out of it, faded already.
		return
	default:
		m.done = loginDone{}
	}
	m.face = ui.Rect{} // noted again as the account shows
	leaving := a.loginLeaving(c.Now())
	a.dialog(c, "login", 0.35*(1-leaving), &l.open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		if b := panel.Bounds(); b.W > 0 {
			m.panel = b
		}
		if leaving > 0 {
			panel.Opacity(1 - leaving)
			if a.motion == motionFull {
				s := 1 + 0.06*leaving
				panel.Scale(s, s)
			}
		}
		ink := a.inkOn(false)
		panel.TextColor(ink.text)
		list := a.loginSources()
		if l.pick == "" && len(list) > 0 {
			l.pick = list[0].id
		}
		a.loginTint(c, l.pick)
		ui.Row(c).Size(720, 500).AlignItems(ui.Stretch).Children(func() {
			a.loginColumn(c, ink, list)
			side := ui.Column(c.Key("login-side")).Grow(1).MinWidth(0).Padding(28, 32, 26, 32).Gap(6).
				AlignItems(ui.Center).Justify(ui.Center)
			side.Children(func() { a.loginSide(c, ink, side, list) })
		})
		a.loginDoneView(c)
		if iconButton(c.Key("login-close"), iconX, 16, ink.muted, "关闭").Absolute().Top(14).Right(14).Clicked() {
			l.open = false
		}
	})
	if !l.open && l.cancel != nil {
		a.cancelLogin()
	}
}

// loginColumn lists the sources, and the way to add one.
func (a *app) loginColumn(c *ui.Context, ink paneInk, list []loginSource) {
	line := ink.line
	ui.Column(c.Key("login-sources")).Width(232).Shrink(0).Padding(22, 12, 16, 14).Gap(2).Label("音源").Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y + 20, W: 1, H: r.H - 40}, line, 0)
	}).Children(func() {
		ui.Text(c, "音源账号").FontSize(13).FontWeight(600).TextColor(ink.muted).Margin(0, 0, 8, 8)
		ui.Scroll(c.Key("login-source-list")).Grow(1).MinHeight(0).Gap(2).Children(func() {
			picked := -1
			for i, s := range list {
				if s.id == a.login.pick {
					picked = i
				}
			}
			a.loginLens(c, ink, picked, a.login.pick)
			next := make(map[string]int, len(list))
			for i, s := range list {
				a.loginSourceRow(c, ink, s, i, next)
			}
			a.lm.rows = next
		})
		add := ui.ButtonBase(c.Key("login-add")).Height(40).PaddingX(10).Gap(10).Radius(14).AlignItems(ui.Center).
			Justify(ui.Start).FocusRing(false).Label("添加插件…")
		if add.Hovered() {
			add.Background(ink.hover.Alpha(0.6))
		}
		add.TextColor(ink.text).Children(func() {
			ui.Icon(c, iconPuzzle).Size(16, 16).TextColor(ink.muted)
			ui.Text(c, "添加插件…").FontSize(13.5)
		})
		if add.Clicked() {
			a.login.open = false
			a.pluginUI.adding, a.pluginUI.asked = true, false
		}
	})
}

// loginSourceRow is the row of s, at in the list. The row picked lies on
// the lens (loginLens), which slides to it.
func (a *app) loginSourceRow(c *ui.Context, ink paneInk, s loginSource, at int, next map[string]int) {
	selected := a.login.pick == s.id
	label := s.name + "：" + s.status
	b := ui.ButtonBase(c.Key("login-source-" + s.id)).Height(52).PaddingX(10).Gap(10).Radius(14).AlignItems(ui.Center).
		Justify(ui.Start).FocusRing(false).Label(label).Selected(selected)
	bg, weight := ui.Transparent, 500
	if selected {
		weight = 600
	} else if b.Hovered() {
		bg = ink.hover.Alpha(0.6)
	}
	b.Background(b.AnimateColor("bg", bg, motionHover))
	a.loginRowMoved(b, s.id, at, next)
	b.TextColor(ink.text).Children(func() {
		if s.prof != nil && s.prof.ImageURL != "" {
			a.avatar(c, s.prof.ImageURL, 32, ink.press)
		} else {
			a.sourceMark(c, s.id, s.name, 32)
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, s.name).FontSize(14).FontWeight(weight).SingleLine().Shrink(1).MinWidth(0)
			ui.Text(c, s.status).FontSize(12).TextColor(ink.muted).SingleLine()
		})
	})
	if b.Clicked() && !selected {
		a.openLoginFor(s.id)
	}
}

// sourceMark is a source's first letter on a round tile of its color, for
// one with no picture of its own.
func (a *app) sourceMark(c *ui.Context, id, name string, size float32) {
	ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Center().LinearGradient(colorSurface(a.sourceColor(id))).Children(func() {
		ui.Text(c, firstLetter(name)).FontSize(size * 0.44).FontWeight(600).TextColor(white)
	})
}

// accountFace is the account signed in on the side: its picture in a ring of
// its source's color, the source's mark at its corner.
func (a *app) accountFace(c *ui.Context, ink paneInk, s loginSource, size float32) {
	color := a.sourceColor(s.id)
	ring := size + 8
	ui.Box(c).Size(ring, ring).Shrink(0).Center().Children(func() {
		ui.Box(c).Absolute().Top(0).Left(0).Size(ring, ring).Radius(ring/2).Border(1.5, color.Alpha(0.55))
		pic := ui.Box(c.Key("login-face")).Size(size, size).Shrink(0)
		if b := pic.Bounds(); b.W > 0 {
			a.lm.face = b
		}
		pic.Children(func() { a.accountPicture(c, s.prof.ImageURL, firstLetter(cmp.Or(s.prof.Name, s.name)), color, size) })
		if s.p != nil || s.id != music.NetEase {
			mark := float32(24)
			ui.Box(c).Absolute().Right(0).Bottom(0).Size(mark, mark).Radius(mark/2).Center().
				LinearGradient(colorSurface(color)).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, 0.3)).Children(func() {
				ui.Text(c, firstLetter(s.name)).FontSize(11).FontWeight(700).TextColor(white)
			})
		}
	})
}

// loginSide is the picked source: its sign-in, or who is signed in.
func (a *app) loginSide(c *ui.Context, ink paneInk, side ui.Element, list []loginSource) {
	var picked *loginSource
	for i := range list {
		if list[i].id == a.login.pick {
			picked = &list[i]
		}
	}
	a.loginSee(c, side, a.loginSceneOf(picked))
	switch {
	case picked == nil && len(list) > 0:
		a.openLoginFor(list[0].id)
	case picked == nil:
		ui.Text(c, "还没有能登录的音源").FontSize(20).FontWeight(700)
		ui.Text(c, "装一个支持登录的音源插件，就能在这里登录").FontSize(13).TextColor(ink.muted).TextAlign(ui.Center)
	case picked.p == nil && !picked.v12 && (picked.prof == nil || a.login.finished):
		a.neteaseLogin(c, side)
	case picked.p != nil && a.pluginUI.login.open && a.pluginUI.login.p == picked.p:
		a.pluginLoginSide(c)
	case picked.v12 && a.pluginUI.login.open && a.pluginUI.login.v12ID == picked.id:
		a.pluginLoginSide(c)
	case picked.prof != nil:
		a.loginAccount(c, ink, *picked)
	default:
		a.loginOut(c, ink, *picked)
	}
}

// loginAccount is who is signed in to s, and the way out, asked about
// first.
func (a *app) loginAccount(c *ui.Context, ink paneInk, s loginSource) {
	l := &a.login
	a.accountFace(c, ink, s, 88)
	ui.Text(c, cmp.Or(s.prof.Name, "已登录")).FontSize(22).FontWeight(700).Margin(14, 0, 0, 0).SingleLine()
	ui.Text(c, "已登录"+s.name+"账号").FontSize(13).TextColor(ink.muted)
	canLeave := s.id == "qq" || (s.p == nil && !s.v12) || (s.p != nil && s.p.Can("signOut")) || (s.v12 && a.v12Plugins != nil && a.v12Plugins.HasMyGoExport(s.id, "signOut"))
	if !canLeave {
		return
	}
	leaving := s.p != nil && a.pluginAccountOf(s.p).leaving
	ui.Row(c).Gap(10).Margin(20, 0, 0, 0).Children(func() {
		switch {
		case leaving:
			settingButton(c.Key("login-leaving"), ink, "正在退出…", nil, true, false).Height(36)
		case l.leaving:
			if settingButton(c.Key("login-stay"), ink, "取消", nil, false, false).Height(36).Clicked() {
				l.leaving = false
			}
			if dangerButton(c.Key("login-leave"), "退出登录", iconSignOut, false).Height(36).Clicked() {
				l.leaving = false
				if s.p == nil && !s.v12 {
					a.signOut()
				} else if s.id == "qq" {
					a.signOutQQ()
				} else if s.v12 {
					a.signOutV12MyGo(s.id)
				} else {
					a.pluginSignOut(s.p)
				}
			}
		default:
			if settingButton(c.Key("login-ask-leave"), ink, "退出登录…", nil, false, true).Height(36).Clicked() {
				l.leaving = true
			}
		}
	})
}

// loginOut is a source nobody is signed in to, with no sign-in under way:
// as one failed or was closed, or its account couldn't be read.
func (a *app) loginOut(c *ui.Context, ink paneInk, s loginSource) {
	ui.Text(c, loginTitle(s.name)).FontSize(20).FontWeight(700).TextAlign(ui.Center)
	sub := "还没有登录"
	switch s.status {
	case "读取失败":
		sub = "没能读取账号，可以重新登录"
	case "正在读取…":
		sub = "正在读取账号…"
	}
	ui.Text(c, sub).FontSize(13).TextColor(ink.muted).TextAlign(ui.Center)
	if s.status == "正在读取…" {
		return
	}
	ui.Box(c).Margin(14, 0, 0, 0).Children(func() {
		if pillButton(c.Key("login-start"), iconQR, "扫码登录", a.sourceColor(s.id), white).Clicked() {
			if s.v12 {
				a.openV12MyGoLoginByID(s.id)
			} else {
				a.openPluginLogin(s.p)
			}
		}
	})
}
