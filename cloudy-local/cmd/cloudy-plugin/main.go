package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"netease-music-mygo/internal/plugin"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "test":
		return runTest(args[1:], stdout, stderr)
	case "pack":
		return runPack(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown subcommand %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: cloudy-plugin <subcommand> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  init <dir>       Create a v1.2 plugin skeleton (template: command|source)")
	fmt.Fprintln(w, "  validate <dir>   Statically audit manifest, permissions, hosts, and package size (no JS executed)")
	fmt.Fprintln(w, "  test <dir>       Execute plugin JS against offline mock host (network blocked by default)")
	fmt.Fprintln(w, "  pack <dir>       Audit and build a reproducible ZIP with SHA-256 registry snippet")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "SECURITY NOTE: `test` executes plugin JavaScript; do NOT use `test` to review untrusted/unknown plugins (use `validate` first).")
}

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("id", "community.example.plugin", "Plugin ID")
	name := fs.String("name", "Community Example Plugin", "Plugin display name")
	tmpl := fs.String("template", "command", "Template type: command | source")
	force := fs.Bool("force", false, "Overwrite existing manifest.json / index.js")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "init requires a target <dir>")
		return 2
	}
	dir := fs.Arg(0)
	if err := scaffoldPlugin(dir, *id, *name, *tmpl, *force); err != nil {
		fmt.Fprintf(stderr, "init failed: %v\n", err)
		return 1
	}
	absDir, _ := filepath.Abs(dir)
	fmt.Fprintf(stdout, "Initialized %q template (%s) in %s\n", *tmpl, *id, absDir)
	return 0
}

