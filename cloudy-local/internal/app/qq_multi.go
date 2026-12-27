package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/music"
	v12plugin "netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/qq"
)

type qqQRState struct {
	open     bool
	gen      int
	channel  qq.QRChannel
	session  *qq.QRSession
	bmp      *ui.Bitmap
	status   qq.QRPollStatus
	account  string
	avatar   string
	err      string
	finished bool
	cancel   context.CancelFunc
}

var qqProfileFetchAllowed = func(a *app) bool { return a.win != nil }

// nativeQQRef returns the active built-in QQ Music RefSource, if initialized.
var nativeQQRef func() music.Source

// initQQSource mounts Cloudy Multi's native QQ Music RefSource into the global
// music.Sources registry so search, streaming, lyrics, and playlists resolve QQ refs.
func (a *app) initQQSource() {
	var restored qq.Session
	if !isolatedProfile && (a.settings.path == "" || !strings.HasPrefix(a.settings.path, os.TempDir())) {
		if disk := qq.LoadSession(); strings.TrimSpace(disk.Cookie) != "" {
			if a.settings.QQCookie == "" || strings.TrimSpace(a.settings.QQCookie) == strings.TrimSpace(disk.Cookie) {
				restored = disk
			}
		}
	}
	if a.qqClient == nil {
		if restored.Cookie != "" {
			a.qqClient = qq.New(restored.Cookie)
			a.qqClient.SetSession(restored)
		} else {
			a.qqClient = qq.New(a.settings.QQCookie)
		}
	} else if restored.Cookie != "" {
		a.qqClient.SetSession(restored)
	} else {
		a.qqClient.SetCookie(a.settings.QQCookie)
	}
	a.qqRef = a.qqClient.AsMusicSource()
	nativeQQRef = func() music.Source { return a.qqRef }
	sources.Set(a.qqRef)
}

func (a *app) qqAccountInfo() (uin, displayName, avatarURL string, ok bool) {
	if a.qqRef != nil {
		if acc, err := a.qqRef.Account(context.Background()); err == nil && acc != nil && strings.TrimSpace(acc.ID) != "" {
			ok = true
			uin = strings.TrimSpace(acc.ID)
			displayName = strings.TrimSpace(acc.Name)
			avatarURL = strings.TrimSpace(acc.ImageURL)
		}
	}
	if upPl := a.plugins.installed["qq"]; upPl != nil && pluginActive(upPl) {
		if upSt, exists := a.sourcesUI.upstreamAuthCache["qq"]; exists && upSt.loggedIn {
			ok = true
			upName := strings.TrimSpace(upSt.accountName)
			if upName != "" && (displayName == "" || displayName == uin || displayName == "QQ "+uin) {
				displayName = upName
			}
			if avatarURL == "" && upSt.avatarURL != "" {
				avatarURL = strings.TrimSpace(upSt.avatarURL)
			}
		}
	}
	if !ok {
		return "", "", "", false
	}
	if displayName == "" || displayName == uin {
		if uin != "" {
			displayName = "QQ " + uin
		} else {
			displayName = "QQ 音乐"
		}
	}
	if avatarURL == "" && uin != "" {
		avatarURL = qq.DefaultAvatarURL(uin)
	}
	return uin, displayName, avatarURL, true
}

func (a *app) refreshQQProfile() {
	if !qqProfileFetchAllowed(a) || a.qqClient == nil {
		return
	}
	uin, displayName, avatarURL, ok := a.qqAccountInfo()
	if !ok || uin == "" {
		return
	}
	hasRealNick := displayName != "" && displayName != "QQ "+uin && displayName != "QQ 音乐"
	if a.v12UI.qqProfileChecking {
		return
	}
	if a.v12UI.qqProfileCheckedUIN == uin && hasRealNick && avatarURL != "" {
		return
	}
	if a.v12UI.qqProfileCheckedUIN == uin && time.Since(a.v12UI.qqProfileCheckedAt) < 15*time.Second {
		return
	}
	a.v12UI.qqProfileChecking = true
	a.v12UI.qqProfileCheckedUIN = uin
	a.v12UI.qqProfileCheckedAt = time.Now()
	client := a.qqClient
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		nick, avatar, err := client.FetchUserProfile(ctx)
		a.post(func() {
			a.v12UI.qqProfileChecking = false
			if err != nil {
				return
			}
			sess := client.Session()
			if (nick != "" || avatar != "") && sess.Cookie != "" && !isolatedProfile && (a.settings.path == "" || !strings.HasPrefix(a.settings.path, os.TempDir())) {
				_ = qq.SaveSession(sess)
			}
			if nick != "" || avatar != "" {
				a.redraw()
			}
		})
	}()
}

