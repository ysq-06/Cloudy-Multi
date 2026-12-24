package app

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/qq"
	sourceplugin "netease-music-mygo/internal/sourceplugin"
)

func buildQQSignInMethods(existing []sourceplugin.SignInMethod) []sourceplugin.SignInMethod {
	out := []sourceplugin.SignInMethod{{ID: "qq", Label: "QQ 扫码"}, {ID: "wechat", Label: "微信扫码"}, {ID: "web", Label: "网页登录"}}
	for _, m := range existing {
		if m.ID != "qq" && m.ID != "wechat" && m.ID != "web" {
			out = append(out, m)
		}
	}
	return out
}

func (a *app) openQQUnifiedLogin(method string, forceScan bool) {
	if method != "" {
		if a.settings.SignInMethods == nil {
			a.settings.SignInMethods = map[string]string{}
		}
		a.settings.SignInMethods["qq"] = method
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) && p.Can("signIn") {
		if forceScan {
			a.openPluginLogin(p)
			return
		}
		a.openLoginFor("qq")
		return
	}
	if forceScan {
		a.openV12MyGoLoginByID("qq")
	} else {
		a.openLoginFor("qq")
	}
}

var qqLoginBrowser = qq.LoginSessionWithBrowser
var qqLoginQR = qq.StartQRLogin

// Both plugin formats share the desktop host's QQ session. No JS webSignIn hook is required.
func (a *app) nativeQQLogin(ctx context.Context, cancel context.CancelFunc, method string, l *pluginLogin, current func() bool) bool {
	switch method {
	case "web":
		l.text = "请在浏览器窗口完成 QQ 音乐登录"
		prev := a.settings.QQCookie
		browser := qqLoginBrowser
		go func() {
			defer cancel()
			sess, err := browser(ctx, 3*time.Minute, prev)
			a.post(func() {
				if !current() {
					return
				}
				if err != nil || strings.TrimSpace(sess.Cookie) == "" {
					diag.Note("qq unified web failed: error=%T", err)
					l.err = "网页登录未完成，请重试或切换扫码登录"
					a.redraw()
					return
				}
				diag.Note("qq unified web confirmed")
				a.finishNativeQQ(l, current, sess, "", sess.AvatarURL)
			})
		}()
	case "qq", "wechat":
		start := qqLoginQR
		go func() {
			defer cancel()
			a.startNativeQQQRSignIn(ctx, l, current, qq.QRChannel(method), start)
		}()
	default:
		return false
	}
	return true
}

func (a *app) finishNativeQQ(l *pluginLogin, current func() bool, sessCopy qq.Session, name, avatar string) {
	a.setQQSession(sessCopy)
	if name == "" {
		_, name, _, _ = a.qqAccountInfo()
	}
	if avatar == "" {
		_, _, avatar, _ = a.qqAccountInfo()
	}
	entry := pluginAuthCacheEntry{
		loaded:      true,
		checkedAt:   time.Now(),
		loggedIn:    true,
		accountName: name,
		avatarURL:   avatar,
	}
	if a.sourcesUI.authCache == nil {
		a.sourcesUI.authCache = map[string]pluginAuthCacheEntry{}
	}
	a.sourcesUI.authCache["qq"] = entry
	if a.sourcesUI.upstreamAuthCache == nil {
		a.sourcesUI.upstreamAuthCache = map[string]pluginAuthCacheEntry{}
	}
	a.sourcesUI.upstreamAuthCache["qq"] = entry
	l.finished = true
	l.scanner = name
	l.avatar = avatar
	prof := &music.Account{ID: "qq", Name: name, ImageURL: avatar}
	if !a.loginWentThrough("qq", prof) {
		time.AfterFunc(1200*time.Millisecond, func() {
			a.post(func() {
				if current() {
					l.open = false
				}
			})
		})
	}
	a.redraw()
}

