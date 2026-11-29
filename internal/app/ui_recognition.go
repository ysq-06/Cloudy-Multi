package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/recognition"
)

var iconRecognition = strokeIcon(`<path d="M3 10v4m4-8v12m5-15v18m5-15v12m4-8v4"/>`)

type recognitionView struct {
	open    bool
	request context.Context
	cancel  context.CancelFunc

	status  string
	results []recognition.Result
}

func (a *app) songRecognitionButton(c *ui.Context) {
	if recognition.Available {
		iconButton(c.Key("song-recognition"), iconRecognition, 15, a.pal.muted, "听歌识曲").Size(24, 28).Tooltip("听歌识曲").OnClick(func() {
			a.songRecognition.open = true
		})
	}
}

func (a *app) closeSongRecognition() {
	a.songRecognition.open = false
	a.cancelSongRecognition()
}

func (a *app) cancelSongRecognition() {
	s := &a.songRecognition
	if s.cancel != nil {
		s.cancel()
		s.request, s.cancel = nil, nil
		s.status = ""
	}
}

func (a *app) startSongRecognition() {
	s := &a.songRecognition
	if !s.open || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	s.request, s.cancel = ctx, cancel
	s.status, s.results = "正在采集系统音频…", nil
	go func() {
		pcm, rate, err := recognition.Capture(ctx)
		var results []recognition.Result
		if err == nil && ctx.Err() == nil {
			a.post(func() {
				if a.songRecognition.request == ctx {
					a.songRecognition.status = "正在匹配歌曲…"
				}
			})
			results, err = recognition.Match(ctx, pcm, rate)
		}
		// The match is asked without the account, which says nothing of what
		// this listener may play: every VIP song came greyed, and stayed so
		// for a member (1.4.1). Ask again as them.
		tracks := recognizedTracks(ctx, results)
		for i := range results {
			results[i].Track = tracks[i]
		}
		status := ""
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			status = "识别超时，请重试。"
		case errors.Is(err, recognition.ErrNoAudio):
			status = "没听到声音。请在 Windows 默认输出设备上播放音乐，再试一次。"
		case err != nil && pcm == nil:
			status = "无法采集系统音频。请检查 Windows 的默认输出设备。"
		case err != nil:
			status = "暂时无法匹配歌曲，请检查网络后重试。"
		case len(results) == 0:
			status = "没找到匹配的歌，可以换一段再试。"
		}
		a.post(func() {
			s := &a.songRecognition
			if s.request != ctx {
				return
			}
			a.cancelSongRecognition()
			s.results, s.status = results, status
		})
	}()
}

// recognitionDetailWait bounds how long results wait for their details.
const recognitionDetailWait = 4 * time.Second

// recognizedTracks is the songs of results as the listener has them, with
// their privileges, or as the match gave them where NetEase does not answer
// in time.
func recognizedTracks(ctx context.Context, results []recognition.Result) []netease.Track {
	tracks := make([]netease.Track, len(results))
	ids := make([]int64, len(results))
	for i, r := range results {
		tracks[i], ids[i] = r.Track, r.Track.ID
	}
	if len(ids) == 0 {
		return tracks
	}
	got := make(chan []netease.Track, 1)
	go func() {
		songs, _ := privilegeDetails(ids) // as many as came
		got <- songs
	}()
	var songs []netease.Track
	select {
	case songs = <-got:
	case <-ctx.Done():
	case <-time.After(recognitionDetailWait):
	}
	for _, song := range songs {
		for i := range tracks {
			if tracks[i].ID == song.ID {
				tracks[i] = song
			}
		}
	}
	return tracks
}

