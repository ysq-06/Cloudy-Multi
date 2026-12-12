package lx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

func TestMain(m *testing.M) {
	// Disable live stream probing for offline tests returning mock cdn.example URLs.
	VerifyStreamURL = nil
	os.Exit(m.Run())
}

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

func TestNormalizeSourceOrderAndBundleRoundTrip(t *testing.T) {
	entries := []Entry{
		{ID: "lx-a", Name: "音源A", BaseURL: "https://a.example.com", APIKey: "k1", Enabled: true},
		{ID: "lx-b", Name: "音源B", BaseURL: "https://b.example.com", Enabled: false},
	}
	order := NormalizeSourceOrder([]string{"lx-b", "qq", "stale-id", "qq"}, entries)
	want := []string{"lx-b", "qq", "netease", "lx-a"}
	if !slices.Equal(order, want) {
		t.Fatalf("NormalizeSourceOrder got %v, want %v", order, want)
	}

	raw, err := MarshalBundle(order, entries)
	if err != nil {
		t.Fatalf("MarshalBundle error: %v", err)
	}
	parsed, err := ParseBundle(raw)
	if err != nil {
		t.Fatalf("ParseBundle error: %v", err)
	}
	if !slices.Equal(parsed.SourceOrder, want) {
		t.Fatalf("round-trip order got %v, want %v", parsed.SourceOrder, want)
	}
	if len(parsed.LXSources) != 2 || parsed.LXSources[0].APIKey != "k1" || parsed.LXSources[1].Enabled {
		t.Fatalf("round-trip entries mismatch: %+v", parsed.LXSources)
	}
}

func TestCandidateImportURLsAndFetchFallback(t *testing.T) {
	raw := "https://ghproxy.net/https://raw.githubusercontent.com/demo/repo/main/src.js"
	cands := CandidateImportURLs(raw, "https://custom.mirror.example")
	if len(cands) < 3 {
		t.Fatalf("expected expanded mirror candidates, got %v", cands)
	}
	if cands[0] != "https://custom.mirror.example/https://raw.githubusercontent.com/demo/repo/main/src.js" {
		t.Fatalf("expected custom mirror first, got %q", cands[0])
	}
	if cands[1] != raw {
		t.Fatalf("expected original URL second, got %q", cands[1])
	}
	if !slices.Contains(cands, "https://gh.llkk.cc/https://raw.githubusercontent.com/demo/repo/main/src.js") ||
		!slices.Contains(cands, "https://gh-proxy.org/https://raw.githubusercontent.com/demo/repo/main/src.js") {
		t.Fatalf("missing default mirrors in %v", cands)
	}

	// Non-GitHub URL stays direct.
	if direct := CandidateImportURLs("https://example.com/lx.js", "https://custom.mirror.example"); !slices.Equal(direct, []string{"https://example.com/lx.js"}) {
		t.Fatalf("unexpected direct candidates: %v", direct)
	}

	// FetchImportContent falls back from failing primary server to custom mirror.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("const API_URL = 'https://lx.ok.example'"))
	}))
	defer okSrv.Close()

	oldMirrors := DefaultMirrors
	DefaultMirrors = []string{failSrv.URL + "/", okSrv.URL + "/"}
	t.Cleanup(func() { DefaultMirrors = oldMirrors })

	body, used, err := FetchImportContent(context.Background(), failSrv.URL+"/https://raw.githubusercontent.com/a/b/c.js", "")
	if err != nil {
		t.Fatalf("FetchImportContent fallback failed: %v", err)
	}
	if !strings.Contains(body, "https://lx.ok.example") || !strings.HasPrefix(used, okSrv.URL) {
		t.Fatalf("unexpected fetch result: body=%q used=%q", body, used)
	}
}

func TestCheckHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/ok/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/ok.mp3"})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	good := CheckHealth(context.Background(), Entry{ID: "1", Name: "好源", BaseURL: srv.URL + "/ok/url/{source}/{id}/{quality}", Enabled: true})
	if !good.OK || !strings.HasPrefix(good.Label, "畅通(网易/QQ)") || !slices.Equal(good.Platforms, []string{SourceNetease, SourceQQ}) || good.Latency < 0 {
		t.Fatalf("expected healthy check, got %+v", good)
	}

	bad := CheckHealth(context.Background(), Entry{ID: "2", Name: "坏源", BaseURL: srv.URL + "/bad", APIKey: "secret-k", Enabled: true})
	if bad.OK || bad.Label != "不可用" || strings.Contains(bad.Err, "secret-k") || bad.Latency < 0*time.Second {
		t.Fatalf("expected failed redacted check, got %+v", bad)
	}
}

func TestCheckHealthWithMirrors(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/mirrored.mp3"})
	}))
	defer okSrv.Close()

	oldMirrors := DefaultMirrors
	DefaultMirrors = []string{failSrv.URL + "/", okSrv.URL + "/"}
	t.Cleanup(func() { DefaultMirrors = oldMirrors })

	entry := Entry{
		ID:      "gh-1",
		Name:    "镜像接口",
		BaseURL: failSrv.URL + "/https://raw.githubusercontent.com/demo/lx/main/api",
		Enabled: true,
	}
	res := CheckHealthWithMirrors(context.Background(), entry, "")
	if !res.OK || !strings.HasPrefix(res.Label, "畅通(网易/QQ·加速)") || !slices.Equal(res.Platforms, []string{SourceNetease, SourceQQ}) || !strings.HasPrefix(res.ResolvedURL, okSrv.URL) {
		t.Fatalf("expected mirror-assisted health pass, got %+v", res)
	}
}

func TestSelectBestStreamExactAndClosest(t *testing.T) {
	// Scenario 1: Exact match beats a faster source that returns a downgraded format.
	fastLower := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/downgraded.mp3"})
	}))
	defer fastLower.Close()

	slowExact := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		if strings.HasSuffix(r.URL.Path, "/flac") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/exact.flac"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer slowExact.Close()

	cands := []Candidate{
		{ID: "fast-lower", Name: "FastLower", BaseURL: fastLower.URL},
		{ID: "slow-exact", Name: "SlowExact", BaseURL: slowExact.URL},
	}
	res, chosen, err := SelectBestStream(context.Background(), cands, "netease", "1001", "lossless")
	if err != nil {
		t.Fatalf("SelectBestStream exact failed: %v", err)
	}
	if chosen.ID != "slow-exact" || res.Quality != "flac" || res.Level != "lossless" {
		t.Fatalf("expected slow-exact flac, got chosen=%+v res=%+v", chosen, res)
	}

	// Scenario 2: When target ("hires" -> flac24bit) is unavailable, closest tier ("flac") beats "128k".
	only128 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/128k") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/128.mp3"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer only128.Close()

	onlyFlac := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/flac") {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/16bit.flac"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer onlyFlac.Close()

	cands2 := []Candidate{
		{ID: "c128", Name: "C128", BaseURL: only128.URL},
		{ID: "cflac", Name: "CFlac", BaseURL: onlyFlac.URL},
	}
	res2, chosen2, err := SelectBestStream(context.Background(), cands2, "qq", "002", "hires")
	if err != nil {
		t.Fatalf("SelectBestStream closest failed: %v", err)
	}
	if chosen2.ID != "cflac" || res2.Quality != "flac" {
		t.Fatalf("expected closest flac for hires, got chosen=%+v res=%+v", chosen2, res2)
	}

	// Scenario 3: On equal tier distance around "exhigh" (320k), higher quality ("flac") beats "128k".
	res3, chosen3, err := SelectBestStream(context.Background(), cands2, "qq", "002", "exhigh")
	if err != nil {
		t.Fatalf("SelectBestStream tie-break failed: %v", err)
	}
	if chosen3.ID != "cflac" || res3.Quality != "flac" {
		t.Fatalf("expected flac preferred on equal distance to 320k, got chosen=%+v res=%+v", chosen3, res3)
	}
}

