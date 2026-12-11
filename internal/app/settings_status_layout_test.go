package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQQSettingsStatusKeepsTitleHorizontal(t *testing.T) {
	a := newTestApp()
	const status = "未登录"
	const detail = "登录后可以搜索并播放 QQ 音乐的曲目；不登录也能用，但 QQ 的结果会被服务端限流"
	for _, width := range []int{420, 824} {
		tt := ui.NewTester(func(c *ui.Context) {
			k := &settingsKit{c: c, a: a, plain: true}
			k.stateRow(status, detail, func() { ui.PrimaryButton(c.Key("login"), "登录") })
		}, width, 200)
		tt.Frame()
		title, titleOK := tt.Find(status)
		desc, descOK := tt.Find(detail)
		button, buttonOK := tt.Find("登录")
		if !titleOK || !descOK || !buttonOK || title.W < 40 || desc.Y < title.Y+title.H-1 || button.X < desc.X+desc.W-1 {
			t.Fatalf("width %d: expected title above detail and clear button; title=%+v, detail=%+v, button=%+v", width, title, desc, button)
		}
	}
}
