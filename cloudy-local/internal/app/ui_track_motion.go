package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

type trackRowLayout struct {
	route     route
	first     *music.Track
	rows      int
	keys      []any
	positions []float32
}

// Cache the identities and content positions, rather than rebuilding a
// map of a long favorite list on every animation frame.
func (a *app) movingTrackRows(tracks []music.Track, items []int, groups []albumGroup, rows int) []float32 {
	var first *music.Track
	if len(tracks) > 0 {
		first = &tracks[0]
	}
	l := &a.trackLayout
	if l.route != a.route || l.first != first || l.rows != rows || l.keys == nil {
		*l = trackRowLayout{route: a.route, first: first, rows: rows, keys: make([]any, rows), positions: make([]float32, len(items))}
		l.keys[0] = "header"
		seen := map[music.TrackKey]int{}
		top := float32(0)
		for n, item := range items {
			l.positions[n] = top
			if item < 0 {
				g := -1 - item
				l.keys[n+1] = "group:" + groups[g].key
				if g == 0 {
					top += 56
				} else {
					top += 70
				}
			} else {
				id := tracks[item].Key()
				l.keys[n+1] = struct {
					ID         music.TrackKey
					Occurrence int
				}{id, seen[id]}
				seen[id]++
				top += 54
			}
		}
		for n := len(items) + 1; n < rows; n++ {
			l.keys[n] = n
		}
	}
	keys := l.keys
	a.trackList.Key = func(n int) any { return keys[n] }
	a.trackList.KeepOffset = true
	return l.positions
}

type trackRowPlace struct {
	order    int
	top      float32
	revision int
}

// A surviving song keeps its old visual position, then slides into the gap
// left by an unlike. A later edit can retarget an unfinished move. part is
// how far it stands aside for a song dragged past it: let go there, the rows
// are where they stood aside to already.
func (a *app) trackRowShift(row ui.Element, id music.TrackKey, top, part float32) float32 {
	place := ui.Local(row, "song-place", func() trackRowPlace { return trackRowPlace{a.orderRevision, top, a.likeRevision} })
	anim := ui.Animation{Duration: 280 * time.Millisecond, Ease: ui.CubicBezier(0.22, 0.8, 0.25, 1)}
	if a.songDrag.on {
		anim = motionLand
	}
	shift := row.AnimateTo("song-shift", part, anim)
	// Songs leaving move the rows after them themselves (track_leave.go).
	if place.order != a.orderRevision {
		isDraggedPrimary := a.songDrag.on && id == a.songDrag.id
		if isDraggedPrimary || a.motion != motionFull {
			// The drag card animates the dropped primary row. Keep its
			// underlying hit target locked at the new slot immediately.
			shift = row.Jump("song-shift", part)
		} else {
			// Neighboring displaced rows and multi-select companions carry
			// their remaining visual offset smoothly into their new slot.
			carry := shift + (place.top - top)
			if abs32(carry) < 0.5 {
				shift = row.Jump("song-shift", part)
			} else {
				row.Jump("song-shift", carry)
				shift = row.AnimateTo("song-shift", part, anim)
			}
		}
	} else if a.motion == motionFull && place.revision != a.likeRevision && place.top != top && !a.tracksLeaving {
		row.Jump("song-shift", shift+place.top-top)
		shift = row.AnimateTo("song-shift", part, anim)
	} else if a.motion != motionFull {
		row.Jump("song-shift", part)
		shift = part
	}
	*place = trackRowPlace{a.orderRevision, top, a.likeRevision}
	return shift
}
