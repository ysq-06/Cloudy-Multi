package app

import (
	"os"
	"strings"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/source/lx"
)

// syncLXSource 把洛雪实验音源配置的最新快照同步给多源桥。
func (a *app) syncLXSource() {
	cfg := lx.Config{
		Enabled:    a.settings.LXSourceEnabled,
		BaseURL:    strings.TrimSpace(a.settings.LXSourceURL),
		APIKey:     strings.TrimSpace(a.settings.LXSourceKey),
		ScriptName: strings.TrimSpace(a.settings.LXSourceName),
	}
	multiBridge.SetLXConfig(func() lx.Config { return cfg })
}

// importLXScriptContent 解析洛雪 .js 音源脚本中的接口地址与密钥并保存。
func (a *app) importLXScriptContent(raw string) error {
	parsed, err := lx.ParseScript(raw)
	if err != nil {
		a.toast = err.Error()
		a.redraw()
		return err
	}
	a.settings.LXSourceURL = parsed.BaseURL
	if parsed.APIKey != "" {
		a.settings.LXSourceKey = parsed.APIKey
	}
	if parsed.Name != "" {
		if parsed.Version != "" {
			a.settings.LXSourceName = parsed.Name + " v" + parsed.Version
		} else {
			a.settings.LXSourceName = parsed.Name
		}
	} else {
		a.settings.LXSourceName = "已导入脚本"
	}
	a.settings.LXSourceEnabled = true
	a.syncLXSource()
	a.settings.save()
	a.toast = "已导入洛雪音源：" + a.settings.LXSourceName
	a.redraw()
	return nil
}

// chooseLXScript 打开文件选择器导入 .js 自定义音源脚本。
func (a *app) chooseLXScript() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win,
			Title:  "选择洛雪自定义音源脚本 (.js)",
			Filters: []mygo.FileFilter{
				{Name: "洛雪音源脚本", Extensions: []string{"js"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.post(func() {
				a.toast = "读取脚本失败：" + err.Error()
			})
			return
		}
		a.post(func() {
			_ = a.importLXScriptContent(string(data))
		})
	}()
}
