package plugin_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/plugin"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/plugins"
)

func encodeTestKRC(plain string) string {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, _ = zw.Write([]byte(plain))
	_ = zw.Close()
	comp := z.Bytes()
	key := []byte{64, 71, 97, 119, 94, 50, 116, 71, 81, 54, 49, 45, 206, 210, 110, 105}
	out := make([]byte, 4+len(comp))
	copy(out[:4], "krc1")
	for i, b := range comp {
		out[4+i] = b ^ key[i%len(key)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func TestOfficialMultiSourcePluginAdapters(t *testing.T) {
	// Deterministic local HTTP mock servers for Kugou, Bodian, and Bilibili APIs.
	var biliSrvURL string
	var biliNavHits atomic.Int32

	kugouSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/search/song":
			if r.URL.Query().Get("signature") == "" {
				http.Error(w, "missing signature", http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"status": 1,
				"data": map[string]any{
					"lists": []map[string]any{{
						"SongName":     "<em>晴天</em>",
						"SingerName":   "周杰伦",
						"Singers":      []map[string]any{{"name": "周杰伦"}},
						"AlbumName":    "叶惠美",
						"Duration":     269,
						"FileHash":     "stdhash123",
						"HQFileHash":   "hqhash123",
						"SQFileHash":   "sqhash123",
						"AlbumID":      "999",
						"MixSongID":    "888",
						"Image":        "http://imge.kugou.com/stdmusic/{size}/cover.jpg",
					}},
				},
			})
		case "/v5/url":
			q := r.URL.Query()
			if q.Get("key") == "" || q.Get("signature") == "" {
				http.Error(w, "missing key/signature", http.StatusBadRequest)
				return
			}
			if q.Get("quality") == "flac" {
				// Simulate lossless fallback -> MP3 320k
				json.NewEncoder(w).Encode(map[string]any{"status": 0, "priv_status": 1})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"status":  1,
				"extName": "mp3",
				"url":     []string{"https://cdns.kugou.com/mock-320.mp3"},
			})
		case "/v1/search":
			json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{{
					"id":        "77",
					"accesskey": "acc77",
				}},
			})
		case "/download":
			krc := "[id:$00000000]\n[1000,2000]<0,500,0>故<500,500,0>事\n"
			json.NewEncoder(w).Encode(map[string]any{
				"content": encodeTestKRC(krc),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer kugouSrv.Close()

	bodianSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/music/list":
			songID := 123456
			songName := "夜曲"
			if r.URL.Query().Get("keyword") == "夜曲VIP" {
				songID = 999999
				songName = "夜曲VIP"
			}
			json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"resultList": []map[string]any{{
						"id":       songID,
						"name":     songName,
						"artist":   "周杰伦",
						"album":    "十一月的萧邦",
						"albumPic": "http://img.kuwo.cn/mock/cover.webp",
						"duration": 226,
					}},
				},
			})
		case "/play/music/v2/audioUrl":
			if r.URL.Query().Get("musicId") == "999999" {
				json.NewEncoder(w).Encode(map[string]any{
					"code": 20012,
					"msg":  "vip only",
				})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"audioHttpsUrl": "https://cdn.kuwo.cn/bd-lossless.flac",
					"format":        "flac",
					"bitrate":       2000,
				},
			})
		case "/play/music/v2/checkRight":
			json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{
					"audition": map[string]any{
						"https": "https://cdn.kuwo.cn/bd-trial.mp3",
					},
				},
			})
		case "/mobi.s":
			rawQ := r.URL.Query().Get("q")
			decoded, _ := base64.StdEncoding.DecodeString(rawQ)
			if !strings.Contains(string(decoded), "rid=123456") {
				http.Error(w, "bad lyric query", http.StatusBadRequest)
				return
			}
			lrcB64 := base64.StdEncoding.EncodeToString([]byte("[00:05.00]为你弹奏肖邦的夜曲"))
			json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{"content": lrcB64},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer bodianSrv.Close()

	biliSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/web-interface/nav":
			biliNavHits.Add(1)
			json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"wbi_img": map[string]any{
						"img_url": "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
						"sub_url": "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
					},
				},
			})
		case "/x/web-interface/wbi/search/type":
			if r.URL.Query().Get("w_rid") == "" {
				http.Error(w, "missing w_rid", http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"result": []map[string]any{{
						"aid":      8888,
						"bvid":     "BV1xx411c7mD",
						"title":    "<em class=\"keyword\">海阔天空</em> 音乐现场",
						"author":   "Beyond官方",
						"pic":      "//i0.hdslb.com/bfs/archive/mock.jpg",
						"duration": "05:26",
					}},
				},
			})
		case "/x/web-interface/view":
			json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"aid":   8888,
					"bvid":  "BV1xx411c7mD",
					"pages": []map[string]any{{"cid": 555}},
				},
			})
		case "/x/player/wbi/playurl":
			json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"dash": map[string]any{
						"audio": []map[string]any{
							{"id": 30280, "bandwidth": 192000, "baseUrl": "https://upos.bilivideo.com/mock-192.m4a"},
						},
						"flac": map[string]any{
							"audio": map[string]any{"id": 30251, "bandwidth": 1200000, "baseUrl": "https://upos.bilivideo.com/mock-hires.flac"},
						},
					},
				},
			})
		case "/x/player/wbi/v2":
			json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"subtitle": map[string]any{
						"subtitles": []map[string]any{{
							"lan":          "zh-cn",
							"subtitle_url": biliSrvURL + "/sub.json",
						}},
					},
				},
			})
		case "/sub.json":
			json.NewEncoder(w).Encode(map[string]any{
				"body": []map[string]any{{
					"from":    12.5,
					"content": "今天我寒夜里看雪飘过",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer biliSrv.Close()
	biliSrvURL = biliSrv.URL

	// Extract the real embedded official plugin into a clean test plugins dir!
	pluginsDir := t.TempDir()
	if err := plugins.EnsureOfficialPlugins(pluginsDir); err != nil {
		t.Fatal(err)
	}
	// Only inside this test tempdir append 127.0.0.1 to allowedHosts so httptest servers pass whitelist.
	manifestFile := filepath.Join(pluginsDir, "cloudy.official.multisource", "manifest.json")
	rawM, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	var m plugin.Manifest
	if err := json.Unmarshal(rawM, &m); err != nil {
		t.Fatal(err)
	}
	m.AllowedHosts = append(m.AllowedHosts, "127.0.0.1")
	patchedM, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestFile, patchedM, 0o644); err != nil {
		t.Fatal(err)
	}

	bridge := multi.New()
	mgr := plugin.NewManager(plugin.ManagerConfig{
		HostVersion:   "1.10.0",
		PluginsDir:    pluginsDir,
		DataDir:       t.TempDir(),
		Bridge:        bridge,
		AllowLoopback: true,
		Configs: map[string]map[string]any{
			"cloudy.official.multisource": {
				"kugouGatewayBase":  kugouSrv.URL,
				"kugouLyricsBase":   kugouSrv.URL,
				"bodianApiOrigin":   bodianSrv.URL + "/",
				"bodianLyricOrigin": bodianSrv.URL + "/mobi.s",
				"bilibiliApiOrigin": biliSrv.URL,
			},
		},
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}
	defer mgr.UnloadAll()

	gotSources := bridge.Sources()
	for _, want := range []music.Source{"kugou", "bodian", "bilibili"} {
		if !slices.Contains(gotSources, want) {
			t.Fatalf("expected source %q registered via public API; got %v", want, gotSources)
		}
	}

	// Verify 1: Kugou search, fallback stream, KRC lyrics, and cover resize.
	bridge.SetSearchMode("kugou")
	kgRes, err := bridge.SearchPage("晴天", 1, 10, 0)
	if err != nil || len(kgRes.Songs) != 1 {
		t.Fatalf("kugou SearchPage failed: res=%+v err=%v", kgRes, err)
	}
	if kgRes.Songs[0].Name != "晴天" || !strings.Contains(kgRes.Songs[0].Album.PicURL, "/400/") {
		t.Fatalf("unexpected kugou song: %+v", kgRes.Songs[0])
	}
	kgStream, err := bridge.Stream(context.Background(), kgRes.Songs[0].ID, "lossless")
	if err != nil || kgStream.URL != "https://cdns.kugou.com/mock-320.mp3" {
		t.Fatalf("kugou stream failed: st=%+v err=%v", kgStream, err)
	}
	kgLyric, err := bridge.Lyrics(kgRes.Songs[0].ID)
	if err != nil || !strings.Contains(kgLyric.LRC, "故事") {
		t.Fatalf("kugou KRC lyrics failed: %+v err=%v", kgLyric, err)
	}

	// Verify 2: Bodian search (.webp->.jpg), stream (lossless flac), base64 LRC.
	bridge.SetSearchMode("bodian")
	bdRes, err := bridge.SearchPage("夜曲", 1, 10, 0)
	if err != nil || len(bdRes.Songs) != 1 {
		t.Fatalf("bodian SearchPage failed: res=%+v err=%v", bdRes, err)
	}
	if !strings.HasSuffix(bdRes.Songs[0].Album.PicURL, ".jpg") {
		t.Fatalf("expected .jpg cover normalization, got %q", bdRes.Songs[0].Album.PicURL)
	}
	bdStream, err := bridge.Stream(context.Background(), bdRes.Songs[0].ID, "lossless")
	if err != nil || bdStream.URL != "https://cdn.kuwo.cn/bd-lossless.flac" || bdStream.Level != "lossless" {
		t.Fatalf("bodian stream failed: st=%+v err=%v", bdStream, err)
	}
	bdLyric, err := bridge.Lyrics(bdRes.Songs[0].ID)
	if err != nil || !strings.Contains(bdLyric.LRC, "为你弹奏肖邦的夜曲") {
		t.Fatalf("bodian lyrics failed: %+v err=%v", bdLyric, err)
	}

	// Verify 3: Bilibili WBI search (and cache reuse), Hi-Res FLAC stream with Referer header, and CC subtitle lyrics.
	bridge.SetSearchMode("bilibili")
	biRes, err := bridge.SearchPage("海阔天空", 1, 10, 0)
	if err != nil || len(biRes.Songs) != 1 {
		t.Fatalf("bilibili SearchPage failed: res=%+v err=%v", biRes, err)
	}
	if strings.Contains(biRes.Songs[0].Name, "<em>") || !strings.HasPrefix(biRes.Songs[0].Album.PicURL, "https://") {
		t.Fatalf("unexpected bilibili normalized track: %+v", biRes.Songs[0])
	}
	biStream, err := bridge.Stream(context.Background(), biRes.Songs[0].ID, "hires")
	if err != nil || biStream.URL != "https://upos.bilivideo.com/mock-hires.flac" || biStream.Headers["Referer"] != "https://www.bilibili.com/" {
		t.Fatalf("bilibili hires stream failed: st=%+v err=%v", biStream, err)
	}
	if biliNavHits.Load() != 1 {
		t.Fatalf("expected WBI key cached via cloudy.cache (1 nav hit), got %d", biliNavHits.Load())
	}
	biLyric, err := bridge.Lyrics(biRes.Songs[0].ID)
	if err != nil || !strings.Contains(biLyric.LRC, "今天我寒夜里看雪飘过") {
		t.Fatalf("bilibili subtitle lyrics failed: %+v err=%v", biLyric, err)
	}

	// Verify 3b: Bilibili video BV link importer via ResolvePlaylistLink.
	imp, err := bridge.ResolvePlaylistLink(context.Background(), "https://www.bilibili.com/video/BV1xx411c7mD")
	if err != nil || imp.Source != "bilibili" || len(imp.Tracks) != 1 {
		t.Fatalf("bilibili BV link importer failed: imp=%+v err=%v", imp, err)
	}

	// Verify 3c: Bodian checkRight audition trial marks IsPreview=true.
	bridge.SetSearchMode("bodian")
	bdVipRes, err := bridge.SearchPage("夜曲VIP", 1, 10, 0)
	if err != nil || len(bdVipRes.Songs) != 1 {
		t.Fatalf("bodian VIP search failed: %+v err=%v", bdVipRes, err)
	}
	trialSt, err := bridge.Stream(context.Background(), bdVipRes.Songs[0].ID, "standard")
	if err != nil || !trialSt.IsPreview || trialSt.URL != "https://cdn.kuwo.cn/bd-trial.mp3" {
		t.Fatalf("expected bodian trial stream with IsPreview=true, got st=%+v err=%v", trialSt, err)
	}

	// Verify 3d: Cookie auth adapter via Manager + secrets store.
	if err := mgr.SetAuthCookie(context.Background(), "bilibili", "SESSDATA=mock_bili"); err != nil {
		t.Fatal(err)
	}
	if authSt, err := mgr.AuthStatus(context.Background(), "bilibili"); err != nil || !authSt.LoggedIn {
		t.Fatalf("expected bilibili cookie auth active, got %+v err=%v", authSt, err)
	}
	_ = mgr.LogoutAuth(context.Background(), "bilibili")

	// Verify 4: Disable cleanly unregisters all 3 plugin sources.
	if err := mgr.Disable("cloudy.official.multisource"); err != nil {
		t.Fatal(err)
	}
	if len(bridge.Sources()) != 0 {
		t.Fatalf("expected all 3 sources unregistered on disable, got %v", bridge.Sources())
	}
	_ = binary.LittleEndian
	_ = time.Second
}

func TestOfficialMultiSourceQRLogin(t *testing.T) {
	var kgPolls, bdPolls, biPolls atomic.Int32

	kgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/qrcode":
			json.NewEncoder(w).Encode(map[string]any{"status": 1, "data": map[string]any{"qrcode": "kg_qr_key_1"}})
		case "/v2/get_userinfo_qrcode":
			n := kgPolls.Add(1)
			if n == 1 {
				json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"status": 2, "nickname": "酷狗测试君", "pic": "http://imge.kugou.com/avatar.jpg"}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"status": 4, "userid": "10086", "token": "kgtok", "nickname": "酷狗测试君", "pic": "http://imge.kugou.com/avatar.jpg"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer kgSrv.Close()

	bdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ucenter/login/qrCode":
			json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"qrCode": "bd_qr_1"}})
		case "/ucenter/login/qrCodeStatus":
			n := bdPolls.Add(1)
			if n == 1 {
				json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"status": 1}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"status": 3}})
		case "/ucenter/users/login":
			json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"id": "20020", "token": "bdtok", "userInfo": map[string]any{"nickname": "波点乐友"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer bdSrv.Close()

	biSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/passport-login/web/qrcode/generate":
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"qrcode_key": "bi_qr_1", "url": "https://passport.bilibili.com/h5-app/passport/login/scan?navhide=1&qrcode_key=bi_qr_1"}})
		case "/x/passport-login/web/qrcode/poll":
			n := biPolls.Add(1)
			if n == 1 {
				json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"code": 86090}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"code": 0, "url": "https://www.bilibili.com?SESSDATA=s123&bili_jct=j456&DedeUserID=99"}})
		case "/x/web-interface/nav":
			json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"uname": "B站测试君", "face": "https://i0.hdslb.com/bfs/face/u.jpg"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer biSrv.Close()

	pluginsDir := t.TempDir()
	if err := plugins.EnsureOfficialPlugins(pluginsDir); err != nil {
		t.Fatal(err)
	}
	manifestFile := filepath.Join(pluginsDir, "cloudy.official.multisource", "manifest.json")
	rawM, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	var m plugin.Manifest
	if err := json.Unmarshal(rawM, &m); err != nil {
		t.Fatal(err)
	}
	m.AllowedHosts = append(m.AllowedHosts, "127.0.0.1")
	patched, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestFile, patched, 0o644); err != nil {
		t.Fatal(err)
	}

	bridge := multi.New()
	mgr := plugin.NewManager(plugin.ManagerConfig{
		HostVersion:   "1.10.0",
		PluginsDir:    pluginsDir,
		DataDir:       t.TempDir(),
		Bridge:        bridge,
		AllowLoopback: true,
		Configs: map[string]map[string]any{
			"cloudy.official.multisource": {
				"kugouLoginBase":         kgSrv.URL,
				"bodianApiOrigin":        bdSrv.URL + "/",
				"bilibiliPassportOrigin": biSrv.URL,
				"bilibiliApiOrigin":      biSrv.URL,
			},
		},
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}
	defer mgr.UnloadAll()

	cases := []struct {
		srcID   string
		wantAcc string
		midStat string
	}{
		{"kugou", "酷狗测试君", "scanned"},
		{"bodian", "波点乐友", "waiting"},
		{"bilibili", "B站测试君", "scanned"},
	}
	for _, tc := range cases {
		t.Run(tc.srcID, func(t *testing.T) {
			ctx := context.Background()
			sess, err := mgr.StartAuthQR(ctx, tc.srcID)
			if err != nil || sess.URL == "" || sess.Ticket == "" {
				t.Fatalf("StartAuthQR(%s) failed: sess=%+v err=%v", tc.srcID, sess, err)
			}
			p1, err := mgr.PollAuthQR(ctx, tc.srcID, sess.Ticket)
			if err != nil || p1.Done || p1.Status != tc.midStat {
				t.Fatalf("PollAuthQR #1 (%s) got %+v err=%v (want status=%q)", tc.srcID, p1, err, tc.midStat)
			}
			p2, err := mgr.PollAuthQR(ctx, tc.srcID, sess.Ticket)
			if err != nil || !p2.Done || p2.Status != "confirmed" || p2.AccountName != tc.wantAcc {
				t.Fatalf("PollAuthQR #2 (%s) got %+v err=%v", tc.srcID, p2, err)
			}
			st, err := mgr.AuthStatus(ctx, tc.srcID)
			if err != nil || !st.LoggedIn || !st.SupportsQR || st.AccountName != tc.wantAcc {
				t.Fatalf("AuthStatus(%s) got %+v err=%v", tc.srcID, st, err)
			}
			if err := mgr.LogoutAuth(ctx, tc.srcID); err != nil {
				t.Fatal(err)
			}
			after, _ := mgr.AuthStatus(ctx, tc.srcID)
			if after.LoggedIn {
				t.Fatalf("expected logged out after LogoutAuth(%s), got %+v", tc.srcID, after)
			}
		})
	}
}

