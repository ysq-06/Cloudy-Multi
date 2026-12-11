package app

import (
	"testing"
	"time"

	"netease-music-mygo/internal/source/qq"
)

func TestQQSessionExpiryPresentation(t *testing.T) {
	var s qqLoginState
	now := time.Unix(1800000000, 0)
	const old = "uin=o123; qm_keyst=fixture-old"
	s.observe(qq.Session{Cookie: old}, now)
	if s.uin != "123" || s.expired {
		t.Fatal("旧版未知到期时间被误判")
	}
	s.observe(qq.Session{Cookie: old, ExpiresAt: now}, now)
	if !s.expired {
		t.Fatal("已到期未被识别")
	}
	s.observe(qq.Session{Cookie: "uin=o234; qm_keyst=fixture-new", ExpiresAt: now.Add(time.Hour)}, now)
	if s.uin != "234" || s.expired {
		t.Fatal("新登录没有重置过期状态")
	}
	s.observe(qq.Session{}, now)
	if s.uin != "" || s.expired {
		t.Fatal("退出后仍显示凭据")
	}
}
