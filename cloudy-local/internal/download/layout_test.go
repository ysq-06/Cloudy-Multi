package download

import (
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/music"
)

// Downloads go in folders of their artist or album, named as asked; what a
// song has not drops out cleanly (#83).
func TestLayoutRelPath(t *testing.T) {
	tr := music.Track{Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}, {Name: "某人"}}, Album: music.Album{Name: "叶惠美"}, No: 3}
	j := filepath.Join
	for _, tc := range []struct {
		l    Layout
		want string
	}{
		{Layout{}, "周杰伦, 某人 - 晴天.flac"},
		{Layout{Folder: "{artist}/{album}"}, j("周杰伦", "叶惠美", "周杰伦, 某人 - 晴天.flac")},
		{Layout{Folder: "{album}", Name: "{track} - {title}"}, j("叶惠美", "03 - 晴天.flac")},
		{Layout{Name: "{title} - {artist}"}, "晴天 - 周杰伦, 某人.flac"},
		{Layout{Folder: `{artist}\{album}`, Name: "{disc}-{track} {title}"}, j("周杰伦", "叶惠美", "03 晴天.flac")},
		{Layout{Folder: "Cloudy"}, j("Cloudy", "周杰伦, 某人 - 晴天.flac")},
	} {
		if got := tc.l.RelPath(tr, "flac"); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.l, got, tc.want)
		}
	}
	odd := music.Track{Name: "A/B: C?", Artists: []music.Artist{{Name: "CON"}}}
	if got := (Layout{Folder: "{artist}/{album}"}).RelPath(odd, "mp3"); got != j("CON_", "未知专辑", "CON - A-B- C.mp3") {
		t.Errorf("odd names: %q", got)
	}
}

func TestLayoutQualityTokenAndTemplateRoundTrip(t *testing.T) {
	tr := music.Track{Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Album: music.Album{Name: "叶惠美"}}
	tmpl := BuildNameTemplate([]string{"{title}", "{artist}", "{quality}"}, " _ ")
	if tmpl != "{title} _ {artist} _ {quality}" {
		t.Fatalf("unexpected template: %q", tmpl)
	}
	order, sep, ok := ParseNameTemplate(tmpl)
	if !ok || sep != " _ " || len(order) != 3 || order[0] != "{title}" || order[2] != "{quality}" {
		t.Fatalf("unexpected parse: ok=%v sep=%q order=%v", ok, sep, order)
	}
	got := (Layout{Name: tmpl}).RelPathWithQuality(tr, "flac", QualityLabel("lossless", ""))
	if got != "晴天 _ 周杰伦 _ FLAC.flac" {
		t.Fatalf("got %q, want %q", got, "晴天 _ 周杰伦 _ FLAC.flac")
	}
	// Empty quality drops out cleanly without dangling separator.
	if got := (Layout{Name: "{artist} - {title} - {quality}"}).RelPathWithQuality(tr, "mp3", ""); got != "周杰伦 - 晴天.mp3" {
		t.Fatalf("empty quality got %q, want %q", got, "周杰伦 - 晴天.mp3")
	}
}
