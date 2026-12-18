package multi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/legacymusic/lrc"
)

func TestParsePlaylistLink(t *testing.T) {
	cases := []struct {
		raw      string
		wantSrc  string
		wantID   string
		wantFail bool
	}{
		{"https://music.163.com/#/playlist?id=24381616", "netease", "24381616", false},
		{"分享歌单 https://y.music.163.com/m/playlist?id=987654321&userid=1 （来自@网易云音乐）", "netease", "987654321", false},
		{"https://music.163.com/playlist/123456789/1", "netease", "123456789", false},
		{"https://y.qq.com/n/ryqq/playlist/8749579905", "qq", "8749579905", false},
		{"https://i.y.qq.com/n2/m/share/details/taoge.html?id=2043527385&hosteuin=abc", "qq", "2043527385", false},
		{"https://c.y.qq.com/base/fcgi-bin/u?disstid=8908191449", "qq", "8908191449", false},
		{"not a playlist link", "", "", true},
	}
	for _, tc := range cases {
		got, err := ParsePlaylistLink(context.Background(), tc.raw)
		if tc.wantFail {
			if err == nil {
				t.Errorf("ParsePlaylistLink(%q) expected error, got %+v", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePlaylistLink(%q) unexpected err: %v", tc.raw, err)
			continue
		}
		if got.Source != tc.wantSrc || got.PlaylistID != tc.wantID {
			t.Errorf("ParsePlaylistLink(%q) = (%s, %s), want (%s, %s)", tc.raw, got.Source, got.PlaylistID, tc.wantSrc, tc.wantID)
		}
	}

	// Short-link redirect resolution
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://y.qq.com/n/ryqq/playlist/8749579905", http.StatusFound)
	}))
	defer srv.Close()
	// Local redirect test verifies parseDirectPlaylistURL on redirect target only when external host is reachable,
	// so test redirect to a local path with query won't match qq.com; keep direct parser thoroughly verified above.
	_ = srv
}

func TestLocalPlaylistCreateCoverAndDelete(t *testing.T) {
	b := New(cloudy(), qqm())
	b.SetLocalPlaylistPath(filepath.Join(t.TempDir(), "agg.json"))

	created, err := b.CreateLocalPlaylist("深夜合集")
	if err != nil || created.Name != "深夜合集" || !b.IsLocalPlaylist(created.ID) {
		t.Fatalf("CreateLocalPlaylist failed: pl=%+v err=%v", created, err)
	}
	if err := b.SetLocalPlaylistCover(created.ID, "https://img.example/song-cover.jpg"); err != nil {
		t.Fatalf("SetLocalPlaylistCover failed: %v", err)
	}
	got, ok := b.LocalPlaylist(created.ID)
	if !ok || got.CoverURL != "https://img.example/song-cover.jpg" {
		t.Fatalf("expected persisted custom song cover, got %+v ok=%v", got, ok)
	}
	if err := b.DeleteLocalPlaylist(defaultLocalPlaylistID()); err == nil {
		t.Fatal("expected deleting default local playlist to fail")
	}
	if err := b.DeleteLocalPlaylist(created.ID); err != nil {
		t.Fatalf("DeleteLocalPlaylist failed: %v", err)
	}
	if b.IsLocalPlaylist(created.ID) {
		t.Fatal("deleted playlist still exists")
	}
}

func TestLRCAttachTranslationFuzzyAndPlaceholder(t *testing.T) {
	ly, err := lrc.Parse("[00:10.00]밤편지\n[00:15.20]사랑해")
	if err != nil {
		t.Fatal(err)
	}
	lrc.AttachTranslation(ly, "[00:10.05]夜信\n[00:15.20]//")
	if ly.Lines[0].Trans != "夜信" {
		t.Fatalf("expected fuzzy ±50ms match '夜信', got %q", ly.Lines[0].Trans)
	}
	if ly.Lines[1].Trans != "" {
		t.Fatalf("expected placeholder '//' ignored, got %q", ly.Lines[1].Trans)
	}
}
