package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

const (
	sqFixtureCookie = "uin=o123456; qm_keyst=fixture-SQ-test-key"
	sqFixturePurl   = "F000fixtureMedia.flac?vkey=fixture-cdn-token"
)

func sqFixtureReply(purl string) string {
	return fmt.Sprintf(`{"code":0,"req_0":{"code":0,"data":{"midurlinfo":[{"songmid":"songFixture","purl":%q}],"sip":["https://example.test/"]}}}`, purl)
}

func setSQFixtureEndpoint(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	old := streamURL
	streamURL = srv.URL
	t.Cleanup(func() { streamURL = old; srv.Close() })
	return srv
}

func TestQQSQStreamChecksExactSignedQuality(t *testing.T) {
	track := music.Track{Source: "qq", ID: "songFixture", Extra: map[string]string{"media_mid": "mediaFixture"}}
	for _, tc := range []struct {
		name, reply string
		wantErr     error
	}{
		{"valid", sqFixtureReply(sqFixturePurl), nil},
		{"missing SQ", sqFixtureReply(""), music.ErrNoPermission},
		{"downgraded", sqFixtureReply("M800fixtureMedia.mp3?label=F000.flac"), ErrSQFormat},
		{"MP3 with FLAC suffix", sqFixtureReply("M800fixtureMedia.flac"), ErrSQFormat},
		{"encrypted", sqFixtureReply("F000fixtureMedia.mflac"), ErrSQFormat},
		{"other host", sqFixtureReply("//example.com/F000fixtureMedia.flac"), ErrSQResponse},
		{"unknown status", `{"req_0":{"code":2001}}`, ErrSQResponse},
		{"malformed", `{"req_0":{"code":0}}`, ErrSQResponse},
		{"wrong track", strings.Replace(sqFixtureReply(sqFixturePurl), "songFixture", "otherFixture", 1), ErrSQResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := setSQFixtureEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				data := r.URL.Query().Get("data")
				var req struct {
					Req0 struct {
						Module string `json:"module"`
						Method string `json:"method"`
						Param  struct {
							Filename []string `json:"filename"`
						} `json:"param"`
					} `json:"req_0"`
				}
				if r.Method != http.MethodGet || r.URL.Query().Get("sign") != sign(data) ||
					json.Unmarshal([]byte(data), &req) != nil || req.Req0.Module != "vkey.GetVkeyServer" ||
					req.Req0.Method != "CgiGetVkey" || len(req.Req0.Param.Filename) != 1 ||
					req.Req0.Param.Filename[0] != "F000songFixturemediaFixture.flac" ||
					!strings.Contains(r.Header.Get("Cookie"), "qqmusic_uin=o123456") {
					t.Error("expected the existing signed account route with only the SQ filename requested")
				}
				_, _ = w.Write([]byte(tc.reply))
			})
			c := New(sqFixtureCookie)
			c.HTTP = srv.Client()
			s, err := c.SQStream(context.Background(), track)
			if !errors.Is(err, tc.wantErr) || calls.Load() != 1 {
				t.Fatalf("strict SQ: error = %v, calls = %d, want %v and one request", err, calls.Load(), tc.wantErr)
			}
			if tc.wantErr != nil && s != nil {
				t.Fatal("failed strict SQ request returned a stream")
			}
			if tc.wantErr == nil && (s == nil || s.URL != "https://example.test/"+sqFixturePurl || s.Format != "flac" || s.Quality != music.QualityLossless) {
				t.Fatal("expected the returned SQ URL and lossless FLAC metadata")
			}
		})
	}
}

func TestQQQualityProbeKeepsSession(t *testing.T) {
	old := cookieFile
	cookiePath := filepath.Join(t.TempDir(), "qq-cookie")
	cookieFile = func() (string, error) { return cookiePath, nil }
	t.Cleanup(func() { cookieFile = old })
	if err := SaveCookie(sqFixtureCookie); err != nil {
		t.Fatal(err)
	}
	var redirected atomic.Int32
	srv := setSQFixtureEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "qm_keyst", Value: "not-a-refresh", Path: "/"})
		switch r.URL.Path {
		case "/denied":
			w.WriteHeader(http.StatusUnauthorized)
		case "/redirect":
			http.Redirect(w, r, "/destination", http.StatusFound)
		case "/destination":
			redirected.Add(1)
		default:
			_, _ = w.Write([]byte(sqFixtureReply(sqFixturePurl)))
		}
	})
	jar, _ := cookiejar.New(nil)
	base, _ := url.Parse(srv.URL)
	jar.SetCookies(base, []*http.Cookie{{Name: "qm_keyst", Value: "jar-fixture", Path: "/"}})
	c := New(LoadCookie())
	c.HTTP = srv.Client()
	c.HTTP.Jar = jar
	track := music.Track{Source: "qq", ID: "songFixture"}
	for path, want := range map[string]error{"/ok": nil, "/denied": ErrSQNetwork, "/redirect": ErrSQNetwork} {
		streamURL = srv.URL + path
		if _, err := c.SQStream(context.Background(), track); !errors.Is(err, want) {
			t.Fatalf("%s: got %v, want %v", path, err, want)
		}
	}
	if redirected.Load() != 0 {
		t.Fatal("SQ credentials must not be forwarded to a redirect")
	}
	raw, err := os.ReadFile(cookiePath)
	if err != nil || string(raw) != sqFixtureCookie || c.Cookie != sqFixtureCookie {
		t.Fatal("SQ probe changed the saved or in-memory session")
	}
	if cookies := jar.Cookies(base); len(cookies) != 1 || cookies[0].Value != "jar-fixture" {
		t.Fatal("SQ probe changed the HTTP cookie jar")
	}
}

type sqTestTransport func(*http.Request) (*http.Response, error)

func (f sqTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQQSQStreamScrubsTransportFailure(t *testing.T) {
	testTrack := music.Track{ID: "songFixture"}
	c := New("")
	c.HTTP = &http.Client{Transport: sqTestTransport(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("raw credentials: %s %s", r.URL, r.Header.Get("Cookie"))
	})}
	if s, err := c.SQStream(context.Background(), testTrack); s != nil || !errors.Is(err, music.ErrNeedLogin) {
		t.Fatalf("anonymous SQ should require login; got %v", err)
	}
	c.SetCookie(sqFixtureCookie)
	if s, err := c.SQStream(context.Background(), testTrack); s != nil || err != ErrSQNetwork {
		t.Fatal("network failure must not return or wrap a credential-bearing transport error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s, err := c.SQStream(ctx, testTrack); s != nil || err != context.Canceled {
		t.Fatal("strict SQ did not preserve cancellation")
	}
}
