package app

import (
	"testing"

	"netease-music-mygo/internal/music"
)

// A song's menu plays it next; for the song playing that would do nothing,
// so it offers 再听一遍 instead, which a second press takes back. The player
// bar's menu has it under 音质, not again among the song's actions.
func TestPlayAgainInTheMenus(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	cur, other := namedSong(1, "一"), namedSong(2, "二")
	a.pl.Cue([]music.Track{cur, other})
	if acts := a.nextActions(other); len(acts) != 1 || acts[0].label != "下一首播放" {
		t.Fatalf("another song offers %v", acts)
	}
	acts := a.nextActions(cur)
	if len(acts) != 1 || acts[0].label != "再听一遍" || acts[0].checked {
		t.Fatalf("the song playing offers %v", acts)
	}
	acts[0].do()
	if !a.pl.Again() || a.toast == "" {
		t.Fatal("再听一遍 did not ask the player")
	}
	if acts = a.nextActions(cur); !acts[0].checked {
		t.Fatal("再听一遍 asked is not checked")
	}
	acts[0].do()
	if a.pl.Again() {
		t.Fatal("a second press kept it")
	}
	count := func(groups [][]menuAction) (n int) {
		for _, g := range groups {
			for _, act := range g {
				if act.label == "再听一遍" || act.label == "下一首播放" {
					n++
				}
			}
		}
		return n
	}
	if n := count(a.songActions(&cur, music.Ref{})); n != 1 {
		t.Fatalf("the song menu has it %d times", n)
	}
	if n := count(a.songActionsNext(&cur, music.Ref{}, false)); n != 0 {
		t.Fatalf("the bar's song actions have it %d times", n)
	}
	file := fixtureTrack(0, music.Track{Name: "文件", LocalPath: "x.mp3"})
	if g := a.songActions(&file, music.Ref{}); g[0][0].label != "下一首播放" {
		t.Fatalf("a file's menu starts %q", g[0][0].label)
	}
	if n := count(a.songActionsNext(&file, music.Ref{}, false)); n != 0 {
		t.Fatalf("the bar's actions for a file have it %d times", n)
	}
	// In a room both hear the same: nothing plays again for one.
	a.together.in = true
	if acts := a.nextActions(cur); len(acts) != 0 {
		t.Fatalf("in a room the song playing offers %v", acts)
	}
}
