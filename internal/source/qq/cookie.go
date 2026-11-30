package qq

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// cookieFile 是登录态的落盘位置。做成变量，测试才能指向临时目录，
// 否则跑测试会把用户真正的登录态删掉。
var cookieFile = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "music3", "qq-cookie"), nil
}

// CookieFile 是 QQ 登录态的落盘位置，和 Cloudy 的其它配置放在一起。
func CookieFile() (string, error) { return cookieFile() }

// LoadCookie 读取保存的登录态，没有就返回空串。
func LoadCookie() string {
	p, err := cookieFile()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveCookie 写入登录态。目录 0700、文件 0600：这是账号凭据，不给别人读。
func SaveCookie(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return errors.New("qq: 登录态为空")
	}
	p, err := cookieFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(v), 0o600)
}

// ClearCookie 删除登录态，退出登录用。文件本来就不存在不算错。
func ClearCookie() error {
	p, err := cookieFile()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// UIN 从 cookie 串里取出 QQ 号；没有就返回空串。
func UIN(cookie string) string {
	uin, _, _ := parseCookie(cookie)
	return uin
}

// parseCookie 拆 uin 与音乐 key。两种 cookie 名都见得到：
// 网页端写 qm_keyst，客户端写 qqmusic_key。
func parseCookie(cookie string) (uin, key string, ok bool) {
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(k) {
		case "uin":
			// 网页端写 o123456，带一个 o 前缀。
			uin = strings.TrimPrefix(strings.TrimSpace(v), "o")
		case "qm_keyst", "qqmusic_key":
			if key == "" {
				key = strings.TrimSpace(v)
			}
		}
	}
	return uin, key, uin != "" && key != ""
}
