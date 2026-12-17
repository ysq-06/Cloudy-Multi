package app

import (
	"context"
	"time"

	"netease-music-mygo/internal/source/qq"
)

// qqLoginState 是设置页「QQ 音乐」那一栏的状态。
type qqLoginState struct {
	running   bool      // 正在等浏览器里完成登录
	uin       string    // 已登录的 QQ 号，空表示未登录
	expired   bool      // 登录专用浏览器给出的音乐凭据到期时间已过
	gen       uint64    // 避免旧登录回调覆盖退出或后续登录
	err       string    // 上一次登录的失败原因
	checkedAt time.Time // 上次读盘的时间，见 refreshQQLogin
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

// startQQLogin 打开浏览器让用户走官方登录，后台轮询登录态。
//
// 为什么非得借浏览器：QQ 音乐的登录态只有它自己的网页流程能给
// （扫码换 musickey 那一跳参数对不上），本程序没有内嵌浏览器。
// 启动的是独立配置目录的实例，不读用户日常浏览器的数据。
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
			if err := qq.SaveSession(session); err != nil {
				a.qqLogin.err = "登录态保存失败：" + err.Error()
				a.redraw()
				return
			}
			// 换掉源里的 cookie，下一次搜索就用新身份，不用重启。
			multiBridge.SetQQSession(session)
			a.resetQQComments()
			a.qqLogin.observe(session, time.Now())
			a.loadQQPlaylists()
			a.loadQQHome()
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
