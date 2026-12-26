package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/player"
	v12plugin "netease-music-mygo/internal/plugin"
)

const (
	pluginVideoMaxW    = 1920
	pluginVideoMaxH    = 1080
	pluginVideoHardMax = 4096
	pluginImageMaxW    = 1920
	pluginImageMaxH    = 1080
)

// computeBackdropVideoSize returns an even-dimension target decode size that fits
// the display resolution (dispW x dispH) 1:1 after cover-cropping (or contain-fitting)
// without upscaling past the source resolution.
func computeBackdropVideoSize(srcW, srcH, dispW, dispH int, fit string) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return 0, 0
	}
	if dispW <= 0 || dispH <= 0 {
		dispW, dispH = pluginVideoMaxW, pluginVideoMaxH
	}
	sx := float64(dispW) / float64(srcW)
	sy := float64(dispH) / float64(srcH)
	scale := max(sx, sy) // cover: enough pixels for 1:1 after cover crop
	if fit == "contain" {
		scale = min(sx, sy)
	}
	if scale > 1.0 {
		scale = 1.0 // never upscale beyond source resolution
	}
	maxEdge := float64(max(srcW, srcH)) * scale
	if maxEdge > pluginVideoHardMax {
		scale *= pluginVideoHardMax / maxEdge
	}
	w := max(2, (int(math.Ceil(float64(srcW)*scale-1e-6))+1)&^1)
	h := max(2, (int(math.Ceil(float64(srcH)*scale-1e-6))+1)&^1)
	if srcW%2 == 0 && w > srcW {
		w = srcW
	}
	if srcH%2 == 0 && h > srcH {
		h = srcH
	}
	return w, h
}

func (m *pluginBackdropManager) targetDisplaySize() (int, int) {
	m.mu.RLock()
	hwnd := m.hostHWND
	m.mu.RUnlock()
	w, h := displaySizeForHWND(hwnd)
	if w <= 0 || h <= 0 {
		return pluginVideoMaxW, pluginVideoMaxH
	}
	return w, h
}

