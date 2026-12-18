package store

import (
	"cmp"
	"os"
	"slices"
	"time"

	"netease-music-mygo/internal/music"
)

func mergeHistory(limit int) func([]HistoryEntry, []HistoryEntry, time.Time) []HistoryEntry {
	return func(current, old []HistoryEntry, since time.Time) []HistoryEntry {
		out := mergeEntries(current, old, func(e HistoryEntry) music.TrackKey {
			return e.Track.Key()
		}, func(e HistoryEntry, _ bool) bool {
			return since.IsZero() || e.At > since.UnixMilli()
		}, func(a, b HistoryEntry) HistoryEntry {
			if b.At > a.At {
				return b
			}
			return a
		})
		slices.SortStableFunc(out, func(a, b HistoryEntry) int { return cmp.Compare(b.At, a.At) })
		return out[:min(len(out), limit)]
	}
}

func mergeListening(current, old []ListenEntry, since time.Time) []ListenEntry {
	type playID struct {
		Track music.TrackKey
		Path  string
		At    int64
		Dev   string
	}
	out := mergeEntries(current, old, func(e ListenEntry) playID {
		// The old log keyed online plays by ID and local plays by path.
		id := playID{Track: e.Track.Key(), At: e.At, Dev: e.Dev}
		if e.Track.Source == music.Local && e.Track.LocalPath != "" {
			id.Track, id.Path = music.TrackKey{}, e.Track.LocalPath
		}
		return id
	}, func(e ListenEntry, exists bool) bool {
		return exists || since.IsZero() || e.At > since.UnixMilli()
	}, func(a, b ListenEntry) ListenEntry {
		a.Told = a.Told || b.Told
		return a
	})
	slices.SortStableFunc(out, func(a, b ListenEntry) int { return cmp.Compare(a.At, b.At) })
	return out
}

func mergeHearts(current, old []Heart, since time.Time) []Heart {
	return mergeEntries(current, old, func(h Heart) [2]music.Ref {
		return [2]music.Ref{h.User, h.Song}
	}, func(h Heart, _ bool) bool {
		return since.IsZero() || h.At > since.Unix()
	}, func(a, b Heart) Heart {
		if b.At > a.At {
			return b
		}
		return a
	})
}

func mergeEntries[E any, K comparable](current, old []E, key func(E) K, accept func(E, bool) bool, pick func(E, E) E) []E {
	out := make([]E, 0, len(current))
	index := make(map[K]int, len(current))
	for side, batch := range [][]E{current, old} {
		for _, e := range batch {
			k := key(e)
			i, ok := index[k]
			if side == 1 && !accept(e, ok) {
				continue
			}
			if ok {
				out[i] = pick(out[i], e)
			} else {
				index[k] = len(out)
				out = append(out, e)
			}
		}
	}
	return out
}

func mergeNetWeeks(current, old NetWeeks, _ time.Time) NetWeeks {
	if current == nil {
		return old
	}
	for week, v := range old {
		if _, ok := current[week]; !ok {
			current[week] = v
		}
	}
	return current
}

func mergeDownloads(current, old []IndexItem, _ time.Time) []IndexItem {
	return mergeEntries(current, old, func(i IndexItem) string { return i.Path },
		func(IndexItem, bool) bool { return true },
		func(a, _ IndexItem) IndexItem { return a })
}

func mergeCovers(current, old OwnCovers, _ time.Time) OwnCovers {
	out := make(OwnCovers, len(current))
	for _, covers := range []OwnCovers{current, old} {
		for key, cover := range covers {
			if _, exists := out[key]; exists {
				continue
			}
			if info, err := os.Stat(cover.Path); err == nil && !info.IsDir() {
				out[key] = cover
			}
		}
	}
	return out
}
