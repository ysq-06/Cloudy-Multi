package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	plugin "netease-music-mygo/internal/sourceplugin"
)

func TestRewrittenSourcePluginsLoadAndActions(t *testing.T) {
	base := filepath.Join("..", "..", "plugins", "upstream-compat")
	cases := []struct {
		dir       string
		id        string
		color     string
		wantEmit  bool
		wantAct   []string
		wantModes []string
	}{
		{"cloudy-plugin-qq", "qq", "#1db954", true, []string{"checkStatus", "clearLogin"}, []string{"wechat", "web"}},
		{"cloudy-plugin-kugou", "kugou", "#2b7de9", true, []string{"checkStatus", "clearLogin"}, nil},
		{"cloudy-plugin-bodian", "bodian", "#475569", true, []string{"checkStatus", "clearLogin"}, nil},
		{"cloudy-plugin-fnos", "fnos", "#d97706", true, []string{"testConnection", "checkStatus", "clearLogin"}, nil},
		{"cloudy-plugin-bilibili", "bilibili", "#fb7299", true, []string{"checkStatus", "clearLogin"}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			dir := filepath.Join(base, tc.dir)
			if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
				t.Fatalf("missing plugin.json: %v", err)
			}
			emitted := make(chan string, 4)
			p, err := plugin.Load(dir, t.TempDir(), plugin.Host{
				Sources: sources,
				Emit: func(_, topic string, _ json.RawMessage) {
					select {
					case emitted <- topic:
					default:
					}
				},
			})
			if err != nil {
				t.Fatalf("Load %s: %v", tc.id, err)
			}
			t.Cleanup(p.Close)

			m := p.Manifest()
			if m.ID != tc.id {
				t.Fatalf("id = %q, want %q", m.ID, tc.id)
			}
			if m.Cloudy.Color != tc.color {
				t.Errorf("color = %q, want %q", m.Cloudy.Color, tc.color)
			}
			if tc.wantEmit && !slices.Contains(m.Cloudy.Services, "emit") {
				t.Errorf("missing emit service in %v", m.Cloudy.Services)
			}
			if len(tc.wantModes) > 0 {
				var gotModes []string
				for _, sm := range p.SignInMethods() {
					gotModes = append(gotModes, sm.ID)
				}
				if !slices.Equal(gotModes, tc.wantModes) {
					t.Errorf("signInMethods = %v, want %v", gotModes, tc.wantModes)
				}
			}
			// No legacy boolean pseudo-buttons left in settings UI.
			for _, st := range m.Settings {
				if (st.Key == "checkStatus" || st.Key == "clearLogin" || st.Key == "testConnection") && st.Type != "action" {
					t.Errorf("setting %q should be type action, got %q", st.Key, st.Type)
				}
				if st.Key == "webLogin" {
					t.Errorf("legacy webLogin setting should be removed from %s", tc.id)
				}
			}
			// All declared actions exist and checkStatus/clearLogin return readable text without throwing.
			for _, actKey := range tc.wantAct {
				found := slices.ContainsFunc(m.Settings, func(st plugin.Setting) bool {
					return st.Key == actKey && st.Type == "action"
				})
				if !found {
					t.Errorf("missing action setting %q", actKey)
				}
				if actKey == "testConnection" {
					// fnOS has no server configured yet, so testConnection must fail cleanly.
					if _, err := p.Act(t.Context(), actKey); err == nil {
						t.Errorf("expected testConnection without server to return error")
					}
					continue
				}
				msg, err := p.Act(t.Context(), actKey)
				if err != nil {
					t.Errorf("action %q returned error: %v", actKey, err)
				}
				if strings.TrimSpace(msg) == "" {
					t.Errorf("action %q returned empty message", actKey)
				}
			}
			if tc.id == "fnos" {
				if !slices.Equal(m.Permissions.Network, []string{"{setting:server}"}) {
					t.Errorf("fnos network = %v, want [{setting:server}]", m.Permissions.Network)
				}
				if err := p.SetSetting("server", "not a url :::"); err == nil {
					t.Errorf("expected invalid fnos server URL to be rejected")
				}
			}
			if tc.id == "bodian" {
				if err := p.SetSetting("cookie", "bodian_uid=123; bodian_token=abc"); err != nil {
					t.Fatalf("bodian SetSetting cookie: %v", err)
				}
				acct, err := p.Account(t.Context())
				if err != nil || acct == nil || acct.ID != "123" {
					t.Fatalf("bodian account after cookie = %+v, %v", acct, err)
				}
				if err := p.SetSetting("cookie", "bodian_uid=456; bodian_token=xyz"); err != nil {
					t.Fatalf("bodian overwrite cookie: %v", err)
				}
				acct, err = p.Account(t.Context())
				if err != nil || acct == nil || acct.ID != "456" {
					t.Fatalf("bodian stale session after overwrite = %+v, %v", acct, err)
				}
			}
			if tc.id == "kugou" {
				if err := p.SetSetting("token", "tok-a"); err != nil {
					t.Fatalf("kugou SetSetting token: %v", err)
				}
				if err := p.SetSetting("userid", "777"); err != nil {
					t.Fatalf("kugou SetSetting userid: %v", err)
				}
				acct, err := p.Account(t.Context())
				if err != nil || acct == nil || acct.ID != "777" {
					t.Fatalf("kugou account = %+v, %v", acct, err)
				}
			}
		})
	}
}