func downscaleImageMax(img image.Image, maxW, maxH int) (image.Image, int, int) {
	b := img.Bounds()
	srcW, srcH := max(1, b.Dx()), max(1, b.Dy())
	if srcW <= maxW && srcH <= maxH {
		return img, srcW, srcH
	}
	scale := min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	dstW := max(1, int(float64(srcW)*scale+0.5))
	dstH := max(1, int(float64(srcH)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst, dstW, dstH
}

// lookPathFFmpeg is overridden in tests to verify preview fallback without ffmpeg.
var lookPathFFmpeg = exec.LookPath

type pluginBackdropEntry struct {
	mgr           *pluginBackdropManager
	pluginID      string
	spec          v12plugin.HostBackdropSpec
	effectiveKind string // "shader" | "image" | "video" | "we-native"
	videoEngine   string // "ffmpeg" | "d3d11-mf" | "mf" | "wallpaper64" | ""

	compiledShader *shader.Shader

	frames      []*ui.Bitmap
	frameDelays []time.Duration
	frameW      int
	frameH      int
	rawLuma     float64
	hasLuma     bool

	mu            sync.RWMutex
	videoFrame    *ui.Bitmap
	videoW        int
	videoH        int
	videoStarted  bool
	videoFallback bool
	cancelVideo   context.CancelFunc
	videoCmd      *exec.Cmd
	weSess        *nativeWESession
	weStarting    bool
	weCancel      context.CancelFunc

	sharedDirty     atomic.Bool
	lastPaintedNano atomic.Int64
	uiStatStartNano atomic.Int64
	uiStatLastNano  atomic.Int64
	uiStatFrames    atomic.Int64
	uiStatMaxGapMs  atomic.Int64
	startedAt       time.Time
	drift           float64
	lastTick        time.Time
}

func (e *pluginBackdropEntry) markPainted(now time.Time) {
	e.lastPaintedNano.Store(now.UnixNano())
	if e.mgr != nil && e.mgr.hidden.Load() {
		e.mgr.hidden.Store(false)
	}
}

func (e *pluginBackdropEntry) isIdle(now time.Time) bool {
	if e.mgr != nil && (e.mgr.powerPaused.Load() || e.mgr.hidden.Load()) {
		return true
	}
	last := e.lastPaintedNano.Load()
	if last == 0 {
		return now.Sub(e.startedAt) > 5*time.Second
	}
	// Keep decoder warm across brief app switches so returning feels instant.
	return now.Sub(time.Unix(0, last)) > 5*time.Second
}

func (e *pluginBackdropEntry) targets(target string) bool {
	return slices.Contains(e.spec.Targets, target)
}

func (e *pluginBackdropEntry) stopVideo() {
	e.mu.Lock()
	cancel := e.cancelVideo
	weCancel := e.weCancel
	weSess := e.weSess
	cmd := e.videoCmd
	e.cancelVideo = nil
	e.weCancel = nil
	e.weSess = nil
	e.videoCmd = nil
	e.videoFrame = nil
	e.videoW, e.videoH = 0, 0
	e.videoStarted = false
	e.mu.Unlock()
	if weCancel != nil {
		weCancel()
	}
	if weSess != nil {
		weSess.stop()
	}
	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (e *pluginBackdropEntry) currentBitmap(now time.Time, paused bool) (*ui.Bitmap, int, int, bool) {
	if e.effectiveKind == "video" || e.spec.Kind == "video" {
		e.mu.RLock()
		vf, vw, vh, fallback := e.videoFrame, e.videoW, e.videoH, e.videoFallback
		dirty := e.sharedDirty.Swap(false)
		e.mu.RUnlock()
		if !fallback && vf != nil && vw > 0 && vh > 0 {
			if dirty {
				vf.SharedUpdated()
			}
			return vf, vw, vh, !paused
		}
	}
	if len(e.frames) == 0 {
		return nil, 0, 0, false
	}
	if len(e.frames) == 1 {
		return e.frames[0], e.frameW, e.frameH, false
	}
	var total time.Duration
	for _, d := range e.frameDelays {
		total += d
	}
	if total <= 0 {
		return e.frames[0], e.frameW, e.frameH, false
	}
	if paused {
		return e.frames[0], e.frameW, e.frameH, false
	}
	elapsed := now.Sub(e.startedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	pos := elapsed % total
	var acc time.Duration
	for i, d := range e.frameDelays {
		acc += d
		if pos < acc {
			return e.frames[i], e.frameW, e.frameH, true
		}
	}
	return e.frames[len(e.frames)-1], e.frameW, e.frameH, true
}

func decodeMediaFileFrames(path string) ([]*ui.Bitmap, []time.Duration, int, int, error) {
	frames, delays, w, h, _, _, err := decodeMediaFileFramesWithLuma(path)
	return frames, delays, w, h, err
}

func decodeMediaFileFramesWithLuma(path string) ([]*ui.Bitmap, []time.Duration, int, int, float64, bool, error) {
	ext := strings.ToLower(filepath.Ext(path))
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, 0, 0, false, err
	}
	defer f.Close()

	if ext == ".gif" {
		anim, err := gif.DecodeAll(f)
		if err != nil {
			return nil, nil, 0, 0, 0, false, err
		}
		if len(anim.Image) == 0 {
			return nil, nil, 0, 0, 0, false, fmt.Errorf("gif %q has no frames", path)
		}
		b := anim.Config
		canvas := image.NewRGBA(image.Rect(0, 0, max(1, b.Width), max(1, b.Height)))
		frames := make([]*ui.Bitmap, 0, len(anim.Image))
		delays := make([]time.Duration, 0, len(anim.Image))
		var luma float64
		var hasLuma bool
		for i, src := range anim.Image {
			draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
			snap := image.NewRGBA(canvas.Bounds())
			copy(snap.Pix, canvas.Pix)
			if !hasLuma && (i == 0 || sampleRGBALuma(snap) >= 18) {
				if l := sampleImageRelativeLuma(snap); l >= 0 {
					luma, hasLuma = l, true
				}
			}
			frames = append(frames, ui.NewBitmap(snap))
			d := 100 * time.Millisecond
			if i < len(anim.Delay) && anim.Delay[i] > 0 {
				d = time.Duration(anim.Delay[i]) * 10 * time.Millisecond
			}
			delays = append(delays, d)
		}
		return frames, delays, max(1, b.Width), max(1, b.Height), luma, hasLuma, nil
	}

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, nil, 0, 0, 0, false, err
	}
	// Cap huge 4K/8K scene textures (e.g. 7680x4320 = 132 MiB RGBA) to 1080p (~8 MiB RGBA)
	// so they fit comfortably in the GPU texture cache and upload smoothly.
	scaled, w, h := downscaleImageMax(img, pluginImageMaxW, pluginImageMaxH)
	var luma float64
	var hasLuma bool
	if l := sampleImageRelativeLuma(scaled); l >= 0 {
		luma, hasLuma = l, true
	}
	return []*ui.Bitmap{ui.NewBitmap(scaled)}, []time.Duration{0}, w, h, luma, hasLuma, nil
}

func sampleRGBALuma(img *image.RGBA) float64 {
	if img == nil || len(img.Pix) < 4 {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	stepX := max(1, w/16)
	stepY := max(1, h/16)
	var sum float64
	var count float64
	for y := 0; y < h; y += stepY {
		row := y * img.Stride
		for x := 0; x < w; x += stepX {
			i := row + x*4
			r := float64(img.Pix[i])
			g := float64(img.Pix[i+1])
			bl := float64(img.Pix[i+2])
			sum += 0.299*r + 0.587*g + 0.114*bl
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / count
}

// decodePreviewPoster decodes a single representative poster bitmap from an image or GIF.
// For animated GIFs whose frame 0 is a black fade-in (common in Wallpaper Engine previews),
// it scans forward to pick the first well-lit frame (or the brightest frame overall).
func decodePreviewPoster(path string) (*ui.Bitmap, int, int, error) {
	img, w, h, err := decodePreviewPosterImage(path)
	if err != nil {
		return nil, 0, 0, err
	}
	return ui.NewBitmap(img), w, h, nil
}

func decodePreviewPosterImage(path string) (image.Image, int, int, error) {
	ext := strings.ToLower(filepath.Ext(path))
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()

	if ext == ".gif" {
		anim, err := gif.DecodeAll(f)
		if err != nil {
			return nil, 0, 0, err
		}
		if len(anim.Image) == 0 {
			return nil, 0, 0, fmt.Errorf("gif %q has no frames", path)
		}
		w, h := max(1, anim.Config.Width), max(1, anim.Config.Height)
		canvas := image.NewRGBA(image.Rect(0, 0, w, h))
		var best *image.RGBA
		bestLuma := -1.0
		for i, src := range anim.Image {
			draw.Draw(canvas, src.Bounds(), src, src.Bounds().Min, draw.Over)
			luma := sampleRGBALuma(canvas)
			if i == 0 && luma >= 18 {
				snap := image.NewRGBA(canvas.Bounds())
				copy(snap.Pix, canvas.Pix)
				return snap, w, h, nil
			}
			if luma > bestLuma {
				bestLuma = luma
				snap := image.NewRGBA(canvas.Bounds())
				copy(snap.Pix, canvas.Pix)
				best = snap
			}
			// Once we find a well-lit frame after a dark fade-in, stop early.
			if luma >= 28 && i >= min(len(anim.Image)-1, 3) {
				break
			}
		}
		if best == nil {
			return nil, 0, 0, fmt.Errorf("gif %q produced no usable frame", path)
		}
		return best, w, h, nil
	}

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := img.Bounds()
	return img, max(1, bounds.Dx()), max(1, bounds.Dy()), nil
}

func decodeVideoFirstFrameFFmpeg(ffmpegPath, path string, maxW, maxH int) (image.Image, int, int, error) {
	if strings.TrimSpace(ffmpegPath) == "" {
		return nil, 0, 0, fmt.Errorf("ffmpeg not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	vf := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", max(2, maxW), max(2, maxH))
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-i", path,
		"-frames:v", "1",
		"-vf", vf,
		"-f", "image2pipe",
		"-vcodec", "png",
		"pipe:1",
	)
	configureHiddenExec(cmd)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg != "" {
			return nil, 0, 0, fmt.Errorf("ffmpeg first frame: %w (%s)", err, msg)
		}
		return nil, 0, 0, fmt.Errorf("ffmpeg first frame: %w", err)
	}
	if out.Len() == 0 {
		return nil, 0, 0, fmt.Errorf("ffmpeg returned empty preview for %q", path)
	}
	img, _, err := image.Decode(bytes.NewReader(out.Bytes()))
	if err != nil {
		return nil, 0, 0, err
	}
	b := img.Bounds()
	return img, max(1, b.Dx()), max(1, b.Dy()), nil
}

func decodeVideoFirstFrame(path, ffmpegPath string, maxW, maxH int) (image.Image, int, int, error) {
	img, w, h, mfErr := decodeVideoFirstFrameNative(path, maxW, maxH)
	if mfErr == nil && img != nil {
		return img, w, h, nil
	}
	if strings.TrimSpace(ffmpegPath) != "" {
		if fimg, fw, fh, fErr := decodeVideoFirstFrameFFmpeg(ffmpegPath, path, maxW, maxH); fErr == nil && fimg != nil {
			return fimg, fw, fh, nil
		} else if mfErr == nil {
			return nil, 0, 0, fErr
		} else {
			return nil, 0, 0, fmt.Errorf("mf: %v; ffmpeg: %w", mfErr, fErr)
		}
	}
	return nil, 0, 0, mfErr
}

type pluginBackdropManager struct {
	mu             sync.RWMutex
	entries        []*pluginBackdropEntry
	cacheDir       string
	hostHWND       uintptr
	materialHidden bool
	powerPaused    atomic.Bool
	hidden         atomic.Bool
	ffmpegResolver func() string
	onFrame        func()
}

func (m *pluginBackdropManager) setPowerPaused(paused bool) {
	if m == nil {
		return
	}
	m.powerPaused.Store(paused)
}

func (m *pluginBackdropManager) setHidden(hidden bool) {
	if m == nil {
		return
	}
	m.hidden.Store(hidden)
}

func (m *pluginBackdropManager) syncMainWindowMaterialLocked() {
	wantHidden := false
	for _, e := range m.entries {
		e.mu.RLock()
		isWE := e.effectiveKind == "we-native" && e.weSess != nil
		e.mu.RUnlock()
		if isWE {
			wantHidden = true
			break
		}
	}
	if wantHidden != m.materialHidden && m.hostHWND != 0 {
		m.materialHidden = wantHidden
		setMainBackdropMaterialDisabled(m.hostHWND, wantHidden)
	}
}

func (m *pluginBackdropManager) syncMainWindowMaterial() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncMainWindowMaterialLocked()
}

func newPluginBackdropManager(onFrame func()) *pluginBackdropManager {
	return &pluginBackdropManager{onFrame: onFrame}
}

func (m *pluginBackdropManager) resolveCacheDir() string {
	m.mu.RLock()
	dir := m.cacheDir
	m.mu.RUnlock()
	if strings.TrimSpace(dir) != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "cloudy-wallpaper-pkg")
}

func (m *pluginBackdropManager) resolveFFmpeg() string {
	m.mu.RLock()
	resolver := m.ffmpegResolver
	m.mu.RUnlock()
	if resolver != nil {
		if p := strings.TrimSpace(resolver()); p != "" {
			return p
		}
		return ""
	}
	if p, err := lookPathFFmpeg("ffmpeg"); err == nil && p != "" {
		return p
	}
	return ""
}

func (m *pluginBackdropManager) startVideoPlayback(ent *pluginBackdropEntry, mediaPath string) bool {
	// 1. Prefer true zero-copy D3D11/DXGI hardware decode on Windows (near-0% CPU, 0 RAM readback).
	if m.startD3D11ZeroCopyDecoder(ent, mediaPath) {
		return true
	}
	// 2. Next, use FFmpeg if available (companion plugin, exe dir, or system PATH).
	if ffmpegPath := m.resolveFFmpeg(); ffmpegPath != "" {
		ent.videoEngine = "ffmpeg"
		m.startVideoDecoder(ent, ffmpegPath, mediaPath)
		return true
	}
	// 3. Fallback to CPU Media Foundation reader.
	if m.startNativeVideoDecoder(ent, mediaPath) {
		return true
	}
	ent.videoFallback = true
	return false
}

func (m *pluginBackdropManager) Set(pluginID string, spec v12plugin.HostBackdropSpec) error {
	ent := &pluginBackdropEntry{
		mgr:           m,
		pluginID:      pluginID,
		spec:          spec,
		effectiveKind: spec.Kind,
		startedAt:     time.Now(),
	}
	ent.markPainted(ent.startedAt)
	switch spec.Kind {
	case "shader":
		sh, err := shader.Compile(spec.ShaderSource)
		if err != nil {
			return fmt.Errorf("compile backdrop shader: %w", err)
		}
		ent.compiledShader = sh
	case "image":
		frames, delays, w, h, luma, hasLuma, err := decodeMediaFileFramesWithLuma(spec.Path)
		if err != nil {
			return fmt.Errorf("decode backdrop image: %w", err)
		}
		ent.frames, ent.frameDelays, ent.frameW, ent.frameH = frames, delays, w, h
		ent.rawLuma, ent.hasLuma = luma, hasLuma
	case "video":
		if strings.EqualFold(filepath.Ext(spec.Path), ".gif") {
			frames, delays, w, h, err := decodeMediaFileFrames(spec.Path)
			if err != nil {
				return fmt.Errorf("decode backdrop gif: %w", err)
			}
			ent.effectiveKind = "image"
			ent.frames, ent.frameDelays, ent.frameW, ent.frameH = frames, delays, w, h
			if img, _, _, ierr := decodePreviewPosterImage(spec.Path); ierr == nil {
				if l := sampleImageRelativeLuma(img); l >= 0 {
					ent.rawLuma, ent.hasLuma = l, true
				}
			}
			break
		}
		if strings.TrimSpace(spec.PreviewPath) != "" {
			if img, w, h, err := decodePreviewPosterImage(spec.PreviewPath); err == nil && img != nil {
				if l := sampleImageRelativeLuma(img); l >= 0 {
					ent.rawLuma, ent.hasLuma = l, true
				}
				ent.frames, ent.frameDelays, ent.frameW, ent.frameH = []*ui.Bitmap{ui.NewBitmap(img)}, []time.Duration{0}, w, h
			}
		}
		if !m.startVideoPlayback(ent, spec.Path) {
			if strings.EqualFold(filepath.Ext(spec.PreviewPath), ".gif") {
				if frames, delays, w, h, err := decodeMediaFileFrames(spec.PreviewPath); err == nil && len(frames) > 0 {
					ent.frames, ent.frameDelays, ent.frameW, ent.frameH = frames, delays, w, h
				}
			}
			if len(ent.frames) == 0 {
				return fmt.Errorf("video backdrop requires ffmpeg, native decoder, or a valid previewPath")
			}
		}
	case "scene":
		loadPreview := func() {
			if len(ent.frames) > 0 || strings.TrimSpace(spec.PreviewPath) == "" {
				return
			}
			if frames, delays, w, h, err := decodeMediaFileFrames(spec.PreviewPath); err == nil {
				ent.frames, ent.frameDelays, ent.frameW, ent.frameH = frames, delays, w, h
			}
		}
		// Immediately show preview/fallback media while optionally launching native wallpaper64.exe
		// in the background (Mineradio-paused route: 0ms UI freeze, full particles/shaders/audio-reactive!).
		m.mu.RLock()
		hostHWND := m.hostHWND
		m.mu.RUnlock()
		if hostHWND != 0 && hasWallpaperEngineCandidate(spec.Path) {
			loadPreview()
			ent.effectiveKind = "image"
			weCtx, weCancel := context.WithCancel(context.Background())
			ent.weCancel = weCancel
			ent.weStarting = true
			pkgPath := spec.Path
			cacheDir := m.resolveCacheDir()
			go func() {
				if weCtx.Err() != nil {
					return
				}
				sess, ok := startNativeWEScene(ent, hostHWND, pkgPath, cacheDir, func() {
					m.syncMainWindowMaterial()
					if m.onFrame != nil {
						m.onFrame()
					}
				})
				if !ok || sess == nil {
					return
				}
				if weCtx.Err() != nil {
					sess.stop()
					return
				}
				ent.mu.Lock()
				ent.weSess = sess
				ent.weStarting = false
				ent.effectiveKind = "we-native"
				ent.videoEngine = "wallpaper64"
				ent.mu.Unlock()
				m.syncMainWindowMaterial()
				if m.onFrame != nil {
					m.onFrame()
				}
			}()
			break
		}
		media, err := v12plugin.ExtractScenePkgMedia(spec.Path, m.resolveCacheDir())
		if err == nil {
			switch media.Kind {
			case "video":
				loadPreview()
				ent.effectiveKind = "video"
				if !m.startVideoPlayback(ent, media.Path) && len(ent.frames) == 0 {
					return fmt.Errorf("scene video playback failed and no preview image is available")
				}
			case "image":
				if frames, delays, w, h, decErr := decodeMediaFileFrames(media.Path); decErr == nil && len(frames) > 0 {
					ent.effectiveKind = "image"
					ent.frames, ent.frameDelays, ent.frameW, ent.frameH = frames, delays, w, h
				} else {
					ent.effectiveKind = "image"
					loadPreview()
				}
			default:
				ent.effectiveKind = "image"
				loadPreview()
			}
		} else {
			ent.effectiveKind = "image"
			loadPreview()
		}
		if ent.effectiveKind == "image" && len(ent.frames) == 0 {
			if err != nil {
				return fmt.Errorf("extract scene backdrop: %w", err)
			}
			return fmt.Errorf("scene package has no embedded playable media or preview image")
		}
	default:
		return fmt.Errorf("unsupported backdrop kind %q", spec.Kind)
	}

	m.mu.Lock()
	var replaced *pluginBackdropEntry
	kept := make([]*pluginBackdropEntry, 0, len(m.entries)+1)
	for _, cur := range m.entries {
		if cur.pluginID == pluginID && cur.spec.ID == spec.ID {
			replaced = cur
			continue
		}
		kept = append(kept, cur)
	}
	kept = append(kept, ent)
	m.entries = kept
	m.syncMainWindowMaterialLocked()
	m.mu.Unlock()

	if replaced != nil {
		replaced.stopVideo()
	}
	if m.onFrame != nil {
		m.onFrame()
	}
	return nil
}

func (m *pluginBackdropManager) startVideoDecoder(ent *pluginBackdropEntry, ffmpegPath, mediaPath string) {
	ctx, cancel := context.WithCancel(context.Background())
	fps := ent.spec.VideoFPS()
	dispW, dispH := m.targetDisplaySize()
	maxEdge := max(dispW, dispH)
	if maxEdge > pluginVideoHardMax {
		scale := float64(pluginVideoHardMax) / float64(maxEdge)
		dispW = int(float64(dispW)*scale + 0.5)
		dispH = int(float64(dispH)*scale + 0.5)
	}
	w := max(2, dispW&^1)
	h := max(2, dispH&^1)
	// Apply the cap before scaling. Avoid duplicating low-rate source frames.
	rate := fmt.Sprintf("fps='if(gt(source_fps,0),min(source_fps,%d),%d)'", fps, fps)
	vf := fmt.Sprintf("%s,scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", rate, w, h, w, h)
	if ent.spec.Fit == "contain" {
		vf = fmt.Sprintf("%s,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", rate, w, h, w, h)
	}
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-stream_loop", "-1",
		// Pace decoding at the source rate. Draining the whole file as fast
		// as possible makes the latest-frame buffer jump when the loop
		// reopens the demuxer at EOF.
		"-re",
		"-fflags", "+genpts",
		"-i", mediaPath,
		"-an",
		"-vf", vf,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"pipe:1",
	)
	configureHiddenExec(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		ent.videoFallback = true
		return
	}
	if err := cmd.Start(); err != nil {
		cancel()
		ent.videoFallback = true
		return
	}
	ent.mu.Lock()
	ent.cancelVideo = cancel
	ent.videoCmd = cmd
	ent.videoStarted = true
	ent.mu.Unlock()

	frameBytes := w * h * 4
	go func() {
		defer func() {
			_ = stdout.Close()
			_ = cmd.Wait()
		}()
		for {
			if ctx.Err() != nil {
				return
			}
			// Read straight into a fresh frame: one allocation per frame, not two
			// (display-sized frames are ~15 MB; the old read+copy doubled GC pressure).
			pix := make([]byte, frameBytes)
			if _, err := io.ReadFull(stdout, pix); err != nil {
				ent.mu.Lock()
				ent.videoFallback = true
				ent.mu.Unlock()
				return
			}
			if ent.isIdle(time.Now()) {
				// Hidden / other tab: keep draining the pipe but do not upload.
				continue
			}
			img := &image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
			bmp := ui.NewBitmap(img)
			ent.mu.Lock()
			ent.videoFrame = bmp
			ent.videoW = w
			ent.videoH = h
			ent.mu.Unlock()
			if m.onFrame != nil {
				m.onFrame()
			}
		}
	}()
}

func (m *pluginBackdropManager) Clear(pluginID, id string) {
	m.mu.Lock()
	var stopped []*pluginBackdropEntry
	kept := m.entries[:0]
	for _, cur := range m.entries {
		if cur.pluginID == pluginID && cur.spec.ID == id {
			stopped = append(stopped, cur)
			continue
		}
		kept = append(kept, cur)
	}
	m.entries = slices.Clone(kept)
	m.syncMainWindowMaterialLocked()
	m.mu.Unlock()
	for _, s := range stopped {
		s.stopVideo()
	}
	if len(stopped) > 0 && m.onFrame != nil {
		m.onFrame()
	}
}

func (m *pluginBackdropManager) ClearPlugin(pluginID string) {
	m.mu.Lock()
	var stopped []*pluginBackdropEntry
	kept := m.entries[:0]
	for _, cur := range m.entries {
		if cur.pluginID == pluginID {
			stopped = append(stopped, cur)
			continue
		}
		kept = append(kept, cur)
	}
	m.entries = slices.Clone(kept)
	m.syncMainWindowMaterialLocked()
	m.mu.Unlock()
	for _, s := range stopped {
		s.stopVideo()
	}
	if len(stopped) > 0 && m.onFrame != nil {
		m.onFrame()
	}
}

func (m *pluginBackdropManager) StopAll() {
	m.mu.Lock()
	stopped := m.entries
	m.entries = nil
	m.syncMainWindowMaterialLocked()
	m.mu.Unlock()
	for _, s := range stopped {
		s.stopVideo()
	}
}

func (m *pluginBackdropManager) activeFor(target string) *pluginBackdropEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].targets(target) {
			return m.entries[i]
		}
	}
	return nil
}

