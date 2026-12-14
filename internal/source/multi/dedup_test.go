package multi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

// Song identity tolerates credit formatting but preserves distinct recordings.
func TestSameSongAcrossSources(t *testing.T) {
	a := ncm.Track{ID: 1, Name: "My　Song", Artists: []ncm.Artist{{Name: "A / B"}}, Album: ncm.Album{Name: "Record"}, Duration: 120000}
	b := ncm.Track{ID: -2, Name: " my song · QQ", Artists: []ncm.Artist{{Name: "b、a"}}, Album: ncm.Album{Name: "record · QQ"}, Duration: 123000}
	if !SameSongAcrossSources(a, b) || CanonicalSongKey(a) != CanonicalSongKey(b) {
		t.Fatal("source suffix or reordered credits prevented match")
	}
	for _, tag := range []string{"Live", "Remix", "DJ", "伴奏", "纯音乐", "Instrumental", "Ver.", "Acoustic"} {
		variant := b
		variant.Name = "My Song (" + tag + ")"
		if SameSongAcrossSources(a, variant) || CanonicalSongKey(a) == CanonicalSongKey(variant) {
			t.Errorf("merged %s", tag)
		}
	}
	b.Artists[0].Name = "C"
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged different artists")
	}
	b.Artists[0].Name = "B"
	b.Album.Name = "Other"
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged different albums")
	}
	b.Album.Name = "QQ"
	if !SameSongAcrossSources(a, b) {
		t.Fatal("missing album with close duration")
	}
	b.Duration++
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged beyond 3s tolerance")
	}
	a.Album.Name = ""
	if !SameSongAcrossSources(a, b) {
		t.Fatal("both albums missing")
	}
	b.ID = 2
	if SameSongAcrossSources(a, b) {
		t.Fatal("merged same provider")
	}
}

// A merged search result can use either official stream and LX without searching again.
func TestMergedSearchAndQuality(t *testing.T) {
	tr := music.Track{Source: "netease", ID: "42", Name: "Song", Artists: []string{"A"}, Album: "Record"}
	ne := &fakeProvider{name: "netease", tracks: []music.Track{tr}, streamURL: "https://example/ne", servedQuality: music.QualityStandard}
	tr.Source, tr.ID = "qq", "mid"
	qq := &fakeProvider{name: "qq", tracks: []music.Track{tr}, streamURL: "https://example/qq", servedQuality: music.QualityHigh}
	b := New(ne, qq)
	search := func(want int) ncm.Track {
		t.Helper()
		r, err := b.SearchPage("Song", ncm.SearchSongs, 10, 0)
		if err != nil || len(r.Songs) != want || r.Total != want {
			t.Fatalf("search: %+v, %v", r, err)
		}
		return r.Songs[0]
	}
	search(2)
	b.SetMergeDuplicates(true)
	song := search(1)
	if song.ID != 42 {
		t.Fatal(song)
	}
	ne.tracks, qq.tracks = nil, nil
	ctx := context.Background()
	peer, ok := b.FindAlternative(ctx, song)
	if !ok || peer.ID != synth("qq", "mid") {
		t.Fatal(peer)
	}
	if back, ok := b.FindAlternative(ctx, peer); !ok || back.ID != song.ID {
		t.Fatal(back)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":"https://example/lx.flac"}`)
	}))
	defer srv.Close()
	b.SetSourcePolicy(func() SourcePolicy {
		return SourcePolicy{LXEnabled: true, LXSources: []lx.Entry{{ID: "lx-a", Enabled: true, BaseURL: srv.URL, Platforms: []string{"netease"}}}}
	})
	for _, id := range []int64{song.ID, peer.ID} {
		opts := b.ProbeTrackQualities(ctx, id, "lossless")
		if len(opts) != 3 || opts[0].SourceID != "lx-a" || opts[1].SourceID != "qq" || opts[2].SourceID != "netease" {
			t.Fatalf("qualities: %+v", opts)
		}
	}
	b.PinTrackSource(song.ID, "qq", "exhigh")
	if st, err := b.Stream(ctx, song.ID, "exhigh"); err != nil || st.URL != qq.streamURL {
		t.Fatalf("pinned: %+v %v", st, err)
	}
	if ne.calls != 2 || qq.calls != 2 {
		t.Fatalf("repeated searches: %d %d", ne.calls, qq.calls)
	}
	b.SetMergeDuplicates(false)
	if _, ok := b.MergedPeerFor(42, "qq"); ok {
		t.Fatal("stale peer")
	}
}
