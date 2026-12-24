package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"netease-music-mygo/internal/source/lx"
)

// Exercise the actual mobile endpoints with local mock sources and no external requests.
func TestMobileSourceRouting(t *testing.T) {
	s, srv, dir, token := newTestServer(t)
	var requests = make(chan string, 32)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Path
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer backend.Close()
	_, err := s.update(func(c *config) error {
		c.LXManualHealthCheck = true
		c.LXSourceEnabled = true
		c.NeteaseSourceEnabled = false
		c.QQSourceEnabled = false
		c.Entries = []lx.Entry{{ID: "test", Name: "test", BaseURL: backend.URL + "/{source}/{id}/{quality}", Platforms: []string{"netease"}, Enabled: true}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, body any, want int) {
		t.Helper()
		r := doReq(t, srv, method, "/api/"+path, token, body)
		defer r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%s: status %d want %d", path, r.StatusCode, want)
		}
	}
	send("PUT", "settings", object{"sourceQuality": object{"test": "lossless"}}, 200)
	send("PUT", "settings", object{"sourceQuality": object{"test": "invalid"}}, 400)
	fresh, err := newCoreState(dir)
	if err != nil || fresh.snapshot().SourceQuality["test"] != "lossless" || s.snapshot().SourceQuality["test"] != "lossless" {
		t.Fatal("settings recovery")
	}
	for range 3 {
		resp := doReq(t, srv, "GET", "/api/stream?id=23", token, nil)
		resp.Body.Close()
		if resp.StatusCode < 400 {
			t.Fatal("failed source produced a stream")
		}
	}
	if len(requests) != 2 {
		t.Fatalf("expected two calls before cooldown, got %d", len(requests))
	}
	if path := <-requests; path != "/wy/23/flac" {
		t.Fatalf("unexpected wire level: %s", path)
	}
	resp := doReq(t, srv, "GET", "/api/lx/qualities?id=test", token, nil)
	defer resp.Body.Close()
	var v struct {
		Levels          []string
		CooldownSeconds int
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || len(v.Levels) != 4 || v.CooldownSeconds < 290 {
		t.Fatalf("levels %v: %v", v, err)
	}
	backup := doReq(t, srv, "GET", "/api/lx/export", token, nil)
	defer backup.Body.Close()
	var bundle json.RawMessage
	if err := json.NewDecoder(backup.Body).Decode(&bundle); err != nil {
		t.Fatal(err)
	}
	send("PUT", "settings", object{"sourceQuality": object{}}, 200)
	if len(s.snapshot().SourceQuality) != 0 {
		t.Fatal("clearing per-source preference failed")
	}
	send("POST", "lx/import-file", object{"name": "sources.json", "content": string(bundle)}, 200)
	if s.snapshot().SourceQuality["test"] != "lossless" {
		t.Fatal("import lost the source preference")
	}
	send("DELETE", "lx/sources/test", nil, 200)
	if len(s.snapshot().SourceQuality) > 0 {
		t.Fatal("deletion left orphan preferences")
	}
}