func scaffoldPlugin(dir, id, name, tmpl string, force bool) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("target directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	manifestPath := filepath.Join(dir, "manifest.json")
	indexPath := filepath.Join(dir, "index.js")
	if !force {
		for _, p := range []string{manifestPath, indexPath} {
			if _, err := os.Stat(p); err == nil {
				return fmt.Errorf("%s already exists (pass --force to overwrite)", p)
			}
		}
	}

	var m plugin.Manifest
	var script string
	switch strings.ToLower(strings.TrimSpace(tmpl)) {
	case "source":
		srcID := "custom"
		if parts := strings.Split(id, "."); len(parts) > 0 && parts[len(parts)-1] != "" {
			cand := strings.ToLower(parts[len(parts)-1])
			if cand != "netease" && cand != "qq" && cand != "local" {
				srcID = cand
			}
		}
		m = plugin.Manifest{
			SchemaVersion:    1,
			APIVersion:       plugin.CurrentAPIVersion,
			ID:               id,
			Name:             name,
			Version:          "0.1.0",
			Description:      "Community source plugin skeleton (API v1.2).",
			Author:           "Community Developer",
			License:          "MIT",
			Kind:             "community",
			Engines:          plugin.Engines{Cloudy: ">=1.11.0 <2.0.0"},
			Main:             "index.js",
			ActivationEvents: []string{"onStartup", "onSearch", "onSource:" + srcID},
			Permissions: []string{
				plugin.PermSourceRegister,
				plugin.PermStorageLocal,
			},
			Contributes: plugin.Contributions{
				Sources: []plugin.SourceContribution{
					{
						ID:        srcID,
						Name:      name,
						Label:     strings.ToUpper(srcID),
						Detail:    "示例搜索与歌词源",
						Qualities: []string{"standard"},
					},
				},
			},
		}
		script = fmt.Sprintf(`'use strict';

exports.onLoad = function () {
  cloudy.storage.set('initCount', (cloudy.storage.get('initCount') || 0) + 1);
};

exports.onEnable = function (ctx) {
  if (!cloudy.capabilities.has('sources')) return;
  ctx.subscriptions.push(
    cloudy.sources.register(
      { id: %q, name: %q, label: %q, qualities: ['standard'] },
      {
        search: function (query, kind, limit) {
          if (kind !== 'song' || !query) return [];
          return [
            {
              id: 'sample-1',
              name: query + ' (Sample)',
              artists: ['Demo Artist'],
              album: 'Sample Album',
              durationMs: 180000,
            },
          ].slice(0, limit || 10);
        },
        getStream: function () {
          throw { code: 'NOT_SUPPORTED', message: '请接入真实音频流解析逻辑' };
        },
        getLyrics: function () {
          return { lrc: '[00:00.00]Sample lyric' };
        },
      }
    )
  );
};
`, srcID, name, strings.ToUpper(srcID))
	case "command", "":
		m = plugin.Manifest{
			SchemaVersion:    1,
			APIVersion:       plugin.CurrentAPIVersion,
			ID:               id,
			Name:             name,
			Version:          "0.1.0",
			Description:      "Community command & track-action plugin skeleton (API v1.2).",
			Author:           "Community Developer",
			License:          "MIT",
			Kind:             "community",
			Engines:          plugin.Engines{Cloudy: ">=1.11.0 <2.0.0"},
			Main:             "index.js",
			ActivationEvents: []string{"onStartup"},
			Permissions: []string{
				plugin.PermPlayerRead,
				plugin.PermLibraryRead,
				plugin.PermUINotify,
				plugin.PermUICommands,
			},
		}
		script = `'use strict';

exports.onEnable = function (ctx) {
  if (cloudy.capabilities.has('ui:commands')) {
    ctx.subscriptions.push(
      cloudy.ui.registerCommand(
        { id: 'summary', title: '显示最近播放数量', description: '离线示例命令' },
        function () {
          var recent = cloudy.library.getRecentTracks(20);
          cloudy.ui.toast('最近播放记录：' + recent.length + ' 首');
          return recent.length;
        }
      ),
      cloudy.ui.registerTrackAction(
        { id: 'inspect', label: '查看曲目来源信息' },
        function (track) {
          cloudy.ui.toast(track.name + ' [' + (track.source || 'unknown') + ']');
        }
      )
    );
  }
};
`
	default:
		return fmt.Errorf("unknown template %q (expected command or source)", tmpl)
	}

	if err := plugin.ValidateManifest(m); err != nil {
		return err
	}
	rawManifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(manifestPath, append(rawManifest, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(indexPath, []byte(script), 0o644)
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hostVer := fs.String("host-version", plugin.CurrentHostVersion, "Target Cloudy host SemVer")
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON audit report")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "validate requires <dir>")
		return 2
	}
	report := plugin.AuditPluginDir(fs.Arg(0), *hostVer)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Fprintf(stdout, "Directory: %s\n", report.Dir)
		if report.Manifest != nil {
			fmt.Fprintf(stdout, "Plugin:    %s (%s v%s, apiVersion=%s)\n", report.Manifest.Name, report.Manifest.ID, report.Manifest.Version, report.Manifest.APIVersion)
		}
		fmt.Fprintf(stdout, "Files:     %d (%d bytes)\n", report.FileCount, report.TotalBytes)
		if len(report.Permissions) > 0 {
			fmt.Fprintln(stdout, "Permissions:")
			for _, p := range report.Permissions {
				fmt.Fprintf(stdout, "  - [%s] %s: %s\n", p.Risk, p.ID, p.Title)
			}
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(stdout, "WARNING [%s] %s: %s\n", w.Code, w.Field, w.Message)
		}
		for _, e := range report.Errors {
			fmt.Fprintf(stdout, "ERROR   [%s] %s: %s\n", e.Code, e.Field, e.Message)
		}
	}
	if !report.Valid() {
		return 1
	}
	return 0
}

