package app

import (
	"context"
	"strings"

	"netease-music-mygo/internal/source/qq"
)

// initQQSource mounts Cloudy Multi's native QQ Music RefSource into the global
// music.Sources registry so search, streaming, lyrics, and playlists resolve QQ refs.
func (a *app) initQQSource() {
	if a.qqClient == nil {
		a.qqClient = qq.New(a.settings.QQCookie)
	} else {
		a.qqClient.SetCookie(a.settings.QQCookie)
	}
	a.qqRef = a.qqClient.AsMusicSource()
	sources.Set(a.qqRef)
}

func (a *app) setQQCookie(cookie string) {
	trimmed := strings.TrimSpace(cookie)
	a.settings.QQCookie = trimmed
	if a.qqClient != nil {
		a.qqClient.SetCookie(trimmed)
	}
	a.changed()
	a.redraw()
}

func (a *app) signOutQQ() {
	if a.qqRef != nil {
		_ = a.qqRef.SignOut(context.Background())
	}
	a.settings.QQCookie = ""
	a.v12UI.qqCookieDraft = ""
	a.changed()
	a.redraw()
}

func (a *app) qqLoggedIn() (string, bool) {
	if a.qqRef == nil {
		return "", false
	}
	acc, err := a.qqRef.Account(context.Background())
	if err != nil || acc == nil || acc.ID == "" {
		return "", false
	}
	return acc.ID, true
}
