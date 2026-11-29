package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/recognition"
)

// Opening the dialog does not capture audio, and dismissing it cancels an active request.
func TestSongRecognitionDismissesCapture(t *testing.T) {
	if !recognition.Available {
		t.Skip("system audio capture is available on Windows")
	}
	a := newTestApp()
	tt := ui.NewTester(a.view, 900, 600)
	tt.SetScale(0.25)
	if err := tt.Click("听歌识曲"); err != nil {
		t.Fatal(err)
	}
	if !a.songRecognition.open || a.songRecognition.cancel != nil {
		t.Fatal("opening the dialog should wait for the start action")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.songRecognition.request, a.songRecognition.cancel = ctx, cancel
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.songRecognition.open || ctx.Err() != context.Canceled {
		t.Fatal("Escape should close the dialog and cancel recognition")
	}
}

// Playing a match starts at the recognized position even when it is the current song.
func TestSongRecognitionPlaysMatchedPosition(t *testing.T) {
	if !recognition.Available {
		t.Skip("system audio capture is available on Windows")
	}
	a := newTestApp()
	track := netease.Track{ID: 19, Name: "Test song", Duration: 120000}
	a.pl.Cue([]netease.Track{track})
	a.pl.Hold(5 * time.Second)
	at := 45020 * time.Millisecond
	a.songRecognition.open = true
	a.songRecognition.results = []recognition.Result{{Track: track, Start: &at}}
	tt := ui.NewTester(a.view, 900, 600)
	tt.SetScale(0.25)
	settle(tt)
	if err := tt.Click("从 0:45 播放 Test song"); err != nil {
		t.Fatal(err)
	}
	if a.songRecognition.open || a.pl.Position() != at {
		t.Fatalf("click left dialog open=%v, position=%v, want %v", a.songRecognition.open, a.pl.Position(), at)
	}
}

// A match is asked without the account, so a member's VIP songs came greyed
// and could not be played (1.4.1): they take what the listener may play.
func TestSongRecognitionTakesTheListenersPrivileges(t *testing.T) {
	defer func(f func([]int64) ([]netease.Track, error)) { privilegeDetails = f }(privilegeDetails)
	privilegeDetails = func(ids []int64) ([]netease.Track, error) {
		return []netease.Track{{ID: 19, Name: "Full name", Privilege: &netease.Privilege{ID: 19, Pl: 320000}}}, nil
	}
	asked := &netease.Privilege{ID: 19}
	tracks := recognizedTracks(context.Background(), []recognition.Result{
		{Track: netease.Track{ID: 19, Name: "Short", Fee: 1, Privilege: asked}},
		{Track: netease.Track{ID: 20, Name: "Not answered"}},
	})
	if !tracks[0].Playable() || tracks[0].Name != "Full name" || tracks[1].Name != "Not answered" {
		t.Fatalf("tracks=%+v", tracks)
	}
}

// A found song's cover, name and artists open their pages, the dialog closed.
func TestSongRecognitionOpensPages(t *testing.T) {
	if !recognition.Available {
		t.Skip("system audio capture is available on Windows")
	}
	track := netease.Track{ID: 19, Name: "Found song", Duration: 120000,
		Artists: []netease.Artist{{ID: 5, Name: "Found artist"}}, Album: netease.Album{ID: 7, Name: "Found album"}}
	for label, want := range map[string]route{
		"查看专辑 Found album": {page: pageAlbum, id: 7},
		"Found song":       {page: pageAlbum, id: 7},
		"Found artist":     {page: pageArtist, id: 5},
	} {
		a := newTestApp()
		a.albums[7] = &albumData{}
		a.artists[5] = &artistData{}
		a.songRecognition.open = true
		a.songRecognition.results = []recognition.Result{{Track: track}}
		tt := ui.NewTester(a.view, 900, 600)
		tt.SetScale(0.25)
		settle(tt)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if a.songRecognition.open || a.route != want {
			t.Fatalf("%s: open=%v, route=%+v, want %+v", label, a.songRecognition.open, a.route, want)
		}
	}
}

// A greyed found song can be pressed: NetEase is asked again, and says why
// it does not play rather than nothing happening.
func TestSongRecognitionGreyIsAsked(t *testing.T) {
	if !recognition.Available {
		t.Skip("system audio capture is available on Windows")
	}
	a := newTestApp()
	a.songRecognition.open = true
	a.songRecognition.results = []recognition.Result{{Track: netease.Track{ID: 19, Name: "VIP song", Fee: 1}}}
	tt := ui.NewTester(a.view, 900, 600)
	tt.SetScale(0.25)
	settle(tt)
	if err := tt.Click("播放 VIP song"); err != nil {
		t.Fatal(err)
	}
	if !a.songRecognition.open || !tt.HasText("这首歌需要 VIP 才能播放") {
		t.Fatalf("open=%v, and no word of why it does not play", a.songRecognition.open)
	}
}
