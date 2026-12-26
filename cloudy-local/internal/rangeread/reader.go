// Package rangeread prefetches bounded HTTP ranges behind a streaming prefix.
package rangeread

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type reader struct {
	client                  *http.Client
	req                     *http.Request
	ctx                     context.Context
	cancel                  context.CancelFunc
	body                    io.ReadCloser
	total, chunk, pos, next int64
	validator, field        string
	pending                 []<-chan []byte
	buf                     bytes.Reader
	single                  bool
}

// Wrap keeps the first GET on the critical path. Only the original authorized
// request is cloned, so redirects still go through the client's header policy.
func Wrap(client *http.Client, req *http.Request, res *http.Response, bytesPerSecond float64) io.ReadCloser {
	if res.StatusCode != 200 || req.Method != "GET" || req.Header.Get("Range") != "" || res.Uncompressed || !strings.EqualFold(res.Header.Get("Accept-Ranges"), "bytes") || res.ContentLength < 1<<20 || !identity(res) {
		return res.Body
	}
	chunk := int64(512 << 10)
	if bytesPerSecond > 0 {
		chunk = int64(max(float64(128<<10), min(float64(512<<10), 2*bytesPerSecond)))
	}
	ctx, cancel := context.WithCancel(req.Context())
	r := &reader{client: client, req: req, ctx: ctx, cancel: cancel, body: res.Body, total: res.ContentLength, chunk: chunk, next: chunk}
	if tag := res.Header.Get("ETag"); strings.HasPrefix(tag, "\"") {
		r.validator, r.field = tag, "ETag"
	} else if date := res.Header.Get("Last-Modified"); date != "" {
		r.validator, r.field = date, "Last-Modified"
	}
	r.fill()
	return r
}

func identity(res *http.Response) bool {
	enc := res.Header.Get("Content-Encoding")
	return enc == "" || strings.EqualFold(enc, "identity")
}

func (r *reader) open(ctx context.Context, start, end int64) (io.ReadCloser, error) {
	req := r.req.Clone(ctx)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end-1))
	req.Header.Set("Accept-Encoding", "identity")
	if r.validator != "" {
		req.Header.Set("If-Range", r.validator)
	}
	res, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	want := fmt.Sprintf("bytes %d-%d/%d", start, end-1, r.total)
	if res.StatusCode != 206 || res.Header.Get("Content-Range") != want || !identity(res) || (res.ContentLength >= 0 && res.ContentLength != end-start) || (r.validator != "" && res.Header.Get(r.field) != "" && res.Header.Get(r.field) != r.validator) {
		res.Body.Close()
		return nil, fmt.Errorf("invalid response for %s (HTTP %d)", want, res.StatusCode)
	}
	return res.Body, nil
}

func (r *reader) fill() {
	// Only two blocks may wait behind the current block.
	for len(r.pending) < 2 && r.next < r.total {
		start := r.next
		end := start + min(r.chunk, r.total-start)
		r.next = end
		done := make(chan []byte, 1)
		r.pending = append(r.pending, done)
		go func() {
			defer close(done)
			ctx, cancel := context.WithTimeout(r.ctx, 8*time.Second)
			defer cancel()
			body, err := r.open(ctx, start, end)
			if err != nil {
				return
			}
			defer body.Close()
			data := make([]byte, end-start)
			if _, err = io.ReadFull(body, data); err == nil {
				done <- data
			}
		}()
	}
}

func (r *reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.single {
		return r.body.Read(p)
	}
	if r.pos >= r.total {
		return 0, io.EOF
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.pos < r.chunk {
		n, err := r.body.Read(p[:min(int64(len(p)), r.chunk-r.pos)])
		r.pos += int64(n)
		return n, err
	}
	if r.buf.Len() == 0 {
		var data []byte
		if r.body != nil {
			// Never stall the playing head for speculative work. Keep reading the
			// initial connection until the next block arrives or we overtake it.
			select {
			case data = <-r.pending[0]:
			default:
				if r.pos >= 2*r.chunk {
					return r.serial(p)
				}
				n, err := r.body.Read(p[:min(int64(len(p)), 2*r.chunk-r.pos)])
				r.pos += int64(n)
				return n, err
			}
			if int64(len(data)) <= r.pos-r.chunk {
				return r.serial(p)
			}
			data = data[r.pos-r.chunk:]
			r.body.Close()
			r.body = nil
		} else {
			select {
			case data = <-r.pending[0]:
			case <-r.ctx.Done():
				return 0, r.ctx.Err()
			}
			if data == nil {
				return r.serial(p)
			}
		}
		r.buf.Reset(data)
		r.pending = r.pending[1:]
		r.fill()
	}
	n, _ := r.buf.Read(p)
	r.pos += int64(n)
	return n, nil
}

// If a later block fails, retry the remaining suffix on one connection.
func (r *reader) serial(p []byte) (int, error) {
	r.cancel()
	r.pending = nil
	if r.body == nil {
		body, err := r.open(r.req.Context(), r.pos, r.total)
		if err != nil {
			return 0, err
		}
		r.body = body
	}
	r.single = true
	return r.body.Read(p)
}

func (r *reader) Close() error {
	r.cancel()
	if r.body != nil {
		return r.body.Close()
	}
	return nil
}
