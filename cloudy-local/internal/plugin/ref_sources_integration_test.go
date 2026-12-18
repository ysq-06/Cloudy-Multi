package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	refmusic "netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/qq"
	sourceplugin "netease-music-mygo/internal/sourceplugin"
)

func TestRefSourcesUnifiedRegistry(t *testing.T) {
	ctx := context.Background()
	sources := &refmusic.Sources{}

	// 1. Upstream sourceplugin (`plugin.json` ESM) mounted with ID "netease"
	spDir := filepath.Join(t.TempDir(), "netease")
	if err := os.MkdirAll(spDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spDir, "plugin.json"), []byte(`{
  "id": "netease",
  "name": "网易云音乐 (sourceplugin)",
  "version": "1.5.5",
  "main": "index.js",
  "playback": "stream"
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spDir, "index.js"), []byte(`
export async function search({ query }) {
  return {
    tracks: [{
      id: "sp-100",
      name: "SP:" + query,
      artists: [{ id: "a1", name: "ArtistSP" }],
      album: { id: "al1", name: "AlbumSP" },
      duration: 180000
    }],
    more: false,
    total: 1
  };
}
export async function stream({ id, quality }) {
  return { url: "https://sp.example/" + id + ".flac", type: "flac", quality: quality || "lossless", bitRate: 900000 };
}
export async function lyrics({ id }) {
  return { lrc: "[00:00.00]LyricsFor:" + id };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	sp, err := sourceplugin.Load(spDir, t.TempDir(), sourceplugin.Host{Sources: sources})
	if err != nil {
		t.Fatalf("sourceplugin.Load: %v", err)
	}
	t.Cleanup(sp.Close)

	// 2. Native QQ Music RefSource with ID "qq"
	qqClient := qq.New("")
	qqSrc := qqClient.AsMusicSource()
	sources.Set(qqSrc)

	// 3. API v1.2 plugin mounted via Manager with RefSources: sources (ID "demo-v12")
	v12Root := filepath.Join(t.TempDir(), "plugins")
	v12Dir := filepath.Join(v12Root, "demo.v12.plugin")
	if err := os.MkdirAll(v12Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v12Dir, "manifest.json"), []byte(`{
  "schemaVersion": 1,
  "apiVersion": "1.2",
  "id": "demo.v12.plugin",
  "name": "Demo v1.2 Plugin",
  "version": "1.0.0",
  "main": "index.js",
  "activationEvents": ["onStartup"],
  "permissions": ["source:register"],
  "contributes": {
    "sources": [{
      "id": "demo-v12",
      "name": "Demo V12",
      "label": "DEMO12",
      "qualities": ["standard", "high", "lossless"]
    }]
  }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v12Dir, "index.js"), []byte(`
exports.onEnable = function(ctx) {
  ctx.subscriptions.push(cloudy.sources.register({
    id: "demo-v12",
    name: "Demo V12",
    qualities: ["standard", "high", "lossless"]
  }, {
    search: function(query) {
      return {
        items: [{
          id: "v12-1",
          name: "V12:" + query,
          artists: ["V12Artist"],
          album: "V12Album",
          durationMs: 205000,
          extra: { token: "secret-extra-token" }
        }],
        total: 1,
        hasMore: false
      };
    },
    getStream: function(track, quality) {
      var tok = (track.extra && track.extra.token) || "missing";
      return {
        url: "https://v12.example/" + track.id + "/" + tok + ".mp3",
        format: "mp3",
        quality: quality
      };
    },
    getLyrics: function(track) {
      return { lrc: "[00:01.00]V12Line:" + track.id };
    }
  }));
};
`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(ManagerConfig{
		HostVersion: CurrentHostVersion,
		PluginsDir:  v12Root,
		DataDir:     t.TempDir(),
		RefSources:  sources,
		CallTimeout: 5 * time.Second,
	})
	t.Cleanup(mgr.UnloadAll)

	if err := mgr.ScanAndLoad(); err != nil {
		t.Fatalf("ScanAndLoad: %v", err)
	}

	// Verify all 3 sources coexist sorted by ID in one refmusic.Sources registry
	all := sources.All()
	if len(all) != 3 {
		t.Fatalf("expected 3 sources in unified registry, got %d", len(all))
	}
	wantIDs := []string{"demo-v12", "netease", "qq"}
	for i, src := range all {
		if src.Info().ID != wantIDs[i] {
			t.Fatalf("source[%d] = %q, want %q", i, src.Info().ID, wantIDs[i])
		}
	}

	// Verify sourceplugin ("netease") search / stream / lyrics via refmusic.Sources
	neSrc, err := sources.Of(refmusic.Ref{Source: "netease", ID: "sp-100"})
	if err != nil {
		t.Fatalf("sources.Of netease: %v", err)
	}
	neRes, err := neSrc.Search(ctx, "Blue", refmusic.SearchTracks, 10, 0)
	if err != nil || len(neRes.Tracks) != 1 || neRes.Tracks[0].Name != "SP:Blue" {
		t.Fatalf("unexpected sourceplugin search result: res=%+v err=%v", neRes, err)
	}
	neSt, err := sources.Stream(ctx, neRes.Tracks[0].Ref(), "lossless")
	if err != nil || neSt.URL != "https://sp.example/sp-100.flac" {
		t.Fatalf("unexpected sourceplugin stream: st=%+v err=%v", neSt, err)
	}
	neLy, err := sources.Lyrics(ctx, neRes.Tracks[0].Ref())
	if err != nil || neLy.LRC != "[00:00.00]LyricsFor:sp-100" {
		t.Fatalf("unexpected sourceplugin lyrics: ly=%+v err=%v", neLy, err)
	}

	// Verify API v1.2 ("demo-v12") search / stream (preserving Extra!) / lyrics via refmusic.Sources
	v12Src, err := sources.Of(refmusic.Ref{Source: "demo-v12", ID: "v12-1"})
	if err != nil {
		t.Fatalf("sources.Of demo-v12: %v", err)
	}
	v12Res, err := v12Src.Search(ctx, "Star", refmusic.SearchTracks, 10, 0)
	if err != nil || len(v12Res.Tracks) != 1 || v12Res.Tracks[0].Name != "V12:Star" {
		t.Fatalf("unexpected v1.2 search result: res=%+v err=%v", v12Res, err)
	}
	v12St, err := sources.Stream(ctx, v12Res.Tracks[0].Ref(), "high")
	if err != nil || v12St.URL != "https://v12.example/v12-1/secret-extra-token.mp3" {
		t.Fatalf("unexpected v1.2 stream (Extra token should be preserved): st=%+v err=%v", v12St, err)
	}
	v12Ly, err := sources.Lyrics(ctx, v12Res.Tracks[0].Ref())
	if err != nil || len(v12Ly.Lines) != 1 || v12Ly.Lines[0].Text != "V12Line:v12-1" {
		t.Fatalf("unexpected v1.2 lyrics: ly=%+v err=%v", v12Ly, err)
	}

	// Verify QQ RefSource Account/SignOut/Can/Info contract without network
	qqResolved, err := sources.Of(refmusic.Ref{Source: "qq", ID: "001"})
	if err != nil || qqResolved.Info().ID != "qq" || !qqResolved.Can("playlists") {
		t.Fatalf("unexpected qq RefSource resolution: err=%v src=%v", err, qqResolved)
	}
	if _, err := qqResolved.Account(ctx); !errors.Is(err, refmusic.ErrSignIn) {
		t.Fatalf("expected ErrSignIn when qq anonymous, got %v", err)
	}

	// Disable API v1.2 plugin -> cleanly removed from RefSources without affecting netease or qq
	if err := mgr.Disable("demo.v12.plugin"); err != nil {
		t.Fatalf("Disable demo.v12.plugin: %v", err)
	}
	if _, err := sources.Of(refmusic.Ref{Source: "demo-v12", ID: "v12-1"}); !errors.Is(err, refmusic.ErrNoSource) {
		t.Fatalf("expected ErrNoSource after disabling demo.v12.plugin, got %v", err)
	}
	remaining := sources.All()
	if len(remaining) != 2 || remaining[0].Info().ID != "netease" || remaining[1].Info().ID != "qq" {
		t.Fatalf("expected [netease qq] remaining, got %+v", remaining)
	}
}
