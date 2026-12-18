package songmatch

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"strconv"

	"netease-music-mygo/internal/music"
)

func song(id int64, title string, names ...string) music.Track {
	track := music.Track{Source: "netease", ID: strconv.FormatInt(id, 10), Name: title}
	for _, name := range names {
		track.Artists = append(track.Artists, music.Artist{Name: name})
	}
	return track
}

func coverOf(id int64) *music.Ref {
	return &music.Ref{Source: "netease", ID: strconv.FormatInt(id, 10)}
}

func idOf(t music.Track) int64 {
	n, _ := strconv.ParseInt(t.ID, 10, 64)
	return n
}

// TestFind uses catalog-shaped results to check search terms, ranking and confidence.
func TestFind(t *testing.T) {
	qingTian := song(186016, "晴天", "周杰伦")
	qingTian.Duration = 269000
	qingTian.Unavailable = true
	covers := []music.Track{
		song(101, "晴天", "翻唱歌手甲"),
		song(102, "晴天", "翻唱歌手乙"),
		song(103, "晴天（翻唱）", "翻唱歌手丙"),
	}
	for i := range covers {
		covers[i].CoverOf = coverOf(186016)
	}
	qingTianResults := append(covers, song(104, "晴天", "同名歌手"), qingTian)
	guYongZhe := []music.Track{
		song(105, "孤勇者 (Live)", "陈奕迅"),
		song(106, "孤勇者 - 伴奏", "陈奕迅"),
		song(107, "孤勇者（鋼琴版）", "陈奕迅"),
		song(1901371647, "孤勇者", "陈奕迅"),
	}
	duet := []music.Track{
		song(108, "告白气球", "其他歌手"),
		song(109, "告白氣球", "费玉清"),
	}
	for _, tc := range []struct {
		name       string
		query      Query
		terms      []string
		pages      [][]music.Track
		wantIDs    []int64
		confidence Confidence
	}{
		{"original with artist", Query{Title: "晴天", Artist: "周杰伦"}, []string{"晴天 周杰伦"}, [][]music.Track{qingTianResults}, []int64{186016, 104, 101, 102, 103}, Sure},
		{"original without artist", Query{Title: "晴天"}, []string{"晴天"}, [][]music.Track{qingTianResults}, []int64{186016, 101, 102, 104, 103}, Unsure},
		{"no artist translation", Query{Title: "晴天", Artist: "Jay Chou"}, []string{"晴天 Jay Chou"}, [][]music.Track{qingTianResults}, []int64{186016, 104, 101, 102, 103}, Unsure},
		{"studio", Query{Title: "孤勇者", Artist: "陈奕迅"}, []string{"孤勇者 陈奕迅"}, [][]music.Track{guYongZhe}, []int64{1901371647, 105, 106, 107}, Sure},
		{"live", Query{Title: "孤勇者 (Live)", Artist: "陈奕迅"}, []string{"孤勇者 (Live) 陈奕迅"}, [][]music.Track{guYongZhe}, []int64{105, 1901371647, 106, 107}, Sure},
		{"piano", Query{Title: "孤勇者 钢琴版", Artist: "陈奕迅"}, []string{"孤勇者 钢琴版 陈奕迅"}, [][]music.Track{guYongZhe}, []int64{107, 1901371647, 105, 106}, Sure},
		{"width and traditional", Query{Title: "Ｌｅｍｏｎ", Artist: "米津玄師"}, []string{"Lemon 米津玄師"}, [][]music.Track{{song(28188427, "Lemon - From THE FIRST TAKE", "米津玄师")}}, []int64{28188427}, Sure},
		{"same singer with an extra credit", Query{Title: "Lemon", Artist: "米津玄师"}, []string{"Lemon 米津玄师"}, [][]music.Track{{song(536622304, "Lemon", "米津玄師"), song(1939880626, "Lemon (cos：米津玄师)", "米津玄师", "韩少泽")}}, []int64{536622304, 1939880626}, Sure},
		{"longer catalog credit", Query{Title: "光年之外", Artist: "邓紫棋"}, []string{"光年之外 邓紫棋"}, [][]music.Track{{song(449818741, "光年之外", "G.E.M.鄧紫棋")}}, []int64{449818741}, Sure},
		{"longer query credit", Query{Title: "光年之外", Artist: "G.E.M.鄧紫棋"}, []string{"光年之外 G.E.M.鄧紫棋"}, [][]music.Track{{song(449818741, "光年之外", "邓紫")}}, []int64{449818741}, Sure},
		{"one character substring", Query{Title: "光年之外", Artist: "邓"}, []string{"光年之外 邓"}, [][]music.Track{{song(449818741, "光年之外", "G.E.M.鄧紫棋")}}, []int64{449818741}, Unsure},
		{"slash credits", Query{Title: "告白气球", Artist: "周杰伦／费玉清"}, []string{"告白气球 周杰伦"}, [][]music.Track{duet}, []int64{109, 108}, Sure},
		{"mixed credits", Query{Title: "告白气球", Artist: "周杰伦、张三，李四 & 王五 Feat. 费玉清"}, []string{"告白气球 周杰伦"}, [][]music.Track{duet}, []int64{109, 108}, Sure},
		{"retry by title", Query{Title: "孤勇者", Artist: "陈奕迅"}, []string{"孤勇者 陈奕迅", "孤勇者"}, [][]music.Track{{qingTian}, guYongZhe}, []int64{1901371647, 105, 106, 107}, Sure},
		{"unrelated", Query{Title: "编出来的歌", Artist: "陈奕迅"}, []string{"编出来的歌 陈奕迅", "编出来的歌"}, [][]music.Track{nil, guYongZhe}, nil, NotFound},
		{"partial title", Query{Title: "天", Artist: "周杰伦"}, []string{"天 周杰伦"}, [][]music.Track{{qingTian}}, []int64{186016}, Unsure},
		{"exact beats partial", Query{Title: "晴天", Artist: "周杰伦"}, []string{"晴天 周杰伦"}, [][]music.Track{{song(111, "雨后晴天", "周杰伦"), covers[2]}}, []int64{103, 111}, Unsure},
		{"close different artists", Query{Title: "告白气球", Artist: "周杰伦 / 费玉清"}, []string{"告白气球 周杰伦"}, [][]music.Track{{duet[1], song(110, "告白气球", "周杰伦")}}, []int64{109, 110}, Unsure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			match, err := Find(t.Context(), tc.query, func(term string, limit int) ([]music.Track, error) {
				if calls >= len(tc.terms) || term != tc.terms[calls] || limit != 30 {
					t.Fatalf("unexpected search #%d: %q, limit %d", calls+1, term, limit)
				}
				page := tc.pages[calls]
				calls++
				return page, nil
			}, nil)
			if err != nil || calls != len(tc.terms) || match.Query != tc.query || match.Confidence != tc.confidence {
				t.Fatalf("Find = %+v, %v, searches = %d", match, err, calls)
			}
			var ids []int64
			for _, track := range match.Candidates {
				ids = append(ids, idOf(track))
			}
			if !slices.Equal(ids, tc.wantIDs) {
				t.Fatalf("candidate IDs = %v, want %v", ids, tc.wantIDs)
			}
			if len(tc.wantIDs) == 0 {
				if match.Track != nil {
					t.Fatalf("NotFound returned track %+v", match.Track)
				}
			} else if match.Track == nil || idOf(*match.Track) != tc.wantIDs[0] {
				t.Fatalf("selected %+v, want ID %d", match.Track, tc.wantIDs[0])
			}
		})
	}
}

