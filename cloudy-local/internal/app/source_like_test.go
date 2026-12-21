package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
)

type likeRouteFixture struct {
	music.Unsupported
	id        string
	canLike   bool
	likeCalls int
}

func (s *likeRouteFixture) Info() music.Info { return music.Info{ID: s.id} }
func (s *likeRouteFixture) Ext() *music.Ext  { return nil }
func (s *likeRouteFixture) Can(capability string) bool {
	return capability == "like" && s.canLike
}
func (s *likeRouteFixture) Like(context.Context, string, bool) error {
	s.likeCalls++
	return nil
}

func TestQQLikeUsesNativeSourceWhenRegisteredAdapterCannotLike(t *testing.T) {
	compat := &likeRouteFixture{id: "qq", canLike: false}
	native := &likeRouteFixture{id: "qq", canLike: true}
	ref := music.Ref{Source: "qq", ID: "qq-song"}
	if got := sourceForLike(ref, compat, native); got != native {
		t.Fatal("QQ favorite did not select the native source with like support")
	}
	if err := sourceForLike(ref, compat, native).Like(context.Background(), ref.ID, true); err != nil {
		t.Fatal(err)
	}
	if native.likeCalls != 1 || compat.likeCalls != 0 {
		t.Fatalf("native calls=%d compat calls=%d", native.likeCalls, compat.likeCalls)
	}

	otherRef := music.Ref{Source: "other", ID: "other-song"}
	if got := sourceForLike(otherRef, compat, native); got != compat {
		t.Fatal("non-QQ source routing changed")
	}
}

func TestQQLikeFailureKeepsServerErrorVisible(t *testing.T) {
	ref := music.Ref{Source: "qq", ID: "mid"}
	got := likeFailedForSource(ref, errors.New("qq: signed mutation returned HTTP 401"), "try again")
	if !strings.Contains(got, "HTTP 401") || !strings.Contains(got, "QQ 音乐收藏失败") {
		t.Fatalf("QQ failure detail was hidden: %q", got)
	}
}

func TestQQLikeFailureExplainsCode2001(t *testing.T) {
	ref := music.Ref{Source: "qq", ID: "mid"}
	got := likeFailedForSource(ref, errors.New("qq: 歌单歌曲操作(AddSonglist)失败 code 0/2001/0/0"), "try again")
	if !strings.Contains(got, "错误码 2001") || !strings.Contains(got, "稍后重试") {
		t.Fatalf("QQ code 2001 was not explained safely: %q", got)
	}
}
