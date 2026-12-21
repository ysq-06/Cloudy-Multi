package plugin

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

func v12Plugin(t *testing.T, host *HostBridge, script string, perms ...string) (*Manager, *Runtime) {
	t.Helper()
	m := Manifest{SchemaVersion: 1, APIVersion: "1.2", ID: "sample", Name: "Sample", Version: "1.0.0", Main: "index.js", Permissions: perms}
	dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{m.Main: script})
	mgr := NewManager(ManagerConfig{Host: host, DataDir: t.TempDir()})
	t.Cleanup(mgr.UnloadAll)
	if err := mgr.LoadDir(dir); err != nil {
		t.Fatal(err)
	}
	return mgr, mgr.plugins[m.ID].rt
}

func v12Call(t *testing.T, rt *Runtime, name string, args ...any) any {
	t.Helper()
	v, err := rt.CallExport(context.Background(), name, args...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// All released API versions still load while unknown versions are rejected.
func TestV12Compatibility(t *testing.T) {
	m := Manifest{SchemaVersion: 1, ID: "sample", Name: "Sample", Version: "1.0.0", Main: "index.js"}
	for _, v := range []string{"1.0", "1.1", "1.2", "1.3"} {
		m.APIVersion = v
		if err := ValidateManifest(m); err != nil {
			t.Fatal(err)
		}
	}
	m.APIVersion = "1.4"
	if ValidateManifest(m) == nil {
		t.Fatal("accepted an unknown version")
	}
}

// Key snapshots are sorted, isolated and persisted independently across stores.
func TestV12Stores(t *testing.T) {
	m, rt := v12Plugin(t, nil, `
exports.fill = () => {
  if (cloudy.secrets.keys().length !== 0) throw new Error('expected empty secrets');
  for (const k of ['z','a']) { cloudy.storage.set(k,1); cloudy.secrets.set(k,'private'); }
  cloudy.storage.keys()[0] = 'changed';
  cloudy.secrets.keys()[0] = 'changed';
  return [cloudy.storage.keys(),cloudy.secrets.keys()].join('|');
};
exports.clear = () => { cloudy.storage.clear(); cloudy.storage.clear(); return cloudy.storage.keys().length; };
`, PermStorageLocal, PermSecretsLocal)
	if got := v12Call(t, rt, "fill"); got != "a,z|a,z" {
		t.Fatal(got)
	}
	if !slices.Equal(newStorage(m.cfg.DataDir, "sample").Keys(), []string{"a", "z"}) {
		t.Fatal("missing persisted keys")
	}
	if v12Call(t, rt, "clear") != int64(0) || len(newStorage(m.cfg.DataDir, "sample").Keys()) != 0 {
		t.Fatal("clear did not persist")
	}
	if !slices.Equal(newSecretStore(m.cfg.DataDir, "sample").Keys(), []string{"a", "z"}) {
		t.Fatal("lost secret names")
	}
}

// Every protected method checks its own permission before checking host availability.
func TestV12Permissions(t *testing.T) {
	_, rt := v12Plugin(t, nil, `exports.invoke = (group,method) => cloudy[group][method](); exports.info = () => cloudy.app.getInfo();`)
	for perm, methods := range map[string]string{
		"player:read":    "player getQueue getVolume getPlayMode getLyrics onQueueChange",
		"player:control": "player play pause togglePlay next prev seek setVolume setShuffle cycleRepeat jumpTo playTracks addToQueue",
		"library:read":   "library getPlaylists getLocalPlaylists getLocalPlaylistTracks getRecentTracks isLiked",
		"library:write":  "library createLocalPlaylist addToLocalPlaylist removeFromLocalPlaylist deleteLocalPlaylist",
		"ui:notify":      "ui toast", "ui:navigate": "ui getRoute navigate setNowPlaying", "ui:commands": "ui registerCommand registerTrackAction",
		"catalog:read": "catalog search getSources resolveTrack", "settings:read": "settings getSnapshot",
		"storage:local": "storage keys clear", "secrets:local": "secrets keys",
	} {
		parts := strings.Fields(methods)
		for _, method := range parts[1:] {
			_, err := rt.CallExport(context.Background(), "invoke", parts[0], method)
			if err == nil || !strings.Contains(err.Error(), perm) {
				t.Errorf("%s: expected %s, got %v", method, perm, err)
			}
		}
	}
	info := v12Call(t, rt, "info").(map[string]any)
	if info["platform"] != runtime.GOOS || info["arch"] != runtime.GOARCH || info["apiVersion"] != CurrentAPIVersion {
		t.Fatal(info)
	}
}

// Missing adapters and missing functions return the unsupported sentinel, and host errors reach JS.
func TestV12HostErrors(t *testing.T) {
	for _, host := range []*HostBridge{nil, {}, {PlayerControl: &HostPlayerControl{}}} {
		_, rt := v12Plugin(t, host, `exports.run = () => cloudy.player.play()`, PermPlayerControl)
		if _, err := rt.CallExport(context.Background(), "run"); !errors.Is(err, music.ErrNotSupported) {
			t.Fatal(err)
		}
	}
	_, rt := v12Plugin(t, &HostBridge{PlayerControl: &HostPlayerControl{Play: func() error { return errors.New("offline") }}}, `exports.run = () => cloudy.player.play()`, PermPlayerControl)
	if _, err := rt.CallExport(context.Background(), "run"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatal(err)
	}
}

// Player methods exchange track snapshots and queue listeners stop after disposal or reset.
func TestV12Player(t *testing.T) {
	var calls []string
	record := func(name string) func() error { return func() error { calls = append(calls, name); return nil } }
	items := []HostTrack{{ID: 3, SourceTrackID: "abc", Artists: []string{"A"}, Extra: map[string]string{"key": "original"}}}
	p := &HostPlayerControl{
		Play: record("play"), Pause: record("pause"), TogglePlay: record("toggle"), Next: record("next"), Prev: record("prev"), CycleRepeat: record("repeat"),
		Queue: func() ([]HostTrack, int) { return items, 0 }, Volume: func() float64 { return .3 }, PlayMode: func() string { return "loop" },
		CurrentLyrics: func() []HostLyricLine { return []HostLyricLine{{AtMs: 42, Text: "line"}} },
		Seek: func(ms int64) error {
			if ms != 90 {
				t.Error(ms)
			}
			return record("seek")()
		},
		SetVolume: func(v float64) error {
			if v != .5 {
				t.Error(v)
			}
			return record("volume")()
		},
		SetShuffle: func(on bool) error {
			if !on {
				t.Error(on)
			}
			return record("shuffle")()
		},
		JumpTo: func(i int) error {
			if i != 2 {
				t.Error(i)
			}
			return record("jump")()
		},
		PlayTracks: func(tracks []HostTrack, i int) error {
			if len(tracks) != 1 || tracks[0].SourceTrackID != "abc" || i != 0 {
				t.Error(tracks, i)
			}
			return record("tracks")()
		},
		AddToQueue: func(tracks []HostTrack) (int, error) { return len(tracks), nil },
	}
	m, rt := v12Plugin(t, &HostBridge{PlayerControl: p}, `
const p = cloudy.player; let seen = [];
const d = p.onQueueChange(n => seen.push(n));
p.onQueueChange(n => seen.push(n*10));
exports.seen = () => seen.join(','); exports.dispose = () => d.dispose();
exports.run = () => {
  const q = p.getQueue(); q.items[0].extra.key = 'changed';
  p.play(); p.pause(); p.togglePlay(); p.next(); p.prev(); p.cycleRepeat();
  p.seek(90); p.setVolume(.5); p.setShuffle(true); p.jumpTo(2); p.playTracks(q.items);
  return p.getState().trackId === 3 && p.getCurrentTrack().title === 'Song' && q.index === 0 &&
    p.getVolume() === .3 && p.getPlayMode() === 'loop' && p.getLyrics()[0].atMs === 42 && p.addToQueue(q.items) === 1;
};`, PermPlayerRead, PermPlayerControl)
	m.UpdatePlayerSnapshot(PlayerSnapshot{TrackID: 3, Title: "Song"})
	if v12Call(t, rt, "run") != true || items[0].Extra["key"] != "original" || strings.Join(calls, ",") != "play,pause,toggle,next,prev,repeat,seek,volume,shuffle,jump,tracks" {
		t.Fatal(calls, items)
	}
	m.NotifyQueueChanged(2)
	v12Call(t, rt, "dispose")
	m.NotifyQueueChanged(3)
	if got := v12Call(t, rt, "seen"); got != "2,20,30" {
		t.Fatal(got)
	}
	rt.ClearHandlers()
	m.NotifyQueueChanged(4)
	if got := v12Call(t, rt, "seen"); got != "2,20,30" {
		t.Fatal(got)
	}
}

// A plugin can create, edit, inspect and remove a local playlist.
func TestV12Library(t *testing.T) {
	var pl HostPlaylist
	var list []HostTrack
	deleted := false
	lib := &HostLibrary{
		Playlists:      func() []HostPlaylist { return []HostPlaylist{{SourceID: "remote"}} },
		LocalPlaylists: func() []HostPlaylist { return []HostPlaylist{pl} },
		LocalPlaylistTracks: func(id int64) []HostTrack {
			if id != 7 {
				t.Error(id)
			}
			return list
		},
		RecentTracks: func(limit int) []HostTrack {
			if limit != 1 {
				t.Error(limit)
			}
			return []HostTrack{{ID: 5, DurationMs: 30}}
		},
		IsLiked: func(id int64) bool { return id == 5 },
		CreateLocalPlaylist: func(name string) (HostPlaylist, error) {
			pl = HostPlaylist{ID: 7, Name: name, Local: true}
			return pl, nil
		},
		AddTracksToLocalPlaylist: func(id int64, tracks []HostTrack) (int, error) {
			if id != 7 {
				t.Error(id)
			}
			list = tracks
			return len(list), nil
		},
		RemoveTracksFromLocalPlaylist: func(id int64, ids []int64) (int, error) {
			if id != 7 || !slices.Equal(ids, []int64{5}) {
				t.Error(id, ids)
			}
			list = nil
			return 1, nil
		},
		DeleteLocalPlaylist: func(id int64) error { deleted = id == 7; return nil },
	}
	_, rt := v12Plugin(t, &HostBridge{Library: lib}, `
exports.run = () => {
  const l = cloudy.library, p = l.createLocalPlaylist('mix'), tracks = l.getRecentTracks(1);
  const ok = p.local && l.getLocalPlaylists()[0].name === 'mix' && l.getPlaylists()[0].sourceId === 'remote' &&
    l.isLiked(tracks[0].id) && l.addToLocalPlaylist(p.id,tracks) === 1 && l.getLocalPlaylistTracks(p.id)[0].durationMs === 30 &&
    l.removeFromLocalPlaylist(p.id,[5]) === 1 && l.getLocalPlaylistTracks(p.id).length === 0;
  l.deleteLocalPlaylist(p.id); return ok;
};`, PermLibraryRead, PermLibraryWrite)
	if v12Call(t, rt, "run") != true || !deleted {
		t.Fatal("playlist round trip failed")
	}
}

// A blocked search leaves the VM available for unrelated calls and settles its promise on return.
func TestV12Catalog(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	cat := &HostCatalog{
		Sources:      func() []HostSourceInfo { return []HostSourceInfo{{Type: "lx", Active: true}} },
		ResolveTrack: func(id int64) (HostTrack, bool) { return HostTrack{Name: "found"}, id == 1 },
		Search: func(ctx context.Context, q, s, k string, l, o int) ([]HostTrack, int, error) {
			if q == "fail" {
				return nil, 0, errors.New("offline")
			}
			if q != "x" || s != "src" || k != "artist" || l != 5 || o != 2 {
				t.Error(q, s, k, l, o)
			}
			close(started)
			select {
			case <-release:
				return []HostTrack{{SourceTrackID: "a"}}, 10, nil
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			}
		},
	}
	_, rt := v12Plugin(t, &HostBridge{Catalog: cat}, `
const c = cloudy.catalog;
exports.run = async () => {
  const p = c.search({query:'x',source:'src',kind:'artist',limit:5,offset:2});
  const page = await p; return p instanceof Promise && page.items[0].sourceTrackId === 'a' && page.total === 10;
};
exports.check = () => c.getSources()[0].active && c.resolveTrack(1).name === 'found' && c.resolveTrack(0) === null;
exports.fail = () => c.search({query:'fail'});`, PermCatalogRead)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan callResult, 1)
	go func() { v, err := rt.CallExport(ctx, "run"); done <- callResult{v, err} }()
	select {
	case <-started:
	case res := <-done:
		t.Fatalf("unexpected return: %+v", res)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if v, err := rt.CallExport(ctx, "check"); err != nil || v != true {
		t.Fatal(v, err)
	}
	close(release)
	if res := <-done; res.err != nil || res.val != true {
		t.Fatal(res)
	}
	if _, err := rt.CallExport(ctx, "fail"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatal(err)
	}
}

// Commands and actions run on the VM, survive stale disposals and disappear on teardown.
func TestV12UI(t *testing.T) {
	var msg string
	var route HostRoute
	var open bool
	h := &HostBridge{UI: &HostUI{
		Toast: func(s string) { msg = s }, GetRoute: func() HostRoute { return route },
		Navigate: func(r HostRoute) error { route = r; return nil }, SetNowPlaying: func(b bool) error { open = b; return nil },
	}, Settings: &HostSettings{Snapshot: func() HostSettingsSnapshot { return HostSettingsSnapshot{QQQuality: "high", Dark: true} }}, AppInfo: &HostAppInfo{Name: "Test", Locale: "en"}}
	m, _ := v12Plugin(t, h, `
exports.onEnable = () => {
  const u = cloudy.ui;
  const old = u.registerCommand({id:'go',title:'old'},()=>{});
  u.registerCommand({id:'go',title:'Go',description:'Show'},async () => {
    await Promise.resolve(); u.navigate({page:'artist',id:4}); u.setNowPlaying(true);
    const s = cloudy.settings.getSnapshot(), a = cloudy.app.getInfo();
    u.toast([s.dark,s.qqQuality,a.name,a.locale,u.getRoute().page].join(','));
  });
  old.dispose(); old.dispose();
  u.registerTrackAction({id:'show',label:'Show'},t=>u.toast(t.name+':'+t.sourceTrackId));
};`, PermUINotify, PermUINavigate, PermUICommands, PermSettingsRead)
	ctx := context.Background()
	cmds, actions := m.Commands(), m.TrackActions()
	if len(cmds) != 1 || cmds[0].FullID != "sample:go" || cmds[0].Description != "Show" || len(actions) != 1 || actions[0].Label != "Show" {
		t.Fatal("invalid registrations")
	}
	if err := m.RunCommand(ctx, "sample:go"); err != nil || msg != "true,high,Test,en,artist" || route.ID != 4 || !open {
		t.Fatal(err, msg, route, open)
	}
	if err := m.RunTrackAction(ctx, "sample:show", HostTrack{Name: "Song", SourceTrackID: "x"}); err != nil || msg != "Song:x" {
		t.Fatal(err, msg)
	}
	if err := m.Disable("sample"); err != nil {
		t.Fatal(err)
	}
	if len(m.Commands())+len(m.TrackActions()) != 0 || m.RunCommand(ctx, "sample:go") == nil || m.RunTrackAction(ctx, "sample:show", HostTrack{}) == nil {
		t.Fatal("disabled registration still active")
	}
	if err := m.Enable("sample"); err != nil {
		t.Fatal(err)
	}
	m.UnloadAll()
	if len(m.Commands())+len(m.TrackActions()) != 0 {
		t.Fatal("unloaded registration still active")
	}
}

// Optional source hooks preserve argument order, pagination and unsupported-method errors.
func TestV12SourceHooks(t *testing.T) {
	m := Manifest{ID: "source", Main: "index.js", APIVersion: "1.2", Permissions: []string{PermSourceRegister}, Contributes: Contributions{Sources: []SourceContribution{{ID: "demo"}, {ID: "empty"}}}}
	dir := writePluginFiles(t, t.TempDir(), m.ID, m, map[string]string{m.Main: `
cloudy.sources.register({id:'demo'},{
  getDailySongs: async () => [{id:'d',name:'Daily',durationMs:42}],
  getArtistSongs: (id,l,o) => ({items:[{id:id+l+o,name:'Artist'}]}),
  getAlbumTracks: id => [{id:id,name:'Album'}],
  getComments: (t,o,l) => ({items:[{id:'a',content:t.source+t.id+o+l}],total:45})
});
cloudy.sources.register({id:'empty'},{});`})
	providers := map[music.Source]*PluginMusicProvider{}
	rt, err := NewRuntime(RuntimeOptions{Manifest: m, Dir: dir, RegisterSrc: func(p music.Provider) Disposable { providers[p.Name()] = p.(*PluginMusicProvider); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ctx := context.Background()
	p := providers["demo"]
	tracks, err := p.DailySongs(ctx)
	if err != nil || len(tracks) != 1 || tracks[0].Duration != 42*time.Millisecond {
		t.Fatal(tracks, err)
	}
	comments, total, err := p.Comments(ctx, tracks[0], 2, 5)
	if err != nil || total != 45 || len(comments) != 1 || comments[0].Content != "demod25" {
		t.Fatal(comments, total, err)
	}
	if a, err := p.ArtistSongs(ctx, "a", 4, 3); err != nil || len(a) != 1 || a[0].ID != "a43" {
		t.Fatal(a, err)
	}
	if a, err := p.AlbumTracks(ctx, "b"); err != nil || len(a) != 1 || a[0].ID != "b" {
		t.Fatal(a, err)
	}
	p = providers["empty"]
	_, e1 := p.DailySongs(ctx)
	_, e2 := p.ArtistSongs(ctx, "", 1, 0)
	_, e3 := p.AlbumTracks(ctx, "")
	_, _, e4 := p.Comments(ctx, music.Track{}, 0, 1)
	for _, e := range []error{e1, e2, e3, e4} {
		if !errors.Is(e, music.ErrNotSupported) {
			t.Fatal(e)
		}
	}
}
