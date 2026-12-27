package lx

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type batchKey struct{}
type trackKey struct{}
type requestTrack struct{ Platform, Song, Quality string }

// WithRequestBatch shares read-only requests only within one playback race
// or probe. Starting a new operation always gives the caller a fresh batch.
func WithRequestBatch(ctx context.Context) context.Context {
	return context.WithValue(ctx, batchKey{}, &requestBatch{calls: make(map[readKey]*pendingRead)})
}

type requestBatch struct {
	mu    sync.Mutex
	calls map[readKey]*pendingRead
}

type readKey struct {
	client *http.Client // includes redirect policy and transport
	limit  int64
	digest [32]byte
}

type pendingRead struct {
	ready   chan struct{}
	cancel  context.CancelFunc
	waiters int
	expires time.Time
	result  httpRead
}

// No live body or caller context is retained. Consumers treat
// the bytes and headers as immutable and decode their own script objects.
type httpRead struct {
	StatusCode    int
	Status        string
	Header        http.Header
	ContentLength int64
	finalURL      string
	data          []byte
	err           error
}

func readHTTP(client *http.Client, req *http.Request, limit int64) httpRead {
	resp, err := client.Do(req)
	if err != nil {
		return httpRead{err: err}
	}
	defer resp.Body.Close()
	r := httpRead{StatusCode: resp.StatusCode, Status: resp.Status, Header: resp.Header, ContentLength: resp.ContentLength}
	if resp.Request != nil && resp.Request.URL != nil {
		r.finalURL = resp.Request.URL.String()
	}
	if client != verifyHTTPClient || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
		r.data, r.err = io.ReadAll(io.LimitReader(resp.Body, limit))
	}
	return r
}

func batchRead(client *http.Client, req *http.Request, limit int64) httpRead {
	ctx := req.Context()
	b, _ := ctx.Value(batchKey{}).(*requestBatch)
	if b == nil || req.Method != http.MethodGet || req.Body != nil || client.Jar != nil {
		return readHTTP(client, req, limit)
	}
	if err := ctx.Err(); err != nil {
		return httpRead{err: err}
	}
	// Keep signed query strings intact. Include every header, even nonstandard
	// authorization fields, without storing raw secrets in the lookup table.
	track, _ := ctx.Value(trackKey{}).(requestTrack)
	raw, err := json.Marshal([]any{track, req.URL.String(), req.Host, req.Header})
	if err != nil {
		return readHTTP(client, req, limit)
	}
	key := readKey{client, limit, sha256.Sum256(raw)}
	b.mu.Lock()
	c := b.calls[key]
	if c != nil && !c.expires.IsZero() {
		if time.Now().Before(c.expires) {
			b.mu.Unlock()
			return c.result
		}
		delete(b.calls, key)
		c = nil
	}
	if c == nil {
		if len(b.calls) >= 128 {
			b.mu.Unlock()
			return readHTTP(client, req, limit)
		}
		// A short-lived caller can leave without cancelling another script's read.
		shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
		c = &pendingRead{ready: make(chan struct{}), cancel: cancel}
		b.calls[key] = c
		go b.run(key, c, req.Clone(shared))
	}
	c.waiters++
	b.mu.Unlock()
	select {
	case <-c.ready:
		return c.result
	case <-ctx.Done():
		b.mu.Lock()
		c.waiters--
		if c.waiters == 0 && b.calls[key] == c && c.expires.IsZero() {
			delete(b.calls, key)
			c.cancel()
			// A deadline is a short-lived failure. Explicit cancellation (e.g.
			// another source winning the race) says nothing about availability.
			if ctx.Err() == context.DeadlineExceeded {
				b.calls[key] = &pendingRead{expires: time.Now().Add(2 * time.Second), result: httpRead{err: context.DeadlineExceeded}}
			}
		}
		b.mu.Unlock()
		return httpRead{err: ctx.Err()}
	}
}

func (b *requestBatch) run(key readKey, c *pendingRead, req *http.Request) {
	r := readHTTP(key.client, req, key.limit)
	c.cancel()
	b.mu.Lock()
	defer b.mu.Unlock()
	c.cancel = nil
	c.result = r
	close(c.ready)
	if b.calls[key] != c {
		return
	}
	switch {
	case errors.Is(r.err, context.Canceled), len(r.data) > 64<<10, r.Header.Get("Set-Cookie") != "", strings.Contains(strings.ToLower(r.Header.Get("Cache-Control")), "no-store"):
		delete(b.calls, key)
	case r.err != nil || r.StatusCode >= 400:
		c.expires = time.Now().Add(2 * time.Second)
	default:
		c.expires = time.Now().Add(10 * time.Second)
	}
}
