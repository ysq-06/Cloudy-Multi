package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEcosystemLegacyAPIVersionsLoadCleanly(t *testing.T) {
	for _, apiVer := range []string{"1.0", "1.1", "1.2"} {
		t.Run("api_"+apiVer, func(t *testing.T) {
			m := Manifest{
				SchemaVersion:    1,
				APIVersion:       apiVer,
				ID:               "legacy.test.v" + strings.ReplaceAll(apiVer, ".", "_"),
				Name:             "Legacy Test " + apiVer,
				Version:          "1.0.0",
				Main:             "index.js",
				ActivationEvents: []string{"onStartup"},
			}
			dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{
				m.Main: `exports.check = () => ({ api: cloudy.apiVersion, hasApp: cloudy.capabilities.has('app:info') });`,
			})
			mgr := NewManager(ManagerConfig{HostVersion: CurrentHostVersion, DataDir: t.TempDir()})
			t.Cleanup(mgr.UnloadAll)
			if err := mgr.LoadDir(dir); err != nil {
				t.Fatalf("expected apiVersion %s to load cleanly: %v", apiVer, err)
			}
			rt := mgr.plugins[m.ID].rt
			val, err := rt.CallExport(context.Background(), "check")
			if err != nil {
				t.Fatalf("CallExport failed for apiVersion %s: %v", apiVer, err)
			}
			res := val.(map[string]any)
			if res["api"] != CurrentAPIVersion || res["hasApp"] != true {
				t.Fatalf("unexpected check output: %+v", res)
			}
		})
	}
}

func TestEcosystemEventsPermissionAndReservedNamespace(t *testing.T) {
	_, rtNoPerm := v12Plugin(t, nil, `
exports.emitWithoutPerm = () => cloudy.events.emit('custom:hello', { ok: true });
`)
	if _, err := rtNoPerm.CallExport(context.Background(), "emitWithoutPerm"); err == nil || !strings.Contains(err.Error(), PermEventsSub) {
		t.Fatalf("expected permission denied on unauthorized events.emit, got %v", err)
	}

	_, rtWithPerm := v12Plugin(t, nil, `
exports.spoofHost = () => cloudy.events.emit('plugin:enabled', { id: 'fake' });
exports.emitBlank = () => cloudy.events.emit('   ');
exports.subOverflow = () => {
  for (let i = 0; i < 32; i++) {
    cloudy.events.on('demo:' + i, () => {});
  }
  cloudy.events.on('demo:overflow', () => {});
};
`, PermEventsSub)

	if _, err := rtWithPerm.CallExport(context.Background(), "spoofHost"); err == nil || !strings.Contains(err.Error(), "plugin:*") {
		t.Fatalf("expected reserved plugin:* rejection, got %v", err)
	}
	if _, err := rtWithPerm.CallExport(context.Background(), "emitBlank"); err == nil {
		t.Fatalf("expected error on blank event name")
	}
	if _, err := rtWithPerm.CallExport(context.Background(), "subOverflow"); err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("expected event subscription quota error, got %v", err)
	}
}

