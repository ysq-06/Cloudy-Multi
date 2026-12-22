package app

import (
	"strings"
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

type qqQualityStubSource struct{ testmusic.Source }

func (s *qqQualityStubSource) Info() music.Info {
	return music.Info{
		ID:   "qq",
		Name: "QQ 音乐",
		Qualities: []music.Quality{
			{ID: "standard", Label: "标准"},
			{ID: "exhigh", Label: "极高 320k"},
			{ID: "lossless", Label: "无损 FLAC"},
			{ID: "hires", Label: "Hi-Res"},
		},
	}
}

func TestQQQualityMenuAndFallbackAreIndependentFromNetEase(t *testing.T) {
	withSources(t,
		&accountStandIn{Source: testmusic.Source{ID: accountSource}},
		&qqQualityStubSource{Source: testmusic.Source{ID: "qq"}},
	)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Quality = "exhigh"
	a.settings.QQQuality = "flac" // legacy value in older settings.json
	a.settings.SourceQuality = nil
	a.settings.LXQualityBestMatch = false

	if got := a.qualityFor("qq"); got != "lossless" {
		t.Fatalf("qualityFor(qq) with legacy flac = %q, want lossless", got)
	}
	a.settings.QQQuality = "standard"
	if got := a.qualityFor("qq"); got != "standard" {
		t.Fatalf("qualityFor(qq) with QQQuality=standard = %q, want standard", got)
	}

	qqTrack := music.Track{Source: "qq", ID: "001", Name: "Test"}
	sub, note := a.qualitySubGroups(&qqTrack)
	if len(sub) == 0 || len(sub[0]) == 0 {
		t.Fatalf("expected non-empty quality submenu for QQ track")
	}
	if note != "标准" {
		t.Fatalf("expected checked note 标准 from QQQuality, got %q", note)
	}
	var losslessAct *menuAction
	for i := range sub[0] {
		act := &sub[0][i]
		if act.tag != "" {
			t.Fatalf("QQ track must not carry NetEase VIP tag %q on %q", act.tag, act.label)
		}
		if act.label == "较高（192k）" || act.label == "超清母带" {
			t.Fatalf("QQ track unexpectedly exposed NetEase-only tier %q", act.label)
		}
		if act.label == "无损（FLAC）" {
			losslessAct = act
		}
	}
	if losslessAct == nil || losslessAct.do == nil {
		t.Fatalf("expected 无损（FLAC） option for QQ track, got %+v", sub[0])
	}
	losslessAct.do()
	if a.settings.Quality != "exhigh" {
		t.Fatalf("clicking QQ quality mutated NetEase Quality to %q", a.settings.Quality)
	}
	if a.settings.QQQuality != "lossless" || a.settings.SourceQuality["qq"] != "lossless" {
		t.Fatalf("expected QQ quality updated to lossless, got QQQuality=%q SourceQuality=%v", a.settings.QQQuality, a.settings.SourceQuality)
	}
}

type streamableQualitySource struct {
	music.Source
}

func (s *streamableQualitySource) Can(what string) bool { return what == "stream" }

func TestDefaultQualityPrefListsAllTiersSourcesAndBestOption(t *testing.T) {
	withSources(t,
		&accountStandIn{Source: testmusic.Source{ID: accountSource}},
		&streamableQualitySource{Source: &qqQualityStubSource{Source: testmusic.Source{ID: "qq"}}},
		&streamableQualitySource{Source: &qualitySource{Source: testmusic.Source{ID: "other"}}},
	)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Quality = "exhigh"
	a.settings.QQQuality = "standard"
	a.settings.LXQualityBestMatch = true

	tr := music.Track{Source: "qq", ID: "001", Name: "Test"}
	m := a.ensureMediaBridge()
	m.mu.Lock()
	m.probes = map[music.Ref]*trackQualityProbe{
		tr.Ref(): {
			done: true,
			options: []sourceQualityOption{
				{SourceID: "qq", SourceName: "QQ 音乐", TrackID: "001", Level: "lossless", RawLevel: "lossless", Format: "flac", Verified: true},
			},
		},
	}
	m.mu.Unlock()

	groups, _ := a.qualitySubGroups(&tr)
	if len(groups) < 2 {
		t.Fatalf("expected meta group with 默认音质偏好, got %+v", groups)
	}
	var pref *menuAction
	for i := range groups[1] {
		if groups[1][i].label == "默认音质偏好" {
			pref = &groups[1][i]
			break
		}
	}
	if pref == nil || len(pref.sub) < 2 {
		t.Fatalf("expected 默认音质偏好 with tier group and sources group, got %+v", pref)
	}
	tierRows := pref.sub[0]
	if len(tierRows) != len(qualityLevels) || tierRows[0].label != "可用最高音质" {
		t.Fatalf("expected all %d tiers with 可用最高音质 first, got %+v", len(qualityLevels), tierRows)
	}
	seenSrc := map[string]bool{}
	for _, row := range pref.sub[1] {
		seenSrc[row.label] = true
		if len(row.sub) == 0 || len(row.sub[0]) != len(qualityLevels) || row.sub[0][0].label != "可用最高音质" {
			t.Fatalf("expected source row %q to expose all tiers + 可用最高音质, got %+v", row.label, row.sub)
		}
	}
	for _, want := range []string{sourceName(accountSource), sourceName("qq"), "别的音源"} {
		if !seenSrc[want] {
			t.Fatalf("expected source %q in 默认音质偏好 sources group, got %v", want, seenSrc)
		}
	}
	// Choosing 可用最高音质 stores "best" while qualityFor / downloadLevel resolve to "jymaster".
	tierRows[0].do()
	if a.rawQualityPrefFor("qq") != qualityBest {
		t.Fatalf("expected rawQualityPrefFor(qq)=%q, got %q", qualityBest, a.rawQualityPrefFor("qq"))
	}
	if a.qualityFor("qq") != "jymaster" {
		t.Fatalf("expected qualityFor(qq)=jymaster, got %q", a.qualityFor("qq"))
	}
	if normalizeQualityTier(qualityBest) != "jymaster" {
		t.Fatalf("expected normalizeQualityTier(best)=jymaster, got %q", normalizeQualityTier(qualityBest))
	}
	a.settings.Quality = qualityBest
	a.settings.DownloadQuality = ""
	if a.downloadLevel() != "jymaster" {
		t.Fatalf("expected downloadLevel()=jymaster when following Quality=best, got %q", a.downloadLevel())
	}
	if !strings.Contains(a.toast, "可用最高音质") || strings.Contains(a.toast, "音质音质") {
		t.Fatalf("unexpected toast %q", a.toast)
	}
}