func TestParseScriptJSBridgeAndExecute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/resolve" && r.URL.Query().Get("id") == "186016" && r.URL.Query().Get("br") == "flac" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]string{"url": "https://cdn.example/qingtian.flac"},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	jsScript := `/*!
 * @name 测试JS桥接源
 * @version 1.0.0
 */
const { EVENT_NAMES, request, on, send, utils } = globalThis.lx

on(EVENT_NAMES.request, ({ source, action, info }) => {
  if (action !== 'musicUrl') return Promise.reject(new Error('unsupported'))
  return new Promise((resolve, reject) => {
    const id = info.musicInfo.songmid || info.musicInfo.id
    const encoded = utils.buffer.bufToString(utils.buffer.from(id, 'utf8'), 'utf8')
    const url = '` + srv.URL + `/resolve?src=' + source + '&id=' + encoded + '&br=' + info.type
    setTimeout(() => {
      request(url, { method: 'GET', headers: { 'X-Demo': '1' } }, (err, resp, body) => {
        if (err) return reject(err)
        if (resp && resp.statusCode === 200 && body && body.data && body.data.url) {
          return resolve(body.data.url)
        }
        reject(new Error('no url'))
      })
    }, 5)
  })
})
send(EVENT_NAMES.inited, { status: true })
`
	parsed, err := ParseScript(jsScript)
	if err != nil {
		t.Fatalf("ParseScript JS bridge failed: %v", err)
	}
	if !parsed.IsJSBridge || parsed.RawScript == "" || parsed.Name != "测试JS桥接源" {
		t.Fatalf("unexpected parsed JS metadata: %+v", parsed)
	}

	res, err := New(Config{
		Enabled:    true,
		ScriptName: parsed.Name,
		Script:     parsed.RawScript,
	}).StreamURLWithMeta(context.Background(), "netease", "186016", "lossless", TrackMeta{
		Name:   "晴天",
		Artist: "周杰伦",
		Album:  "叶惠美",
	})
	if err != nil {
		t.Fatalf("ExecuteScriptStream failed: %v", err)
	}
	if res.URL != "https://cdn.example/qingtian.flac" || res.Format != "flac" || res.Level != "lossless" || res.Quality != "flac" {
		t.Fatalf("unexpected JS stream result: %+v", res)
	}
}

func TestVerifyStreamURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/521":
			w.WriteHeader(521)
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>error</body></html>"))
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":404,"msg":"not found"}`))
		case "/flac":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(append([]byte("fLaC"), make([]byte, 32)...))
		case "/mp3":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(append([]byte("ID3\x04\x00"), make([]byte, 32)...))
		case "/ogg":
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(append([]byte("OggS\x00"), make([]byte, 32)...))
		}
	}))
	defer srv.Close()

	if _, _, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/521"); err == nil {
		t.Fatal("expected HTTP 521 to fail stream verification")
	}
	if _, _, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/html"); err == nil {
		t.Fatal("expected HTML payload to fail stream verification")
	}
	if _, _, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/json"); err == nil {
		t.Fatal("expected JSON payload to fail stream verification")
	}

	if _, fmtName, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/flac"); err != nil || fmtName != "flac" {
		t.Fatalf("expected flac verification pass, fmt=%q err=%v", fmtName, err)
	}
	if _, fmtName, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/mp3"); err != nil || fmtName != "mp3" {
		t.Fatalf("expected mp3 verification pass, fmt=%q err=%v", fmtName, err)
	}
	if _, fmtName, _, err := defaultVerifyStreamURL(context.Background(), srv.URL+"/ogg"); err != nil || fmtName != "ogg" {
		t.Fatalf("expected ogg verification pass, fmt=%q err=%v", fmtName, err)
	}
}