func TestEcosystemCommandAndStorageQuotasAndClearData(t *testing.T) {
	host, _ := NewMockHostBridge()
	m, rt := v12Plugin(t, host, `
exports.bigStorage = () => cloudy.storage.set('blob', 'x'.repeat(70000));
exports.bigSecret = () => cloudy.secrets.set('tok', 'y'.repeat(17000));
exports.saveValid = () => {
  cloudy.storage.set('k', 'v');
  cloudy.secrets.set('s', 'sec');
};
exports.cmdOverflow = () => {
  for (let i = 0; i < 16; i++) {
    cloudy.ui.registerCommand({ id: 'c' + i, title: 'Cmd ' + i }, () => {});
  }
  // Updating existing id stays within quota
  cloudy.ui.registerCommand({ id: 'c0', title: 'Cmd 0 Updated' }, () => {});
  // 17th unique command must hit quota
  cloudy.ui.registerCommand({ id: 'overflow', title: 'Overflow' }, () => {});
};
`, PermStorageLocal, PermSecretsLocal, PermUICommands)

	if _, err := rt.CallExport(context.Background(), "bigStorage"); err == nil || !strings.Contains(err.Error(), ErrValueTooLarge.Error()) {
		t.Fatalf("expected storage quota error, got %v", err)
	}
	if _, err := rt.CallExport(context.Background(), "bigSecret"); err == nil || !strings.Contains(err.Error(), ErrValueTooLarge.Error()) {
		t.Fatalf("expected secret quota error, got %v", err)
	}
	if _, err := rt.CallExport(context.Background(), "cmdOverflow"); err == nil || !strings.Contains(err.Error(), ErrQuotaExceeded.Error()) {
		t.Fatalf("expected command registration quota error, got %v", err)
	}
	if _, err := rt.CallExport(context.Background(), "saveValid"); err != nil {
		t.Fatalf("saveValid failed: %v", err)
	}
	if len(newStorage(m.cfg.DataDir, "sample").Keys()) == 0 || len(newSecretStore(m.cfg.DataDir, "sample").Keys()) == 0 {
		t.Fatal("expected saved storage & secret files on disk before ClearPluginData")
	}
	rt.cache.Set("ephemeral", "secret-val", 60000)
	if v, ok := rt.cache.Get("ephemeral"); !ok || v != "secret-val" {
		t.Fatal("expected in-memory cache populated before ClearPluginData")
	}
	if err := m.ClearPluginData("sample"); err != nil {
		t.Fatalf("ClearPluginData: %v", err)
	}
	if _, ok := rt.cache.Get("ephemeral"); ok {
		t.Fatal("expected ClearPluginData to wipe active runtime cache")
	}
	if len(newStorage(m.cfg.DataDir, "sample").Keys()) != 0 || len(newSecretStore(m.cfg.DataDir, "sample").Keys()) != 0 {
		t.Fatal("expected ClearPluginData to wipe both storage and secrets")
	}
	// Persist again, then disable and verify ClearPluginData wipes disk files while plugin is disabled.
	_ = newStorage(m.cfg.DataDir, "sample").Set("afterDisable", "v")
	_ = newSecretStore(m.cfg.DataDir, "sample").Set("afterDisableSec", "sec")
	if err := m.Disable("sample"); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if len(m.Commands()) != 0 || len(m.TrackActions()) != 0 {
		t.Fatalf("expected all registered commands cleared on Disable, got %d", len(m.Commands()))
	}
	if err := m.ClearPluginData("sample"); err != nil {
		t.Fatalf("ClearPluginData while disabled: %v", err)
	}
	if len(newStorage(m.cfg.DataDir, "sample").Keys()) != 0 || len(newSecretStore(m.cfg.DataDir, "sample").Keys()) != 0 {
		t.Fatal("expected ClearPluginData while disabled to wipe disk files")
	}
}

