package player

import (
	"testing"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
)

func TestFetchLyricsQQRoute(t *testing.T) {
	const qqID = -1234
	oldQQ, oldOwn := IsQQTrack, OwnLyrics
	t.Cleanup(func() { IsQQTrack, OwnLyrics = oldQQ, oldOwn })
	IsQQTrack = func(id int64) bool { return id == qqID }
	OwnLyrics = nil
	calls := 0
	of := func(id int64) (netease.LyricTexts, error) {
		calls++
		if id != qqID {
			t.Fatalf("错误的歌词 ID %d", id)
		}
		return netease.LyricTexts{LRC: "[00:00.10]a line", Translation: "[00:00.10]一句"}, nil
	}
	tr := netease.Track{ID: qqID}
	got, err := FetchLyrics(tr, of)
	if err != nil || len(got) != 1 || calls != 1 || got[0].Text != "a line" || got[0].Translation != "一句" {
		t.Fatalf("QQ 歌词=%+v，调用次数=%d，err=%v", got, calls, err)
	}
	if lines, err := FetchLyrics(netease.Track{ID: -2}, of); err != nil || len(lines) != 0 || calls != 1 {
		t.Fatal("无来源的负数 ID 不应请求线上歌词")
	}
	OwnLyrics = func(netease.Track) []lyrics.Line { return lyrics.FromText("[00:00.10]自选") }
	if lines, err := FetchLyrics(tr, of); err != nil || len(lines) != 1 || calls != 1 {
		t.Fatal("自选歌词应优先于 QQ 歌词")
	}
}

func TestQQTrackWantsMoreWords(t *testing.T) {
	const qqID = -5678
	oldQQ, oldOwn, oldMore := IsQQTrack, OwnLyrics, MoreWords
	t.Cleanup(func() { IsQQTrack, OwnLyrics, MoreWords = oldQQ, oldOwn, oldMore })

	IsQQTrack = func(id int64) bool { return id == qqID }
	OwnLyrics = nil
	MoreWords = func(tr netease.Track) []lyrics.Line {
		return []lyrics.Line{{At: 0, Text: "逐字", Timed: true}}
	}

	qqTrack := netease.Track{ID: qqID, Name: "晴天"}
	lineTimed := lyrics.FromText("[00:01.00]故事的小黄花")
	if !wantsMoreWords(qqTrack, lineTimed) {
		t.Fatal("line-timed QQ lyrics should trigger MoreWords")
	}
	if !wantsFoundLyrics(qqTrack, nil) {
		t.Fatal("empty QQ lyrics should trigger MoreWords fallback")
	}

	unregistered := netease.Track{ID: -9999, Name: "本地"}
	if wantsMoreWords(unregistered, lineTimed) || wantsFoundLyrics(unregistered, nil) {
		t.Fatal("unregistered negative ID must not trigger MoreWords")
	}

	OwnLyrics = func(netease.Track) []lyrics.Line { return lyrics.FromText("[00:01.00]自选") }
	if wantsMoreWords(qqTrack, lineTimed) || wantsFoundLyrics(qqTrack, nil) {
		t.Fatal("custom user lyrics should suppress MoreWords")
	}
}
