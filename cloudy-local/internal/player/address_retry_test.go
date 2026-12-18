package player

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"netease-music-mygo/internal/music"
)

// A rejected or incomplete address answer must recover through the real
// request path without another click: as the source reports a refusal, an
// answer it could not read, or no address.
func TestAddressResponseAutomaticallyRecovers(t *testing.T) {
	for _, failure := range []struct {
		name string
		err  error
	}{
		{"refused", errors.New("获取播放地址失败（400）")},
		{"signed_out", errors.New("获取播放地址失败（301）")},
		{"busy", errors.New("获取播放地址失败（-460）")},
		{"unreadable", errors.New("invalid character '<' looking for beginning of value")},
		{"no_address", music.ErrNoStream},
	} {
		t.Run(failure.name, func(t *testing.T) {
			quietNavigation(t)
			retryAudio(t)
			requests := 0
			songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
				if id != 2 {
					return nil, errors.New("player test: no stream")
				}
				requests++
				if requests == 1 {
					return nil, failure.err
				}
				return &Stream{URL: "https://audio.test/song", Type: "mp3", Level: "exhigh"}, nil
			}
			p, ch := navigationPlayer(t, []music.Track{{Source: "netease", ID: "1"}, {Source: "netease", ID: "2", Duration: 5000}, {Source: "netease", ID: "3"}})
			p.Next()
			finishNavigation(t, p, ch)
			if requests != 2 || p.Current().ID != "2" || !p.Ready() || !p.Playing() || p.Loading() {
				t.Fatalf("URL failure stopped or skipped: requests=%v current=%v ready=%v playing=%v loading=%v error=%q", requests, p.Current().ID, p.Ready(), p.Playing(), p.Loading(), p.Err())
			}
		})
	}
}

// An unknown URL error code must keep loading beyond the old three-attempt fallback.
func TestAddressFailuresKeepRetrying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quietNavigation(t)
		calls := 0
		songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
			calls++
			return nil, errors.New("获取播放地址失败（400）")
		}
		p, ch := navigationPlayer(t, []music.Track{{Source: "netease", ID: "1"}, {Source: "netease", ID: "2"}, {Source: "netease", ID: "3"}})
		p.Next()
		settleRetries(ch)
		for _, delay := range []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second} {
			time.Sleep(delay)
			settleRetries(ch)
		}
		if calls != 7 || p.Current().ID != "2" || !p.Loading() || !p.Playing() {
			t.Fatalf("URL retry stopped: calls=%v current=%v loading=%v playing=%v error=%q", calls, p.Current().ID, p.Loading(), p.Playing(), p.Err())
		}
	})
}

// A song the service refuses with its own code, or answers again and again
// with no address, is skipped instead of holding the queue on it.
func TestAddressRefusedSongIsSkipped(t *testing.T) {
	for _, refusal := range []struct {
		name  string
		err   func() error
		calls int
	}{
		{"song_code", func() error { return music.ErrUnavailable }, 1},
		{"no_address", func() error { return music.ErrNoStream }, 1 + songRetries},
	} {
		t.Run(refusal.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				quietNavigation(t)
				calls := 0
				songURL = func(ctx context.Context, id int64, level string) (*Stream, error) {
					if id == 2 {
						calls++
						return nil, refusal.err()
					}
					return nil, errors.New("获取播放地址失败（400）")
				}
				p, ch := navigationPlayer(t, []music.Track{{Source: "netease", ID: "1"}, {Source: "netease", ID: "2"}, {Source: "netease", ID: "3"}})
				p.Next()
				for range 6 {
					settleRetries(ch)
					time.Sleep(4 * time.Second)
				}
				settleRetries(ch)
				if calls != refusal.calls || p.Current().ID != "3" {
					t.Fatalf("refused song held the queue: calls=%v current=%v error=%q", calls, p.Current().ID, p.Err())
				}
			})
		})
	}
}
