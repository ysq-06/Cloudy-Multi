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
		{dir: "cloudy-plugin-qq", id: "qq", needCaps: []string{"stream", "search", "lyrics", "playlist", "suggest", "account", "signOut"}},
		{dir: "cloudy-plugin-kugou", id: "kugou", needCaps: []string{"stream", "search", "lyrics", "account", "signOut"}},
		{dir: "cloudy-plugin-bodian", id: "bodian", needCaps: []string{"stream", "search", "lyrics", "account", "signOut"}},
		{dir: "cloudy-plugin-bilibili", id: "bilibili", needCaps: []string{"stream", "search", "lyrics", "account", "signOut"}},
		{dir: "cloudy-plugin-lx", id: "lx", needCaps: []string{"stream", "search", "account", "signOut"}},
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
			for _, st := range m.Settings {
				if st.Page != "sources" {
					t.Errorf("%s: setting %q has Page=%q, want \"sources\"", sp.id, st.Key, st.Page)
				}
			}
		})
	}
}
