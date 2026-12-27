package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/diag"
)

// Set only by the diagnostic build, independent of display compatibility.
var gpuTraceBuild string
var gpuTrace atomic.Pointer[traceSession]
var openTraceCounter func() (gpuReader, error)

type gpuReader interface {
	sample() (gpuLoad, error)
	close()
}
type gpuLoad struct {
	engines                          int
	d3, decode, process, copy, other float64
	otherKind                        string
}

func (g *gpuLoad) add(kind string, v float64) {
	g.engines++
	dst := &g.other
	switch strings.ToLower(kind) {
	case "3d", "graphics":
		dst = &g.d3
	case "videodecode", "video decode":
		dst = &g.decode
	case "videoprocessing", "videoprocess", "video processing":
		dst = &g.process
	case "copy":
		dst = &g.copy
	default:
		if v > g.other {
			g.otherKind = kind
		}
	}
	*dst = max(*dst, v)
}

type traceSession struct {
	lines      chan string
	stop, done chan struct{}
	dropped    atomic.Uint64
	scroll     atomic.Int64
	// Only the main view accesses these fields.
	last traceView
}
type traceView struct {
	transition                                            string
	page                                                  pageKind
	pane                                                  int
	tab                                                   settingsCategory
	np, settings, playing, hidden, occluded, power, glass bool
	w, h                                                  int
}

func traceNote(format string, args ...any) {
	t := gpuTrace.Load()
	if t == nil {
		return
	}
	line := time.Now().Format("2006-01-02 15:04:05.000 ") + fmt.Sprintf(format, args...) + "\n"
	select {
	case t.lines <- line:
	default:
		t.dropped.Add(1)
	}
}

func traceRender(format string, args ...any) {
	// No shader names, errors, user captions, media paths or typed text.
	switch {
	case strings.HasPrefix(format, "input: scroll"):
		t := gpuTrace.Load()
		if t == nil {
			return
		}
		now := time.Now().UnixMilli()
		if now-t.scroll.Load() < 200 {
			return
		}
		t.scroll.Store(now)
	case strings.HasPrefix(format, "input: pointer"), strings.HasPrefix(format, "d3d11: id=") && !strings.Contains(format, "adapter="):
	case strings.HasPrefix(format, "render: ready"):
	default:
		return
	}
	traceNote(format, args...)
}

func (a *app) traceViewState(c *ui.Context) {
	t := gpuTrace.Load()
	if t == nil {
		return
	}
	w, h := c.Size()
	v := traceView{page: a.route.page, pane: a.npPane, tab: a.settingsView.tab, np: a.npOpen, settings: a.settingsView.open, playing: a.pl != nil && a.pl.Playing(), hidden: a.mainHidden, occluded: a.mainOccluded, power: a.settings.saving(), glass: a.settings.playerGlass(), w: int(w), h: int(h)}
	v.transition = a.npTransition()
	if v == t.last {
		return
	}
	t.last = v
	traceNote("view page=%d nowPlaying=%t pane=%d analysis=%t settings=%t tab=%d playing=%t hidden=%t occluded=%t saving=%t barGlass=%t size=%dx%d transition=%q", v.page, v.np, v.pane, v.np && v.pane == paneAnalysis, v.settings, v.tab, v.playing, v.hidden, v.occluded, v.power, v.glass, v.w, v.h, v.transition)
}

func startGPUTrace() func() {
	if gpuTraceBuild == "" || openTraceCounter == nil {
		return func() {}
	}
	exe, err := os.Executable()
	if err != nil {
		return func() {}
	}
	path := filepath.Join(filepath.Dir(exe), "gpu-trace.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		path = filepath.Join(filepath.Dir(diag.Path()), "gpu-trace.log")
		f, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			diag.Note("gpu-trace unavailable")
			return func() {}
		}
	}
	t := &traceSession{lines: make(chan string, 512), stop: make(chan struct{}), done: make(chan struct{})}
	gpuTrace.Store(t)
	ui.SetGPUTrace(traceRender)
	traceNote("start build=%s pid=%d sampleMs=250 units=percent perEngineClass=max", gpuTraceBuild, os.Getpid())
	go t.write(f, path)
	return func() {
		ui.SetGPUTrace(nil)
		gpuTrace.Store(nil)
		close(t.stop)
		select {
		case <-t.done:
		case <-time.After(time.Second):
		}
	}
}

func (t *traceSession) write(f *os.File, path string) {
	defer close(t.done)
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var size int64
	if info, err := f.Stat(); err == nil {
		size = info.Size()
	}
	put := func(line string) {
		if f == nil {
			return
		}
		if size >= 16<<20 {
			f.Close()
			if os.Rename(path, path+".1") != nil {
				f = nil
				return
			}
			f, _ = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if f == nil {
				return
			}
			size = 0
		}
		n, _ := f.WriteString(line)
		size += int64(n)
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	var reader gpuReader
	defer func() {
		if reader != nil {
			reader.close()
		}
	}()
	var retry, last time.Time
	for {
		select {
		case line := <-t.lines:
			put(line)
		case <-t.stop:
			for len(t.lines) > 0 {
				put(<-t.lines)
			}
			put(time.Now().Format("2006-01-02 15:04:05.000 ") + "stop\n")
			return
		case <-tick.C:
			now := time.Now()
			if n := t.dropped.Swap(0); n > 0 {
				traceNote("dropped=%d", n)
			}
			if reader == nil {
				if now.Before(retry) {
					continue
				}
				var err error
				reader, err = openTraceCounter()
				if err != nil {
					traceNote("gpu unavailable=%v", err)
					retry = now.Add(5 * time.Second)
					continue
				}
				// Counter discovery can take longer than a sample. Discard any
				// queued tick and count from the actual priming read.
				last = time.Now()
				tick.Reset(250 * time.Millisecond)
				continue
			}
			g, err := reader.sample()
			if err != nil {
				traceNote("gpu unavailable=%v", err)
				reader.close()
				reader = nil
				retry = now.Add(2 * time.Second)
				continue
			}
			if g.engines == 0 {
				traceNote("gpu no-pid-samples")
			} else {
				traceNote("gpu ms=%d 3D=%.2f decode=%.2f process=%.2f copy=%.2f other=%.2f peak=%.2f engines=%d otherKind=%q", now.Sub(last).Milliseconds(), g.d3, g.decode, g.process, g.copy, g.other, max(g.d3, g.decode, g.process, g.copy, g.other), g.engines, g.otherKind)
			}
			last = now
		}
	}
}
