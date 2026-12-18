package multi

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
)

type pageCall struct {
	limit  int
	offset int
}

type pagedProvider struct {
	*fakeProvider
	pageCalls []pageCall
	pageFn    func(limit, offset int) ([]music.Track, error)
}

func (p *pagedProvider) SearchPage(_ context.Context, _ string, _ music.Kind, limit, offset int) ([]music.Track, error) {
	p.calls++
	p.pageCalls = append(p.pageCalls, pageCall{limit: limit, offset: offset})
	return p.pageFn(limit, offset)
}

func makeTracks(src music.Source, prefix string, start, count int) []music.Track {
	out := make([]music.Track, count)
	for i := range out {
		n := start + i
		out[i] = music.Track{
			Source:   src,
			ID:       fmt.Sprintf("%s%d", prefix, n),
			Name:     fmt.Sprintf("Song %s%d", prefix, n),
			Artists:  []string{"周杰伦"},
			Album:    fmt.Sprintf("Album %d", n),
			Duration: 240 * time.Second,
		}
	}
	return out
}

func TestSearchQQShortPageContinuesAndStops(t *testing.T) {
	qq := &pagedProvider{
		fakeProvider: &fakeProvider{name: "qq"},
		pageFn: func(limit, offset int) ([]music.Track, error) {
			page := offset/limit + 1
			switch page {
			case 1:
				return makeTracks("qq", "q", 1, 15), nil
			case 2:
				return makeTracks("qq", "q", 16, 15), nil
			default:
				return nil, nil
			}
		},
	}
	b := New(qq)
	b.SetSearchMode(ModeQQ)

	p1, err := b.SearchPage("周杰伦", ncm.SearchSongs, 60, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Songs) != 15 || !p1.More || p1.Total != 15 {
		t.Fatalf("page 1 = (len=%d, more=%v, total=%d), want (15, true, 15)", len(p1.Songs), p1.More, p1.Total)
	}

	p2, err := b.SearchPage("周杰伦", ncm.SearchSongs, 60, 60)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Songs) != 15 || !p2.More || p2.Total != 30 {
		t.Fatalf("page 2 = (len=%d, more=%v, total=%d), want (15, true, 30)", len(p2.Songs), p2.More, p2.Total)
	}

	p3, err := b.SearchPage("周杰伦", ncm.SearchSongs, 60, 120)
	if err != nil {
		t.Fatal(err)
	}
	if len(p3.Songs) != 0 || p3.More || p3.Total != 30 {
		t.Fatalf("page 3 = (len=%d, more=%v, total=%d), want (0, false, 30)", len(p3.Songs), p3.More, p3.Total)
	}

	wantCalls := []pageCall{{60, 0}, {60, 60}, {60, 120}}
	if !slices.Equal(qq.pageCalls, wantCalls) {
		t.Fatalf("QQ calls = %+v, want %+v", qq.pageCalls, wantCalls)
	}
}

func TestSearchQQDeduplicatesRepeatedPageAndStops(t *testing.T) {
	qq := &pagedProvider{
		fakeProvider: &fakeProvider{name: "qq"},
		pageFn: func(limit, offset int) ([]music.Track, error) {
			switch offset / limit {
			case 0:
				return makeTracks("qq", "q", 1, 2), nil
			case 1:
				return makeTracks("qq", "q", 2, 2), nil // overlaps q2, adds q3
			default:
				return makeTracks("qq", "q", 1, 3), nil // all already seen
			}
		},
	}
	b := New(qq)
	b.SetSearchMode(ModeQQ)

	p1, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Songs) != 2 || !p1.More || p1.Total != 2 {
		t.Fatalf("page 1 = (len=%d, more=%v, total=%d), want (2, true, 2)", len(p1.Songs), p1.More, p1.Total)
	}

	p2, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Songs) != 1 || p2.Songs[0].Name != "Song q3" || !p2.More || p2.Total != 3 {
		t.Fatalf("page 2 = %+v, want only Song q3 with More=true Total=3", p2)
	}

	p3, err := b.SearchPage("周杰伦", ncm.SearchSongs, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(p3.Songs) != 0 || p3.More || p3.Total != 3 {
		t.Fatalf("page 3 = (len=%d, more=%v, total=%d), want (0, false, 3)", len(p3.Songs), p3.More, p3.Total)
	}
}

