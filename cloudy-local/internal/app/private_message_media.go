package app

import (
	"time"

	"netease-music-mygo/internal/music"
)

// loadPrivateMediaDetail fills in what a message shares, of the account's
// source, the only one with messages; tests replace it.
var loadPrivateMediaDetail = func(kind, id string) (music.MessageMedia, error) {
	m := music.MessageMedia{Kind: kind, ID: id}
	switch kind {
	case "song":
		tracks, err := sourceDetails(accountSource, []string{id})
		if err != nil {
			return m, err
		}
		for _, tr := range tracks {
			if tr.ID == id {
				m.Title, m.Subtitle, m.CoverURL = tr.Name, tr.ArtistNames(), tr.Album.ImageURL
				return m, nil
			}
		}
	case "playlist":
		pl, err := playlistSummary(accountRef(id))
		if err != nil {
			return m, err
		}
		if pl != nil && pl.ID == id {
			m.Title, m.Subtitle, m.CoverURL = pl.Name, pl.Owner, pl.ImageURL
			return m, nil
		}
	case "album":
		page, err := sourceAlbum(accountRef(id))
		if err != nil {
			return m, err
		}
		al := page.Album
		m.Title, m.Subtitle, m.CoverURL = al.Name, (music.Track{Artists: al.Artists}).ArtistNames(), al.ImageURL
		return m, nil
	}
	return m, music.ErrUnavailable
}

type privateMediaKey struct {
	kind, id string
}

type privateMediaEntry struct {
	media   music.MessageMedia
	loading bool
	retryAt time.Time
}

// Metadata is memory-only, shared by resource, and discarded with the account.
// Image bytes still belong to artCache, including its existing failure retry.
type privateMediaCache struct {
	items map[privateMediaKey]*privateMediaEntry
}

func (a *app) privateMedia(media music.MessageMedia) music.MessageMedia {
	if a.profile == nil {
		return media
	}
	if !a.dm.open {
		return a.dm.media.cached(media) // keep resolved content throughout the exit; never start work
	}
	if a.dm.media == nil {
		a.dm.media = &privateMediaCache{}
	}
	cache, account := a.dm.media, a.accountGen
	return cache.resolve(media, time.Now(), loadPrivateMediaDetail, func(fn func()) {
		a.post(func() {
			if a.accountGen == account && a.dm.media == cache {
				fn()
			}
		})
	})
}

func (c *privateMediaCache) resolve(media music.MessageMedia, now time.Time,
	load func(string, string) (music.MessageMedia, error), post func(func())) music.MessageMedia {
	if media.CoverURL != "" || media.ID == "" {
		return media
	}
	switch media.Kind {
	case "song", "album", "playlist":
	default:
		return media
	}
	if c.items == nil {
		c.items = map[privateMediaKey]*privateMediaEntry{}
	}
	key := privateMediaKey{media.Kind, media.ID}
	e := c.items[key]
	if e == nil {
		e = &privateMediaEntry{}
		c.items[key] = e
	}
	if !e.loading && e.media.CoverURL == "" && !now.Before(e.retryAt) {
		e.loading = true
		go func() {
			detail, err := load(key.kind, key.id)
			post(func() {
				e.loading = false
				e.retryAt = now.Add(time.Minute)
				if err == nil && detail.Kind == key.kind && detail.ID == key.id {
					e.media = detail
				}
			})
		}()
	}
	return c.cached(media)
}

func (c *privateMediaCache) cached(media music.MessageMedia) music.MessageMedia {
	if c == nil || media.CoverURL != "" || media.ID == "" {
		return media
	}
	if e := c.items[privateMediaKey{media.Kind, media.ID}]; e != nil {
		if media.Title == "" {
			media.Title = e.media.Title
		}
		if media.Subtitle == "" {
			media.Subtitle = e.media.Subtitle
		}
		media.CoverURL = e.media.CoverURL
	}
	return media
}
