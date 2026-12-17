package app

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/source/qq"
)

var (
	startQQQRLogin = qq.StartQRLogin
	pollQQQRLogin  = qq.PollQRLogin
)

// qqQRState holds the state for the direct QQ / WeChat QR login modal.
type qqQRState struct {
	open     bool
	gen      int
	channel  qq.QRChannel
	session  *qq.QRSession
	bmp      *ui.Bitmap
	status   qq.QRPollStatus
	account  string
	err      string
	finished bool
}

// qqLoginState 是设置页「QQ 音乐」那一栏的状态。
type qqLoginState struct {
	running   bool      // 正在等浏览器里完成登录
	uin       string    // 已登录的 QQ 号，空表示未登录
	expired   bool      // 登录专用浏览器给出的音乐凭据到期时间已过
	gen       uint64    // 避免旧登录回调覆盖退出或后续登录
	err       string    // 上一次登录的失败原因
	checkedAt time.Time // 上次读盘的时间，见 refreshQQLogin
	qr        qqQRState
}

// qqLoginTimeout 是等用户扫码/输密码的上限。太短会打断正常操作，
// 太长又会让用户以为卡住了。
const qqLoginTimeout = 3 * time.Minute

// refreshQQLogin 从磁盘读一次登录态。设置页每帧都会调，所以限流：
// 一秒最多读一次，登录/退出时会主动清掉 checkedAt 强制重读。
func (a *app) refreshQQLogin() {
	if a.qqLogin.running || time.Since(a.qqLogin.checkedAt) < time.Second {
		return
	}
	a.qqLogin.observe(qq.LoadSession(), time.Now())
	a.qqLogin.checkedAt = time.Now()
}

func (s *qqLoginState) observe(session qq.Session, now time.Time) {
	s.uin = qq.UIN(session.Cookie)
	s.expired = s.uin != "" && session.Expired(now)
}

func (a *app) applyQQSession(session qq.Session) error {
	if err := qq.SaveSession(session); err != nil {
		return err
	}
	// 换掉源里的 cookie，下一次搜索就用新身份，不用重启。
	multiBridge.SetQQSession(session)
	a.resetQQComments()
	a.qqLogin.observe(session, time.Now())
	a.qqLogin.checkedAt = time.Now()
	a.qqLogin.err = ""
	a.loadQQPlaylists()
	a.loadQQHome()
	return nil
}

// openQQQRLogin opens the direct QQ / WeChat QR login modal and starts polling.
func (a *app) openQQQRLogin(channel qq.QRChannel) {
	if channel != qq.QRChannelWeChat {
		channel = qq.QRChannelQQ
	}
	q := &a.qqLogin.qr
	q.gen++
	gen := q.gen
	*q = qqQRState{
		open:    true,
		gen:     gen,
		channel: channel,
	}
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		sess, err := startQQQRLogin(ctx, channel)
		cancel()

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
			q := &a.qqLogin.qr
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
			a.pollQQQR(gen, sess)
			a.redraw()
		})
	}()
}

func (a *app) pollQQQR(gen int, sess *qq.QRSession) {
	interval := sess.PollInterval
	if interval < 800*time.Millisecond {
		interval = 1500 * time.Millisecond
	}
	go func() {
		for {
			time.Sleep(interval)
			q := &a.qqLogin.qr
			if q.channel == "" {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
			res, err := pollQQQRLogin(ctx, sess)
			cancel()

			doneCh := make(chan bool, 1)
			a.post(func() {
				q := &a.qqLogin.qr
				if gen != q.gen || !q.open || q.finished {
					doneCh <- true
					return
				}
				if err != nil {
					log.Printf("[qq] qr poll: %v", err)
					doneCh <- false
					return
				}
				if res == nil {
					doneCh <- false
					return
				}
				q.status = res.Status
				if res.Account != "" {
					q.account = res.Account
				}
				switch res.Status {
				case qq.QRConfirmed:
					if saveErr := a.applyQQSession(res.Session); saveErr != nil {
						q.err = "登录态保存失败：" + saveErr.Error()
						doneCh <- true
						a.redraw()
						return
					}
					q.finished = true
					a.closeQQQRSoon(gen)
					doneCh <- true
					a.redraw()
				case qq.QRExpired, qq.QRRefused:
					doneCh <- true
					a.redraw()
				default:
					doneCh <- false
					a.redraw()
				}
			})
			if <-doneCh {
				return
			}
		}
	}()
}

func (a *app) closeQQQRSoon(gen int) {
	go func() {
		time.Sleep(1000 * time.Millisecond)
		a.post(func() {
			if gen == a.qqLogin.qr.gen {
				a.qqLogin.qr.open = false
				a.toast = "已保存 QQ 音乐登录凭据"
				a.redraw()
			}
		})
	}()
}

// qqQRDialog renders the QQ / WeChat dual-channel QR login dialog with a
// secondary fallback link to the legacy browser / WebView login flow.
func (a *app) qqQRDialog(c *ui.Context) {
	p := a.pal
	q := &a.qqLogin.qr
	a.dialog(c, "qq-qr-login", 0.35, &q.open, func(panel ui.Element) {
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
			sub = "你已取消本次授权，可刷新重试"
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
					btn := ui.ButtonBase(c.Key("qq-ch-"+string(ch.id))).Height(30).PaddingX(14).Radius(999).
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
			q.gen++
			q.open = false
			a.startQQLogin()
		}
	})
}