// TestFindOriginalDetails checks that origin votes recover a missing track and survive lookup errors.
func TestFindOriginalDetails(t *testing.T) {
	const originalID = 186016
	original := song(originalID, "晴天", "周杰倫")
	tracks := []music.Track{song(101, "晴天", "甲"), song(102, "晴天", "乙"), song(103, "晴天", "丙")}
	for i := range tracks {
		tracks[i].CoverOf = coverOf(originalID)
	}
	otherCover := song(104, "晴天", "丁")
	otherCover.CoverOf = coverOf(200)
	for _, tc := range []struct {
		name       string
		tracks     []music.Track
		artist     string
		detailsErr error
		wantCalls  int
		wantID     int64
		confidence Confidence
	}{
		{"missing original", tracks, "周杰伦", nil, 1, originalID, Sure},
		{"details error", tracks, "周杰伦", errors.New("details failed"), 1, 101, Unsure},
		{"most referenced original gets the bonus", append([]music.Track{otherCover}, tracks...), "", nil, 1, originalID, Unsure},
		{"original already in search", append(slices.Clone(tracks), original), "周杰伦", nil, 0, originalID, Sure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			search := func(string, int) ([]music.Track, error) { return tc.tracks, nil }
			details := func(ids []string) ([]music.Track, error) {
				calls++
				if !slices.Equal(ids, []string{strconv.Itoa(originalID)}) {
					t.Fatalf("details IDs = %v, want [%d]", ids, originalID)
				}
				if tc.detailsErr != nil {
					return nil, tc.detailsErr
				}
				return []music.Track{original}, nil
			}
			match, err := Find(t.Context(), Query{Title: "晴天", Artist: tc.artist}, search, details)
			if err != nil || match.Track == nil || idOf(*match.Track) != tc.wantID || match.Confidence != tc.confidence || calls != tc.wantCalls {
				t.Fatalf("Find = %+v, %v, details calls = %d", match, err, calls)
			}
			if len(match.Candidates) == 0 || idOf(match.Candidates[0]) != tc.wantID {
				t.Fatalf("expected ID %d as first candidate, got %+v", tc.wantID, match.Candidates)
			}
		})
	}
}

