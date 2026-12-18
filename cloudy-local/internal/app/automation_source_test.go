package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/testmusic"
)

// demoSource is a source for automation's tests, which can do what caps
// say, with the songs of Tracks and the playlists of lists.
type demoSource struct {
	testmusic.Source
	caps  []string
	ext   music.Ext
	lists map[string]*music.Playlist
	own   []music.Playlist
	// found is what Search answers, whatever was asked.
	found *music.SearchResult
	// details, if set, answers Details in place of Tracks.
	details func(ids []string) []music.Track
}

func newDemoSource(id string, caps ...string) *demoSource {
	s := &demoSource{caps: caps, lists: map[string]*music.Playlist{}}
	s.ID, s.Tracks = id, map[string]music.Track{}
	s.ext.Library = demoLibrary{s: s}
	return s
}

func (s *demoSource) Can(what string) bool { return slices.Contains(s.caps, what) }
func (s *demoSource) Ext() *music.Ext      { return &s.ext }
func (s *demoSource) Search(context.Context, string, music.SearchKind, int, int) (*music.SearchResult, error) {
	if s.found == nil {
		return &music.SearchResult{}, nil
	}
	res := *s.found
	res.Tracks = slices.Clone(res.Tracks)
	return &res, nil
}
func (s *demoSource) Playlist(_ context.Context, id string) (*music.Playlist, error) {
	pl, ok := s.lists[id]
	if !ok {
		return nil, music.ErrUnavailable
	}
	out := *pl
	out.Tracks = slices.Clone(pl.Tracks)
	return &out, nil
}
func (s *demoSource) Playlists(context.Context) ([]music.Playlist, error) { return s.own, nil }

type demoLibrary struct {
	music.Library
	s *demoSource
}