func runTest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hostVer := fs.String("host-version", plugin.CurrentHostVersion, "Target Cloudy host SemVer")
	runCmds := fs.Bool("run-commands", true, "Execute all registered ui.registerCommand handlers against MockHost")
	allowNet := fs.Bool("allow-network", false, "Explicitly permit controlled outbound HTTP (disabled by default for safety)")
	timeoutSec := fs.Int("timeout-sec", 10, "Per-call timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "test requires <dir>")
		return 2
	}
	dir := fs.Arg(0)
	report := plugin.AuditPluginDir(dir, *hostVer)
	if !report.Valid() {
		for _, e := range report.Errors {
			fmt.Fprintf(stderr, "ERROR [%s] %s: %s\n", e.Code, e.Field, e.Message)
		}
		return 1
	}

	tmpData, err := os.MkdirTemp("", "cloudy-plugin-test-data-*")
	if err != nil {
		fmt.Fprintf(stderr, "create temp data dir: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmpData)

	host, state := plugin.NewMockHostBridge()
	mgr := plugin.NewManager(plugin.ManagerConfig{
		HostVersion:    *hostVer,
		Host:           host,
		DataDir:        tmpData,
		DisableNetwork: !*allowNet,
		CallTimeout:    time.Duration(max(1, *timeoutSec)) * time.Second,
	})
	defer mgr.UnloadAll()

	if err := mgr.LoadDir(report.Dir); err != nil {
		fmt.Fprintf(stderr, "LoadDir failed: %v\n", err)
		return 1
	}
	id := report.Manifest.ID
	for _, ev := range report.Manifest.ActivationEvents {
		mgr.ActivateByEvent(ev)
	}

	infos := mgr.List()
	if len(infos) == 0 {
		fmt.Fprintln(stderr, "plugin not discovered by manager")
		return 1
	}
	info := infos[0]
	if info.Status != plugin.StatusEnabled {
		fmt.Fprintf(stderr, "expected plugin enabled, got status=%s (%s)\n", info.Status, info.LastError)
		return 1
	}

	cmds := mgr.Commands()
	actions := mgr.TrackActions()
	if *runCmds {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max(1, *timeoutSec))*time.Second)
		for _, cmd := range cmds {
			if err := mgr.RunCommand(ctx, cmd.FullID); err != nil {
				cancel()
				fmt.Fprintf(stderr, "command %s failed: %v\n", cmd.FullID, err)
				return 1
			}
		}
		cancel()
	}

	if err := mgr.Disable(id); err != nil {
		fmt.Fprintf(stderr, "Disable failed: %v\n", err)
		return 1
	}
	if len(mgr.Commands()) != 0 || len(mgr.TrackActions()) != 0 {
		fmt.Fprintf(stderr, "resource leak after Disable: commands=%d trackActions=%d\n", len(mgr.Commands()), len(mgr.TrackActions()))
		return 1
	}
	netMode := "network=blocked"
	if *allowNet {
		netMode = "network=controlled"
	}
	fmt.Fprintf(stdout, "PASS %s v%s (sources=%d, commands=%d, trackActions=%d, toasts=%d, %s, clean teardown verified)\n",
		id, report.Manifest.Version, len(report.Manifest.Contributes.Sources), len(cmds), len(actions), len(state.Toasts), netMode)
	return 0
}

func runPack(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pack", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outZip := fs.String("out", "", "Output ZIP path (defaults to <parent>/<id>-<version>.zip)")
	downloadURL := fs.String("download-url", "https://example.com/releases/<file>.zip", "Placeholder downloadUrl for RegistryEntry snippet")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "pack requires <dir>")
		return 2
	}
	res, err := plugin.PackPluginDir(fs.Arg(0), *outZip)
	if err != nil {
		fmt.Fprintf(stderr, "pack failed: %v\n", err)
		return 1
	}
	dl := *downloadURL
	if strings.Contains(dl, "<file>.zip") {
		dl = strings.ReplaceAll(dl, "<file>.zip", filepath.Base(res.OutputPath))
	}
	entry := plugin.RegistryEntry{
		ID:          res.Manifest.ID,
		Name:        res.Manifest.Name,
		Version:     res.Manifest.Version,
		APIVersion:  res.Manifest.APIVersion,
		Description: res.Manifest.Description,
		Author:      res.Manifest.Author,
		License:     res.Manifest.License,
		Homepage:    res.Manifest.Homepage,
		Engines:     res.Manifest.Engines,
		DownloadURL: dl,
		SHA256:      res.SHA256,
		Permissions: res.Manifest.Permissions,
	}
	rawEntry, _ := json.MarshalIndent(entry, "", "  ")
	fmt.Fprintf(stdout, "Archive: %s\nFiles:   %d\nSize:    %d bytes\nSHA-256: %s\n\nRegistryEntry snippet (SHA-256 only verifies package integrity, not safety review):\n%s\n",
		res.OutputPath, res.FileCount, res.Size, res.SHA256, string(rawEntry))
	return 0
}
