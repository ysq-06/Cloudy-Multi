package netease

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSongCommentCountOnlyAcceptsExplicitTotals(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"positive", `{"code":200,"total":27}`, 27},
		{"zero", `{"code":200,"total":0}`, 0},
		{"missing", `{"code":200,"comments":[]}`, -1},
		{"null", `{"code":200,"total":null}`, -1},
		{"negative", `{"code":200,"total":-1}`, -1},
		{"API failure", `{"code":429,"total":0}`, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = songContextTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Path != "/api/v1/resource/comments/R_SO_4_123" || r.URL.Query().Get("limit") != "0" || r.URL.Query().Get("offset") != "0" {
					t.Errorf("unexpected count request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			got, err := SongCommentCount(context.Background(), 123)
			if got != tc.want || (err != nil) != (tc.want < 0) {
				t.Fatalf("count=(%d, %v); want %d", got, err, tc.want)
			}
		})
	}
}

func TestSongCommentCountPropagatesContext(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = songContextTransport(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() != context.Canceled {
			t.Error("request did not inherit cancellation")
		}
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if n, err := SongCommentCount(ctx, 123); n != -1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("count=(%d, %v); want cancellation", n, err)
	}
}