func (a *app) setQQCookie(cookie string) {
	a.setQQSession(qq.Session{Cookie: cookie})
}

func (a *app) setQQSession(sess qq.Session) {
	a.qqGen++
	a.resetPlaybackAccount("qq")
	a.qqLiked, a.qqLikesLoaded, a.qqLikesLoading = nil, false, false
	a.clearQQLikeEdits()
	trimmed := strings.TrimSpace(sess.Cookie)
	sess.Cookie = trimmed
	a.settings.QQCookie = trimmed
	if a.qqClient == nil {
		a.initQQSource()
	}
	if a.qqClient != nil {
		a.qqClient.SetSession(sess)
	}
	if trimmed != "" && !isolatedProfile && (a.settings.path == "" || !strings.HasPrefix(a.settings.path, os.TempDir())) {
		_ = qq.SaveSession(sess)
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) {
		_ = a.pluginJob(func() (func(), error) {
			err := p.SetSetting("cookie", trimmed)
			return func() {
				a.invalidateUpstreamPluginAccountCache("qq")
				a.resetPlaybackAccount("qq")
				a.refreshUpstreamPluginAccount("qq")
				a.redraw()
			}, err
		})
	}
	if info, ok := a.v12MyGoInfo("qq"); ok && info.Status == v12plugin.StatusEnabled {
		a.invalidateV12MyGoAccount("qq")
		mgr := a.v12Plugins
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			_ = mgr.CallMyGoSetSetting(ctx, "qq", "cookie", trimmed)
			cancel()
			a.post(func() {
				a.invalidateV12MyGoAccount("qq")
				a.resetPlaybackAccount("qq")
				a.refreshV12MyGoAccount("qq")
				a.redraw()
			})
		}()
	}
	a.v12UI.qqProfileCheckedUIN = ""
	a.v12UI.qqProfileChecking = false
	a.changed()
	clearAggSearchCache()
	a.searches = map[route]*searchData{}
	if a.route.page == pageSearch {
		a.load(a.route)
	}
	a.loadHome()
	a.loadQQPlaylists()
	a.refreshQQProfile()
	a.redraw()
}