// startQQLogin 打开浏览器让用户走官方登录，后台轮询登录态（备用方式）。
func (a *app) startQQLogin() {
	if a.qqLogin.running {
		return
	}
	a.qqLogin.running, a.qqLogin.err = true, ""
	a.qqLogin.gen++
	gen := a.qqLogin.gen
	a.qqLogin.checkedAt = time.Time{}
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), qqLoginTimeout)
		defer cancel()
		old := qq.LoadSession()
		session, err := qq.LoginSessionWithBrowser(ctx, qqLoginTimeout, old.Cookie)

		a.post(func() {
			if gen != a.qqLogin.gen {
				return
			}
			a.qqLogin.running = false
			if err != nil {
				a.qqLogin.err = qqLoginMessage(err)
				a.redraw()
				return
			}
			if saveErr := a.applyQQSession(session); saveErr != nil {
				a.qqLogin.err = "登录态保存失败：" + saveErr.Error()
				a.redraw()
				return
			}
			a.toast = "已保存 QQ 音乐登录凭据"
			a.redraw()
		})
	}()
}

// qqLoginMessage 把错误翻成用户看得懂的话。
func qqLoginMessage(err error) string {
	switch {
	case err == qq.ErrNoBrowser:
		return "没有找到 Edge 或 Chrome，无法打开登录页"
	case err == qq.ErrLoginTimeout:
		return "等待登录超时，请重试"
	case err == context.DeadlineExceeded:
		return "等待登录超时，请重试"
	default:
		return "登录失败：" + err.Error()
	}
}

// signOutQQ 忘掉 QQ 登录态。曲目立即失效，搜索退回匿名（QQ 结果为空）。
func (a *app) signOutQQ() {
	if err := qq.ClearCookie(); err != nil {
		a.toast = "退出登录失败：" + err.Error()
		a.redraw()
		return
	}
	multiBridge.SetQQCookie("")
	a.resetQQComments()
	a.qqLogin.gen++
	a.qqLogin.qr.gen++
	a.qqLogin.qr.open = false
	a.qqLogin.running = false
	a.qqLogin.uin, a.qqLogin.err = "", ""
	a.qqLogin.expired = false
	a.qqLogin.checkedAt = time.Time{}
	a.qqPlGen++
	a.qqPlaylists = nil
	a.qqHomeGen++
	a.qqDaily = nil
	a.loadQQHome()
	a.toast = "已退出 QQ 音乐"
	a.redraw()
}

// loadQQPlaylists refreshes the signed-in QQ user's playlists in the sidebar.
func (a *app) loadQQPlaylists() {
	a.qqPlGen++
	gen := a.qqPlGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		pls, err := multiBridge.QQUserPlaylists(ctx)
		if err != nil {
			return
		}
		a.post(func() {
			if gen != a.qqPlGen {
				return
			}
			a.qqPlaylists = pls
			a.redraw()
		})
	}()
}

// loadQQHome refreshes QQ daily recommended songs and recommended playlists for the home page.
func (a *app) loadQQHome() {
	a.qqHomeGen++
	gen := a.qqHomeGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		daily, _ := fetchQQDailySongs(ctx)
		rec, _ := fetchQQRecPlaylists(ctx, 20)
		a.post(func() {
			if gen != a.qqHomeGen {
				return
			}
			a.qqDaily = daily
			a.qqRecPlaylists = rec
			a.redraw()
		})
	}()
}

func formatQQChannelHint(ch qq.QRChannel) string {
	if strings.EqualFold(string(ch), string(qq.QRChannelWeChat)) {
		return "微信"
	}
	return "QQ"
}