// recognizedRow is a song found: its cover and name go to its album, its
// artists to theirs.
func (a *app) recognizedRow(c *ui.Context, result recognition.Result, ink paneInk) {
	track := result.Track
	playable := track.Playable()
	ui.Row(c.Key(track.ID)).AlignItems(ui.Center).Gap(10).Children(func() {
		album := track.Album.ID != 0
		cover := ui.ButtonBase(c.Key("album-cover")).Size(40, 40).Radius(8).FocusRing(false).Label("查看专辑 " + track.Album.Name).Disabled(!album)
		cover.Children(func() { a.coverBox(c, "cover", track.Album.PicURL, 96, 40, 8) })
		if album {
			cover.Tooltip("查看专辑：" + track.Album.Name)
			a.pressPose(cover, 0.97)
			cover.OnClick(func() { a.openPage(route{page: pageAlbum, id: track.Album.ID}) })
		}
		words := ui.Column(c).Grow(1).MinWidth(0).Gap(2)
		if !playable {
			cover.Opacity(0.42)
			words.Opacity(0.42)
		}
		words.Children(func() {
			// In a row, the link is as wide as its words.
			ui.Row(c.Key("title")).MinWidth(0).Children(func() {
				ui.RichText(c).SingleLine().FontSize(14).FontWeight(600).Shrink(1).MinWidth(0).Children(func() {
					if album {
						a.link(c.Key("name"), track.Name, ink.text, a.pal.accent, route{page: pageAlbum, id: track.Album.ID})
					} else {
						ui.Text(c, track.Name)
					}
				})
			})
			ui.Row(c.Key("by")).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if track.Explicit() {
					explicitBadge(c, ink.muted, a.pal.bg, 13)
				}
				if !playable {
					ui.Text(c, "VIP").FontSize(9).FontWeight(800).TextColor(a.pal.accent).Padding(0, 4).Radius(3).Border(1, a.pal.accent.Alpha(0.6))
				}
				a.artistLinks(c, &track, ink.muted, ink.text).FontSize(12).SingleLine().Shrink(1).MinWidth(0)
			})
		})
		label := "播放 " + track.Name
		if result.Start != nil {
			at := clock(*result.Start)
			ui.Text(c.Key("match-time"), at).FontSize(12).FontFeatures("tnum").TextColor(ink.muted)
			label = "从 " + at + " 播放 " + track.Name
		}
		color := ink.text
		if !playable {
			color = ink.muted
		}
		iconButton(c.Key("play"), iconPlay, 16, color, label).Tooltip(label).OnClick(func() { a.playRecognized(result) })
		more := iconButton(c.Key("more"), iconMore, 16, ink.muted, "更多操作 "+track.Name).Tooltip("更多")
		if more.Clicked() {
			a.menuBelow(more, a.nowPlaying, a.songActions(&track, 0), a.songHead(&track))
		}
	})
}

// playRecognized plays a song found, from where it was heard: one that looks
// unplayable is asked about again first, as a greyed song of a list is.
func (a *app) playRecognized(result recognition.Result) {
	play := func(t netease.Track) {
		a.closeSongRecognition()
		if result.Start != nil {
			a.pl.PlayNowAt(t, *result.Start)
		} else {
			a.pl.PlayNow(t)
		}
	}
	tracks := []netease.Track{result.Track}
	if tracks[0].Playable() {
		play(tracks[0])
		return
	}
	a.playGrey(tracks, 0, func() { play(tracks[0]) })
}

func (a *app) songRecognitionDialog(c *ui.Context) {
	if !recognition.Available {
		return
	}
	s := &a.songRecognition
	a.dialog(c, "recognition", 0.25, &s.open, func(panel ui.Element) {
		ink := a.inkOn(a.nowPlaying)
		width, _ := c.Size()
		a.dialogPane(panel.Width(min(460, width-32)).Clip().TextColor(ink.text).Label("听歌识曲"), 24, a.nowPlaying)
		panel.Children(func() {
			dialogHeader(c, ink, "听歌识曲", "采集默认输出设备上约 6 秒的声音，只发送音频指纹给网易云。", a.closeSongRecognition)
			ui.Column(c.Key("results")).Padding(4, 28, 4, 28).Gap(8).Children(func() {
				status := s.status
				if status == "" && len(s.results) == 0 {
					status = "先在电脑上播放要找的歌，再点击开始识曲。"
				}
				if status != "" {
					ui.Text(c.Key("status"), status).FontSize(13).TextColor(ink.muted).LineHeight(1.5)
				}
				for _, result := range s.results {
					a.recognizedRow(c, result, ink)
				}
			})
			dialogFooter(c, func() {
				if s.cancel != nil {
					fillButton(c.Key("cancel"), "取消识别", nil, ink.hover, ink.text, !s.open).OnClick(a.cancelSongRecognition)
				} else {
					label := "开始识曲"
					if s.status != "" || len(s.results) != 0 {
						label = "再识别一次"
					}
					primaryButton(c.Key("start"), label, iconRecognition, a.pal, !s.open).OnClick(a.startSongRecognition)
				}
			})
		})
	})
	if !s.open && s.cancel != nil {
		a.cancelSongRecognition()
	}
}