func TestSearchAggregatedIndependentPagingAndCrossPageDedup(t *testing.T) {
	mk := func(src music.Source, id, name string) music.Track {
		return music.Track{
			Source:   src,
			ID:       id,
			Name:     name,
			Artists:  []string{"周杰伦"},
			Album:    name,
			Duration: 240 * time.Second,
		}
	}
	ne := &pagedProvider{
		fakeProvider: &fakeProvider{name: "netease"},
		pageFn: func(limit, offset int) ([]music.Track, error) {
			switch offset / limit {
			case 0:
				return []music.Track{mk("netease", "101", "晴天"), mk("netease", "102", "稻香"), mk("netease", "103", "七里香")}, nil
			case 1:
				return []music.Track{mk("netease", "104", "夜曲"), mk("netease", "105", "东风破")}, nil
			default:
				return nil, nil
			}
		},
	}
	qq := &pagedProvider{
		fakeProvider: &fakeProvider{name: "qq"},
		pageFn: func(limit, offset int) ([]music.Track, error) {
			switch offset / limit {
			case 0:
				return []music.Track{mk("qq", "qq101", "晴天"), mk("qq", "qq201", "花海")}, nil
			case 1:
				return []music.Track{mk("qq", "qq102", "稻香"), mk("qq", "qq202", "搁浅")}, nil
			case 2:
				return []music.Track{mk("qq", "qq203", "发如雪")}, nil
			default:
				return nil, nil
			}
		},
	}

	b := New(ne, qq)
	b.SetMergeDuplicates(true)

	names := func(songs []ncm.Track) []string {
		out := make([]string, len(songs))
		for i, s := range songs {
			out[i] = s.Name
		}
		return out
	}

	p1, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(p1.Songs), []string{"晴天", "稻香", "花海", "七里香"}) || !p1.More || p1.Total != 4 {
		t.Fatalf("page 1 = %v (more=%v, total=%d)", names(p1.Songs), p1.More, p1.Total)
	}

	p2, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(p2.Songs), []string{"夜曲", "东风破", "搁浅"}) || !p2.More || p2.Total != 7 {
		t.Fatalf("page 2 = %v (more=%v, total=%d)", names(p2.Songs), p2.More, p2.Total)
	}
	if peerID, ok := b.MergedPeerFor(102, "qq"); !ok || peerID != synth("qq", "qq102") {
		t.Fatalf("cross-page duplicate 稻香 was not linked: ok=%v peer=%d", ok, peerID)
	}

	p3, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 6)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(p3.Songs), []string{"发如雪"}) || !p3.More || p3.Total != 8 {
		t.Fatalf("page 3 = %v (more=%v, total=%d)", names(p3.Songs), p3.More, p3.Total)
	}

	p4, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 9)
	if err != nil {
		t.Fatal(err)
	}
	if len(p4.Songs) != 0 || p4.More || p4.Total != 8 {
		t.Fatalf("page 4 = %v (more=%v, total=%d)", names(p4.Songs), p4.More, p4.Total)
	}

	wantCalls := []pageCall{{3, 0}, {3, 3}, {3, 6}, {3, 9}}
	if !slices.Equal(ne.pageCalls, wantCalls) || !slices.Equal(qq.pageCalls, wantCalls) {
		t.Fatalf("source calls ne=%+v qq=%+v, want %+v", ne.pageCalls, qq.pageCalls, wantCalls)
	}

	// Re-opening page 1 hits cache while resetting cross-page state so page 2 works again.
	cachedP1, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(cachedP1.Songs), []string{"晴天", "稻香", "花海", "七里香"}) || !cachedP1.More || cachedP1.Total != 4 {
		t.Fatalf("cached page 1 = %v (more=%v, total=%d)", names(cachedP1.Songs), cachedP1.More, cachedP1.Total)
	}
	if len(ne.pageCalls) != 4 || len(qq.pageCalls) != 4 {
		t.Fatalf("expected cache hit on repeat page 1, got ne=%d qq=%d", len(ne.pageCalls), len(qq.pageCalls))
	}
	againP2, err := b.SearchPage("周杰伦", ncm.SearchSongs, 3, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(againP2.Songs), []string{"夜曲", "东风破", "搁浅"}) || !againP2.More {
		t.Fatalf("page 2 after cached page 1 = %v (more=%v)", names(againP2.Songs), againP2.More)
	}
}
