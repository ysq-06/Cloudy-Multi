package app

import (
	"fmt"
	"slices"
	"time"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
)

// Signed in, the listener finds what they played last, on their phone or
// wherever, waiting in the player: paused, with where they heard it under
// its title.

// recentPlays returns the listener's recent plays at the account's
// source; tests replace it.
var recentPlays = accountPlays

// pickedUp is the song a login picked up, while it waits to play.
type pickedUp struct {
	song  music.Ref
	heard string // where and when, as "12分钟前在手机上听过"
}

// pickUp queues the songs the listener played last, paused, if nothing is
// in the player.
func (a *app) pickUp(uid int64) {
	go func() {
		plays, err := recentPlays(100)
		a.post(func() {
			if err != nil || a.profile == nil || a.uid() != uid || a.pl.Current() != nil {
				return
			}
			songs, last, ok := lastStretch(plays, time.Now())
			if !ok {
				return
			}
			order := make([]int, len(songs))
			for i := range order {
				order[i] = i
			}
			a.pl.Restore(player.Session{Queue: songs, Order: order, At: len(songs) - 1})
			a.picked = pickedUp{song: last.Track.Ref(), heard: heardAt(last, time.Now())}
			where := "上次"
			if d := deviceName(last.Device); d != "" {
				where = "在" + d + "上"
			}
			a.toast = "已接上你" + where + "听的《" + last.Track.Name + "》，按空格键继续"
		})
	}()
}

// lastStretch returns the songs of the listener's last stretch of
// listening, in the order they played, and the last play of them: on one
// device, each song within half an hour of the next, the last in the past
// week. Songs they may not play are left out, and songs played twice show
// where they played last.
func lastStretch(plays []music.Play, now time.Time) (songs []music.Track, last music.Play, ok bool) {
	if len(plays) == 0 || now.Sub(time.UnixMilli(plays[0].At)) > 7*24*time.Hour {
		return nil, music.Play{}, false
	}
	seen := map[music.Ref]bool{}
	for i, p := range plays {
		if i > 0 && (p.Device != plays[0].Device || time.Duration(plays[i-1].At-p.At)*time.Millisecond > 30*time.Minute) || len(songs) == 50 {
			break
		}
		if p.Track.Unavailable || seen[p.Track.Ref()] {
			continue
		}
		seen[p.Track.Ref()] = true
		if len(songs) == 0 {
			last = p
		}
		songs = append(songs, p.Track)
	}
	slices.Reverse(songs)
	return songs, last, len(songs) > 0
}

// heardAt says when and where a song was played.
func heardAt(p music.Play, now time.Time) string {
	d := now.Sub(time.UnixMilli(p.At))
	var when string
	switch {
	case d < 2*time.Minute:
		when = "刚刚"
	case d < time.Hour:
		when = fmt.Sprintf("%d分钟前", int(d/time.Minute))
	case d < 24*time.Hour:
		when = fmt.Sprintf("%d小时前", int(d/time.Hour))
	default:
		when = fmt.Sprintf("%d天前", int(d/(24*time.Hour)))
	}
	if where := deviceName(p.Device); where != "" {
		return when + "在" + where + "上听过"
	}
	return when + "听过"
}

// deviceName names the kind of device NetEase calls os, or "".
func deviceName(os string) string {
	switch os {
	case "iphone", "android", "ipad", "harmony":
		return "手机"
	case "osx", "pc", "mac", "windows", "linux":
		return "电脑"
	case "web":
		return "网页版"
	}
	return ""
}
