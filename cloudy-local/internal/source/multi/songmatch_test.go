package multi

import (
	"context"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/ocr"
	"netease-music-mygo/internal/legacysongmatch"
)

func TestMatchOnSourceAndStripSuffix(t *testing.T) {
	ne := &fakeProvider{name: "netease"}
	qqP := &fakeProvider{
		name: "qq",
		searchFn: func(query string) []music.Track {
			return []music.Track{
				{
					Source:   "qq",
					ID:       "001q",
					Name:     "晴天",
					Artists:  []string{"周杰伦"},
					Album:    "叶惠美",
					Duration: 269 * time.Second,
				},
			}
		},
	}
	b := New(ne, qqP)

	m, err := b.MatchOnSource(context.Background(), songmatch.Query{
		Title:    "晴天",
		Artist:   "周杰伦",
		Duration: 269 * time.Second,
	}, "qq")
	if err != nil {
		t.Fatalf("MatchOnSource error: %v", err)
	}
	if m.Confidence != songmatch.Sure || m.Track == nil {
		t.Fatalf("expected Sure match, got %+v", m)
	}
	if m.Track.ID >= 0 || !b.IsQQTrack(m.Track.ID) {
		t.Fatalf("expected registered negative QQ track ID, got %d", m.Track.ID)
	}
	if m.Track.Album.Name != "叶惠美" {
		t.Fatalf("expected stripped album name 叶惠美, got %q", m.Track.Album.Name)
	}
}

func TestMatchCrossSourceFallbackAndFindAlternative(t *testing.T) {
	ne := &fakeProvider{
		name: "netease",
		searchFn: func(query string) []music.Track {
			// Only an unplayable VIP-locked track on NetEase.
			return []music.Track{{
				Source:   "netease",
				ID:       "186016",
				Name:     "晴天",
				Artists:  []string{"周杰伦"},
				Duration: 269 * time.Second,
				Extra:    map[string]string{"fee": "1"},
			}}
		},
	}
	qqP := &fakeProvider{
		name: "qq",
		searchFn: func(query string) []music.Track {
			return []music.Track{{
				Source:   "qq",
				ID:       "0039MnYb0qxYhV",
				Name:     "晴天",
				Artists:  []string{"周杰伦"},
				Duration: 269 * time.Second,
			}}
		},
	}
	b := New(ne, qqP)

	cm, err := b.MatchCrossSource(context.Background(), songmatch.Query{
		Title:    "晴天",
		Artist:   "周杰伦",
		Duration: 269 * time.Second,
	}, "netease")
	if err != nil {
		t.Fatalf("MatchCrossSource error: %v", err)
	}
	if cm.Source != "qq" || cm.Confidence != songmatch.Sure || cm.Track == nil {
		t.Fatalf("expected fallback to playable qq Sure match, got %+v", cm)
	}

	alt, ok := b.FindAlternative(context.Background(), ncm.Track{
		ID:       186016,
		Name:     "晴天",
		Artists:  []ncm.Artist{{Name: "周杰伦"}},
		Duration: 269000,
	})
	if !ok || !b.IsQQTrack(alt.ID) {
		t.Fatalf("expected FindAlternative to find QQ track, got ok=%v alt=%+v", ok, alt)
	}
}

func TestMatchOCRResult(t *testing.T) {
	ne := &fakeProvider{
		name: "netease",
		searchFn: func(query string) []music.Track {
			return []music.Track{{
				Source:  "netease",
				ID:      "418603077",
				Name:    "稻香",
				Artists: []string{"周杰伦"},
			}}
		},
	}
	b := New(ne)
	res := ocr.Result{
		Lines: []ocr.Line{
			{Text: "播放全部"},
			{Text: "04:29"},
			{Text: "1. 稻香 - 周杰伦"},
		},
	}
	matches := b.MatchOCRResult(context.Background(), res, "netease")
	if len(matches) != 1 {
		t.Fatalf("expected 1 parsed OCR song line, got %d (%+v)", len(matches), matches)
	}
	if matches[0].Match.Confidence != songmatch.Sure || matches[0].Match.Track == nil || matches[0].Match.Track.ID != 418603077 {
		t.Fatalf("unexpected OCR match: %+v", matches[0])
	}
}
