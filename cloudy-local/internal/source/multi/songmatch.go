package multi

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/ocr"
	"netease-music-mygo/internal/legacysongmatch"
	sourceNetease "netease-music-mygo/internal/source/netease"
)

// CrossMatch records a songmatch result together with the provider source it came from.
type CrossMatch struct {
	songmatch.Match
	Source music.Source
}

// OCRMatch pairs one recognized OCR line with its parsed query and cross-source match.
type OCRMatch struct {
	Line   string
	Query  songmatch.Query
	Match  songmatch.Match
	Source music.Source
}

var (
	ocrIndexPrefixRe = regexp.MustCompile(`^\s*\d{1,3}[\.、\)]\s+`)
	ocrTimeOnlyRe    = regexp.MustCompile(`^\s*\d{1,2}:\d{2}(:\d{2})?\s*$`)
	ocrNumberOnlyRe  = regexp.MustCompile(`^\s*\d+\s*$`)
	ocrSplitSeps     = []string{" - ", " — ", " – ", " / ", " | "}
)

// MatchOnSource matches q against the named source ("netease" or "qq") using
// upstream songmatch scoring.
func (b *Bridge) MatchOnSource(ctx context.Context, q songmatch.Query, source music.Source) (songmatch.Match, error) {
	p := b.providerOf(source)
	if p == nil {
		return songmatch.Match{Query: q}, fmt.Errorf("multi: 没有 %s 这个源", source)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var search songmatch.Search
	var details songmatch.Details
	if _, realNetease := p.(*sourceNetease.Client); realNetease && source == "netease" {
		search = ncm.Search
		details = ncm.SongDetails
	} else {
		search = func(term string, limit int) ([]ncm.Track, error) {
			tracks, err := p.Search(ctx, term, music.KindSong, limit)
			if err != nil {
				return nil, err
			}
			out := make([]ncm.Track, 0, len(tracks))
			for _, t := range tracks {
				nt := b.convert(t)
				// Keep album clean when scoring/inspecting converted tracks.
				nt.Album.Name = StripSourceSuffix(nt.Album.Name, t.Source)
				if feeStr := t.Extra["fee"]; feeStr != "" {
					if fee, err := strconv.Atoi(feeStr); err == nil {
						nt.Fee = fee
					}
				}
				out = append(out, nt)
			}
			return out, nil
		}
	}

	m, err := songmatch.Find(ctx, q, search, details)
	if err == nil && m.Track != nil && m.Track.ID > 0 {
		b.rememberNeteaseTrack(*m.Track)
	}
	return m, err
}

// MatchCrossSource searches preferSource first and falls back to the other
// configured source when no Sure (and playable) match is found.
func (b *Bridge) MatchCrossSource(ctx context.Context, q songmatch.Query, preferSource music.Source) (CrossMatch, error) {
	order := b.sourceOrder(preferSource)
	if len(order) == 0 {
		return CrossMatch{Match: songmatch.Match{Query: q}}, fmt.Errorf("multi: 没有可用的源")
	}
	var best CrossMatch
	var lastErr error
	for _, src := range order {
		m, err := b.MatchOnSource(ctx, q, src)
		if err != nil {
			lastErr = err
			continue
		}
		if m.Track != nil && best.Track == nil {
			best = CrossMatch{Match: m, Source: src}
		}
		if m.Confidence == songmatch.Sure && m.Track != nil && (src != "netease" || m.Track.Playable()) {
			return CrossMatch{Match: m, Source: src}, nil
		}
		// Keep a higher-confidence fallback if preferred source was only Unsure/NotFound.
		if m.Confidence > best.Confidence && m.Track != nil {
			best = CrossMatch{Match: m, Source: src}
		}
	}
	if best.Track != nil {
		return best, nil
	}
	if lastErr != nil {
		return CrossMatch{Match: songmatch.Match{Query: q}}, lastErr
	}
	return CrossMatch{Match: songmatch.Match{Query: q}}, nil
}

// FindAlternative looks up a matching track on the opposite source of tr and
// reuses a merged peer before asking songmatch for a Sure match.
func (b *Bridge) FindAlternative(ctx context.Context, tr ncm.Track) (ncm.Track, bool) {
	src := b.trackSource(tr.ID)
	target := music.Source("qq")
	if src == "qq" {
		target = "netease"
	}
	if id, ok := b.MergedPeerFor(tr.ID, target); ok {
		if target == "netease" {
			if peer, found := b.lookupNeteaseTrack(id); found {
				return peer, true
			}
		} else if peer, found := b.lookup(id); found {
			return b.convert(peer), true
		}
	}
	if b.providerOf(target) == nil {
		return ncm.Track{}, false
	}
	q := QueryFromTrack(tr)
	if q.Title == "" {
		return ncm.Track{}, false
	}
	m, err := b.MatchOnSource(ctx, q, target)
	if err != nil || m.Track == nil {
		return ncm.Track{}, false
	}
	if m.Confidence != songmatch.Sure && !SameSongAcrossSources(tr, *m.Track) {
		return ncm.Track{}, false
	}
	if target == "netease" && !m.Track.Playable() {
		return ncm.Track{}, false
	}
	return *m.Track, true
}

// MatchOCRResult parses recognized OCR lines into track queries and matches
// them across sources, preferring preferSource.
func (b *Bridge) MatchOCRResult(ctx context.Context, res ocr.Result, preferSource music.Source) []OCRMatch {
	var out []OCRMatch
	for _, ln := range res.Lines {
		q, ok := ParseOCRLine(ln.Text)
		if !ok {
			continue
		}
		m, err := b.MatchCrossSource(ctx, q, preferSource)
		if err != nil {
			out = append(out, OCRMatch{Line: ln.Text, Query: q, Match: songmatch.Match{Query: q}})
			continue
		}
		out = append(out, OCRMatch{Line: ln.Text, Query: q, Match: m.Match, Source: m.Source})
	}
	return out
}

// QueryFromTrack builds a songmatch.Query from a netease.Track (including
// converted QQ tracks).
func QueryFromTrack(tr ncm.Track) songmatch.Query {
	artists := make([]string, 0, len(tr.Artists))
	for _, ar := range tr.Artists {
		if name := strings.TrimSpace(ar.Name); name != "" {
			artists = append(artists, name)
		}
	}
	return songmatch.Query{
		Title:    strings.TrimSpace(tr.Name),
		Artist:   strings.Join(artists, " / "),
		Duration: time.Duration(tr.Duration) * time.Millisecond,
	}
}

// ParseOCRLine extracts a songmatch.Query from a single OCR text line such as
// "1. 晴天 - 周杰伦" or "稻香". Non-song UI noise lines return false.
func ParseOCRLine(line string) (songmatch.Query, bool) {
	s := strings.TrimSpace(line)
	if s == "" || ocrTimeOnlyRe.MatchString(s) || ocrNumberOnlyRe.MatchString(s) {
		return songmatch.Query{}, false
	}
	s = ocrIndexPrefixRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if len([]rune(s)) < 2 {
		return songmatch.Query{}, false
	}
	switch s {
	case "播放全部", "全部播放", "收藏", "下载", "评论", "分享", "单曲", "歌手", "专辑", "歌单":
		return songmatch.Query{}, false
	}
	for _, sep := range ocrSplitSeps {
		if idx := strings.Index(s, sep); idx > 0 {
			title := strings.TrimSpace(s[:idx])
			artist := strings.TrimSpace(s[idx+len(sep):])
			if title != "" {
				return songmatch.Query{Title: title, Artist: artist}, true
			}
		}
	}
	return songmatch.Query{Title: s}, true
}

// StripSourceSuffix removes the display-only " · QQ" (or standalone "QQ")
// suffix added by Bridge.convert.
func StripSourceSuffix(album string, src music.Source) string {
	if src == "" || src == "netease" {
		return album
	}
	tag := strings.ToUpper(string(src))
	if album == tag {
		return ""
	}
	return strings.TrimSuffix(album, " · "+tag)
}

func (b *Bridge) sourceOrder(prefer music.Source) []music.Source {
	var order []music.Source
	if prefer != "" && b.providerOf(prefer) != nil {
		order = append(order, prefer)
	}
	for _, p := range b.providersSnapshot() {
		if p.Name() != prefer {
			order = append(order, p.Name())
		}
	}
	return order
}

func (b *Bridge) trackSource(id int64) music.Source {
	if t, ok := b.lookup(id); ok {
		return t.Source
	}
	return "netease"
}
