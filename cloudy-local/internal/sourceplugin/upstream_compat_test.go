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
	}{
		{dir: "cloudy-plugin-qq", id: "qq", needCaps: []string{"stream", "search", "lyrics", "playlist", "suggest", "account", "signIn", "signOut"}},
		{dir: "cloudy-plugin-kugou", id: "kugou", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut"}},
		{dir: "cloudy-plugin-bodian", id: "bodian", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut"}},
		{dir: "cloudy-plugin-bilibili", id: "bilibili", needCaps: []string{"stream", "search", "lyrics", "account", "signIn", "signOut"}},
		{dir: "cloudy-plugin-lx", id: "lx", needCaps: []string{"stream", "search", "account", "signIn", "signOut"}},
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
			for _, st := range m.Settings {
				if st.Page != "sources" {
					t.Errorf("%s: setting %q has Page=%q, want \"sources\"", sp.id, st.Key, st.Page)
				}
				if sp.id == "lx" && st.Key == "scriptFile" && st.Type == "file" {
					hasScriptFile = true
				}
			}
			if sp.id == "lx" && !hasScriptFile {
				t.Fatalf("lx plugin must declare a scriptFile setting with type=\"file\"")
			}
		})
	}

	t.Run("lx_file_import_roundtrip", func(t *testing.T) {
		p, err := Load(filepath.Join(root, "cloudy-plugin-lx"), t.TempDir(), Host{})
		if err != nil {
			t.Fatalf("Load(lx) failed: %v", err)
		}
		t.Cleanup(func() { p.Close() })

		if err := p.SetSetting("scriptFile", `{"name":"demo.js","content":"// @name DemoLX\nconst API_URL = 'https://lx.example.com/api';\nconst API_KEY = 'secret123';"}`); err != nil {
			t.Fatalf("SetSetting(scriptFile): %v", err)
		}
		acct, err := p.SignIn(t.Context(), nil)
		if err != nil {
			t.Fatalf("SignIn(lx) after importing scriptFile failed: %v", err)
		}
		if acct == nil || acct.Name == "" {
			t.Fatalf("expected non-empty account after lx file import, got %+v", acct)
		}
	})
}
