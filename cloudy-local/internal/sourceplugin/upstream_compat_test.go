package plugin

import (
	"path/filepath"
	"testing"
)

func TestUpstreamCompatPluginsLoadAndContract(t *testing.T) {
	specs := []struct {
		dir      string
		id       string
		needCaps []string
		webLogin bool
	}{
		{dir: "cloudy-plugin-qq", id: "qq", needCaps: []string{"stream", "search", "lyrics", "playlist", "suggest", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-kugou", id: "kugou", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-bodian", id: "bodian", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-bilibili", id: "bilibili", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut", "setSetting"}, webLogin: true},
		{dir: "cloudy-plugin-lx", id: "lx", needCaps: []string{"stream", "search", "account", "signIn", "signOut", "setSetting"}, webLogin: false},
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
				if st.Page != "sources" {
					t.Errorf("%s: setting %q has Page=%q, want \"sources\"", sp.id, st.Key, st.Page)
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
}
