package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/player"
	plugin "netease-music-mygo/internal/sourceplugin"
)

const extraPlugin = `{"id":"x","name":"带附加信息的音源","version":"1.0.0","cloudy":{"extensions":{"download":1}}}`

// Each function refuses a call without what the plugin gave with the song.
const extraScript = `
const has = (extra, mid) => { if (extra?.mid !== mid) throw {code: "failed", message: "extra: " + JSON.stringify(extra)}; };
const both = ({trackIds, extras}) => {
  if (trackIds.length !== 3) throw Error("songs: " + trackIds);
  has(extras?.["1"], "m1");
  has(extras?.["2"], "m2");
  if ("3" in extras) throw Error("extra of a song that has none");
};
export const stream = ({extra}) => { has(extra, "m1"); return {url: "https://example.com/1.mp3"}; };
export const lyrics = ({extra}) => { has(extra, "m1"); return {lrc: "[00:01.00]词"}; };
export const like = ({extra}) => has(extra, "m1");
export const addToPlaylist = both;
export const removeFromPlaylist = both;
export const cloudy = {download: {stream: ({extra}) => { has(extra, "m1"); throw {code: "unavailable"}; }}};`

// A song's extra comes back to its plugin with every call about the song:
// plugins.md said so, but only scrobble's did, so a plugin that needs a
// second ID to stream a song had to look it up each time (cloudy-netease#14).
func TestExtraComesBackToThePlugin(t *testing.T) {
	withSources(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(extraPlugin), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(extraScript), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := plugin.Load(dir, t.TempDir(), plugin.Host{Sources: sources})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	song := func(id, extra string) music.Track {
		return music.Track{Source: "x", ID: id, Name: "歌" + id, Duration: 1000, Extra: json.RawMessage(extra)}
	}
	one := song("1", `{"mid":"m1"}`)
	songs := []music.Track{one, song("2", `{"mid":"m2"}`), song("3", "")}
	list := music.Ref{Source: "x", ID: "9"}

	if _, err := sources.Stream(music.WithTracks(context.Background(), one), one.Ref(), ""); err != nil {
		t.Errorf("stream: %v", err)
	}
	if lines, err := player.FetchLyrics(one, sourceLyrics); err != nil || len(lines) == 0 {
		t.Errorf("lyrics: %v, %v", lines, err)
	}
	if err := likeSong(one, true); err != nil {
		t.Errorf("like: %v", err)
	}
	if err := addToPlaylist(list, songs); err != nil {
		t.Errorf("addToPlaylist: %v", err)
	}
	if err := removeFromPlaylist(list, songs); err != nil {
		t.Errorf("removeFromPlaylist: %v", err)
	}
	// It has the extra, and then no copy to save.
	if _, err := download.Fetch(t.Context(), sourceExtensions(one.Ref()).Download, one, "", t.TempDir(), nil); err != music.ErrUnavailable {
		t.Errorf("download: %v", err)
	}
}