func (a *app) signOutQQ() {
	a.qqGen++
	a.resetPlaybackAccount("qq")
	a.qqLiked, a.qqLikesLoaded, a.qqLikesLoading = nil, false, false
	a.clearQQLikeEdits()
	if a.qqRef != nil {
		_ = a.qqRef.SignOut(context.Background())
	}
	a.settings.QQCookie = ""
	delete(a.sourcesUI.authCache, "qq")
	delete(a.sourcesUI.upstreamAuthCache, "qq")
	a.v12UI.qqCookieDraft = ""
	a.v12UI.qqProfileCheckedUIN = ""
	a.v12UI.qqProfileChecking = false
	a.qqPlGen++
	a.qqPlaylists = nil
	a.qqPlExpanded = nil
	a.scheduleStartupSnapshotSave()
	if !isolatedProfile && (a.settings.path == "" || !strings.HasPrefix(a.settings.path, os.TempDir())) {
		_ = qq.ClearCookie()
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) {
		displayName := strings.TrimSpace(p.Info().Name)
		if displayName == "" {
			displayName = "qq"
		}
		go func() {
			_ = p.SetSetting("cookie", "")
			var signOutErr error
			if p.Can("signOut") {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				signOutErr = p.SignOut(ctx)
				cancel()
			}
			a.post(func() {
				if signOutErr != nil {
					a.say("plugin", "退出登录失败："+signOutErr.Error())
					return
				}
				if a.sourcesUI.upstreamAuthCache == nil {
					a.sourcesUI.upstreamAuthCache = make(map[string]pluginAuthCacheEntry)
				}
				a.sourcesUI.upstreamAuthCache["qq"] = pluginAuthCacheEntry{
					loaded:    true,
					loggedIn:  false,
					checkedAt: time.Now(),
				}
				a.toast = "已退出 " + displayName + " 登录"
				a.redraw()
			})
		}()
	}
	if info, ok := a.v12MyGoInfo("qq"); ok && info.Status == v12plugin.StatusEnabled {
		displayName := strings.TrimSpace(info.Manifest.Name)
		if displayName == "" {
			displayName = "qq"
		}
		if a.sourcesUI.authCache == nil {
			a.sourcesUI.authCache = make(map[string]pluginAuthCacheEntry)
		}
		a.sourcesUI.authCache["qq"] = pluginAuthCacheEntry{
			loaded:    true,
			loggedIn:  false,
			checkedAt: time.Now(),
		}
		mgr := a.v12Plugins
		alreadyToasted := a.plugins.installed["qq"] != nil && pluginActive(a.plugins.installed["qq"])
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			_ = mgr.CallMyGoSetSetting(ctx, "qq", "cookie", "")
			var signOutErr error
			if mgr.HasMyGoExport("qq", "signOut") {
				signOutErr = mgr.CallMyGoSignOut(ctx, "qq")
			}
			cancel()
			a.post(func() {
				if signOutErr != nil {
					a.say("plugin", "退出登录失败："+signOutErr.Error())
					return
				}
				if a.sourcesUI.authCache == nil {
					a.sourcesUI.authCache = make(map[string]pluginAuthCacheEntry)
				}
				a.sourcesUI.authCache["qq"] = pluginAuthCacheEntry{
					loaded:    true,
					loggedIn:  false,
					checkedAt: time.Now(),
				}
				if !alreadyToasted {
					a.toast = "已退出 " + displayName + " 登录"
				}
				a.redraw()
			})
		}()
	}
	a.changed()
	clearAggSearchCache()
	a.searches = map[route]*searchData{}
	if a.route.page == pageSearch {
		a.load(a.route)
	}
	a.redraw()
}

func (a *app) qqLoggedInState() bool {
	_, ok := a.qqLoggedIn()
	return ok
}

func (a *app) addToQQPlaylist(playlistID, playlistName string, song music.Track) {
	if a.qqRef == nil || !a.qqLoggedInState() {
		a.say("playlist-add", "请先登录 QQ 音乐")
		return
	}
	qqRef := music.Ref{Source: "qq", ID: playlistID}
	if a.playlistContainsAll(qqRef, []music.Track{song}) {
		a.say("playlist-add", "歌曲已在歌单中")
		return
	}
	src := a.qqRef
	gen := a.qqGen
	if song.Source == "qq" {
		go func() {
			ctx, cancel := sourceContext()
			defer cancel()
			err := src.AddToPlaylist(music.WithTracks(ctx, song), playlistID, []string{song.ID})
			a.post(func() {
				if gen != a.qqGen {
					return
				}
				if errors.Is(err, music.ErrInPlaylist) {
					a.say("playlist-add", "歌曲已在歌单中")
					return
				}
				if err != nil {
					a.say("playlist-add", likeFailedForSource(song.Ref(), err, "添加到 QQ 歌单失败，请稍后重试"))
					return
				}
				a.say("playlist-add", "已添加到 QQ 歌单「"+playlistName+"」")
				a.loadQQPlaylists()
			})
		}()
		return
	}
	a.say("playlist-add", "正在匹配 QQ 音乐对应歌曲…")
	post := postPlaylistAdd
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		matched, ok := resolveTrackForPlaylist(a, ctx, song, "qq")
		if !ok {
			post(a, func() {
				if gen == a.qqGen {
					a.say("playlist-add", "在 QQ 音乐未找到对应歌曲，可添加到聚合歌单")
				}
			})
			return
		}
		if matched.Source == "" {
			matched.Source = "qq"
		}
		err := src.AddToPlaylist(music.WithTracks(ctx, matched), playlistID, []string{matched.ID})
		post(a, func() {
			if gen != a.qqGen {
				return
			}
			if errors.Is(err, music.ErrInPlaylist) {
				a.rememberPeerTrack(song, "qq", matched)
				a.say("playlist-add", "歌曲已在歌单中")
				return
			}
			if err != nil {
				a.say("playlist-add", likeFailedForSource(matched.Ref(), err, "添加到 QQ 歌单失败，请稍后重试"))
				return
			}
			a.rememberPeerTrack(song, "qq", matched)
			a.say("playlist-add", "已匹配并添加到 QQ 歌单「"+playlistName+"」")
			a.loadQQPlaylists()
		})
	}()
}

