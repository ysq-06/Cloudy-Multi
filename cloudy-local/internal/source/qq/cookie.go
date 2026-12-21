package qq

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"netease-music-mygo/internal/distprofile"
)

// cookieFile 是登录态的落盘位置。做成变量，测试才能指向临时目录。
var cookieFile = func() (string, error) {
	if distprofile.Installed() {
		return distprofile.Path("qq", "qq-cookie")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "music3", "qq-cookie"), nil
}

// CookieFile 是 QQ 登录态的落盘位置。
func CookieFile() (string, error) { return cookieFile() }

// Session stores the selected QQ music key and its browser-reported expiry
// along with optional cached display nickname and avatar URL.
type Session struct {
	Cookie    string    `json:"cookie"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
	Nick      string    `json:"nick,omitempty"`
	AvatarURL string    `json:"avatarUrl,omitempty"`
}

// Expired reports expiry only when the browser supplied a non-zero expiry.
func (s Session) Expired(now time.Time) bool {
	return !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)
}

// LoadSession reads current JSON sessions and legacy plain-cookie files.
func LoadSession() Session {
	p, err := cookieFile()
	if err != nil {
		return Session{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Session{}
	}
	var s Session
	if json.Unmarshal(b, &s) == nil && s.Cookie != "" {
		s.Cookie = strings.TrimSpace(s.Cookie)
		s.Nick = strings.TrimSpace(s.Nick)
		s.AvatarURL = strings.TrimSpace(s.AvatarURL)
		return s
	}
	if strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
		return Session{}
	}
	return Session{Cookie: strings.TrimSpace(string(b))}
}

// LoadCookie remains the legacy cookie-only API.
func LoadCookie() string { return LoadSession().Cookie }

// SaveSession atomically replaces the profile-local session file.
func SaveSession(s Session) error {
	s.Cookie = strings.TrimSpace(s.Cookie)
	if s.Cookie == "" {
		return errors.New("qq: 登录态为空")
	}
	p, err := cookieFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	var b []byte
	s.Nick = strings.TrimSpace(s.Nick)
	s.AvatarURL = strings.TrimSpace(s.AvatarURL)
	if s.ExpiresAt.IsZero() && s.Nick == "" && s.AvatarURL == "" {
		b = []byte(s.Cookie)
	} else {
		b, err = json.Marshal(s)
		if err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".qq-cookie-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0o600); err == nil {
		_, err = f.Write(b)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// SaveCookie remains compatible with callers that only have a cookie string.
func SaveCookie(v string) error { return SaveSession(Session{Cookie: v}) }

// ClearCookie 删除登录态，文件本来就不存在不算错。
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
func UIN(cookie string) string { uin, _, _ := parseCookie(cookie); return uin }

// parseCookie 拆 uin 与音乐 key。
func parseCookie(cookie string) (uin, key string, ok bool) {
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		switch strings.TrimSpace(k) {
		case "uin":
			uin = strings.TrimPrefix(strings.TrimSpace(v), "o")
		case "qm_keyst", "qqmusic_key":
			if key == "" {
				key = strings.TrimSpace(v)
			}
		}
	}
	return uin, key, uin != "" && key != ""
}
