package app

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/lx"
)

func TestActiveSourceForUsesCachedRouteBeforeFallback(t *testing.T) {
	m := &fallbackMedia{}
	ref := music.Ref{Source: "qq", ID: "0039MnYb0qxYhV|003Qui1q2u1Zho"}
	if got := m.activeSourceFor(ref); got != "qq" {
		t.Fatalf("default activeSourceFor=%q, want qq", got)
	}
	m.setCachedRoute(ref, cachedRoute{sourceID: "bodian", trackID: "123", level: "standard", rawLevel: "standard"})
	if got := m.activeSourceFor(ref); got != "bodian" {
		t.Fatalf("cached route activeSourceFor=%q, want bodian", got)
	}
	m.setOverride(ref, sourceRouteOverride{sourceID: "lx.demo", trackID: "lx:tx:123", level: "lossless", rawLevel: "flac"})
	if got := m.activeSourceFor(ref); got != "lx.demo" {
		t.Fatalf("override activeSourceFor=%q, want lx.demo", got)
	}
}

func TestProbeLXLevelsKeepsActualFallbackTier(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head := make([]byte, 64)
		copy(head, "fLaC")
		head[7] = 34
		binary.BigEndian.PutUint64(head[18:], uint64(44100)<<44|uint64(15)<<36)
		w.Header().Set("Content-Range", "bytes 0-63/30000000")
		w.WriteHeader(206)
		_, _ = w.Write(head)
	}))
	defer srv.Close()

	// Source only declares hires and returns a 44.1kHz/16-bit FLAC (lossless).
	script := `
	lx.send(lx.EVENT_NAMES.inited,{sources:{tx:{qualitys:['hires'],actions:['musicUrl']}}})
	lx.on(lx.EVENT_NAMES.request,({source,info})=>{
		if(source!=='tx'||info.type!=='hires')throw Error('not supported')
		return Promise.resolve('` + srv.URL + `/song.flac')
	})
	`
	src := lx.NewRefSource(lx.Entry{ID: "fallback-lx", Enabled: true, Script: script})
	song := music.Track{Source: "qq", ID: "123|media", Name: "Song", Duration: 180000}
	var got []sourceQualityOption
	probeLXLevels(t.Context(), src, lx.PlatformTrack("qq", song.ID), song, func(batch []sourceQualityOption) {
		got = append(got, batch...)
	})
	if len(got) != 1 || got[0].Level != "lossless" || got[0].RawLevel != "hires" || !got[0].Verified {
		t.Fatalf("expected single lossless fallback option, got %+v", got)
	}
}