func TestTrialStreamDetection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/trial-30s":
			w.Header().Set("Content-Range", "bytes 0-63/480000")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(append([]byte("ID3\x04\x00"), make([]byte, 32)...))
		case "/full":
			w.Header().Set("Content-Range", "bytes 0-63/3500000")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(append([]byte("ID3\x04\x00"), make([]byte, 32)...))
		}
	}))
	defer srv.Close()

	// RS02 trial URL must be rejected even without HTTP probe.
	if _, err := finalizeStreamResult(context.Background(), "http://ws.stream.qqmusic.qq.com/RS0200123.mp3", "320k", 208_000); !errors.Is(err, music.ErrNoPermission) {
		t.Fatalf("expected RS02 trial URL rejected with ErrNoPermission, got %v", err)
	}

	oldVerify := VerifyStreamURL
	VerifyStreamURL = defaultVerifyStreamURL
	t.Cleanup(func() { VerifyStreamURL = oldVerify })

	// 480KB clip on a 3:28 (208s) track must be flagged as trial clip.
	if _, err := finalizeStreamResult(context.Background(), srv.URL+"/trial-30s", "320k", 208_000); !errors.Is(err, music.ErrNoPermission) {
		t.Fatalf("expected 30s 480KB clip on 208s track rejected as trial, got %v", err)
	}

	// 3.5MB full track on a 3:28 track must pass.
	if res, err := finalizeStreamResult(context.Background(), srv.URL+"/full", "320k", 208_000); err != nil || res == nil {
		t.Fatalf("expected 3.5MB full track accepted, res=%+v err=%v", res, err)
	}

	// 480KB audio on a short 35s interlude must NOT trigger trial rejection.
	if res, err := finalizeStreamResult(context.Background(), srv.URL+"/trial-30s", "320k", 35_000); err != nil || res == nil {
		t.Fatalf("expected short 35s interlude accepted without false positive, res=%+v err=%v", res, err)
	}
}