func TestOfficialMultiSourceLiveSmoke(t *testing.T) {
	if os.Getenv("CLOUDY_LIVE_SMOKE") != "1" {
		t.Skip("skipping live smoke test unless CLOUDY_LIVE_SMOKE=1")
	}
	pluginsDir := t.TempDir()
	if err := plugins.EnsureOfficialPlugins(pluginsDir); err != nil {
		t.Fatal(err)
	}
	bridge := multi.New()
	mgr := plugin.NewManager(plugin.ManagerConfig{
		HostVersion: "1.10.0",
		PluginsDir:  pluginsDir,
		DataDir:     t.TempDir(),
		Bridge:      bridge,
		CallTimeout: 7 * time.Second,
	})
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatal(err)
	}
	defer mgr.UnloadAll()

	for _, src := range []string{"kugou", "bodian", "bilibili"} {
		t.Run(src, func(t *testing.T) {
			bridge.SetSearchMode(src)
			res, err := bridge.SearchPage("晴天 周杰伦", 1, 5, 0)
			if err != nil {
				t.Logf("[%s] live search returned err (non-fatal if upstream rate-limits): %v", src, err)
				return
			}
			if len(res.Songs) == 0 {
				t.Fatalf("[%s] live search returned 0 songs", src)
			}
			first := res.Songs[0]
			t.Logf("[%s] live search hit: %q - %s (%dms) cover=%v", src, first.Name, first.ArtistNames(), first.Duration, first.Album.PicURL != "")
		})
	}
}