func (a *app) startNativeQQQRSignIn(ctx context.Context, l *pluginLogin, current func() bool, channel qq.QRChannel, start func(context.Context, qq.QRChannel) (*qq.QRSession, error)) {
	client := "手机 QQ"
	if channel == qq.QRChannelWeChat {
		client = "微信"
	}
	startCtx, startCancel := context.WithTimeout(ctx, 12*time.Second)
	sess, err := start(startCtx, channel)
	startCancel()

	var bmp *ui.Bitmap
	if err == nil && sess != nil && len(sess.ImagePNG) > 0 {
		if img, _, decErr := image.Decode(bytes.NewReader(sess.ImagePNG)); decErr == nil {
			bmp = ui.NewBitmap(enlarge(img, 552))
		} else {
			err = decErr
		}
	}
	if err == nil && (sess == nil || bmp == nil) {
		err = context.DeadlineExceeded
	}
	a.post(func() {
		if !current() {
			return
		}
		if err != nil {
			l.err = "无法获取二维码：" + clampText(err.Error(), 200)
			a.redraw()
			return
		}
		l.prompted(music.SignInPrompt{
			Text: "请使用" + client + " 扫码登录 QQ 音乐",
		}, nil, bmp, nil)
		a.redraw()
	})
	if err != nil {
		return
	}

	interval := sess.PollInterval
	if interval < 800*time.Millisecond {
		interval = 1500 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	errCount := 0
	scanned := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		pCtx, pCancel := context.WithTimeout(ctx, 16*time.Second)
		res, pollErr := qq.PollQRLogin(pCtx, sess)
		pCancel()
		if ctx.Err() != nil {
			return
		}
		if pollErr != nil {
			errCount++
			diag.Note("qq unified qr poll: channel=%s scanned=%t error=%T", channel, scanned, pollErr)
			if scanned || errCount >= 3 {
				a.post(func() {
					if current() {
						l.err = clampText(pollErr.Error(), 200)
						a.redraw()
					}
				})
				return
			}
			continue
		}
		errCount = 0
		if res == nil {
			continue
		}
		switch res.Status {
		case qq.QRScanned:
			scanned = true
			name, avatar := res.Account, res.Session.AvatarURL
			a.post(func() {
				if current() {
					l.prompted(music.SignInPrompt{
						Text:    "请在" + client + " 上确认登录",
						Scanned: true,
						Name:    name,
						Avatar:  avatar,
					}, nil, nil, nil)
					a.redraw()
				}
			})
		case qq.QRExpired:
			a.post(func() {
				if current() {
					l.err = "二维码已过期，请刷新"
					a.redraw()
				}
			})
			return
		case qq.QRRefused:
			a.post(func() {
				if current() {
					l.err = "已取消本次授权，可刷新重试"
					a.redraw()
				}
			})
			return
		case qq.QRConfirmed:
			sessCopy := res.Session
			name, avatar := res.Account, res.Session.AvatarURL
			diag.Note("qq unified qr confirmed")
			a.post(func() {
				if !current() {
					return
				}
				a.finishNativeQQ(l, current, sessCopy, name, avatar)
			})
			return
		}
	}
}

func (a *app) v12MyGoInfo(id string) (v12plugin.PluginInfo, bool) {
	if a.v12Plugins == nil {
		return v12plugin.PluginInfo{}, false
	}
	for _, info := range a.v12Plugins.List() {
		if info.Manifest.ID == id && info.Manifest.CompatFormat == "mygo" {
			return info, true
		}
	}
	return v12plugin.PluginInfo{}, false
}

func (a *app) invalidateV12MyGoAccount(id string) {
	if a.sourcesUI.authCache != nil {
		if st, ok := a.sourcesUI.authCache[id]; ok {
			st.checkedAt = time.Time{}
			a.sourcesUI.authCache[id] = st
		}
	}
}

func (a *app) refreshV12MyGoAccount(id string) pluginAuthCacheEntry {
	if a.v12Plugins == nil {
		return pluginAuthCacheEntry{}
	}
	if a.sourcesUI.authCache == nil {
		a.sourcesUI.authCache = map[string]pluginAuthCacheEntry{}
	}
	st := a.sourcesUI.authCache[id]
	if st.checking || (!st.checkedAt.IsZero() && time.Since(st.checkedAt) < 15*time.Second) {
		return st
	}
	st.checking = true
	st.checkedAt = time.Now()
	a.sourcesUI.authCache[id] = st
	mgr := a.v12Plugins
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		res, err := mgr.CallMyGoAccount(ctx, id)
		cancel()
		a.post(func() {
			cur := pluginAuthCacheEntry{
				loaded:    true,
				checking:  false,
				checkedAt: time.Now(),
			}
			if err == nil {
				cur.loggedIn = res.LoggedIn
				cur.accountName = res.AccountName
				cur.avatarURL = res.AvatarURL
			} else {
				cur.err = err.Error()
			}
			a.sourcesUI.authCache[id] = cur
			a.redraw()
		})
	}()
	return st
}

