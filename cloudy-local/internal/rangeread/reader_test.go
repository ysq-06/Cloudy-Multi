package rangeread

import (
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestOrderedRanges(t *testing.T) {
	const block = 128 << 10
	data := make([]byte, 9*block+1234)
	rand.New(rand.NewSource(7)).Read(data)
	for _, mode := range []string{"parallel", "ignored", "wrong-offset", "later-failure", "no-ranges"} {
		t.Run(mode, func(t *testing.T) {
			var count atomic.Int32
			both := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test") != "ok" {
					t.Error("missing headers")
				}
				if mode != "no-ranges" {
					w.Header().Set("Accept-Ranges", "bytes")
				}
				w.Header().Set("ETag", `"v1"`)
				span := r.Header.Get("Range")
				if span == "" {
					w.Header().Set("Content-Length", fmt.Sprint(len(data)))
					w.Write(data[:512])
					w.(http.Flusher).Flush()
					if mode != "no-ranges" {
						select {
						case <-both:
						case <-time.After(2 * time.Second):
							t.Error("no concurrent requests")
						}
					}
					w.Write(data[512:block])
					w.(http.Flusher).Flush()
					if mode == "parallel" || mode == "later-failure" {
						select {
						case <-r.Context().Done():
							return
						case <-time.After(time.Second):
							t.Error("original request not released")
						}
					}
					w.Write(data[block:])
					return
				}
				if count.Add(1) == 2 {
					close(both)
				}
				if r.Header.Get("If-Range") != `"v1"` {
					t.Error("validator not forwarded")
				}
				var start, end int
				if _, err := fmt.Sscanf(span, "bytes=%d-%d", &start, &end); err != nil {
					t.Error(err)
					return
				}
				if mode == "ignored" {
					w.Write(data)
					return
				}
				if mode == "later-failure" && start == 3*block && end != len(data)-1 {
					http.Error(w, "error", 503)
					return
				}
				if mode == "wrong-offset" {
					start++
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				w.WriteHeader(206)
				w.Write(data[start : end+1])
			}))
			defer srv.Close()
			req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL, nil)
			req.Header.Set("X-Test", "ok")
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body := Wrap(srv.Client(), req, res, 64000)
			defer body.Close()
			if mode != "no-ranges" {
				select {
				case <-both:
				case <-time.After(3 * time.Second):
					t.Fatal("missing overlap")
				}
				// Hold the consumer until the first range is buffered.
				rr := body.(*reader)
				select {
				case data := <-rr.pending[0]:
					ready := make(chan []byte, 1)
					ready <- data
					rr.pending[0] = ready
				case <-time.After(3 * time.Second):
					t.Fatal("first range stuck")
				}
			}
			got, err := io.ReadAll(body)
			if err != nil || !bytes.Equal(data, got) {
				t.Fatalf("size=%d err=%v", len(got), err)
			}
			if mode == "no-ranges" && count.Load() != 0 {
				t.Fatal("unadvertised ranges")
			}
			if mode == "parallel" && count.Load() != 9 {
				t.Fatal(count.Load())
			}
		})
	}
}

func TestCloseCancelsPrefetch(t *testing.T) {
	started, stopped := make(chan struct{}, 2), make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			started <- struct{}{}
			<-r.Context().Done()
			stopped <- struct{}{}
			return
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", "3000000")
		w.Write([]byte("prefix"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL, nil)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := Wrap(srv.Client(), req, res, 0)
	defer body.Close()
	b := make([]byte, 6)
	if _, err := io.ReadFull(body, b); err != nil || string(b) != "prefix" {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("not started")
		}
	}
	body.Close()
	for range 2 {
		select {
		case <-stopped:
		case <-time.After(2 * time.Second):
			t.Fatal("not canceled")
		}
	}
}

// Model a server with a per-connection bandwidth cap and no audio content.
func TestThrottledTransfer(t *testing.T) {
	const block = 16 << 10
	data := make([]byte, 2<<20)
	rand.New(rand.NewSource(5)).Read(data)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end := 0, len(data)-1
		w.Header().Set("Accept-Ranges", "bytes")
		span := r.Header.Get("Range")
		if span != "" {
			if _, err := fmt.Sscanf(span, "bytes=%d-%d", &start, &end); err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		}
		w.Header().Set("Content-Length", fmt.Sprint(end-start+1))
		if span != "" {
			w.WriteHeader(206)
		}
		for i := start; i <= end; i += block {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(6 * time.Millisecond):
			}
			if _, err := w.Write(data[i:min(i+block, end+1)]); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	for _, parallel := range []bool{false, true} {
		start := time.Now()
		req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL, nil)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if parallel {
			res.Body = Wrap(srv.Client(), req, res, 128<<10)
		}
		got, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal(err, len(got))
		}
		t.Logf("parallel=%t 2MiB elapsed=%v", parallel, time.Since(start))
	}
}
