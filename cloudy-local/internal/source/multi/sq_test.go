package multi

import (
	"context"
	"errors"
	"testing"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

type sqProviderFixture struct {
	*fakeProvider
	sqCalls, regularCalls int
	lastTrack             music.Track
	sqStream              *music.Stream
	sqErr                 error
}

func (p *sqProviderFixture) SQStream(_ context.Context, t music.Track) (*music.Stream, error) {
	p.sqCalls++
	p.lastTrack = t
	return p.sqStream, p.sqErr
}

func (p *sqProviderFixture) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	p.regularCalls++
	return p.fakeProvider.Stream(ctx, t, q)
}

func TestQQBridgeSQStrictAndRegularFallback(t *testing.T) {
	p := &sqProviderFixture{fakeProvider: qqm()}
	p.servedQuality = music.QualityHigh
	b := New(cloudy(), p)
	tr := p.tracks[0]
	id := b.convert(tr).ID
	b.SetQQLevel(func() string { return "lossless" })
	if got := b.QQLevel(); got != "lossless" {
		t.Fatalf("bridge dropped the SQ preference: %q", got)
	}
	p.sqStream = &music.Stream{URL: "https://example.test/F000fixture.flac", Format: "flac", Quality: music.QualityLossless}
	ctx := context.Background()
	if s, err := b.SQStream(ctx, id); err != nil || s.Type != "flac" || s.Source != "qq" || s.Level != "lossless" || p.lastTrack.ID != tr.ID {
		t.Fatalf("strict SQ route returned %+v, %v", s, err)
	}
	for _, tc := range []struct{ sent, want error }{
		{music.ErrNoPermission, ncm.ErrUnavailable},
		{music.ErrNeedLogin, ncm.ErrNotSignedIn},
		{qq.ErrSQFormat, qq.ErrSQFormat},
		{qq.ErrSQNetwork, qq.ErrSQNetwork},
		{qq.ErrSQResponse, qq.ErrSQResponse},
	} {
		p.sqErr = tc.sent
		if s, err := b.SQStream(ctx, id); s != nil || !errors.Is(err, tc.want) {
			t.Fatalf("strict SQ route returned %+v, %v; expected %v", s, err, tc.want)
		}
	}
	p.sqErr = nil
	p.sqStream.Format = "mp3"
	if s, err := b.SQStream(ctx, id); s != nil || !errors.Is(err, qq.ErrSQFormat) {
		t.Fatal("strict SQ must not report other formats")
	}
	calls := p.sqCalls
	if s, err := b.SQStream(ctx, 42); s != nil || !errors.Is(err, music.ErrNotSupported) || p.sqCalls != calls || p.regularCalls != 0 {
		t.Fatal("strict SQ tried a non-QQ track or fell back to ordinary playback")
	}
	if s, err := b.Stream(ctx, id, "standard"); err != nil || s.Type != "mp3" || s.Level != "exhigh" || p.sqCalls != calls || p.regularCalls != 1 {
		t.Fatalf("regular MP3 route changed under SQ preference: %+v, %v", s, err)
	}
}
