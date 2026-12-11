package app

import (
	"path/filepath"
	"testing"
)

func TestLXSourceDefaultsAndImportScript(t *testing.T) {
	def := defaultSettings()
	if def.LXSourceEnabled {
		t.Fatal("experimental LX source must be disabled by default")
	}

	a := newTestApp()
	a.settings = def
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")

	script := `/*!
 * @name 测试实验音源
 * @version 0.9.1
 */
const API_URL = 'https://lx.test.invalid/api'
const API_KEY = 'secret-demo-key'
`
	if err := a.importLXScriptContent(script); err != nil {
		t.Fatalf("importLXScriptContent failed: %v", err)
	}
	if !a.settings.LXSourceEnabled || a.settings.LXSourceURL != "https://lx.test.invalid/api" ||
		a.settings.LXSourceKey != "secret-demo-key" || a.settings.LXSourceName != "测试实验音源 v0.9.1" {
		t.Fatalf("unexpected LX settings after import: %+v", a.settings)
	}

	// Unparseable/obfuscated script should preserve previous valid URL and return error.
	if err := a.importLXScriptContent("eval(function(p,a,c,k,e,d){return p}())"); err == nil {
		t.Fatal("expected error for obfuscated script")
	}
	if a.settings.LXSourceURL != "https://lx.test.invalid/api" {
		t.Fatalf("previous valid LXSourceURL was overwritten: %q", a.settings.LXSourceURL)
	}
}
