package player

import (
	"context"
	"netease-music-mygo/internal/music"
	"testing"
	"testing/synctest"
	"time"
)

type restoreQQMedia struct{ calls int }

func (m *restoreQQMedia) Stream(context.Context, music.Ref, string) (*music.Stream, error) {
	m.calls++
	return nil, music.ErrSignIn
}
func (m *restoreQQMedia) Lyrics(context.Context, music.Ref) (*music.Lyrics, error) {
	return nil, music.ErrUnsupported
}
func TestQQRestoreWaitsForPlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quietNavigation(t)
		p, ch := navigationPlayer(t, []music.Track{{Source: "qq", ID: "2"}})
		m := &restoreQQMedia{}
		p.Media = m
		q := []music.Track{{Source: "netease", ID: "1"}, {Source: "qq", ID: "2"}}
		if !p.Restore(Session{Queue: q, Order: []int{1, 0}, At: 0, Position: 12345}) {
			t.Fatal("restore")
		}
		settleRetries(ch)
		if p.Current().ID != "2" || p.Position() != 12345*time.Millisecond || p.Loading() || p.Playing() || m.calls != 0 || p.err != "" {
			t.Fatalf("paused: %v %d %s", p.Position(), m.calls, p.err)
		}
		p.TogglePlay()
		settleRetries(ch)
		if m.calls != 1 || p.err != "请先登录 QQ 音乐" {
			t.Fatalf("explicit play: %d %s", m.calls, p.err)
		}
	})
}

type reasonQQMedia struct{ err error }

func (m *reasonQQMedia) Stream(context.Context, music.Ref, string) (*music.Stream, error) {
	return nil, m.err
}
func (m *reasonQQMedia) Lyrics(context.Context, music.Ref) (*music.Lyrics, error) {
	return nil, music.ErrUnsupported
}

func TestQQSignInErrorUsesReasonWhenPresent(t *testing.T) {
	const custom = "QQ 音乐未登录，且备用音源均不可用"
	synctest.Test(t, func(t *testing.T) {
		quietNavigation(t)
		p, ch := navigationPlayer(t, []music.Track{{Source: "qq", ID: "2"}})
		p.Media = &reasonQQMedia{err: music.Fail(music.ErrSignIn, custom)}
		p.TogglePlay()
		settleRetries(ch)
		if p.Err() != custom {
			t.Fatalf("with reason: got %q, want %q", p.Err(), custom)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		quietNavigation(t)
		p, ch := navigationPlayer(t, []music.Track{{Source: "qq", ID: "2"}})
		p.Media = &reasonQQMedia{err: music.ErrSignIn}
		p.TogglePlay()
		settleRetries(ch)
		if p.Err() != "请先登录 QQ 音乐" {
			t.Fatalf("bare ErrSignIn: got %q, want %q", p.Err(), "请先登录 QQ 音乐")
		}
	})
}
