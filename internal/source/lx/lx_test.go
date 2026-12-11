package lx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
)

func TestClientStreamURLVariantsAndRedaction(t *testing.T) {
	var gotPath, gotKey, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("X-Request-Key")
		gotUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/url/wy/186016/320k":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": "https://cdn.example/186016.mp3",
			})
		case "/url/tx/0039MnYb0qxYhV/flac":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]string{"url": "https://cdn.example/song.flac"},
			})
		case "/custom/tx/001/128k":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url": "https://cdn.example/001.mp3",
			})
		case "/url/wy/404/320k":
			w.WriteHeader(http.StatusForbidden)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 1,
				"msg":  "bad key super-secret-key",
			})
		}
	}))
	defer srv.Close()

	// NetEase standard endpoint
	c := New(Config{Enabled: true, BaseURL: srv.URL, APIKey: "super-secret-key"})
	res, err := c.StreamURL(context.Background(), "netease", "186016", "exhigh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/url/wy/186016/320k" || gotKey != "super-secret-key" || !strings.HasPrefix(gotUA, "lx-music-request/") {
		t.Fatalf("unexpected request: path=%q key=%q ua=%q", gotPath, gotKey, gotUA)
	}
	if res.URL != "https://cdn.example/186016.mp3" || res.Format != "mp3" || res.Level != "exhigh" {
		t.Fatalf("unexpected stream result: %+v", res)
	}

	// QQ lossless object payload
	res2, err := c.StreamURL(context.Background(), "qq", "0039MnYb0qxYhV", "lossless")
	if err != nil {
		t.Fatalf("unexpected QQ error: %v", err)
	}
	if gotPath != "/url/tx/0039MnYb0qxYhV/flac" || res2.Format != "flac" || res2.Level != "lossless" {
		t.Fatalf("unexpected QQ result: path=%q res=%+v", gotPath, res2)
	}

	// Custom template URL
	cTpl := New(Config{Enabled: true, BaseURL: srv.URL + "/custom/{source}/{id}/{quality}"})
	res3, err := cTpl.StreamURL(context.Background(), "qq", "001", "standard")
	if err != nil || res3.URL != "https://cdn.example/001.mp3" || res3.Level != "standard" {
		t.Fatalf("unexpected template result: res=%+v err=%v", res3, err)
	}

	// Disabled returns ErrNotSupported
	if _, err := New(Config{Enabled: false, BaseURL: srv.URL}).StreamURL(context.Background(), "qq", "001", "standard"); !errors.Is(err, music.ErrNotSupported) {
		t.Fatalf("expected ErrNotSupported when disabled, got %v", err)
	}

	// Redact API key from error text
	_, err = c.StreamURL(context.Background(), "netease", "999", "exhigh")
	if err == nil || strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("APIKey leaked in error: %v", err)
	}
}

func TestParseScript(t *testing.T) {
	script := `/*!
 * @name 测试洛雪音源
 * @version 1.2.0
 * @author Tester
 */
const API_URL = 'https://lx.example.com/api'
const API_KEY = 'demo-key-123'
`
	parsed, err := ParseScript(script)
	if err != nil {
		t.Fatalf("ParseScript failed: %v", err)
	}
	if parsed.Name != "测试洛雪音源" || parsed.Version != "1.2.0" || parsed.Author != "Tester" {
		t.Fatalf("unexpected metadata: %+v", parsed)
	}
	if parsed.BaseURL != "https://lx.example.com/api" || parsed.APIKey != "demo-key-123" {
		t.Fatalf("unexpected URL/key: %+v", parsed)
	}

	tplScript := `
// @name 模板音源
const requestUrl = ` + "`https://api.example.org/v2/${source}/${musicInfo.songmid}/${quality}`" + `
`
	parsedTpl, err := ParseScript(tplScript)
	if err != nil {
		t.Fatalf("ParseScript template failed: %v", err)
	}
	if parsedTpl.BaseURL != "https://api.example.org/v2/{source}/{id}/{quality}" {
		t.Fatalf("unexpected normalized template URL: %q", parsedTpl.BaseURL)
	}

	obfuscated := `eval(function(p,a,c,k,e,d){return p}('0 1=2',3,3,'var|x|1'.split('|'),0,{}))`
	if _, err := ParseScript(obfuscated); err == nil {
		t.Fatal("expected error for obfuscated script without plain URL")
	}
}