func TestOfficialPreloadCompatDualHealthAndObfuscatedParse(t *testing.T) {
	// 1. Obfuscated JS script with version.json must parse as IsJSBridge, not grab version.json.
	obf := `/*!
 * @name fish_music
 * @version 1.9.0
 */
(function(_0xabc){ const u = 'https://m-api.ceseet.me/version.json'; })()`
	parsed, err := ParseScript(obf)
	if err != nil {
		t.Fatalf("expected obfuscated JS to parse: %v", err)
	}
	if !parsed.IsJSBridge || parsed.BaseURL != "" || parsed.RawScript == "" {
		t.Fatalf("expected obfuscated script routed to JS bridge, got %+v", parsed)
	}

	// 2. lx.on returns a Promise, resp.bytes / resp.raw Buffer exist, and CheckHealthWithMirrors passes when QQ succeeds even if NetEase fails.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("src") == "tx" {
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://cdn.example/qq-ok.mp3"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	script := `/*!
 * @name 仅QQ可用源
 */
const { EVENT_NAMES, request, on, utils } = globalThis.lx
on(EVENT_NAMES.request, ({ source, action, info }) => {
  return new Promise((resolve, reject) => {
    request('` + srv.URL + `/?src=' + source, (err, resp, body) => {
      if (err || !resp || resp.statusCode !== 200) return reject(new Error('fail'))
      if (!resp.bytes || !resp.raw || !utils.buffer.bufToString(resp.raw, 'utf8')) {
        return reject(new Error('missing resp.bytes or resp.raw'))
      }
      resolve(body.url)
    })
  })
}).then(() => {})
`
	res := CheckHealthWithMirrors(context.Background(), Entry{
		ID:      "lx-qq-only",
		Name:    "仅QQ可用源",
		Script:  script,
		Enabled: true,
	}, "")
	if !res.OK || !strings.HasPrefix(res.Label, "畅通(QQ)") || !slices.Equal(res.Platforms, []string{SourceQQ}) {
		t.Fatalf("expected dual-platform health check pass via QQ, got %+v", res)
	}
}

func TestPlatformNormalizationAndDualHealthClassification(t *testing.T) {
	if got := NormalizePlatforms([]string{"tx", "qq", "wy", "unknown", "netease"}); !slices.Equal(got, []string{SourceNetease, SourceQQ}) {
		t.Fatalf("NormalizePlatforms mismatch: %v", got)
	}
	if !SupportsPlatform(nil, SourceNetease) || !SupportsPlatform([]string{SourceQQ}, SourceQQ) || SupportsPlatform([]string{SourceQQ}, SourceNetease) {
		t.Fatal("SupportsPlatform returned unexpected result")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/both/url/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/both.mp3"})
		case strings.HasPrefix(r.URL.Path, "/ne/url/wy/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": "https://cdn.example/wy.mp3"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	resBoth := CheckHealthWithMirrors(context.Background(), Entry{ID: "both", Name: "双源", BaseURL: srv.URL + "/both", Enabled: true}, "")
	if !resBoth.OK || !slices.Equal(resBoth.Platforms, []string{SourceNetease, SourceQQ}) || !strings.HasPrefix(resBoth.Label, "畅通(网易/QQ)") {
		t.Fatalf("expected dual platform result, got %+v", resBoth)
	}

	resNE := CheckHealthWithMirrors(context.Background(), Entry{ID: "ne", Name: "网易源", BaseURL: srv.URL + "/ne", Enabled: true}, "")
	if !resNE.OK || !slices.Equal(resNE.Platforms, []string{SourceNetease}) || !strings.HasPrefix(resNE.Label, "畅通(网易)") {
		t.Fatalf("expected NetEase-only result, got %+v", resNE)
	}
}

func TestJSSandboxConsoleMetadataAndQuota(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(map[string]any{"url": "https://cdn.example/quota-ok.mp3"})
	}))
	defer srv.Close()

	// 1. console.group / groupEnd and full currentScriptInfo header fields must work cleanly.
	scriptOK := `/*!
 * @name Huibq源
 * @version 1.2.3
 * @author Huibq
 * @description 社区聚合测试脚本
 * @homepage https://example.org/lx
 */
const { EVENT_NAMES, on, request, currentScriptInfo } = globalThis.lx
console.group('init')
console.table({ a: 1 })
console.groupEnd()
on(EVENT_NAMES.request, ({ action, info }) => {
  if (currentScriptInfo.author !== 'Huibq' || currentScriptInfo.version !== '1.2.3' || !currentScriptInfo.description || !currentScriptInfo.homepage) {
    return Promise.reject(new Error('missing currentScriptInfo metadata'))
  }
  return new Promise((resolve, reject) => {
    request('` + srv.URL + `', (err, resp, body) => {
      if (err) return reject(err)
      resolve(body.url)
    })
  })
})
`
	res, err := New(Config{Enabled: true, ScriptName: "Huibq源", Script: scriptOK}).StreamURL(context.Background(), SourceNetease, "186016", "standard")
	if err != nil || res == nil || res.URL != "https://cdn.example/quota-ok.mp3" {
		t.Fatalf("expected JS metadata & console.group test to pass: res=%+v err=%v", res, err)
	}

	// 2. Exceeding maxJSHTTPRequests (12) in a single run must be rejected without runaway requests.
	hits = 0
	scriptLoop := `
const { EVENT_NAMES, on, request } = globalThis.lx
on(EVENT_NAMES.request, () => {
  return new Promise((resolve, reject) => {
    let n = 0
    function next() {
      request('` + srv.URL + `', (err) => {
        if (err) return reject(err)
        n++
        if (n > 20) return resolve('https://cdn.example/never.mp3')
        next()
      })
    }
    next()
  })
})
`
	if _, err := New(Config{Enabled: true, ScriptName: "Loop", Script: scriptLoop}).StreamURL(context.Background(), SourceNetease, "186016", "standard"); err == nil || !strings.Contains(err.Error(), "请求次数超限") {
		t.Fatalf("expected HTTP quota error after 12 requests, got %v (hits=%d)", err, hits)
	}
	if hits != maxJSHTTPRequests {
		t.Fatalf("expected exactly %d HTTP hits before quota trip, got %d", maxJSHTTPRequests, hits)
	}
}
