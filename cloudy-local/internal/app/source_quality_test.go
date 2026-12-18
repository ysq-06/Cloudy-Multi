package app

import (
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/testmusic"
)

type qualitySource struct{ testmusic.Source }

func (s *qualitySource) Info() music.Info {
	return music.Info{ID: "other", Name: "别的音源", Qualities: []music.Quality{{ID: "lo", Label: "低"}, {ID: "mid", Label: "中"}, {ID: "hi", Label: "高"}}}
}

// Each source streams at its own level, named as its plugin names them:
// NetEase's level is never sent to another source.
func TestQualityPerSource(t *testing.T) {
	withSources(t, &accountStandIn{Source: testmusic.Source{ID: accountSource}}, &qualitySource{Source: testmusic.Source{ID: "other"}})
	a := newTestApp()
	a.settings.Quality = "exhigh"
	if a.qualityFor(accountSource) != "exhigh" || a.qualityFor("other") != "mid" || a.qualityFor(music.Local) != "exhigh" {
		t.Fatalf("defaults: %q %q", a.qualityFor(accountSource), a.qualityFor("other"))
	}
	a.settings.SourceQuality = map[string]string{"other": "hi"}
	if a.qualityFor("other") != "hi" || a.qualityFor(accountSource) != "exhigh" {
		t.Fatal("one source's level changed the other's")
	}
	if a.qualityFor("gone") != "" {
		t.Fatal("a source not installed has a level")
	}
}
