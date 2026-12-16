package player

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/netease"
)

func sqFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestQQFLACValidatesDecodedAudio(t *testing.T) {
	b := sqFixture(t)
	off, err := flacDataStart(downloaded(b))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"metadata only", b[:off]},
		{"truncated first frame", b[:off+12]},
		{"non FLAC", []byte("QMC encrypted or other unknown payload")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if s, err := decodeSQ(downloaded(tc.data)); s != nil || !errors.Is(err, ErrSQInvalidAudio) {
				t.Fatalf("want invalid audio; got stream %v, error %v", s != nil, err)
			}
		})
	}
	s, err := decodeSQ(downloaded(b))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var dst [256]float32
	if n, err := s.Read(dst[:]); err != nil || n != len(dst) || s.pos != int64(n/2) {
		t.Fatalf("prepared stream did not preserve samples at position zero: n=%d pos=%d err=%v", n, s.pos, err)
	}
}

func sqPlaybackFixture(t *testing.T, payload []byte) (*Player, chan func(), *atomic.Int32) {
	t.Helper()
	quietNavigation(t)
	ordinary := retryAudio(t)
	songURL = func(context.Context, int64, string) (*netease.Stream, error) { return ordinary, nil }
	oldQQ, oldSQ, oldLevel := IsQQTrack, ResolveSQStream, QQLevel
	t.Cleanup(func() { IsQQTrack, ResolveSQStream, QQLevel = oldQQ, oldSQ, oldLevel })
	IsQQTrack = func(id int64) bool { return id == -1 || id == -2 }
	QQLevel = func() string { return "exhigh" }
	ResolveSQStream = func(context.Context, int64) (*netease.Stream, error) {
		return &netease.Stream{URL: "https://sq.test/song", Size: int64(len(payload)), Type: "flac", Source: "qq", Level: QualitySQ}, nil
	}
	requests := new(atomic.Int32)
	transport := http.DefaultTransport
	http.DefaultTransport = navigationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "sq.test" {
			return transport.RoundTrip(r)
		}
		requests.Add(1)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload)), Request: r}, nil
	})
	p, ch := navigationPlayer(t, []netease.Track{{ID: -1, Duration: 5000}, {ID: -2, Duration: 5000}})
	p.Jump(0)
	finishNavigation(t, p, ch)
	if p.Playing() {
		p.TogglePlay()
	}
	p.Seek(750 * time.Millisecond)
	return p, ch, requests
}

func waitSQ(t *testing.T, posts <-chan func(), done <-chan error) error {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case f := <-posts:
			f()
		case err := <-done:
			return err
		case <-deadline.C:
			t.Fatal("SQ callback was not delivered")
		}
	}
}

func TestQQFLACFailureKeepsPlayback(t *testing.T) {
	p, ch, _ := sqPlaybackFixture(t, []byte("not a FLAC stream"))
	oldOut, oldStream, oldInfo, pos, gen := p.out, p.stream, p.info, p.Position(), p.gen
	done := make(chan error, 1)
	p.TrySQ(func(err error) { done <- err })
	if err := waitSQ(t, ch, done); !errors.Is(err, ErrSQInvalidAudio) {
		t.Fatalf("failure = %v", err)
	}
	if p.out != oldOut || p.stream != oldStream || p.info != oldInfo || p.Position() != pos || p.gen != gen || p.Playing() {
		t.Fatal("failed SQ selection changed playback")
	}
}

func TestQQFLACSwitchReusesPreparedAudio(t *testing.T) {
	p, ch, requests := sqPlaybackFixture(t, sqFixture(t))
	pos, oldStream := p.Position(), p.stream
	done := make(chan error, 1)
	p.TrySQ(func(err error) { done <- err })
	if err := waitSQ(t, ch, done); err != nil {
		t.Fatal(err)
	}
	if p.info == nil || p.info.Level != QualitySQ || p.info.Type != "flac" || p.stream == oldStream || p.Playing() || p.Position() != pos {
		t.Fatalf("switch did not retain track position/pause or install FLAC: info=%v pos=%v want=%v playing=%v", p.info, p.Position(), pos, p.Playing())
	}
	if requests.Load() != 1 {
		t.Fatalf("switch downloaded %d times; want 1", requests.Load())
	}
}

func TestQQFLACIgnoresStaleCheck(t *testing.T) {
	p, ch, _ := sqPlaybackFixture(t, sqFixture(t))
	nowStarted, release := make(chan struct{}), make(chan struct{})
	orig := ResolveSQStream
	ResolveSQStream = func(ctx context.Context, id int64) (*netease.Stream, error) {
		close(nowStarted)
		<-release
		return orig(ctx, id)
	}
	done := make(chan error, 1)
	p.TrySQ(func(err error) { done <- err })
	<-nowStarted
	p.Jump(1)
	close(release)
	if err := waitSQ(t, ch, done); !errors.Is(err, ErrSQStale) {
		t.Fatalf("stale result = %v", err)
	}
	finishNavigation(t, p, ch)
	if p.Current().ID != -2 || p.info == nil || p.info.Type != "mp3" {
		t.Fatal("stale SQ selection replaced a different track")
	}
}

func TestQQFLACConfiguredLoadFallbackHasActualMetadata(t *testing.T) {
	p, ch, requests := sqPlaybackFixture(t, []byte("wrong format"))
	QQLevel = func() string { return QualitySQ }
	p.Jump(1)
	finishNavigation(t, p, ch)
	if requests.Load() != 1 || p.info == nil || p.info.Type != "mp3" || p.info.Level != "exhigh" {
		t.Fatalf("expected one strict attempt then a truthful MP3 fallback: attempts=%d info=%v", requests.Load(), p.info)
	}
}

func TestQQFLACPreflightTimeoutInterruptsMediaRead(t *testing.T) {
	oldSQ, transport := ResolveSQStream, http.DefaultTransport
	t.Cleanup(func() { ResolveSQStream, http.DefaultTransport = oldSQ, transport })
	ResolveSQStream = func(context.Context, int64) (*netease.Stream, error) {
		return &netease.Stream{URL: "https://stall-sq.test/song", Type: "flac", Source: "qq", Level: QualitySQ}, nil
	}
	requests := new(atomic.Int32)
	http.DefaultTransport = navigationTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "stall-sq.test" {
			return transport.RoundTrip(r)
		}
		requests.Add(1)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: &retryBody{ctx: r.Context()}, Request: r}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if info, s, err := openSQ(ctx, -1); info != nil || s != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a deadline without a stream, got info=%v stream=%v err=%v", info, s != nil, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("want deadline to exercise a media read, saw %d requests", requests.Load())
	}
}