func (a *app) loadQQHearts() {
	if a.qqLikesLoaded || a.qqLikesLoading || a.qqRef == nil || !a.qqLoggedInState() {
		return
	}
	a.qqLikesLoading = true
	gen, src := a.qqGen, a.qqRef
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		liked, err := src.LikedIDs(ctx)
		a.post(func() {
			if gen != a.qqGen {
				return
			}
			a.qqLikesLoading = false
			if err != nil {
				return
			}
			a.qqLiked = make(map[music.Ref]bool, len(liked))
			for id := range liked {
				ref := music.Ref{Source: "qq", ID: id}
				if a.likeEdits == nil || a.likeEdits[ref] == nil {
					a.qqLiked[ref] = true
				}
			}
			a.qqLikesLoaded = true
			a.redraw()
		})
	}()
}

var fetchQQPlaylists = defaultFetchQQPlaylists

func defaultFetchQQPlaylists(a *app) ([]music.Playlist, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var firstPls []music.Playlist
	var firstErr error
	if a.qqRef != nil {
		pls, err := a.qqRef.Playlists(ctx)
		if err == nil && len(pls) > 0 {
			return pls, nil
		}
		firstPls, firstErr = pls, err
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) && p.Can("playlists") {
		if pls, err := p.Playlists(ctx); err == nil {
			return pls, nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return firstPls, nil
}

func (a *app) qqSideAvailable() bool {
	if len(a.qqPlaylists) > 0 {
		return true
	}
	if _, ok := a.qqLoggedIn(); ok {
		return true
	}
	if p := a.plugins.installed["qq"]; p != nil && pluginActive(p) && p.Can("playlists") && a.sourcesUI.upstreamAuthCache["qq"].loggedIn {
		return true
	}
	return false
}

func (a *app) loadQQPlaylists() {
	if !a.qqSideAvailable() {
		return
	}
	a.qqPlGen++
	gen := a.qqPlGen
	a.qqPlAt = time.Now()
	go func() {
		pls, err := fetchQQPlaylists(a)
		a.post(func() {
			if gen != a.qqPlGen {
				return
			}
			if err == nil {
				a.qqPlaylists = pls
				a.loadQQHearts()
				a.scheduleStartupSnapshotSave()
				a.redraw()
				return
			}
			if errors.Is(err, music.ErrSignIn) || errors.Is(err, music.ErrNoCopyright) {
				a.qqPlaylists = nil
				a.redraw()
			}
		})
	}()
}

func (a *app) refreshQQPlaylists(now time.Time) {
	if a.win == nil || !a.qqSideAvailable() || now.Sub(a.qqPlAt) < personalRefreshGap {
		return
	}
	a.loadQQPlaylists()
}

func (a *app) startQQBrowserLogin() {
	if a.v12UI.qqBrowserBusy {
		return
	}
	a.v12UI.qqBrowserBusy = true
	a.toast = "正在打开 QQ 音乐浏览器登录窗口…"
	a.redraw()
	prev := a.settings.QQCookie
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		sess, err := qq.LoginSessionWithBrowser(ctx, 3*time.Minute, prev)
		a.post(func() {
			a.v12UI.qqBrowserBusy = false
			if err != nil {
				diag.Note("qq browser login failed: %v", err)
				a.say("qq-login", "QQ 浏览器登录失败："+err.Error())
			} else if strings.TrimSpace(sess.Cookie) == "" {
				diag.Note("qq browser login: empty cookie")
				a.say("qq-login", "未获取到有效的 QQ 音乐登录 Cookie")
			} else {
				diag.Note("qq browser login succeeded")
				a.setQQSession(sess)
				a.say("qq-login", "QQ 音乐浏览器登录成功")
			}
			a.redraw()
		})
	}()
}

func (a *app) qqLoggedIn() (string, bool) {
	if a.qqRef == nil {
		return "", false
	}
	acc, err := a.qqRef.Account(context.Background())
	if err != nil || acc == nil || acc.ID == "" {
		return "", false
	}
	return acc.ID, true
}

func (a *app) closeQQQRLogin() {
	q := &a.v12UI.qqQR
	q.gen++
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
	q.open = false
	a.redraw()
}

func (a *app) openQQQRLogin(channel qq.QRChannel) {
	if channel != qq.QRChannelWeChat {
		channel = qq.QRChannelQQ
	}
	q := &a.v12UI.qqQR
	if q.cancel != nil {
		q.cancel()
	}
	q.gen++
	gen := q.gen
	ctx, cancel := context.WithCancel(context.Background())
	*q = qqQRState{
		open:    true,
		gen:     gen,
		channel: channel,
		cancel:  cancel,
	}
	a.redraw()

	go func() {
		startCtx, startCancel := context.WithTimeout(ctx, 12*time.Second)
		sess, err := qq.StartQRLogin(startCtx, channel)
		startCancel()

		var bmp *ui.Bitmap
		if err == nil && sess != nil && len(sess.ImagePNG) > 0 {
			if img, _, decErr := image.Decode(bytes.NewReader(sess.ImagePNG)); decErr == nil {
				bmp = ui.NewBitmap(img)
			} else {
				err = decErr
			}
		}
		if err == nil && (sess == nil || bmp == nil) {
			err = context.DeadlineExceeded
		}
		a.post(func() {
			q := &a.v12UI.qqQR
			if gen != q.gen || !q.open {
				return
			}
			if err != nil {
				q.err = "无法获取二维码：" + err.Error()
				a.redraw()
				return
			}
			q.session = sess
			q.bmp = bmp
			q.status = qq.QRWaiting
			a.pollQQQR(ctx, gen, sess)
			a.redraw()
		})
	}()
}

func (a *app) pollQQQR(parent context.Context, gen int, sess *qq.QRSession) {
	interval := sess.PollInterval
	if interval < 800*time.Millisecond {
		interval = 1500 * time.Millisecond
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		errCount := 0
		for {
			select {
			case <-parent.Done():
				return
			case <-ticker.C:
			}
			pCtx, pCancel := context.WithTimeout(parent, 16*time.Second)
			res, err := qq.PollQRLogin(pCtx, sess)
			pCancel()

			doneCh := make(chan bool, 1)
			a.post(func() {
				q := &a.v12UI.qqQR
				if gen != q.gen || !q.open || q.finished {
					doneCh <- true
					return
				}
				if err != nil {
					errCount++
					log.Printf("[qq] qr poll: %v", err)
					diag.Note("qq qr poll (%s, status=%s): %v", sess.Channel, q.status, err)
					if q.status == qq.QRScanned || errCount >= 3 {
						q.err = err.Error()
						a.redraw()
						doneCh <- true
						return
					}
					doneCh <- false
					return
				}
				errCount = 0
				if res == nil {
					doneCh <- false
					return
				}
				q.status = res.Status
				if res.Account != "" {
					q.account = res.Account
				}
				if res.Session.AvatarURL != "" {
					q.avatar = res.Session.AvatarURL
				}
				switch res.Status {
				case qq.QRConfirmed:
					q.finished = true
					diag.Note("qq qr confirmed (%s)", sess.Channel)
					a.setQQSession(res.Session)
					a.toast = "已保存 QQ 音乐登录凭据"
					go func() {
						time.Sleep(900 * time.Millisecond)
						a.post(func() {
							if a.v12UI.qqQR.gen == gen {
								a.closeQQQRLogin()
							}
						})
					}()
					doneCh <- true
				case qq.QRExpired, qq.QRRefused:
					doneCh <- true
				default:
					doneCh <- false
				}
				a.redraw()
			})
			select {
			case stop := <-doneCh:
				if stop {
					return
				}
			case <-parent.Done():
				return
			}
		}
	}()
}

func (a *app) qqQRDialog(c *ui.Context) {
	p := a.pal
	q := &a.v12UI.qqQR
	open := q.open
	a.dialog(c, "qq-qr-login", 0.35, &open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		panel.Width(356).Padding(26, 28, 24, 28).Gap(6).AlignItems(ui.Center)

		title := "QQ 音乐扫码登录"
		sub := "请使用手机 QQ 扫描二维码"
		if q.channel == qq.QRChannelWeChat {
			sub = "请使用微信扫描二维码"
		}
		switch {
		case q.finished:
			title = "登录成功"
			if q.account != "" {
				sub = "已登录：" + q.account
			} else {
				sub = "已保存 QQ 音乐登录凭据"
			}
		case q.err != "":
			sub = q.err
		case q.status == qq.QRScanned:
			title = "扫描成功"
			sub = "请在手机上确认登录"
		case q.status == qq.QRExpired:
			sub = "二维码已过期，请刷新"
		case q.status == qq.QRRefused:
			sub = "已取消本次授权，可刷新重试"
		}

		ui.Text(c, title).FontSize(20).FontWeight(700)
		if !q.finished {
			ui.Row(c.Key("qq-qr-channels")).Gap(8).Margin(4, 0, 6, 0).Children(func() {
				for _, ch := range []struct {
					id    qq.QRChannel
					label string
				}{
					{qq.QRChannelQQ, "QQ 扫码"},
					{qq.QRChannelWeChat, "微信扫码"},
				} {
					active := q.channel == ch.id
					bg, fg := p.hover.Over(p.bg), p.text
					if active {
						bg, fg = p.accent, p.onAccent
					}
					btn := ui.ButtonBase(c.Key("qq-ch-" + string(ch.id))).Height(30).PaddingX(14).Radius(999).
						Background(bg).TextColor(fg).FocusRing(false).Label(ch.label)
					btn.Children(func() {
						ui.Text(c, ch.label).FontSize(12.5).FontWeight(600).SingleLine()
					})
					if btn.Clicked() && !active {
						a.openQQQRLogin(ch.id)
					}
				}
			})
		}
		ui.Text(c, sub).FontSize(13).TextColor(p.muted).TextAlign(ui.Center).Margin(0, 0, 12, 0)

		ui.Box(c).Size(212, 212).Radius(14).Background(ui.RGB(255, 255, 255)).Border(1, p.hairline).Children(func() {
			if q.bmp != nil {
				opacity := float32(1)
				if q.status == qq.QRScanned || q.status == qq.QRExpired || q.status == qq.QRRefused || q.finished || q.err != "" {
					opacity = 0.14
				}
				ui.Box(c).Padding(8).Fill().Opacity(opacity).Children(func() {
					ui.Image(c, q.bmp).Fill().Fit(ui.Contain)
				})
			} else if q.err == "" {
				s := shimmer{base: ui.RGBA(0, 0, 0, 0.08), sheen: ui.RGBA(0, 0, 0, 0.03)}.in(c)
				qrSkeleton(c, s, 14).Absolute().Top(0).Left(0).Right(0).Bottom(0)
			}
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Children(func() {
				if (q.finished || q.status == qq.QRScanned) && q.avatar != "" {
					a.avatar(c, q.avatar, 44, ui.RGBA(0, 0, 0, 0.08))
				}
				switch {
				case q.finished:
					ui.Text(c, "登录成功").FontSize(15).FontWeight(700).TextColor(ui.Hex("#1d1d1f"))
				case q.status == qq.QRScanned:
					ui.Text(c, "已扫码，请在手机确认").FontSize(13).FontWeight(600).TextColor(ui.Hex("#1d1d1f"))
				case q.status == qq.QRExpired || q.status == qq.QRRefused || q.err != "":
					if pillButton(c.Key("qq-qr-refresh"), iconRefresh, "刷新二维码", p.accent, p.onAccent).Clicked() {
						a.openQQQRLogin(q.channel)
					}
				}
			})
		})

		ui.Text(c, "优先支持手机 QQ 与微信直接扫码").FontSize(11.5).TextColor(p.faint).Margin(14, 0, 0, 0)
		if !q.finished && textLink(c.Key("qq-qr-browser-fallback"), "使用浏览器 / WebView 登录（备用）", p.muted).Clicked() {
			a.closeQQQRLogin()
			a.startQQBrowserLogin()
		}
	})
	if !open && q.open {
		a.closeQQQRLogin()
	}
}