func (a *app) signOutV12MyGo(id string) {
	if a.v12Plugins == nil {
		return
	}
	mgr := a.v12Plugins
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := mgr.CallMyGoSignOut(ctx, id)
		cancel()
		a.post(func() {
			if err != nil {
				a.say("plugin", "退出登录失败："+clampText(err.Error(), 200))
				return
			}
			if a.sourcesUI.authCache == nil {
				a.sourcesUI.authCache = map[string]pluginAuthCacheEntry{}
			}
			a.sourcesUI.authCache[id] = pluginAuthCacheEntry{
				loaded:    true,
				checkedAt: time.Now(),
			}
			a.toast = "已退出登录"
			a.redraw()
		})
	}()
}

func (a *app) openV12MyGoLoginByID(id string) {
	info, ok := a.v12MyGoInfo(id)
	if id != "qq" && (!ok || a.v12Plugins == nil) {
		return
	}
	l := &a.pluginUI.login
	if l.cancel != nil {
		l.cancel()
	}
	a.cancelLogin()
	a.login.open = true
	a.login.pick = id
	a.login.leaving = false
	ctx, cancel := context.WithTimeout(context.Background(), pluginLoginTime)
	*l = pluginLogin{
		open:   true,
		gen:    l.gen + 1,
		v12ID:  id,
		name:   cmp0(info.Manifest.Name, id),
		cancel: cancel,
	}
	method := ""
	var methods []sourceplugin.SignInMethod
	if ok && a.v12Plugins != nil {
		for _, m := range a.v12Plugins.MyGoSignInMethods(id) {
			if m.ID != "" {
				methods = append(methods, sourceplugin.SignInMethod{ID: m.ID, Label: cmp0(m.Label, m.ID)})
			}
		}
	}
	if id == "qq" {
		l.name = "QQ 音乐"
		methods = buildQQSignInMethods(methods)
	}
	if len(methods) > 0 {
		l.methods = methods
		last := a.settings.SignInMethods[id]
		l.method = max(0, slices.IndexFunc(l.methods, func(m sourceplugin.SignInMethod) bool { return m.ID == last }))
		method = l.methods[l.method].ID
	}
	gen := l.gen
	current := func() bool { return gen == l.gen && l.open && a.login.open && a.login.pick == id }
	if id == "qq" && a.nativeQQLogin(ctx, cancel, method, l, current) {
		return
	}
	mgr := a.v12Plugins
	go func() {
		defer cancel()
		acct, err := mgr.CallMyGoSignIn(ctx, id, method, func(s v12plugin.MyGoSignInPrompt) {
			var code *qr.Code
			var picture *ui.Bitmap
			var bad error
			if s.QRImage != "" {
				picture, bad = qrPicture(s.QRImage)
			} else if s.QR != "" {
				code, bad = qr.Encode(s.QR, qr.Q)
			}
			a.post(func() {
				if current() {
					l.prompted(music.SignInPrompt{
						QR:      s.QR,
						QRImage: s.QRImage,
						Text:    s.Text,
						Name:    s.Name,
						Avatar:  s.Avatar,
						Scanned: s.Scanned,
					}, code, picture, bad)
				}
			})
		})
		a.post(func() {
			if !current() {
				return
			}
			if err != nil {
				l.err = pluginLoginError(err)
				return
			}
			if a.sourcesUI.authCache == nil {
				a.sourcesUI.authCache = map[string]pluginAuthCacheEntry{}
			}
			a.sourcesUI.authCache[id] = pluginAuthCacheEntry{
				loaded:      true,
				checkedAt:   time.Now(),
				loggedIn:    acct.LoggedIn,
				accountName: acct.AccountName,
				avatarURL:   acct.AvatarURL,
			}
			l.finished = true
			l.scanner = acct.AccountName
			l.avatar = acct.AvatarURL
			var prof *music.Account
			if acct.LoggedIn {
				prof = &music.Account{ID: id, Name: acct.AccountName, ImageURL: acct.AvatarURL}
			}
			if !a.loginWentThrough(id, prof) {
				time.AfterFunc(1200*time.Millisecond, func() {
					a.post(func() {
						if current() {
							l.open = false
						}
					})
				})
			}
		})
	}()
}