func TestEcosystemRegistryInstallRollbackZipHardeningAndProvenance(t *testing.T) {
	type zipItem struct {
		name         string
		body         []byte
		mode         os.FileMode
		corruptSize  bool
		overrideSize uint64
	}
	makeRawZip := func(items []zipItem) ([]byte, string) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, it := range items {
			h := &zip.FileHeader{Name: it.name, Method: zip.Deflate}
			if it.mode != 0 {
				h.SetMode(it.mode)
			} else {
				h.SetMode(0o644)
			}
			w, _ := zw.CreateHeader(h)
			_, _ = w.Write(it.body)
		}
		_ = zw.Close()
		raw := buf.Bytes()
		sum := sha256.Sum256(raw)
		return raw, hex.EncodeToString(sum[:])
	}
	buildZip := func(id, version string, extraFiles int) ([]byte, string) {
		manifest := fmt.Sprintf(`{"schemaVersion":1,"apiVersion":"1.2","id":%q,"name":"Pkg","version":%q,"main":"index.js","engines":{"cloudy":">=1.10.0 <2.0.0"}}`, id, version)
		items := []zipItem{
			{name: "manifest.json", body: []byte(manifest)},
			{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		}
		for i := 0; i < extraFiles; i++ {
			items = append(items, zipItem{name: fmt.Sprintf("extra_%d.txt", i), body: []byte("ok")})
		}
		return makeRawZip(items)
	}

	okZip, okSum := buildZip("remote.good.pkg", "1.2.0", 0)
	v2Zip, v2Sum := buildZip("remote.good.pkg", "2.0.0", 0)
	incompatManifest := `{"schemaVersion":1,"apiVersion":"1.2","id":"remote.good.pkg","name":"Pkg","version":"1.2.0","main":"index.js","engines":{"cloudy":">=99.0.0"}}`
	incompatZip, incompatSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(incompatManifest)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
	})
	dupZip, dupSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.dup.pkg","name":"Dup","version":"1.0.0","main":"index.js"}`)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		{name: "INDEX.js", body: []byte("exports.onEnable = () => { throw new Error('collision'); };")},
	})
	travZip, travSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.trav.pkg","name":"Trav","version":"1.0.0","main":"index.js"}`)},
		{name: "../escape.js", body: []byte("bad")},
	})
	symZip, symSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.sym.pkg","name":"Sym","version":"1.0.0","main":"index.js"}`)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		{name: "link", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
	})
	smuggledProvZip, smuggledProvSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.prov.pkg","name":"Prov","version":"1.0.0","main":"index.js"}`)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		{name: provenanceFileName, body: []byte(`{"origin":"bundled"}`)},
	})
	oversizeSingleZip, oversizeSingleSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.bigfile.pkg","name":"BigFile","version":"1.0.0","main":"index.js"}`)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		{name: "big.bin", body: bytes.Repeat([]byte("A"), maxArchiveSingleFileBytes+1)},
	})
	// Build 5 files x 7 MiB = 35 MiB (> 32 MiB extracted cap) compressing tiny inside HTTP response.
	sevenMiB := bytes.Repeat([]byte("Z"), 7<<20)
	zipBombTotalZip, zipBombTotalSum := makeRawZip([]zipItem{
		{name: "manifest.json", body: []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"remote.total.pkg","name":"Total","version":"1.0.0","main":"index.js"}`)},
		{name: "index.js", body: []byte("exports.onEnable = () => {};")},
		{name: "p1.bin", body: sevenMiB},
		{name: "p2.bin", body: sevenMiB},
		{name: "p3.bin", body: sevenMiB},
		{name: "p4.bin", body: sevenMiB},
		{name: "p5.bin", body: sevenMiB},
	})
	bombCountZip, bombCountSum := buildZip("remote.bomb.pkg", "1.0.0", maxArchiveFiles+5)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good.zip":
			_, _ = w.Write(okZip)
		case "/v2.zip":
			_, _ = w.Write(v2Zip)
		case "/incompat.zip":
			_, _ = w.Write(incompatZip)
		case "/dup.zip":
			_, _ = w.Write(dupZip)
		case "/trav.zip":
			_, _ = w.Write(travZip)
		case "/sym.zip":
			_, _ = w.Write(symZip)
		case "/prov.zip":
			_, _ = w.Write(smuggledProvZip)
		case "/bigfile.zip":
			_, _ = w.Write(oversizeSingleZip)
		case "/total.zip":
			_, _ = w.Write(zipBombTotalZip)
		case "/bomb.zip":
			_, _ = w.Write(bombCountZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	targetRoot := t.TempDir()
	dataDir := t.TempDir()

	// 1. Seed a valid installed v1.2.0 plugin with a sentinel file to prove rollback/preservation.
	m, err := InstallRegistryEntry(ctx, RegistryInstallOptions{
		RegistryURL: srv.URL + "/index.json",
		TargetRoot:  targetRoot,
		DataDir:     dataDir,
		HostVersion: CurrentHostVersion,
	}, RegistryEntry{
		ID:                  "remote.good.pkg",
		Version:             "1.2.0",
		DownloadURL:         srv.URL + "/good.zip",
		SHA256:              okSum,
		UnverifiedSignature: "ed25519:unverified-demo-sig",
	})
	if err != nil || m.ID != "remote.good.pkg" {
		t.Fatalf("seed InstallRegistryEntry failed: m=%+v err=%v", m, err)
	}
	sentinelPath := filepath.Join(targetRoot, "remote.good.pkg", "keep-sentinel.txt")
	if err := os.WriteFile(sentinelPath, []byte("original-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Failing updates MUST preserve the existing remote.good.pkg directory and sentinel file!
	failingUpdates := []struct {
		name  string
		opts  RegistryInstallOptions
		entry RegistryEntry
		want  string
	}{
		{
			name:  "id_mismatch",
			opts:  RegistryInstallOptions{RegistryURL: srv.URL + "/index.json", TargetRoot: targetRoot, DataDir: dataDir},
			entry: RegistryEntry{ID: "spoofed.id", Version: "2.0.0", DownloadURL: srv.URL + "/v2.zip", SHA256: v2Sum},
			want:  "does not match registry id",
		},
		{
			name:  "version_mismatch",
			opts:  RegistryInstallOptions{RegistryURL: srv.URL + "/index.json", TargetRoot: targetRoot, DataDir: dataDir},
			entry: RegistryEntry{ID: "remote.good.pkg", Version: "9.9.9", DownloadURL: srv.URL + "/v2.zip", SHA256: v2Sum},
			want:  "does not match registry version",
		},
		{
			name:  "incompatible_host",
			opts:  RegistryInstallOptions{RegistryURL: srv.URL + "/index.json", TargetRoot: targetRoot, DataDir: dataDir, HostVersion: "1.11.0"},
			entry: RegistryEntry{ID: "remote.good.pkg", Version: "1.2.0", DownloadURL: srv.URL + "/incompat.zip", SHA256: incompatSum},
			want:  ErrIncompatible.Error(),
		},
		{
			name:  "revoked_entry",
			opts:  RegistryInstallOptions{RegistryURL: srv.URL + "/index.json", TargetRoot: targetRoot, DataDir: dataDir},
			entry: RegistryEntry{ID: "remote.good.pkg", Version: "2.0.0", DownloadURL: srv.URL + "/v2.zip", SHA256: v2Sum, Revoked: true, RevokedReason: "compromised"},
			want:  ErrPluginRevoked.Error(),
		},
	}
	for _, tc := range failingUpdates {
		if _, err := InstallRegistryEntry(ctx, tc.opts, tc.entry); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got %v", tc.name, tc.want, err)
		}
		if b, err := os.ReadFile(sentinelPath); err != nil || string(b) != "original-v1" {
			t.Fatalf("%s: existing plugin installation was corrupted or deleted! err=%v data=%q", tc.name, err, string(b))
		}
	}

	// 3. Provenance write failure MUST roll back the swapped plugin directory back to original-v1!
	badFileAsDataDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(badFileAsDataDir, []byte("blocker"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallRegistryEntry(ctx, RegistryInstallOptions{
		RegistryURL: srv.URL + "/index.json",
		TargetRoot:  targetRoot,
		DataDir:     badFileAsDataDir,
	}, RegistryEntry{
		ID:          "remote.good.pkg",
		Version:     "2.0.0",
		DownloadURL: srv.URL + "/v2.zip",
		SHA256:      v2Sum,
	}); err == nil || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("expected provenance persistence error, got %v", err)
	}
	if b, err := os.ReadFile(sentinelPath); err != nil || string(b) != "original-v1" {
		t.Fatalf("expected rollback to preserve original-v1 on provenance failure, got err=%v data=%q", err, string(b))
	}

	// 4. Reject unsafe ZIP payloads explicitly without silent truncation.
	unsafeZips := []struct {
		url, sum, want string
	}{
		{"/dup.zip", dupSum, "duplicate archive path"},
		{"/trav.zip", travSum, "unsafe archive path"},
		{"/sym.zip", symSum, "non-regular file"},
		{"/prov.zip", smuggledProvSum, "forbidden archive entry"},
		{"/bigfile.zip", oversizeSingleSum, "exceeds"},
		{"/total.zip", zipBombTotalSum, "exceeds"},
		{"/bomb.zip", bombCountSum, "file limit"},
	}
	for _, tc := range unsafeZips {
		if _, err := InstallRegistryEntry(ctx, RegistryInstallOptions{
			RegistryURL: srv.URL + "/index.json",
			TargetRoot:  targetRoot,
			DataDir:     dataDir,
		}, RegistryEntry{
			DownloadURL: srv.URL + tc.url,
			SHA256:      tc.sum,
		}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got %v", tc.url, tc.want, err)
		}
	}

	// 5. Verify provenance distinguishes bundled vs forged kind vs remote unverified signature.
	forgedOfficialDir := filepath.Join(targetRoot, "fake.official.pkg")
	if err := os.MkdirAll(forgedOfficialDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(forgedOfficialDir, "manifest.json"), []byte(`{"schemaVersion":1,"apiVersion":"1.2","id":"fake.official.pkg","name":"Fake","version":"1.0.0","kind":"official","main":"index.js"}`), 0o644)
	_ = os.WriteFile(filepath.Join(forgedOfficialDir, "index.js"), []byte(`exports.onEnable = () => {};`), 0o644)
	_ = os.WriteFile(filepath.Join(forgedOfficialDir, provenanceFileName), []byte(`{"origin":"bundled"}`), 0o600)

	mgr := NewManager(ManagerConfig{
		PluginsDir: targetRoot,
		DataDir:    dataDir,
		BundledIDs: []string{"host.real.bundled"},
	})
	t.Cleanup(mgr.UnloadAll)
	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatalf("ScanAndLoad: %v", err)
	}
	byID := map[string]PluginInfo{}
	for _, info := range mgr.List() {
		byID[info.Manifest.ID] = info
	}
	fakeInfo := byID["fake.official.pkg"]
	if fakeInfo.Provenance.Origin != OriginLocal || fakeInfo.Provenance.Basis != ProvenanceBasisPathInferred {
		t.Fatalf("forged kind/file must NOT yield bundled provenance, got %+v", fakeInfo.Provenance)
	}
	remoteInfo := byID["remote.good.pkg"]
	if remoteInfo.Provenance.Origin != OriginRemote ||
		remoteInfo.Provenance.Basis != ProvenanceBasisRegistryRecord ||
		remoteInfo.Provenance.SHA256 != okSum ||
		remoteInfo.Provenance.SignatureStatus != SignatureUnverified ||
		remoteInfo.Provenance.UnverifiedSignature != "ed25519:unverified-demo-sig" {
		t.Fatalf("unexpected remote provenance: %+v", remoteInfo.Provenance)
	}
}

func TestEcosystemOfflineNetworkIsolationWithMockHost(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	m := Manifest{
		SchemaVersion:    1,
		APIVersion:       "1.2",
		ID:               "offline.net.test",
		Name:             "Offline Network Test",
		Version:          "1.0.0",
		Main:             "index.js",
		ActivationEvents: []string{"onStartup"},
		Permissions:      []string{PermNetworkHTTP, PermPlayerRead, PermUINotify},
		AllowedHosts:     []string{"127.0.0.1", "localhost"},
	}
	dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{
		m.Main: fmt.Sprintf(`
exports.tryNet = () => cloudy.http.request({ url: %q });
exports.tryMock = () => {
  if (cloudy.capabilities.has('http')) throw new Error('http capability should be hidden when network disabled');
  const mode = cloudy.player.getPlayMode();
  cloudy.ui.toast('mode=' + mode);
  return mode;
};
`, srv.URL),
	})

	host, state := NewMockHostBridge()
	mgr := NewManager(ManagerConfig{
		Host:           host,
		DataDir:        t.TempDir(),
		AllowLoopback:  true,
		DisableNetwork: true,
	})
	t.Cleanup(mgr.UnloadAll)
	if err := mgr.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	rt := mgr.plugins[m.ID].rt
	if _, err := rt.CallExport(context.Background(), "tryNet"); err == nil || !strings.Contains(err.Error(), ErrNetworkDisabled.Error()) {
		t.Fatalf("expected %q when DisableNetwork=true, got %v", ErrNetworkDisabled.Error(), err)
	}
	if hit {
		t.Fatal("expected HTTP test server never reached when network disabled")
	}
	v, err := rt.CallExport(context.Background(), "tryMock")
	if err != nil || v != "order" || len(state.Toasts) != 1 || state.Toasts[0] != "mode=order" {
		t.Fatalf("expected offline mock host APIs to keep working, got v=%v err=%v toasts=%v", v, err, state.Toasts)
	}
}

func TestEcosystemAuditPackDeterministicAndMockHost(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "deterministic.pkg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "community.pack.check",
  "name": "Pack Check",
  "version": "1.0.0",
  "engines": { "cloudy": ">=1.11.0 <2.0.0" },
  "main": "index.js",
  "permissions": ["player:read", "player:control", "catalog:read"]
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
exports.exercise = async () => {
  if (!cloudy.capabilities.has('catalog:read')) throw new Error('missing cap');
  const sr = await cloudy.catalog.search({ query: 'Horizon' });
  cloudy.player.playTracks(sr.items, 0);
  return cloudy.player.getQueue().items.length;
};
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	rep := AuditPluginDir(dir, CurrentHostVersion)
	if !rep.Valid() || len(rep.Permissions) != 3 {
		t.Fatalf("unexpected audit report: %+v", rep)
	}

	zip1 := filepath.Join(t.TempDir(), "a.zip")
	zip2 := filepath.Join(t.TempDir(), "b.zip")
	r1, err := PackPluginDir(dir, zip1)
	if err != nil {
		t.Fatalf("PackPluginDir 1: %v", err)
	}
	r2, err := PackPluginDir(dir, zip2)
	if err != nil {
		t.Fatalf("PackPluginDir 2: %v", err)
	}
	if r1.SHA256 == "" || r1.SHA256 != r2.SHA256 {
		t.Fatalf("expected deterministic zip sha256, got %s vs %s", r1.SHA256, r2.SHA256)
	}

	host, state := NewMockHostBridge()
	mgr := NewManager(ManagerConfig{Host: host, DataDir: t.TempDir()})
	t.Cleanup(mgr.UnloadAll)
	if err := mgr.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	v, err := mgr.plugins["community.pack.check"].rt.CallExport(context.Background(), "exercise")
	if err != nil {
		t.Fatalf("exercise against MockHostBridge failed: %v", err)
	}
	if v != int64(1) || !state.Playing {
		t.Fatalf("expected queue length 1 & Playing=true on mock host, got %v playing=%v", v, state.Playing)
	}
}