func (m *pluginBackdropManager) HasTarget(target string) bool {
	return m.activeFor(target) != nil
}

func (a *app) wallpaperCacheDir() string {
	if a.settings.path != "" && isUnderTempDir(a.settings.path) {
		return filepath.Join(filepath.Dir(a.settings.path), "wallpaper-pkg-cache")
	}
	if dir, err := mygo.App.Path(mygo.PathCache); err == nil && dir != "" {
		return filepath.Join(dir, "wallpaper-pkg")
	}
	return filepath.Join(os.TempDir(), "cloudy-wallpaper-pkg")
}

var companionFFmpegPluginIDs = []string{
	"cloudy.media.ffmpeg",
	"community.ffmpeg-mini",
}

func regularFileExists(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular()
}

func (a *app) resolveFFmpegPath() string {
	exeName := "ffmpeg"
	if runtime.GOOS == "windows" {
		exeName = "ffmpeg.exe"
	}
	// 1. Companion prerequisite plugin (only when installed & enabled).
	if pdir := strings.TrimSpace(a.v12PluginsDir()); pdir != "" {
		for _, id := range companionFFmpegPluginIDs {
			if a.isV12PluginDisabled(id) {
				continue
			}
			pluginDir := filepath.Join(pdir, id)
			if !regularFileExists(filepath.Join(pluginDir, "manifest.json")) {
				continue
			}
			cand := filepath.Join(pluginDir, "bin", exeName)
			if regularFileExists(cand) {
				return cand
			}
		}
	}
	// 2. Same directory as the running executable.
	if exe, err := executablePath(); err == nil && strings.TrimSpace(exe) != "" {
		cand := filepath.Join(filepath.Dir(exe), exeName)
		if regularFileExists(cand) {
			return cand
		}
	}
	// 3. System PATH.
	if p, err := lookPathFFmpeg("ffmpeg"); err == nil && p != "" {
		return p
	}
	return ""
}