// TestArtistScript checks that the spelling table applies to artist credits.
func TestArtistScript(t *testing.T) {
	traditional := artistSet(splitArtists("米津玄師／張學友、陳奕迅、劉德華、鄧紫棋、楊千嬅、成龍、伍佰 & China Blue、王力宏、林俊傑、魏如萱、東山奈央、梁朝偉"))
	simplified := artistSet(splitArtists("米津玄师/张学友、陈奕迅、刘德华、邓紫棋、杨千嬅、成龙、伍佰 & China Blue、王力宏、林俊杰、魏如萱、东山奈央、梁朝伟"))
	if !slices.Equal(traditional, simplified) {
		t.Fatalf("artist sets differ: %v and %v", traditional, simplified)
	}
}

// TestDurationAndPlayable checks that equal scores prefer playable tracks and that duration can break the tie.
func TestDurationAndPlayable(t *testing.T) {
	locked := song(1, "Lemon", "米津玄師")
	locked.Unavailable, locked.Duration = true, 250000
	tracks := []music.Track{locked}
	for id := int64(2); id <= 10; id++ {
		track := song(id, "Lemon (feat. guest)", "米津玄师")
		track.Duration = 235000
		tracks = append(tracks, track)
	}
	search := func(string, int) ([]music.Track, error) { return tracks, nil }
	q := Query{Title: "Lemon", Artist: "米津玄师"}
	match, err := Find(t.Context(), q, search, nil)
	if err != nil || match.Track == nil || idOf(*match.Track) != 2 || len(match.Candidates) != 8 || match.Confidence != Sure {
		t.Fatalf("without duration: %+v, %v", match, err)
	}
	q.Duration = 255 * time.Second
	match, err = Find(t.Context(), q, search, nil)
	if err != nil || match.Track == nil || idOf(*match.Track) != 1 || match.Confidence != Sure {
		t.Fatalf("with duration: %+v, %v", match, err)
	}
}

// TestFindStopsOnError checks that an error or cancellation stops the fallback search.
func TestFindStopsOnError(t *testing.T) {
	q := Query{Title: "晴天", Artist: "周杰伦"}
	searchErr := errors.New("search failed")
	calls := 0
	search := func(string, int) ([]music.Track, error) {
		calls++
		return nil, searchErr
	}
	if _, err := Find(t.Context(), q, search, nil); !errors.Is(err, searchErr) || calls != 1 {
		t.Fatalf("search error = %v, calls = %d", err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls = 0
	_, err := Find(ctx, q, func(string, int) ([]music.Track, error) {
		calls++
		cancel()
		return nil, nil
	}, nil)
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("canceled search error = %v, calls = %d", err, calls)
	}
	if _, err := Find(ctx, q, search, nil); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("already canceled search error = %v, calls = %d", err, calls)
	}
}
