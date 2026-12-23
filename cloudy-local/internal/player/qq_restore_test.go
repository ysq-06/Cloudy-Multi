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