var pluginBackdropsMu sync.Mutex

func (a *app) ensurePluginBackdrops() *pluginBackdropManager {
	pluginBackdropsMu.Lock()
	defer pluginBackdropsMu.Unlock()
	if a.pluginBackdrops == nil {
		a.pluginBackdrops = newPluginBackdropManager(func() {
			// Thread-safe & coalesced: only invalidate the main window instead of
			// calling a.post(a.redraw), which ran syncThumbs() and invalidated all 6 windows twice.
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}
	cacheDir := a.wallpaperCacheDir()
	hwnd := atomic.LoadUintptr(&a.hostHWND)
	a.pluginBackdrops.mu.Lock()
	a.pluginBackdrops.cacheDir = cacheDir
	a.pluginBackdrops.ffmpegResolver = a.resolveFFmpegPath
	if hwnd != 0 {
		a.pluginBackdrops.hostHWND = hwnd
	}
	a.pluginBackdrops.mu.Unlock()
	return a.pluginBackdrops
}

func (a *app) stopPluginBackdrops() {
	if a.pluginBackdrops != nil {
		a.pluginBackdrops.StopAll()
	}
}

func (a *app) hasPluginBackdrop(target string) bool {
	return a.pluginBackdrops != nil && a.pluginBackdrops.HasTarget(target)
}

func (a *app) hasActivePluginVideoBackdrop() bool {
	m := a.pluginBackdrops
	if m == nil || m.hidden.Load() || m.powerPaused.Load() {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.entries {
		e.mu.RLock()
		kind := e.effectiveKind
		e.mu.RUnlock()
		if kind == "video" || kind == "we-native" {
			return true
		}
	}
	return false
}

// sharedPluginBackdrop returns the active entry when both home and nowplaying
// resolve to the exact same plugin backdrop, allowing the root layer to paint
// it once instead of twice during Now Playing transitions.
func (a *app) sharedPluginBackdrop() *pluginBackdropEntry {
	if a.pluginBackdrops == nil {
		return nil
	}
	home := a.pluginBackdrops.activeFor("home")
	if home == nil {
		return nil
	}
	if a.pluginBackdrops.activeFor("nowplaying") == home {
		return home
	}
	return nil
}

func (a *app) paintSharedRootBackdrop(root ui.Element, ent *pluginBackdropEntry) {
	if ent == nil {
		return
	}
	deep := a.pal.bg
	fog := a.pal.accent
	light := !a.pal.dark
	k := clamp01(a.npK)
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		a.paintPluginBackdropEntry(p, r, ent, deep, fog, 1, false)
		if light && k < 1 {
			p.Fill(r, white.Alpha(0.18*(1-k)), 0)
		}
	})
}

func containMediaRect(dst ui.Rect, srcW, srcH int) ui.Rect {
	if dst.W <= 0 || dst.H <= 0 || srcW <= 0 || srcH <= 0 {
		return dst
	}
	scale := min(dst.W/float32(srcW), dst.H/float32(srcH))
	w, h := float32(srcW)*scale, float32(srcH)*scale
	return ui.Rect{
		X: dst.X + (dst.W-w)/2,
		Y: dst.Y + (dst.H-h)/2,
		W: w,
		H: h,
	}
}

func (a *app) paintPluginBackdropEntry(p *ui.Painter, r ui.Rect, ent *pluginBackdropEntry, deep, fog ui.Color, opacity float32, lightVeil bool) {
	if ent == nil {
		return
	}
	now := p.Now()
	wallNow := time.Now()
	ent.markPainted(wallNow)
	playing := a.pl != nil && a.pl.Playing()
	paused := a.backdropPausedByPowerSaver() || (ent.spec.PauseWhenAudioPaused && !playing)
	alpha := float32(ent.spec.Opacity) * opacity
	if alpha <= 0 {
		return
	}

	ent.mu.RLock()
	effKind := ent.effectiveKind
	vidEng := ent.videoEngine
	vidW, vidH := ent.videoW, ent.videoH
	ent.mu.RUnlock()

	if vidEng == "d3d11-mf" {
		ns := wallNow.UnixNano()
		if prev := ent.uiStatLastNano.Swap(ns); prev > 0 {
			gapMs := (ns - prev) / 1e6
			for {
				cur := ent.uiStatMaxGapMs.Load()
				if gapMs <= cur || ent.uiStatMaxGapMs.CompareAndSwap(cur, gapMs) {
					break
				}
			}
		}
		ent.uiStatFrames.Add(1)
		startNs := ent.uiStatStartNano.Load()
		if startNs == 0 {
			ent.uiStatStartNano.CompareAndSwap(0, ns)
		} else if elapsed := time.Duration(ns - startNs); elapsed >= 5*time.Second {
			if ent.uiStatStartNano.CompareAndSwap(startNs, ns) {
				frames := ent.uiStatFrames.Swap(0)
				maxGap := ent.uiStatMaxGapMs.Swap(0)
				diag.Note("backdrop-ui: fps=%.1f frames=%d maxGapMs=%d out=%dx%d",
					float64(frames)/elapsed.Seconds(), frames, maxGap, vidW, vidH)
			}
		}
	}

	switch effKind {
	case "we-native":
		// Live Wallpaper Engine window is composited directly behind this transparent
		// DirectComposition window via DwmRegisterThumbnail (0% CPU copy, full native scene).
		if ent.spec.Dim > 0 {
			p.Fill(r, ui.RGBA(0, 0, 0, float32(ent.spec.Dim)*alpha), 0)
		}
	case "shader":
		if ent.compiledShader == nil {
			return
		}
		if !paused && p.Accelerated() {
			dt := now.Sub(ent.lastTick).Seconds()
			if ent.lastTick.IsZero() || dt <= 0 || dt > 0.25 {
				dt = 1.0 / 30
			}
			ent.drift += dt
		}
		ent.lastTick = now
		bass := float32(0)
		if playing && a.pl != nil {
			if lv, live := a.pl.Levels(); live {
				var sum float32
				for i := range min(6, player.Bands) {
					sum += lv[i]
				}
				bass = min(1, sum/6)
			}
		}
		uniforms := map[string]any{
			"Time": float32(ent.drift),
			"Bass": bass,
			"Deep": deep,
			"Fog":  fog,
		}
		ent.compiledShader.Draw(p, r, shader.Options{Uniforms: uniforms})
		if ent.spec.Dim > 0 {
			p.Fill(r, ui.RGBA(0, 0, 0, float32(ent.spec.Dim)*alpha), 0)
		}
		if !paused && p.Accelerated() {
			p.After(backdropFrame)
		}
	case "image", "video":
		bmp, bw, bh, animate := ent.currentBitmap(now, paused)
		if bmp == nil {
			return
		}
		dst := coverRect(r, float32(bw), float32(bh))
		if ent.spec.Fit == "contain" {
			dst = containMediaRect(r, bw, bh)
		}
		p.Clip(r, 0, func() {
			p.ImageRegion(bmp, ui.Rect{}, dst, ui.ImageOptions{Tint: white.Alpha(alpha)})
		})
		if ent.spec.Dim > 0 {
			p.Fill(r, ui.RGBA(0, 0, 0, float32(ent.spec.Dim)*alpha), 0)
		}
		if animate {
			ent.mu.RLock()
			eng := ent.videoEngine
			ent.mu.RUnlock()
			// Video decoders wake the UI on frame delivery. Animated images need a timer.
			if eng == "" || ent.mgr == nil || ent.mgr.onFrame == nil {
				fps := ent.spec.VideoFPS()
				p.After(time.Second / time.Duration(fps))
			}
		}
	}
	if lightVeil {
		p.Fill(r, white.Alpha(0.18), 0)
	}
}

func (a *app) pluginHomeBackdrop(page ui.Element) {
	ent := a.pluginBackdrops.activeFor("home")
	if ent == nil {
		return
	}
	deep := a.pal.bg
	fog := a.pal.accent
	light := !a.pal.dark
	page.Draw(func(p *ui.Painter, r ui.Rect) {
		a.paintPluginBackdropEntry(p, r, ent, deep, fog, 1, light)
	})
}

func (a *app) pluginNowPlayingBackdrop(c *ui.Context, art *artwork, tint ui.Color, opacity float32) bool {
	if a.sharedPluginBackdrop() != nil {
		return true
	}
	ent := a.pluginBackdrops.activeFor("nowplaying")
	if ent == nil {
		return false
	}
	deep, fog := backdropColors(tint)
	if art != nil && len(art.palette) >= 2 {
		fog = art.palette[1]
	}
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		a.paintPluginBackdropEntry(p, r, ent, deep, fog, opacity, false)
	})
	return true
}
