package multi

import (
	"context"
	"testing"

	"netease-music-mygo/internal/legacymusic"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/qq"
)

type fakeQQFullProvider struct {
	fakeProvider
	userPls  []qq.UserPlaylist
	sqStream *music.Stream
	sqErr    error
	sqCalls  int
	renamed  map[int64]string
	deleted  map[int64]bool
	added    map[int64][]music.Track
	removed  map[int64][]music.Track
}

func (f *fakeQQFullProvider) SQStream(context.Context, music.Track) (*music.Stream, error) {
	f.sqCalls++
	if f.sqErr != nil {
		return nil, f.sqErr
	}
	return f.sqStream, nil
}

func (f *fakeQQFullProvider) UserPlaylists(context.Context) ([]qq.UserPlaylist, error) {
	return append([]qq.UserPlaylist(nil), f.userPls...), nil
}

func (f *fakeQQFullProvider) CreatePlaylist(_ context.Context, name string) (qq.UserPlaylist, error) {
	pl := qq.UserPlaylist{DirID: 88, TID: 888888, Name: name}
	f.userPls = append(f.userPls, pl)
	return pl, nil
}

func (f *fakeQQFullProvider) RenamePlaylist(_ context.Context, dirID int64, name string) error {
	if f.renamed == nil {
		f.renamed = map[int64]string{}
	}
	f.renamed[dirID] = name
	return nil
}

func (f *fakeQQFullProvider) DeletePlaylist(_ context.Context, dirID int64) error {
	if f.deleted == nil {
		f.deleted = map[int64]bool{}
	}
	f.deleted[dirID] = true
	return nil
}

func (f *fakeQQFullProvider) AddSongsToPlaylist(_ context.Context, dirID int64, tracks []music.Track) error {
	if f.added == nil {
		f.added = map[int64][]music.Track{}
	}
	f.added[dirID] = append(f.added[dirID], tracks...)
	return nil
}

func (f *fakeQQFullProvider) RemoveSongsFromPlaylist(_ context.Context, dirID int64, tracks []music.Track) error {
	if f.removed == nil {
		f.removed = map[int64][]music.Track{}
	}
	f.removed[dirID] = append(f.removed[dirID], tracks...)
	return nil
}

func TestQQUserPlaylistsAndSQLosslessGrouping(t *testing.T) {
	ne := &fakeProvider{name: "netease", streamErr: music.ErrNoPermission}
	qf := &fakeQQFullProvider{
		fakeProvider: fakeProvider{
			name:          "qq",
			streamURL:     "https://qq.example/m800.mp3",
			servedQuality: music.QualityHigh,
		},
		userPls: []qq.UserPlaylist{
			{DirID: qq.LikedDirID, TID: 2043527385, Name: "我喜欢", Count: 10, IsLiked: true},
			{DirID: 17, TID: 8908191449, Name: "华语", Count: 5},
		},
		sqStream: &music.Stream{URL: "https://qq.example/F000abc.flac", Format: "flac", Quality: music.QualityLossless},
	}
	b := New(ne, qf)

	// 1. QQ user playlists load & CRUD
	pls, err := b.QQUserPlaylists(context.Background())
	if err != nil || len(pls) != 2 {
		t.Fatalf("QQUserPlaylists failed: pls=%+v err=%v", pls, err)
	}
	if pls[0].SpecialType != 5 || b.IsQQEditablePlaylist(pls[0].ID) {
		t.Fatalf("expected liked playlist SpecialType=5 and non-editable, got %+v", pls[0])
	}
	if !b.IsQQEditablePlaylist(pls[1].ID) {
		t.Fatalf("expected user playlist editable: %+v", pls[1])
	}

	created, err := b.CreateQQPlaylist(context.Background(), "测试歌单")
	if err != nil || !b.IsQQEditablePlaylist(created.ID) {
		t.Fatalf("CreateQQPlaylist failed: %+v err=%v", created, err)
	}
	if err := b.RenameQQPlaylist(context.Background(), created.ID, "新名字"); err != nil || qf.renamed[88] != "新名字" {
		t.Fatalf("RenameQQPlaylist failed: err=%v renamed=%+v", err, qf.renamed)
	}

	tr := b.convert(music.Track{Source: "qq", ID: "0039MnYb0qxYhV", Name: "晴天"})
	if err := b.AddTracksToQQPlaylist(context.Background(), created.ID, []ncm.Track{tr}); err != nil || len(qf.added[88]) != 1 {
		t.Fatalf("AddTracksToQQPlaylist failed: err=%v added=%+v", err, qf.added)
	}
	if err := b.RemoveTracksFromQQPlaylist(context.Background(), created.ID, []int64{tr.ID}); err != nil || len(qf.removed[88]) != 1 {
		t.Fatalf("RemoveTracksFromQQPlaylist failed: err=%v removed=%+v", err, qf.removed)
	}
	if err := b.DeleteQQPlaylist(context.Background(), created.ID); err != nil || !qf.deleted[88] || b.IsQQPlaylist(created.ID) {
		t.Fatalf("DeleteQQPlaylist failed: err=%v deleted=%+v", err, qf.deleted)
	}

	// 2. SQ FLAC is grouped into lossless options during multi-tier probing
	opts := b.ProbeAllTrackQualities(context.Background(), tr.ID)
	foundQQSQ := false
	for _, opt := range opts {
		if opt.SourceID == "qq" && opt.Level == "lossless" && opt.Format == "flac" && opt.Available {
			foundQQSQ = true
			break
		}
	}
	if !foundQQSQ {
		t.Fatalf("expected QQ SQ FLAC option under lossless tier, got opts=%+v", opts)
	}

	// 3. Pinning QQ lossless streams via SQStream (even after cache cleared)
	b.clearProbeCache(tr.ID)
	b.PinTrackSource(tr.ID, "qq", "lossless")
	st, err := b.Stream(context.Background(), tr.ID, "lossless")
	if err != nil || st == nil || st.Type != "flac" || st.Level != "lossless" || st.URL != "https://qq.example/F000abc.flac" {
		t.Fatalf("expected pinned QQ lossless to resolve SQ FLAC, got st=%+v err=%v", st, err)
	}
}
