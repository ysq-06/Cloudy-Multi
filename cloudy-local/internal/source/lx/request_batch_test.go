package lx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Three overlapping source lists hit each distinct endpoint once, including failures.
func TestRequestBatchOverlap(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.HasPrefix(r.URL.Path, "/C/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `{"url":"https://example.invalid/fixture.mp3"}`)
	}))
	defer srv.Close()
	ctx := WithSkipVerify(WithRequestBatch(t.Context()))
	for _, group := range []string{"ABC", "BCD", "CDE"} {
		for _, id := range group {
			client := New(Config{Enabled: true, BaseURL: srv.URL + "/" + string(id)})
			_, err := client.StreamURL(ctx, SourceQQ, "123", "high")
			if (err != nil) != (id == 'C') {
				t.Fatalf("endpoint %c: %v", id, err)
			}
		}
	}
	if hits.Load() != 5 {
		t.Fatalf("got %d requests, want 5", hits.Load())
	}
	t.Logf("9 attempts, %d outbound requests", hits.Load())
}

// Separate script VMs share a resolver only for the same track and quality.
func TestRequestBatchScripts(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"url":"https://example.invalid/file.flac"}`)
	}))
	defer srv.Close()
	ctx := WithSkipVerify(WithRequestBatch(t.Context()))
	resolve := func(scriptID, id, q string) {
		t.Helper()
		script := fmt.Sprintf(`// %s
const { EVENT_NAMES, request, on, send } = globalThis.lx
on(EVENT_NAMES.request, () => new Promise((resolve,reject) => {
 request("%s", {method:"GET"}, (err, resp, body) => err ? reject(err) : resolve(body.url))
}))
send(EVENT_NAMES.inited, {status:true})`, scriptID, srv.URL)
		res, err := New(Config{Enabled: true, Script: script, ScriptName: scriptID}).StreamURL(ctx, SourceQQ, id, q)
		if err != nil || res == nil || res.URL != "https://example.invalid/file.flac" {
			t.Fatalf("%v %v", res, err)
		}
	}
	resolve("a", "123", "high")
	resolve("b", "123", "high")
	if hits.Load() != 1 {
		t.Fatalf("duplicate GETs: %d", hits.Load())
	}
	resolve("b", "123", "lossless")
	resolve("b", "456", "lossless")
	if hits.Load() != 3 {
		t.Fatalf("mixed tracks or qualities: %d", hits.Load())
	}
}

// Request identity includes credentials, the signed query, and redirect policy.
func TestRequestBatchIsolation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/fail" {
			w.WriteHeader(503)
		}
		if r.URL.Path == "/private" {
			w.Header().Set("Cache-Control", "no-store")
		}
	}))
	defer srv.Close()
	ctx := WithRequestBatch(t.Context())
	get := func(client *http.Client, method, path, key string, want int32) {
		t.Helper()
		r, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, nil)
		r.Header.Set("X-Request-Key", key)
		got := batchRead(client, r, 128)
		if got.err != nil || hits.Load() != want {
			t.Fatalf("%s %s: %v hits=%d want %d", method, path, got.err, hits.Load(), want)
		}
	}
	c := srv.Client()
	get(c, "GET", "/fail", "a", 1)
	get(c, "GET", "/fail", "a", 1)
	get(c, "GET", "/fail", "b", 2)
	get(c, "GET", "/fail?x=1", "b", 3)
	get(&http.Client{}, "GET", "/fail?x=1", "b", 4)
	get(c, "POST", "/fail", "a", 5)
	get(c, "POST", "/fail", "a", 6)
	get(c, "GET", "/private", "a", 7)
	get(c, "GET", "/private", "a", 8)
	ctx = WithRequestBatch(t.Context())
	get(c, "GET", "/fail", "a", 9)
}

// A caller leaving a shared probe must not abort the other source's response.
func TestRequestBatchCancelOne(t *testing.T) {
	var hits atomic.Int32
	started, release := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			fmt.Fprint(w, "ok")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	ctx, stop := context.WithTimeout(WithRequestBatch(t.Context()), 2*time.Second)
	defer stop()
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	read := func(ctx context.Context) <-chan httpRead {
		ch := make(chan httpRead, 1)
		go func() {
			r, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
			ch <- batchRead(srv.Client(), r, 64)
		}()
		return ch
	}
	a := read(first)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	b := read(ctx)
	batch := ctx.Value(batchKey{}).(*requestBatch)
	for {
		batch.mu.Lock()
		joined := false
		for _, call := range batch.calls {
			joined = call.waiters == 2
		}
		batch.mu.Unlock()
		if joined {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("second caller did not join")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if !errors.Is((<-a).err, context.Canceled) {
		t.Fatal("first caller still active")
	}
	close(release)
	if got := <-b; got.err != nil || string(got.data) != "ok" || hits.Load() != 1 {
		t.Fatalf("second read: %v, hits=%d", got.err, hits.Load())
	}
}

// A new explicit probe rechecks the audio header even when the previous batch succeeded.
func TestRequestBatchVerify(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "audio/flac")
		fmt.Fprint(w, "fLaC"+strings.Repeat("\x00", 60))
	}))
	defer srv.Close()
	for i := int32(1); i <= 2; i++ {
		ctx := WithBypassVerifyCache(WithRequestBatch(t.Context()))
		for range 2 {
			if _, _, _, err := defaultVerifyStreamURL(ctx, srv.URL); err != nil {
				t.Fatal(err)
			}
		}
		if hits.Load() != i {
			t.Fatalf("probe %d: %d requests", i, hits.Load())
		}
	}
}
