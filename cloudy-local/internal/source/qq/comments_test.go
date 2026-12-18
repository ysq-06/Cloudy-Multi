package qq

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

type commentTestTransport func(*http.Request) (*http.Response, error)

func (f commentTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCommentsDistinguishesEmptyUnknownAndFailure(t *testing.T) {
	const empty = `{"code":0,"data":{"CommentList":{"Comments":[]}}}`
	track := music.Track{Source: "qq", ID: "fixtureMID", Extra: map[string]string{SongNumberKey: "456"}}
	transportErr := errors.New("fixture disconnected")
	for _, tc := range []struct {
		name  string
		parts string
		read  error
		total int
		fail  bool
	}{
		{name: "ignores legacy false zero", parts: empty + `,"req_2":{"code":10000,"data":{"response":{"count":0}}}`, total: -1},
		{name: "empty unknown", parts: empty, total: -1},
		{name: "empty confirmed by list total", parts: `{"code":0,"data":{"CommentList":{"Total":0}}}`, total: 0},
		{name: "malformed optional count", parts: empty + `,"req_2":{"code":"unexpected"}`, total: -1},
		{name: "malformed optional list total", parts: `{"code":0,"data":{"CommentList":{"Comments":[],"Total":"unexpected"}}}`, total: -1},
		{name: "uses latest list total", parts: `{"code":0,"data":{"CommentList":{"Comments":[],"Total":25}}}`, total: 25},
		{name: "invalid list", parts: `{"code":0,"data":{}}`, fail: true},
		{name: "absent list entries", parts: `{"code":0,"data":{"CommentList":{}}}`, fail: true},
		{name: "null unconfirmed entries", parts: `{"code":0,"data":{"CommentList":{"Comments":null}}}`, fail: true},
		{name: "business failure", parts: `{"code":2001}`, fail: true},
		{name: "network failure", read: transportErr, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{HTTP: &http.Client{Transport: commentTestTransport(func(r *http.Request) (*http.Response, error) {
				if tc.read != nil {
					return nil, tc.read
				}
				body := fmt.Sprintf(`{"code":0,"req_1":%s,"req_0":%s}`, empty, tc.parts)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			out, err := c.Comments(context.Background(), track, 0, CommentPageSize)
			if tc.fail {
				if out != nil || err == nil || (tc.read != nil && !errors.Is(err, tc.read)) {
					t.Fatalf("failure collapsed into a successful page: %+v %v", out, err)
				}
			} else if err != nil || out.Total != tc.total || len(out.Latest) != 0 || len(out.Hot) != 0 {
				t.Fatalf("invalid empty page: %+v %v", out, err)
			}
		})
	}
}

func TestCommentCountRejectsDefaultAndUnconfirmedTotals(t *testing.T) {
	track := music.Track{Source: "qq", Extra: map[string]string{SongNumberKey: "456"}}
	for _, body := range []string{
		`{"code":0,"req_0":{"code":10000,"data":{"response":{"biz_type":0,"biz_id":"","count":0}}}}`,
		`{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[]}}}}`,
		`{"code":0,"req_0":{"code":0,"data":{"CommentList":{"Comments":[{"CmId":"sample"}],"Total":0,"HasMore":0}}}}`,
	} {
		c := &Client{HTTP: &http.Client{Transport: commentTestTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}}
		if count, err := c.CommentCount(context.Background(), track); count != -1 || err == nil {
			t.Errorf("unconfirmed total treated as known: count=%d err=%v body=%s", count, err, body)
		}
	}
}
