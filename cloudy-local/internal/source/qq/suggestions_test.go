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
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSuggestions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s, Content-Type %q", r.Method, r.Header.Get("Content-Type"))
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Referer() != "" || r.UserAgent() != "Go-http-client/1.1" {
			t.Error("request sent credentials or set a custom client identity")
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		operation, _ := req["req_0"].(map[string]any)
		params, _ := operation["param"].(map[string]any)
		id, _ := params["search_id"].(string)
		if !regexp.MustCompile(`^[1-9][0-9]{17}$`).MatchString(id) {
			t.Errorf("search_id = %q", id)
		}
		wantReq := map[string]any{
			"comm": map[string]any{"ct": float64(24), "cv": float64(0)},
			"req_0": map[string]any{
				"module": "music.smartboxCgi.SmartBoxCgi", "method": "GetSmartBoxResult",
				"param": map[string]any{"search_id": id, "query": "周杰", "num_per_page": float64(0), "page_idx": float64(0)},
			},
		}
		if !reflect.DeepEqual(req, wantReq) {
			t.Errorf("request = %#v, want %#v", req, wantReq)
		}
		fmt.Fprint(w, `{"code":0,"req_0":{"code":0,"data":{"items":[
			{"type":0,"hint":" 周杰伦 "}, {"type":1,"hint":"skip singer"},
			{"type":0,"hint":"周杰伦 晴天"}, {"type":0,"hint":"周杰伦"},
			{"type":0,"hint":" "}, {"type":0,"hint":87},
			{"type":"0","hint":"skip string type"}, {"hint":"skip missing type"},
			null, false, {"type":null,"hint":"skip null type"}
		]}}}`)
	}))
	defer srv.Close()
	t.Setenv("MUSIC3_QQ_COOKIE", "uin=o9; qm_keyst=env-secret")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, []*http.Cookie{{Name: "jar-secret", Value: "value"}})
	c := &Client{Cookie: "uin=o1; qm_keyst=client-secret", HTTP: &http.Client{Jar: jar}}
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })
	got, err := c.Suggestions(context.Background(), "  周杰 \t")
	if want := []string{"周杰伦", "周杰伦 晴天"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Suggestions = %q, %v; want %q, nil", got, err, want)
	}
	if cookies := jar.Cookies(u); len(cookies) != 1 || cookies[0].Name != "jar-secret" {
		t.Error("Suggestions mutated the caller's cookie jar")
	}
}

func TestSuggestionsBlank(t *testing.T) {
	old := searchURL
	searchURL = ":invalid-endpoint-must-not-be-used:"
	t.Cleanup(func() { searchURL = old })
	got, err := New("").Suggestions(context.Background(), " \t\u3000\n")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Suggestions = %v, %v; want a non-nil empty slice", got, err)
	}
}

func TestSuggestionsResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		errSub string
	}{
		{"empty", 200, `{"code":0,"req_0":{"code":0,"data":{"items":[]}}}`, ""},
		{"filtered", 200, `{"code":0,"req_0":{"code":0,"data":{"items":[{"type":1,"hint":"not a hint"}]}}}`, ""},
		{"HTTP error", 429, `Too Many Requests`, "HTTP 429"},
		{"gateway error", 200, `{"code":2001}`, "2001"},
		{"method error", 200, `{"code":0,"req_0":{"code":100}}`, "100"},
		{"method subcode", 200, `{"code":0,"req_0":{"code":0,"subcode":42}}`, "42"},
		{"missing envelope", 200, `{"code":0}`, "req_0.code"},
		{"missing data", 200, `{"code":0,"req_0":{"code":0}}`, "req_0.data"},
		{"bad items", 200, `{"code":0,"req_0":{"code":0,"data":{"items":true}}}`, "解析失败"},
		{"bad json", 200, `{`, "解析失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			old := searchURL
			searchURL = srv.URL
			t.Cleanup(func() { searchURL = old })
			got, err := New("").Suggestions(context.Background(), "晴天")
			if tc.errSub == "" {
				if err != nil || got == nil || len(got) != 0 {
					t.Fatalf("Suggestions = %v, %v; want a non-nil empty slice", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.errSub) || got != nil {
				t.Fatalf("Suggestions = %v, %v; want nil and error containing %q", got, err, tc.errSub)
			}
			if calls := calls.Load(); calls != 1 {
				t.Errorf("performed %d requests; want 1 without a retry/fallback", calls)
			}
		})
	}
}

func TestSuggestionsCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("request sent after context cancellation")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	old := searchURL
	searchURL = srv.URL
	t.Cleanup(func() { searchURL = old })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New("").Suggestions(ctx, "晴天"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v; want context.Canceled", err)
	}
}
