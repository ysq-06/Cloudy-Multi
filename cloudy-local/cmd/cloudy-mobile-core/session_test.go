package main

import (
	"encoding/json"
	"net/http"
	"netease-music-mygo/internal/legacymusic"
	"os"
	"testing"
)

func TestPlaybackSession(t *testing.T) {
	s, srv, dir, token := newTestServer(t)
	for _, method := range []string{"GET", "PUT"} {
		r := doReq(t, srv, method, "/api/session", "", nil)
		r.Body.Close()
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatal("missing authentication")
		}
	}
	s.bridge.RestoreTrackMeta(map[int64]music.Track{-2: {Source: "qq", ID: "test-mid"}})
	tracks := []trackView{{ID: 1, Source: "netease", Name: "One"}, {ID: -2, Source: "qq", Name: "Two"}}
	for _, tc := range []struct {
		p    mobileSession
		code int
	}{
		{mobileSession{Queue: tracks, Recent: tracks[1:]}, 200},
		{mobileSession{Queue: []trackView{{ID: -2, Source: "netease"}}}, 400},
		{mobileSession{}, 400},
	} {
		r := doReq(t, srv, "PUT", "/api/session", token, tc.p)
		r.Body.Close()
		if r.StatusCode != tc.code {
			t.Fatalf("got %d want %d", r.StatusCode, tc.code)
		}
	}
	restored, err := newCoreState(dir)
	if err != nil {
		t.Fatal(err)
	}
	result, err := restored.readSession(nil)
	if err != nil {
		t.Fatal(err)
	}
	session := result.(mobileSession)
	if len(session.Queue) != 2 || len(session.Recent) != 1 || session.Queue[1].ID != -2 {
		t.Fatalf("bad session: %+v", session)
	}
	if mt, ok := restored.bridge.Track(-2); !ok || mt.ID != "test-mid" {
		t.Fatal("QQ metadata missing")
	}
	r := doReq(t, srv, "GET", "/api/session", token, nil)
	defer r.Body.Close()
	var fields map[string]any
	if json.NewDecoder(r.Body).Decode(&fields) != nil || len(fields) != 2 || fields["queue"] == nil {
		t.Fatal("unexpected wire format")
	}
	if err := os.WriteFile(s.sessionPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.readSession(nil); err == nil {
		t.Fatal("accepted corrupt file")
	}
}