// settingsQQAccountGroup renders the v1.11 QQ Music account card inside
// Settings -> Account.
func (a *app) settingsQQAccountGroup(k *settingsKit) {
	k.group("QQ 音乐", func() {
		a.settingsQQAccountRows(k)
	})
}

// settingsQQAccountRows renders the v1.11 QQ Music login controls (primary
// QR scan with QQ/WeChat channels + browser/WebView fallback).
func (a *app) settingsQQAccountRows(k *settingsKit) {
	c, ink := k.c, k.ink
	uin, name, avatarURL, logged := a.qqAccountInfo()
	if logged {
		a.refreshQQProfile()
	}
	switch {
	case a.v12UI.qqBrowserBusy:
		k.stateRow("正在等待登录", "请在浏览器窗口完成 QQ 登录",
			func() {
				ui.PrimaryButton(c.Key("qq-waiting"), "等待登录…").Disabled(true).Opacity(0.6)
			})
	case !logged || uin == "":
		k.row("未登录", "优先支持 QQ / 微信直接扫码登录，保留浏览器 / WebView 登录备用；不登录也可匿名搜歌", func() {
			if ui.PrimaryButton(c.Key("qq-qr-login"), "扫码登录").Clicked() {
				a.openQQUnifiedLogin("qq", true)
			}
			if ui.Button(c.Key("qq-browser-login"), "浏览器登录（备用）").Clicked() {
				a.startQQBrowserLogin()
			}
		})
	default:
		desc := "已保存 QQ 登录凭据"
		if name != "QQ "+uin && uin != "" {
			desc = "已登录 QQ 账号 · " + uin
		}
		k.block("QQ 音乐 已登录 退出登录 "+name+" "+uin, func() {
			ui.Row(c).Padding(16, 20).Gap(14).AlignItems(ui.Center).Children(func() {
				if avatarURL != "" {
					a.avatar(c, avatarURL, 44, ink.press)
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, name).FontSize(16).FontWeight(700).SingleLine()
					ui.Text(c, desc).FontSize(12.5).TextColor(ink.muted)
				})
				if ui.Button(c.Key("qq-qr-relogin"), "重新扫码").Clicked() {
					a.openQQUnifiedLogin("qq", true)
				}
				if ui.Button(c.Key("qq-relogin"), "浏览器备用").Clicked() {
					a.startQQBrowserLogin()
				}
				if b := k.button("qq-logout", "退出登录", iconSignOut, false, true); b.Clicked() {
					a.growFrom("sign-out", b, 14)
					a.signOutQQ()
				}
			})
		})
	}
}
