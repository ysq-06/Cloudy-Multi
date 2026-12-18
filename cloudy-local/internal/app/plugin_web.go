package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/sourceplugin"
)

// WebViews share cookies. Ask before giving a plugin any existing session.
func pluginWebSignIn(o plugin.WebSignIn) (string, error) {
	if !mygo.WebViewAvailable() {
		return "", music.ErrUnsupported
	}
	site, err := url.Parse(o.CookiesOf)
	if err != nil {
		return "", err
	}
	page, err := url.Parse(o.URL)
	if err != nil {
		return "", err
	}
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Title:   "插件网页登录",
		Message: fmt.Sprintf("允许插件 %s 读取 %s 的登录 Cookie？", o.Plugin, site.Host),
		Detail:  "将打开 " + page.Host + "，已登录的会话也会交给此插件。",
		Buttons: []string{"取消", "允许"},
	})
	if err != nil {
		return "", err
	}
	if result.Button != 1 {
		return "", context.Canceled
	}
	w := mygo.NewWindow(mygo.WindowOptions{Title: o.Plugin + " · 登录", URL: o.URL, Width: 520, Height: 720, Page: mygo.PageOptions{UserAgent: o.UserAgent}})
	if w == nil {
		return "", context.Canceled
	}
	defer w.Destroy()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(5 * time.Minute)
	defer timeout.Stop()
	for {
		select {
		case <-timeout.C:
			return "", context.DeadlineExceeded
		case <-tick.C:
			if w.IsDestroyed() {
				return "", context.Canceled
			}
			cookies, err := mygo.Cookies.List(mygo.CookieFilter{URL: o.CookiesOf})
			if err != nil {
				return "", err
			}
			seen := map[string]bool{}
			var pairs []string
			for _, c := range cookies {
				seen[c.Name] = c.Value != ""
				pairs = append(pairs, c.Name+"="+c.Value)
			}
			ready := true
			for _, k := range o.Until {
				ready = ready && seen[k]
			}
			if ready {
				return strings.Join(pairs, "; "), nil
			}
		}
	}
}
