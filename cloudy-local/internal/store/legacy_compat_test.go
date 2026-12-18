package store

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/store/legacy"
)

// The old adapter wrote both the rollback bytes and the decoded tracks.
// Keep paths and empty aliases even though Track's JSON normally omits them.
type trackSnapshot struct {
	music.Track
	Path    string
	Aliases []string `json:"aliases"`
}

func (s trackSnapshot) track() music.Track {
	s.Track.LocalPath, s.Track.Aliases = s.Path, s.Aliases
	return s.Track
}

type legacyExpectation struct {
	Bytes       string
	Track       trackSnapshot
	Plain, File *trackSnapshot
}

func legacyGolden(t *testing.T) map[string]legacyExpectation {
	t.Helper()
	return read[map[string]legacyExpectation](t, filepath.Join("testdata", "legacy.golden"))
}

// The offline decoder matches the old source adapter for every fixture track.
func TestLegacyTrackCompatibility(t *testing.T) {
	golden := legacyGolden(t)
	err := fs.WalkDir(os.DirFS(fixtures), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(name) != ".json" {
			return err
		}
		t.Run(name, func(t *testing.T) {
			v := jsonValue(t, readBytes(t, filepath.Join(fixtures, name)))
			adaptFixtureTracks(t, v, func(raw []byte, standalone legacy.Track) {
				want, ok := golden[string(raw)]
				if !ok {
					t.Fatalf("missing golden for %s", raw)
				}
				equal(t, standalone.Music(), want.Track.track())
				checkSavedBytes(t, standalone.Music(), want.Bytes)
			})
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Rollback files must contain exactly the bytes the old writer produced.
func TestLegacySavedBytes(t *testing.T) {
	file := music.Track{Source: music.Local, ID: "file", Name: "Mix", LocalPath: "Mix.flac", Album: music.Album{TagArtist: "Guest", Explicit: true}}
	ref := music.Ref{Source: music.NetEase, ID: "9007199254740993"}
	golden := legacyGolden(t)
	tagged := golden["tag"].Track.track()
	if !reflect.DeepEqual(legacy.Tagged(file, ref), tagged) {
		t.Fatal("file tag changed")
	}
	for name, tr := range map[string]music.Track{
		"song":    {Source: music.NetEase, ID: "42", Name: "A & B"},
		"rights":  {Source: music.NetEase, ID: "7", Artists: []music.Artist{{ID: "3", Name: "A"}}, Album: music.Album{ID: "55", ImageURL: "cover"}, Explicit: true, No: 2, Disc: 3, Aliases: []string{}, Reason: "daily", CoverOf: &ref, Extra: json.RawMessage(`{"fee":1,"mark":8,"albumMark":9,"privilege":{"id":7,"st":-1,"pl":0,"cs":false}}`)},
		"episode": {Source: music.NetEase, ID: "9", EpisodeID: "123", ShowID: "456", Description: "show", Duration: 1234},
		"file":    file, "tagged": tagged,
	} {
		t.Run(name, func(t *testing.T) {
			want := golden[name]
			got := checkSavedBytes(t, tr, want.Bytes)
			var saved legacy.Saved
			if err := json.Unmarshal(got, &saved); err != nil {
				t.Fatal(err)
			}
			equal(t, saved.Track, want.Track.track())
			equal(t, legacy.Plain(tr), want.Plain.track())
			equal(t, legacy.FromFile(tr, "copy.flac"), want.File.track())
		})
	}
}

func checkSavedBytes(t *testing.T, tr music.Track, want string) []byte {
	t.Helper()
	got, err := json.Marshal(legacy.Saved{Track: tr})
	if err != nil || !bytes.Equal(got, []byte(want)) {
		t.Fatalf("got %s (%v), want %s", got, err, want)
	}
	return got
}
