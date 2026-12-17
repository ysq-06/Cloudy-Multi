package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIInitValidateTestPackWorkflow(t *testing.T) {
	work := t.TempDir()
	pluginDir := filepath.Join(work, "demo.cli")
	zipPath := filepath.Join(work, "demo.cli.zip")

	var out, errBuf bytes.Buffer
	if code := run([]string{"init", "--id", "community.cli.demo", "--name", "CLI Demo", "--template", "command", pluginDir}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed (%d): %s %s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"validate", pluginDir}, &out, &errBuf); code != 0 {
		t.Fatalf("validate failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "community.cli.demo") {
		t.Fatalf("unexpected validate output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"test", pluginDir}, &out, &errBuf); code != 0 {
		t.Fatalf("test failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "PASS community.cli.demo") {
		t.Fatalf("unexpected test output: %s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"pack", "--out", zipPath, pluginDir}, &out, &errBuf); code != 0 {
		t.Fatalf("pack failed (%d): %s %s", code, out.String(), errBuf.String())
	}
	st, err := os.Stat(zipPath)
	if err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty archive at %s: %v", zipPath, err)
	}
	if !strings.Contains(out.String(), `"sha256"`) {
		t.Fatalf("expected RegistryEntry JSON in pack output: %s", out.String())
	}
}

func TestCLIValidateRejectsMissingManifest(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"validate", t.TempDir()}, &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit code for invalid plugin directory")
	}
}

func TestCLITestBlocksNetworkByDefaultWhileMockHostWorks(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_, _ = w.Write([]byte("reachable"))
	}))
	defer srv.Close()

	pluginDir := filepath.Join(t.TempDir(), "net.check")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "community.net.blocked",
  "name": "Network Blocked Check",
  "version": "1.0.0",
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["network:http", "ui:commands", "ui:notify", "player:read"],
  "allowedHosts": ["127.0.0.1", "localhost"]
}`
	script := fmt.Sprintf(`
exports.onEnable = function (ctx) {
  ctx.subscriptions.push(
    cloudy.ui.registerCommand({ id: 'offline-ok', title: 'Offline OK' }, function () {
      if (cloudy.capabilities.has('http')) throw new Error('expected http capability hidden');
      cloudy.ui.toast('mock=' + cloudy.player.getPlayMode());
      return 'ok';
    })
  );
};
exports.tryHttp = async function () {
  return await cloudy.http.request({ url: %q });
};
`, srv.URL)
	_ = os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(manifest), 0o644)
	_ = os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(script), 0o644)

	var out, errBuf bytes.Buffer
	// Default test runs offline mock host commands cleanly while keeping network=blocked.
	code := run([]string{"test", pluginDir, "--run-commands=true"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "toasts=1, network=blocked") {
		t.Fatalf("expected offline pass with network=blocked & toast=1, got code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// If a registered command attempts outbound HTTP in default offline mode, CLI test fails and never hits srv.
	netScript := fmt.Sprintf(`
exports.onEnable = function (ctx) {
  ctx.subscriptions.push(
    cloudy.ui.registerCommand({ id: 'ping', title: 'Ping' }, async function () {
      await cloudy.http.request({ url: %q });
    })
  );
};
`, srv.URL)
	_ = os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(netScript), 0o644)
	out.Reset()
	errBuf.Reset()
	code = run([]string{"test", pluginDir, "--run-commands=true"}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit when plugin attempts network in default offline mode: %s", out.String())
	}
	if hit {
		t.Fatal("default CLI test mode must block outbound HTTP connections")
	}
	if !strings.Contains(errBuf.String(), "outbound network disabled") {
		t.Fatalf("expected offline network error message, got %s", errBuf.String())
	}
}