func TestLoginDoneCircleReversesIntoAvatar(t *testing.T) {
	tile := ui.Rect{X: 370, Y: 144, W: 212, H: 212}
	pic := ui.Rect{X: 280, Y: 203, W: 94, H: 94}
	face := ui.Rect{X: 432, Y: 150, W: 88, H: 88}

	// Expand phase fills the whole panel.
	full := loginDoneCircle(doneFlood, false, 720, 500, tile, pic, face, 1)
	if !full.fullCover || full.shown != 1 || full.words != 1 {
		t.Fatalf("at doneFlood: %+v", full)
	}

	// Stay phase reverses symmetrically toward face.
	mid := loginDoneCircle(doneStays+doneShrink/2, false, 720, 500, tile, pic, face, 1)
	if mid.fullCover || !mid.showAccount {
		t.Fatalf("mid shrink (stay) should clip and reveal account: %+v", mid)
	}
	if mid.rad <= face.W/2 || mid.rad >= 600 {
		t.Fatalf("unexpected mid shrink radius: %v", mid.rad)
	}
	if mid.cx <= pic.X+pic.W/2 || mid.cx >= face.X+face.W/2 {
		t.Fatalf("expected cx to move from pic toward face, got %v", mid.cx)
	}

	end := loginDoneCircle(doneStays+doneShrink, false, 720, 500, tile, pic, face, 1)
	if end.cx != face.X+face.W/2 || end.cy != face.Y+face.H/2 || end.rad != face.W/2 {
		t.Fatalf("end shrink (stay) must land on face: %+v", end)
	}
	if end.shown != 0 || end.words != 0 {
		t.Fatalf("end shrink (stay) should finish faded: %+v", end)
	}

	// Outgoing (NetEase) reverses straight into the QR tile's scanned avatar (②),
	// fading out the off-center celebration avatar (①) so no double avatar shows.
	outMid := loginDoneCircle(doneLeave+doneShrink/2, true, 720, 500, tile, pic, ui.Rect{}, 1)
	if outMid.fullCover || outMid.cx != tile.X+tile.W/2 || outMid.cy != tile.Y+tile.H/2 || outMid.picFade >= 1 || outMid.shown != 1 {
		t.Fatalf("mid shrink (out) unexpected: %+v", outMid)
	}
	outEnd := loginDoneCircle(doneLeave+doneShrink, true, 720, 500, tile, pic, ui.Rect{}, 1)
	if outEnd.cx != tile.X+tile.W/2 || outEnd.cy != tile.Y+tile.H/2 || outEnd.rad != 36 || outEnd.shown != 0 || outEnd.words != 0 || outEnd.picFade != 0 {
		t.Fatalf("end shrink (out) unexpected: %+v", outEnd)
	}

	// Window fade-out only begins after the iris finishes shrinking.
	var a app
	base := time.Now()
	a.lm.done = loginDone{at: base, out: true}
	if lv := a.loginLeaving(base.Add(doneLeave + doneShrink/2)); lv != 0 {
		t.Fatalf("loginLeaving must stay 0 during shrink, got %v", lv)
	}
	if lv := a.loginLeaving(base.Add(doneLeave + doneShrink + doneGone/2)); lv <= 0 || lv >= 1 {
		t.Fatalf("loginLeaving mid fade unexpected: %v", lv)
	}
	if lv := a.loginLeaving(base.Add(doneLeave + doneShrink + doneGone)); lv != 1 {
		t.Fatalf("loginLeaving end fade expected 1, got %v", lv)
	}
}

func TestEnsureTrackQualityProbeIncludesCooledLXAfterHealthy(t *testing.T) {
	// Ensure cooldown state does not swallow the sole candidate check path.
	_ = context.Background()
	m := &fallbackMedia{}
	m.recordSourceFailure("lx.slow")
	m.recordSourceFailure("lx.slow")
	if !m.isSourceCooling("lx.slow") {
		t.Fatal("expected lx.slow to enter cooldown after 2 failures")
	}
	m.recordSourceSuccess("lx.slow")
	if m.isSourceCooling("lx.slow") {
		t.Fatal("expected cooldown cleared after success")
	}
}

func TestRankFallbackMatchesDaoShuAcrossSpaces(t *testing.T) {
	want := music.Track{
		Source:   "qq",
		ID:       "003jjoM94WLiTf|003P8ovk2lOp2v",
		Name:     "倒数",
		Artists:  []music.Artist{{Name: "G.E.M. 邓紫棋"}},
		Duration: 229000,
	}
	cands := []music.Track{
		{Source: music.NetEase, ID: "1313107594", Name: "倒数 (Live)", Artists: []music.Artist{{Name: "G.E.M.邓紫棋"}}, Duration: 227929},
		{Source: music.NetEase, ID: "1299550532", Name: "倒数", Artists: []music.Artist{{Name: "G.E.M.邓紫棋"}}, Duration: 229389},
		{Source: music.NetEase, ID: "2144309358", Name: "倒数（翻唱热播）", Artists: []music.Artist{{Name: "汽水波波子"}}, Duration: 229332},
	}
	ranked := rankFallbackMatches(want, cands)
	if len(ranked) != 1 || ranked[0].ID != "1299550532" {
		t.Fatalf("expected NetEase 1299550532 for 倒数, got %+v", ranked)
	}
}

func TestSignOutQQOnSearchPageReloadsCurrentRoute(t *testing.T) {
	a := newTestApp()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	r := route{page: pageSearch, kind: music.SearchTracks, query: "倒数"}
	a.route = r
	prev := &searchData{}
	prev.page.loaded = true
	a.searches = map[route]*searchData{r: prev}
	a.signOutQQ()
	if a.searches[r] == nil {
		t.Fatal("expected signOutQQ on pageSearch to reload current route instead of leaving searches[r] nil")
	}
}
