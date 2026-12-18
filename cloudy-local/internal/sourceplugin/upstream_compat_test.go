package plugin

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
)

func TestUpstreamCompatPluginsLoadAndContract(t *testing.T) {
	specs := []struct {
		dir      string
		id       string
		needCaps []string
		webLogin bool
	}{
		{dir: "cloudy-plugin-qq", id: "qq", needCaps: []string{"stream", "search", "lyrics", "playlist", "artist", "album", "suggest", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-kugou", id: "kugou", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-bodian", id: "bodian", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-bilibili", id: "bilibili", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-lx", id: "lx", needCaps: []string{"stream", "search", "account", "signIn", "signOut", "setSetting"}, webLogin: false},
		{dir: "cloudy-plugin-fnos", id: "fnos", needCaps: []string{"stream", "search", "lyrics", "playlists", "playlist", "album", "artist", "liked", "like", "recent", "played", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
	}

	root := filepath.Join("..", "..", "plugins", "upstream-compat")
	for _, sp := range specs {
		sp := sp
		t.Run(sp.id, func(t *testing.T) {
			p, err := Load(filepath.Join(root, sp.dir), t.TempDir(), Host{})
			if err != nil {
				t.Fatalf("Load(%s) failed: %v", sp.dir, err)
			}
			t.Cleanup(func() { p.Close() })

			if got := p.Info().ID; got != sp.id {
				t.Fatalf("Info().ID = %q, want %q", got, sp.id)
			}
			if p.Info().Name == "" {
				t.Fatalf("Info().Name is empty for %s", sp.id)
			}
			for _, capName := range sp.needCaps {
				if !p.Can(capName) {
					t.Errorf("%s: expected Can(%q) = true", sp.id, capName)
				}
			}
			m := p.Manifest()
			if m.Cloudy.API != 1 {
				t.Errorf("%s: Cloudy.API = %d, want 1", sp.id, m.Cloudy.API)
			}
			if len(m.Settings) == 0 {
				t.Fatalf("%s: expected non-empty settings", sp.id)
			}
			hasScriptFile := false
			hasSourceURL := false
			hasWebLogin := false
			for _, st := range m.Settings {
				wantPage := "sources"
				if sp.id == "fnos" {
					wantPage = ""
				}
				if st.Page != wantPage {
					t.Errorf("%s: setting %q has Page=%q, want %q", sp.id, st.Key, st.Page, wantPage)
				}
				if sp.id == "lx" && st.Key == "scriptFile" && st.Type == "file" {
					hasScriptFile = true
				}
				if sp.id == "lx" && st.Key == "sourceUrl" && st.Type == "text" {
					hasSourceURL = true
				}
				if st.Key == "webLogin" && st.Type == "boolean" {
					hasWebLogin = true
				}
			}
			if sp.webLogin {
				if !hasWebLogin {
					t.Fatalf("%s plugin must declare a webLogin boolean setting for vanilla upstream login", sp.id)
				}
				if err := p.SetSetting("webLogin", "false"); err != nil {
					t.Fatalf("%s: SetSetting(webLogin, false) failed: %v", sp.id, err)
				}
			}
			if sp.id == "lx" && (!hasScriptFile || !hasSourceURL) {
				t.Fatalf("lx plugin must declare scriptFile (file) and sourceUrl (text) settings")
			}
			if sp.id == "qq" {
				for _, host := range []string{"*.tc.qq.com", "open.weixin.qq.com", "lp.open.weixin.qq.com"} {
					if !slices.Contains(m.Permissions.Network, host) {
						t.Errorf("qq manifest missing %s network permission", host)
					}
				}
				hasTCHeaders := false
				for _, rh := range m.RequestHeaders {
					if slices.Contains(rh.Hosts, "*.tc.qq.com") {
						hasTCHeaders = true
					}
				}
				if !hasTCHeaders {
					t.Errorf("qq manifest missing *.tc.qq.com requestHeaders rule")
				}
				var hasCheckStatus bool
				var hasClearLogin bool
				var hasLoginMode bool
				for _, st := range m.Settings {
					if st.Key == "checkStatus" && st.Type == "boolean" && st.Page == "sources" {
						hasCheckStatus = true
					}
					if st.Key == "clearLogin" && st.Type == "boolean" && st.Page == "sources" {
						hasClearLogin = true
					}
					if st.Key == "loginMode" && st.Type == "select" {
						var hasWechat, hasWeb bool
						for _, opt := range st.Options {
							if opt.Value == "wechat" {
								hasWechat = true
							}
							if opt.Value == "web" {
								hasWeb = true
							}
						}
						hasLoginMode = hasWechat && hasWeb
					}
				}
				if !hasCheckStatus {
					t.Errorf("qq manifest missing checkStatus boolean setting")
				}
				if !hasClearLogin {
					t.Errorf("qq manifest missing clearLogin boolean setting")
				}
				if !hasLoginMode {
					t.Errorf("qq manifest missing loginMode select setting with wechat and web options")
				}
			}
			if sp.id == "kugou" {
				hasAndroidUA := false
				for _, rh := range m.RequestHeaders {
					if rh.Headers["User-Agent"] == "Android15-1070-11083-46-0-DiscoveryDRADProtocol-wifi" {
						hasAndroidUA = true
					}
				}
				if !hasAndroidUA {
					t.Errorf("kugou manifest missing updated Android User-Agent in requestHeaders")
				}
			}
			if sp.id != "qq" && sp.id != "fnos" {
				res, err := p.Search(t.Context(), "test", music.SearchArtists, 5, 0)
				if err != nil {
					t.Fatalf("%s: offline non-track Search(artists) failed: %v", sp.id, err)
				}
				if res == nil || res.Len() != 0 || res.Total != 0 || res.More {
					t.Fatalf("%s: expected empty SearchResult for unsupported kind=artists, got %+v", sp.id, res)
				}
			}
		})
	}

	t.Run("lx_file_and_paste_import_roundtrip", func(t *testing.T) {
		p, err := Load(filepath.Join(root, "cloudy-plugin-lx"), t.TempDir(), Host{})
		if err != nil {
			t.Fatalf("Load(lx) failed: %v", err)
		}
		t.Cleanup(func() { p.Close() })

		// 1. Cloudy Multi file picker JSON payload
		if err := p.SetSetting("scriptFile", `{"name":"demo.js","content":"// @name DemoLX\nconst API_URL = 'https://lx.example.com/api';\nconst API_KEY = 'secret123';"}`); err != nil {
			t.Fatalf("SetSetting(scriptFile wrapper): %v", err)
		}
		acct, err := p.SignIn(t.Context(), nil)
		if err != nil {
			t.Fatalf("SignIn(lx) after importing wrapper failed: %v", err)
		}
		if acct == nil || acct.Name == "" {
			t.Fatalf("expected non-empty account after lx file import, got %+v", acct)
		}

		// 2. Vanilla upstream Cloudy direct raw JS paste into scriptFile text fallback
		p2, err := Load(filepath.Join(root, "cloudy-plugin-lx"), t.TempDir(), Host{})
		if err != nil {
			t.Fatalf("Load(lx) #2 failed: %v", err)
		}
		t.Cleanup(func() { p2.Close() })

		if err := p2.SetSetting("scriptFile", "// @name PasteLX\nconst BASE_URL = 'https://paste.example.com';"); err != nil {
			t.Fatalf("SetSetting(scriptFile raw paste): %v", err)
		}
		acct2, err := p2.Account(t.Context())
		if err != nil || acct2 == nil || acct2.Name == "" {
			t.Fatalf("Account(lx) after raw paste failed: acct=%+v err=%v", acct2, err)
		}
	})

	t.Run("fnos_headers_stream_and_status_contract", func(t *testing.T) {
		p, err := Load(filepath.Join(root, "cloudy-plugin-fnos"), t.TempDir(), Host{})
		if err != nil {
			t.Fatalf("Load(fnos) failed: %v", err)
		}
		t.Cleanup(func() { p.Close() })

		if err := p.SetSetting("server", "http://192.168.1.10:5666"); err != nil {
			t.Fatalf("SetSetting(server) failed: %v", err)
		}
		if err := p.SetSetting("token", "demo-token"); err != nil {
			t.Fatalf("SetSetting(token) failed: %v", err)
		}

		imgURL, _ := url.Parse("http://192.168.1.10:5666/music/api/v1/static/cover?coverId=album_1&size=600")
		audioURL, _ := url.Parse("http://192.168.1.10:5666/music/api/v1/track/stream?guid=track_abc")
		for _, tc := range []struct {
			kind string
			u    *url.URL
		}{
			{kind: KindImage, u: imgURL},
			{kind: KindAudio, u: audioURL},
		} {
			hdrs := p.HeadersFor(tc.u, tc.kind)
			if hdrs["Cookie"] != "music-token=demo-token" {
				t.Fatalf("HeadersFor(%s) = %#v, want Cookie music-token=demo-token", tc.kind, hdrs)
			}
		}

		st, err := p.Stream(t.Context(), "track_abc", "lossless")
		if err != nil {
			t.Fatalf("Stream(fnos) failed: %v", err)
		}
		if st.URL != "http://192.168.1.10:5666/music/api/v1/track/stream?guid=track_abc" {
			t.Fatalf("unexpected fnos stream URL: %q", st.URL)
		}
		if st.Headers["Cookie"] != "music-token=demo-token" {
			t.Fatalf("unexpected stream Cookie header: %q", st.Headers["Cookie"])
		}
		if authx := st.Headers["authx"]; !strings.Contains(authx, "nonce=") || !strings.Contains(authx, "timestamp=") || !strings.Contains(authx, "sign=") {
			t.Fatalf("unexpected stream authx header: %q", authx)
		}

		err = p.SetSetting("checkStatus", "true")
		if err == nil || !strings.Contains(err.Error(), "已登录") {
			t.Fatalf("expected signed-in checkStatus error containing 已登录, got %v", err)
		}
		err = p.SetSetting("clearLogin", "true")
		if err == nil || !strings.Contains(err.Error(), "已退出") {
			t.Fatalf("expected clearLogin error containing 已退出, got %v", err)
		}
		if acct, err := p.Account(t.Context()); err != nil || acct != nil {
			t.Fatalf("expected nil Account() after clearLogin, got acct=%+v err=%v", acct, err)
		}
		if hdrs := p.HeadersFor(imgURL, KindImage); len(hdrs) != 0 {
			t.Fatalf("expected empty HeadersFor after clearLogin, got %#v", hdrs)
		}
	})

	t.Run("qq_check_status_reporting", func(t *testing.T) {
		p, err := Load(filepath.Join(root, "cloudy-plugin-qq"), t.TempDir(), Host{})
		if err != nil {
			t.Fatalf("Load(qq) failed: %v", err)
		}
		t.Cleanup(func() { p.Close() })

		err = p.SetSetting("checkStatus", "true")
		if err == nil || !strings.Contains(err.Error(), "未登录") {
			t.Fatalf("expected signed-out checkStatus error containing 未登录, got %v", err)
		}
		if err := p.SetSetting("cookie", "uin=123456; qqmusic_key=testkey"); err != nil {
			t.Fatalf("SetSetting(cookie) failed: %v", err)
		}
		err = p.SetSetting("checkStatus", "true")
		if err == nil || !strings.Contains(err.Error(), "已登录") || !strings.Contains(err.Error(), "123456") {
			t.Fatalf("expected signed-in checkStatus error containing 已登录 and 123456, got %v", err)
		}

		err = p.SetSetting("clearLogin", "true")
		if err == nil || !strings.Contains(err.Error(), "已退出") {
			t.Fatalf("expected clearLogin confirmation error containing 已退出, got %v", err)
		}
		acct, err := p.Account(t.Context())
		if err != nil {
			t.Fatalf("Account() after clearLogin returned error: %v", err)
		}
		if acct != nil {
			t.Fatalf("expected nil Account() after clearLogin, got %+v", acct)
		}
		err = p.SetSetting("checkStatus", "true")
		if err == nil || !strings.Contains(err.Error(), "未登录") {
			t.Fatalf("expected signed-out checkStatus error containing 未登录 after clearLogin, got %v", err)
		}
		if err := p.SetSetting("cookie", "uin=654321; qqmusic_key=newkey"); err != nil {
			t.Fatalf("SetSetting(new cookie) failed: %v", err)
		}
		acct2, err := p.Account(t.Context())
		if err != nil || acct2 == nil || acct2.ID != "654321" {
			t.Fatalf("expected Account().ID == 654321 after setting new cookie, got acct=%+v err=%v", acct2, err)
		}
	})
}