func (a *app) runV12MyGoAction(pluginID string, field v12plugin.ConfigField) {
	if a.v12Plugins == nil {
		return
	}
	resKey := "v12-action-" + pluginID + "-" + field.Key
	if a.pluginUI.acting == nil {
		a.pluginUI.acting = map[string]bool{}
	}
	if a.pluginUI.actionResults == nil {
		a.pluginUI.actionResults = map[string]pluginActionResult{}
	}
	if a.pluginUI.acting[resKey] {
		return
	}
	a.pluginUI.acting[resKey] = true
	delete(a.pluginUI.actionResults, resKey)
	mgr := a.v12Plugins
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginActionTime)
		said, err := mgr.CallMyGoAction(ctx, pluginID, field.Key)
		cancel()
		a.post(func() {
			delete(a.pluginUI.acting, resKey)
			if err != nil {
				msg := pluginError(err)
				a.pluginUI.actionResults[resKey] = pluginActionResult{text: msg, err: true}
				a.say("plugin", msg)
			} else if said != "" {
				msg := clampText(said, 200)
				a.pluginUI.actionResults[resKey] = pluginActionResult{text: msg, err: false}
				a.say("plugin", msg)
			}
			a.invalidateV12MyGoAccount(pluginID)
			a.redraw()
		})
	}()
}

// studioV12AuthBlock renders the exact same brand-tinted account card as
// studioUpstreamAuthBlock for v12 mygo-compat plugins (bilibili, kugou,
// bodian, fnos, qq, etc.) installed from the plugin market.
func (a *app) studioV12AuthBlock(k *settingsKit, info v12plugin.PluginInfo) {
	if a.v12Plugins == nil || info.Status != v12plugin.StatusEnabled {
		return
	}
	id := info.Manifest.ID
	if info.Manifest.CompatFormat != "mygo" || !a.v12Plugins.HasMyGoExport(id, "signIn") {
		return
	}
	c, ink := k.c, k.ink
	brand := a.sourceColor(id)
	name := cmp0(info.Manifest.Name, id)
	hint := studioAccountHint(id)

	if id == "qq" {
		st := a.refreshV12MyGoAccount(id)
		loggedIn, acctName, acctAvatar := st.loggedIn, st.accountName, st.avatarURL
		if _, qName, qAvatar, qOk := a.qqAccountInfo(); qOk {
			loggedIn = true
			if qName != "" {
				acctName = qName
			}
			if qAvatar != "" {
				acctAvatar = qAvatar
			}
		}
		status := "未登录"
		if loggedIn {
			status = "已登录"
		} else if st.checking && !st.loaded {
			status = "检查中"
		}
		a.studioAccountCard(k, id, name, acctAvatar, acctName, status, hint, loggedIn, st.checking && !st.loaded && !loggedIn, true, func() {
			if !loggedIn {
				if pillButton(c.Key("qq-v12-qr-btn"), iconQR, "QQ 扫码", brand, white).Height(32).PaddingX(14).Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				if settingButton(c.Key("qq-v12-wx-btn"), ink, "微信扫码", iconQR, false, false).Height(32).PaddingX(12).Clicked() {
					a.openQQUnifiedLogin("wechat", true)
				}
				if len(a.v12Plugins.MyGoSignInMethods(id)) > 0 {
					if k.button("qq-v12-web-login", "网页登录", nil, false, false).Clicked() {
						a.openQQUnifiedLogin("web", true)
					}
				}
				return
			}
			if pillButton(c.Key("qq-v12-rescan-btn"), iconRefresh, "重扫", brand, white).Height(32).PaddingX(14).Clicked() {
				a.openQQUnifiedLogin("qq", true)
			}
			k.confirm("qq-v12-signout", "退出登录", false, func() {
				a.signOutQQ()
			})
		})
		return
	}

	st := a.refreshV12MyGoAccount(id)
	loggedIn := st.loggedIn
	status := "未登录"
	loading := st.checking && !st.loaded && !loggedIn
	switch {
	case loggedIn:
		status = "已登录"
	case st.err != "":
		status = "读取失败"
	case loading:
		status = "检查中"
	}
	btnLabel := "扫码登录"
	btnIcon := iconQR
	if id == "fnos" {
		btnLabel = "登录"
		btnIcon = iconUser
	} else if loggedIn {
		btnLabel = "重新扫码"
		btnIcon = iconRefresh
	}
	if id == "fnos" && loggedIn {
		btnLabel = "切换账号"
		btnIcon = iconRefresh
	}
	canSignOut := a.v12Plugins.HasMyGoExport(id, "signOut")
	a.studioAccountCard(k, id, name, st.avatarURL, st.accountName, status, hint, loggedIn, loading, loggedIn && canSignOut, func() {
		if pillButton(c.Key("v12-sign-in-"+id), btnIcon, btnLabel, brand, white).Height(32).PaddingX(14).Clicked() {
			a.openV12MyGoLoginByID(id)
		}
		if loggedIn && canSignOut {
			k.confirm("v12-sign-out-"+id, "退出登录", false, func() {
				a.signOutV12MyGo(id)
			})
		}
	})
}
