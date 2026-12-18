package player

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
)

// A song cached by Cloudy 1.5 is "<id>-<level>.<type>" beside its
// "<id>-<level>.json": an upgrade must still find it, or songs the
// listener had offline stop playing.
func TestLegacyCacheFound(t *testing.T) {
	dir := t.TempDir()
	audio := []byte("fLaC0123456789")
	os.WriteFile(filepath.Join(dir, "186016-lossless.json"), []byte(`{"size":14,"type":"flac","level":"lossless","gain":-3.5,"peak":0.9}`), 0o600)
	os.WriteFile(filepath.Join(dir, "186016-lossless.flac"), audio, 0o600)
	c := NewCache(dir, 0)
	d, st, ok := c.lookup("186016", "exhigh")
	if !ok {
		t.Fatal("a song kept at a better level was not found")
	}
	d.Close()
	if st.Level != "lossless" || st.Type != "flac" || st.Size != 14 || st.Gain != -3.5 {
		t.Errorf("stream = %+v", st)
	}
	if _, _, ok := c.lookup("186016", "hires"); ok {
		t.Error("a song kept below the level asked for was found")
	}
	if cacheKey("186016", "lossless") != "186016-lossless" {
		t.Errorf("key = %q", cacheKey("186016", "lossless"))
	}
}

// Loudness is kept by song, by episode for an episode, and by file, its
// size and time, for a file.
func TestLegacyLoudKeys(t *testing.T) {
	if k := loudKey(music.Track{Source: "netease", ID: "186016"}, ""); k != "n186016" {
		t.Errorf("song = %q", k)
	}
	if k := loudKey(music.Track{Source: "netease", ID: "2087654321", EpisodeID: "2534567890"}, ""); k != "p2534567890" {
		t.Errorf("episode = %q", k)
	}
	if k := loudKey(music.Track{Source: music.Local, ID: "-5"}, ""); k != "" {
		t.Errorf("a file without its path = %q", k)
	}
	path := filepath.Join(t.TempDir(), "Song.FLAC")
	os.WriteFile(path, []byte("12345"), 0o600)
	info, _ := os.Stat(path)
	want := "f" + strings.ToLower(filepath.Clean(path)) + "|5|" + strconv.FormatInt(info.ModTime().Unix(), 10)
	if k := loudKey(music.Track{Source: music.Local, ID: "-5", LocalPath: path}, path); k != want {
		t.Errorf("file = %q", k)
	}
}
