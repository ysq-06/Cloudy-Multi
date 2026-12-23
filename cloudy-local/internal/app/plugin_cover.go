package app

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"time"

	xdraw "golang.org/x/image/draw"

	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/sourceplugin"
)

const (
	pluginCoverMaxDim   = 512
	pluginCoverMaxBytes = 256 << 10
)

// shrinkPluginCover scales oversized system media-control artwork down to at
// most 512px JPEG so multi-megabyte raw PNG covers are not cloned and decoded
// multiple times in the NowPlaying / SMTC pipeline.
func shrinkPluginCover(raw []byte) []byte {
	if len(raw) <= pluginCoverMaxBytes {
		return raw
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return raw
	}
	if w > pluginCoverMaxDim || h > pluginCoverMaxDim {
		scale := min(float64(pluginCoverMaxDim)/float64(w), float64(pluginCoverMaxDim)/float64(h))
		nw := max(1, int(float64(w)*scale+0.5))
		nh := max(1, int(float64(h)*scale+0.5))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil || buf.Len() >= len(raw) {
		return raw
	}
	return buf.Bytes()
}

// Plugin artwork uses its original URL and headers, never the legacy cookie jar.
func pluginCover(t music.Track) ([]byte, error, bool) {
	src, _ := sources.Of(t.Ref())
	p, ok := src.(*plugin.Plugin)
	if !ok || t.LocalPath != "" {
		return nil, nil, false
	}
	target := sizedImage(t.Album.ImageURL, pluginCoverMaxDim)
	if target == "" {
		target = t.Album.ImageURL
	}
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		return nil, err, true
	}
	headers := func(r *http.Request) {
		for k, v := range p.HeadersFor(r.URL, "image") {
			r.Header.Set(k, v)
		}
	}
	headers(req)
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		r.Header = make(http.Header)
		headers(r)
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err, true
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status), true
	}
	const limit = 16 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if len(b) > limit {
		return nil, errors.New("cover too large"), true
	}
	if err != nil {
		return nil, err, true
	}
	return shrinkPluginCover(b), nil, true
}