func (l demoLibrary) Details(_ context.Context, ids []string) ([]music.Track, error) {
	if l.s.details != nil {
		return l.s.details(ids), nil
	}
	var out []music.Track
	for _, id := range ids {
		if t, ok := l.s.Tracks[id]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

type (
	demoSocial   struct{ music.Social }
	demoTogether struct{ music.Together }
)

// withSources has the app's sources be srcs alone, for the test.
func withSources(t *testing.T, srcs ...music.Source) {
	old := sources
	sources = &music.Sources{}
	for _, src := range srcs {
		sources.Set(src)
	}
	t.Cleanup(func() { sources = old })
}

// runAutomation carries req out as the socket would, but on the test's
// goroutine: fetching first, for the commands that fetch.
func runAutomation(a *app, req automationRequest) (automationFetched, error) {
	switch req.Action {
	case "play_files", "search", "play_song", "play_playlist":
		f, err := a.automationFetch(req)
		if err == nil {
			err = a.automationPlay(req, f)
		}
		return f, err
	}
	return automationFetched{}, a.automationAction(req)
}

// automationSnapshot is what a refused request must leave as it was.
func automationSnapshot(a *app) string {
	s := a.automationState()
	b, _ := json.Marshal([]any{s.Page, s.PageRef, s.PageSource, s.Search, s.Track, s.Queue, s.QueueCount, s.PlayMode, s.Liked, s.SongRecognition, s.Together})
	return string(b)
}

const hugeID = "9007199254740993" // past what a float64 keeps

// hello lists each source with what it can do, sorted, every command
// with the sources it works with where only some do, and leaves out a
// command none can do; a source gone is offered no more, and refused.
func TestAutomationCatalog(t *testing.T) {
	demo := newDemoSource("demo", "stream", "search", "playlist", "album", "like")
	echo := newDemoSource("echo", "search", "stream")
	echo.ext.Library = nil // it streams, but can't look a song up by its ID
	withSources(t, echo, demo)
	actions, pages, srcs := automationCatalog()
	byID := map[string]automationSourceInfo{}
	var ids []string
	for _, s := range srcs {
		byID[s.ID] = s
		ids = append(ids, s.ID)
	}
	if !slices.Equal(ids, []string{"demo", "echo", music.Local}) {
		t.Fatalf("sources %v", ids)
	}
	check := func(id string, caps []string, ext map[string]int, pages []string) {
		t.Helper()
		s := byID[id]
		if !slices.Equal(s.Capabilities, caps) || !maps.Equal(s.Extensions, ext) || !slices.Equal(s.Pages, pages) {
			t.Errorf("%s: %+v", id, s)
		}
	}
	check("demo", []string{"album", "like", "playlist", "search", "stream"}, map[string]int{music.ExtLibrary: 1}, []string{"playlist", "search", "album"})
	check("echo", []string{"search", "stream"}, map[string]int{}, []string{"search"})
	check(music.Local, []string{}, map[string]int{}, []string{"recent"})
	if b, _ := json.Marshal(byID[music.Local]); string(b) != `{"id":"local","name":"本地","capabilities":[],"extensions":{},"pages":["recent"]}` {
		t.Errorf("local as hello lists it: %s", b)
	}
	if want := []string{"home", "playlist", "search", "album", "downloads", "recent", "local", "week"}; !slices.Equal(pages, want) {
		t.Errorf("pages %v, want %v", pages, want)
	}
	offered := map[string][]string{}
	var names []string
	for _, act := range actions {
		offered[act.Name] = act.Sources
		names = append(names, act.Name)
	}
	for name, want := range map[string][]string{
		"navigate": nil, "pause": nil, "play_files": nil,
		"search": {"demo", "echo"}, "play_song": {"demo"}, "play_playlist": {"demo"},
	} {
		if got, ok := offered[name]; !ok || !slices.Equal(got, want) {
			t.Errorf("%s offered with %v (%t), want %v", name, got, ok, want)
		}
	}
	// demo likes, but the app keeps hearts of the account's songs alone.
	for _, hidden := range []string{"set_liked", "open_song_recognition", "close_song_recognition", "together_open", "together_create", "together_join", "together_leave"} {
		if _, ok := offered[hidden]; ok {
			t.Errorf("%s offered, though no source can", hidden)
		}
	}
	// In the order they are declared in.
	if !slices.IsSortedFunc(names, func(x, y string) int {
		return slices.IndexFunc(automationActions, func(a automationActionInfo) bool { return a.Name == x }) -
			slices.IndexFunc(automationActions, func(a automationActionInfo) bool { return a.Name == y })
	}) {
		t.Errorf("commands out of order: %v", names)
	}

	sources.Remove("demo")
	actions, _, _ = automationCatalog()
	for _, act := range actions {
		if slices.Contains(act.Sources, "demo") || act.Name == "play_song" {
			t.Errorf("%s still offered with %v", act.Name, act.Sources)
		}
	}
	if _, err := automationTarget("demo", "search"); err == nil || !strings.HasPrefix(err.Error(), "no_source:") {
		t.Fatalf("a source gone: %v", err)
	}
	if _, err := automationTarget(music.Local, "search"); err == nil || !strings.HasPrefix(err.Error(), "unsupported:") {
		t.Fatalf("a source that can't: %v", err)
	}
}

// Two sources have songs of the same IDs: each plays its own, by its ID as
// it is, and app_state names it so.
func TestAutomationPlaysBySource(t *testing.T) {
	demo, echo := newDemoSource("demo", "stream"), newDemoSource("echo", "stream")
	ids := []string{hugeID, "0007", "a:b/c?d#e%f 曲"}
	for _, src := range []*demoSource{demo, echo} {
		for _, id := range ids {
			tr := testmusic.TrackFrom(src.ID, id)
			tr.Name = src.ID + " " + id
			src.Tracks[id] = tr
		}
	}
	withSources(t, demo, echo)
	a := newTestApp()
	for _, id := range ids {
		for _, src := range []string{"echo", "demo"} {
			if _, err := runAutomation(a, automationRequest{Action: "play_song", Source: src, ID: id}); err != nil {
				t.Fatal(err)
			}
			cur := a.pl.Current()
			s := a.automationState()
			if cur == nil || cur.Ref() != (music.Ref{Source: src, ID: id}) || cur.Name != src+" "+id || s.Track.Source != src || s.Track.ID != id {
				t.Fatalf("play_song %s %q played %+v, app_state %+v", src, id, cur, s.Track)
			}
		}
	}
	if _, err := runAutomation(a, automationRequest{Action: "play_song", Source: "echo", ID: hugeID}); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(a.automationState().Track); !strings.Contains(string(b), `"source":"echo","id":"9007199254740993"`) {
		t.Fatalf("app_state track %s", b)
	}
}

// A refused request names why, by its code, and leaves the page, the
// queue and the player as they were: no source taken in place of the one
// asked, no song in place of the one asked.
func TestAutomationRefusals(t *testing.T) {
	demo := newDemoSource("demo", "stream", "search", "playlist")
	demo.Tracks["0007"] = testmusic.TrackFrom("demo", "0007")
	echo := newDemoSource("echo", "stream")
	// echo answers for 0007 with its number, as another song.
	echo.details = func([]string) []music.Track { return []music.Track{testmusic.TrackFrom("echo", "7")} }
	withSources(t, demo, echo)
	a := newTestApp()
	a.pl.Cue([]music.Track{testmusic.TrackFrom("demo", "q1"), testmusic.TrackFrom("demo", "q2")})
	a.route = route{page: pageAlbum, ref: music.Ref{Source: "demo", ID: "al1"}}
	before := automationSnapshot(a)
	for _, c := range []struct {
		req  automationRequest
		code string
	}{
		{automationRequest{Action: "play_song", ID: hugeID}, "invalid_ref:"},
		{automationRequest{Action: "play_song", Source: "Demo!", ID: hugeID}, "invalid_ref:"},
		{automationRequest{Action: "play_song", Source: "missing-h8", ID: hugeID}, "no_source:"},
		{automationRequest{Action: "play_song", Source: music.Local, ID: hugeID}, "unsupported:"},
		{automationRequest{Action: "play_song", Source: "demo"}, "invalid_ref:"},
		{automationRequest{Action: "play_song", Source: "demo", ID: "7"}, "not_found:"},
		{automationRequest{Action: "play_song", Source: "echo", ID: "0007"}, "not_found:"},
		{automationRequest{Action: "search", Source: music.Local, Query: "x"}, "unsupported:"},
		{automationRequest{Action: "search", Source: "echo", Query: "x"}, "unsupported:"},
		{automationRequest{Action: "search", Source: "demo", Query: " "}, "invalid_args:"},
		{automationRequest{Action: "play_playlist", Source: "demo", ID: "1", Query: "x"}, "invalid_args:"},
		{automationRequest{Action: "play_playlist", Source: "demo"}, "invalid_ref:"},
		{automationRequest{Action: "play_playlist", Source: "echo", ID: "1"}, "unsupported:"},
		{automationRequest{Action: "set_liked", Source: "demo", ID: "q1", Enabled: new(true)}, "unsupported:"},
		{automationRequest{Action: "navigate", Page: "playlist", Source: "demo"}, "invalid_ref:"},
		{automationRequest{Action: "navigate", Page: "playlist", ID: "1"}, "invalid_ref:"},
		{automationRequest{Action: "navigate", Page: "album", Source: "demo", ID: "1"}, "unsupported:"},
		{automationRequest{Action: "navigate", Page: "home", Source: "demo"}, "invalid_args:"},
		{automationRequest{Action: "navigate", Page: "nowhere"}, "invalid_args:"},
		{automationRequest{Action: "navigate"}, "invalid_args:"},
		{automationRequest{Action: "navigate", Page: "search", Source: "demo", ID: "x", Query: "x"}, "invalid_args:"},
		{automationRequest{Action: "navigate", Page: "search", Source: "demo", Query: "x", Args: map[string]any{"kind": 3}}, "invalid_args:"},
		{automationRequest{Action: "navigate", Page: "search", Source: "demo", Query: "x", Args: map[string]any{"kind": "songs"}}, "invalid_args:"},
		{automationRequest{Action: "navigate", Page: "search", Source: "demo", Query: "x", Args: map[string]any{"kind": "users"}}, "unsupported:"},
		{automationRequest{Action: "navigate", Page: "recent", Source: "demo"}, "unsupported:"},
		{automationRequest{Action: "navigate", Page: "daily", Source: "demo"}, "unsupported:"},
		{automationRequest{Action: "together_join", Source: music.Local, Args: map[string]any{"link": "x"}}, "unsupported:"},
		{automationRequest{Action: "open_song_recognition", Source: music.Local}, "unsupported:"},
		{automationRequest{Action: "close_song_recognition", Source: "demo"}, "unsupported:"},
		{automationRequest{Action: "no_such_command"}, "invalid_args:"},
	} {
		_, err := runAutomation(a, c.req)
		if err == nil || !strings.HasPrefix(err.Error(), c.code) {
			t.Errorf("%+v: %v, want %s", c.req, err, c.code)
		}
		if after := automationSnapshot(a); after != before {
			t.Fatalf("%+v changed the app:\n%s\n%s", c.req, before, after)
		}
	}
	if _, err := runAutomation(a, automationRequest{Action: "no_such_command"}); err == nil || !strings.Contains(err.Error(), "this Cloudy has: navigate") {
		t.Fatalf("an unknown command: %v", err)
	}
	// A song a source passes off as another's is the source's own.
	echo.details = func([]string) []music.Track { return []music.Track{testmusic.TrackFrom("demo", "0007")} }
	f, err := a.automationFetch(automationRequest{Action: "play_song", Source: "echo", ID: "0007"})
	if err != nil || f.tracks[0].Ref() != (music.Ref{Source: "echo", ID: "0007"}) {
		t.Fatalf("echo's answer: %+v, %v", f.tracks, err)
	}
}

// What a source answered after it went, or after it was put in again
// anew, is dropped: nothing plays.
func TestAutomationDropsAnswersOfAChangedSource(t *testing.T) {
	demo := newDemoSource("demo", "stream")
	demo.Tracks[hugeID] = testmusic.TrackFrom("demo", hugeID)
	withSources(t, demo)
	a := newTestApp()
	a.pl.Cue([]music.Track{testmusic.TrackFrom("demo", "q1")})
	before := automationSnapshot(a)
	req := automationRequest{Action: "play_song", Source: "demo", ID: hugeID}
	for _, change := range []func(){
		func() { sources.Set(newDemoSource("demo", "stream")) },
		func() { sources.Remove("demo") },
	} {
		sources.Set(demo)
		f, err := a.automationFetch(req)
		if err != nil {
			t.Fatal(err)
		}
		change()
		if err := a.automationPlay(req, f); err == nil || !strings.HasPrefix(err.Error(), "stale_target:") || automationSnapshot(a) != before {
			t.Fatalf("played what a changed source answered: %v", err)
		}
	}
}

// search asks the source named alone, keeps what it found to the limit,
// as that source's, and answers [] for nothing found.
func TestAutomationSearchBySource(t *testing.T) {
	demo, echo := newDemoSource("demo", "search"), newDemoSource("echo", "search")
	demo.found = &music.SearchResult{}
	for i := range 12 {
		// Tagged as echo's: the answer is demo's, whatever it says.
		demo.found.Tracks = append(demo.found.Tracks, testmusic.TrackFrom("echo", fmt.Sprintf("%04d", i)))
	}
	withSources(t, demo, echo)
	a := newTestApp()
	f, err := a.automationFetch(automationRequest{Action: "search", Source: "demo", Query: "x", Args: map[string]any{"limit": float64(3)}})
	if err != nil || len(f.found) != 3 {
		t.Fatalf("found %+v, %v", f.found, err)
	}
	for i, tr := range f.found {
		if tr.Source != "demo" || tr.ID != fmt.Sprintf("%04d", i) {
			t.Fatalf("found %+v", f.found)
		}
	}
	f, err = a.automationFetch(automationRequest{Action: "search", Source: "echo", Query: "x"})
	if err != nil {
		t.Fatal(err)
	}
	state := a.automationState()
	state.SearchResults = f.found
	if b, _ := json.Marshal(state); !strings.Contains(string(b), `"search_results":[]`) {
		t.Fatalf("nothing found: %s", b)
	}
	if b, _ := json.Marshal(a.automationState()); strings.Contains(string(b), "search_results") {
		t.Fatalf("app_state without a search: %s", b)
	}
}

// navigate opens each of the five pages of one thing by source and id, as
// it is, and app_state names it back; a source's own pages take the
// source alone.
func TestAutomationRoutes(t *testing.T) {
	account := newDemoSource(accountSource, "playlist", "album", "artist", "show", "search")
	account.ext.Social = demoSocial{}
	demo := newDemoSource("demo", "playlist", "album", "artist", "show", "search")
	withSources(t, account, demo)
	a := newTestApp()
	for _, page := range []string{"playlist", "album", "artist", "user", "podcast"} {
		for _, id := range []string{hugeID, "0007", "show:007", "a/b?c#d%e"} {
			for _, src := range []string{accountSource, "demo"} {
				r, err := automationRoute(automationRequest{Action: "navigate", Page: page, Source: src, ID: id})
				if src == "demo" && (page == "user" || page == "podcast") {
					if err == nil || !strings.HasPrefix(err.Error(), "unsupported:") {
						t.Fatalf("%s of demo: %v", page, err)
					}
					continue
				}
				if err != nil || automationPages[r.page] != page || r.ref != (music.Ref{Source: src, ID: id}) {
					t.Fatalf("%s %s %q: %+v, %v", page, src, id, r, err)
				}
				a.route = r
				s := a.automationState()
				if s.Page != page || s.PageRef == nil || *s.PageRef != (automationRef{Source: src, ID: id}) || s.PageSource != "" {
					t.Fatalf("app_state of %+v: %+v %q", r, s.PageRef, s.PageSource)
				}
			}
		}
	}
	r, err := automationRoute(automationRequest{Action: "navigate", Page: "search", Source: "demo", Query: " 海阔天空 ", Args: map[string]any{"kind": "playlists"}})
	if err != nil || r.ref != (music.Ref{Source: "demo"}) || r.query != "海阔天空" || r.kind != music.SearchPlaylists {
		t.Fatalf("search: %+v, %v", r, err)
	}
	a.route = r
	if s := a.automationState(); s.PageSource != "demo" || s.Search != "海阔天空" || s.SearchKind != "playlists" || s.PageRef != nil {
		t.Fatalf("app_state of a search: %q %q %q", s.PageSource, s.Search, s.SearchKind)
	}
	if r, err := automationRoute(automationRequest{Action: "navigate", Page: "search", Source: accountSource, Query: "x", Args: map[string]any{"kind": "users"}}); err != nil || r.kind != music.SearchUsers {
		t.Fatalf("users of a source of users: %+v, %v", r, err)
	}
	for page, src := range map[string]string{"recent": music.Local, "home": "", "week": ""} {
		r, err := automationRoute(automationRequest{Action: "navigate", Page: page, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		a.route = r
		if s := a.automationState(); s.Page != page || s.PageSource != src || s.PageRef != nil {
			t.Fatalf("app_state of %s: %q %v", page, s.PageSource, s.PageRef)
		}
	}
}

// play_playlist by a query plays the one playlist of the user's it names,
// and offers, without playing any, those it may mean otherwise.
func TestAutomationPlaylistByQuery(t *testing.T) {
	demo := newDemoSource("demo", "stream", "playlist", "playlists", "search")
	demo.own = []music.Playlist{{ID: "0007", Name: "收藏"}, {ID: "0008", Name: "收藏夹"}, {ID: "9", Name: "跑步歌单"}, {ID: "10", Name: "通勤歌单"}}
	demo.lists["0007"] = &music.Playlist{ID: "0007", Name: "收藏", Tracks: []music.Track{testmusic.TrackFrom("echo", "1"), testmusic.TrackFrom("demo", "2")}}
	demo.lists["9"] = &music.Playlist{ID: "9", Name: "跑步歌单"}
	demo.found = &music.SearchResult{}
	for i := range 7 {
		demo.found.Playlists = append(demo.found.Playlists, music.Playlist{ID: fmt.Sprint("p", i), Name: "海阔天空"})
	}
	withSources(t, demo)
	a := newTestApp()
	cue := func() string {
		a.pl.Cue([]music.Track{testmusic.TrackFrom("demo", "q1")})
		return automationSnapshot(a)
	}
	before := cue()
	f, err := runAutomation(a, automationRequest{Action: "play_playlist", Source: "demo", Query: "收藏"})
	if err != nil || f.listRef != (music.Ref{Source: "demo", ID: "0007"}) || f.playlist != "收藏" {
		t.Fatalf("played %+v %q, %v", f.listRef, f.playlist, err)
	}
	if q := a.pl.Queue(); len(q) != 2 || q[0].Ref() != (music.Ref{Source: "demo", ID: "1"}) || q[1].Ref() != (music.Ref{Source: "demo", ID: "2"}) {
		t.Fatalf("queue %+v", q)
	}
	before = cue()
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"歌单", []string{"9", "10"}},
		{"海阔天空", []string{"p0", "p1", "p2", "p3", "p4"}},
	} {
		_, err := runAutomation(a, automationRequest{Action: "play_playlist", Source: "demo", Query: c.query})
		text, ok := strings.CutPrefix(fmt.Sprint(err), "ambiguous_playlist: ")
		var choices []struct{ Source, ID, Name string }
		if !ok || json.Unmarshal([]byte(text), &choices) != nil {
			t.Fatalf("%q: %v", c.query, err)
		}
		var got []string
		for _, ch := range choices {
			if ch.Source != "demo" || ch.Name == "" {
				t.Fatalf("%q offered %+v", c.query, ch)
			}
			got = append(got, ch.ID)
		}
		if !slices.Equal(got, c.want) || automationSnapshot(a) != before {
			t.Fatalf("%q offered %v, want %v, or played one", c.query, got, c.want)
		}
	}
	for _, id := range []string{"9", "missing", "7"} {
		if _, err := runAutomation(a, automationRequest{Action: "play_playlist", Source: "demo", ID: id}); err == nil || !strings.HasPrefix(err.Error(), "not_found:") || automationSnapshot(a) != before {
			t.Fatalf("playlist %q: %v", id, err)
		}
	}
	f, err = runAutomation(a, automationRequest{Action: "play_playlist", Source: "demo", ID: "0007", Args: map[string]any{"shuffle": true}})
	if err != nil || !a.pl.Shuffle() || len(a.pl.Queue()) != 2 || f.listRef.ID != "0007" {
		t.Fatalf("shuffled: %v, shuffle=%t", err, a.pl.Shuffle())
	}
}

// 一起听 asks for an account first, then for the very track or room it
// names; none of it opens login or a room.
func TestAutomationTogetherGuards(t *testing.T) {
	account := newDemoSource(accountSource, "stream")
	account.ext.Together = demoTogether{}
	withSources(t, account)
	a := newTestApp()
	a.pl.Cue([]music.Track{testmusic.TrackFrom(accountSource, "0007")})
	before := automationSnapshot(a)
	link := map[string]any{"link": "https://example.com/invite"}
	reject := func(req automationRequest, code string) {
		t.Helper()
		_, err := runAutomation(a, req)
		if err == nil || !strings.HasPrefix(err.Error(), code) || a.login.open || a.together.open || a.together.busy != "" || automationSnapshot(a) != before {
			t.Fatalf("%+v: %v, want %s", req, err, code)
		}
	}
	for _, act := range []string{"together_open", "together_create"} {
		reject(automationRequest{Action: act, Source: accountSource, ID: "0007"}, "sign_in:")
	}
	reject(automationRequest{Action: "together_join", Source: accountSource, Args: link}, "sign_in:")
	reject(automationRequest{Action: "together_leave", Source: accountSource, ID: "a"}, "sign_in:")
	a.profile = &music.Account{ID: "1"}
	before = automationSnapshot(a)
	reject(automationRequest{Action: "together_create", Source: accountSource, ID: "7"}, "stale_target:")
	reject(automationRequest{Action: "together_open", Source: accountSource}, "invalid_ref:")
	reject(automationRequest{Action: "together_leave", Source: accountSource, ID: "a"}, "stale_target:")
	reject(automationRequest{Action: "together_join", Source: accountSource}, "invalid_args:")
	reject(automationRequest{Action: "together_join", Source: accountSource, Args: map[string]any{"link": 5}}, "invalid_args:")
	reject(automationRequest{Action: "together_create", Source: music.Local, ID: "0007"}, "unsupported:")
}
