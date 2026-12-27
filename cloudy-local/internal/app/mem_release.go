package app

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"runtime/pprof"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/source/lx"
)

// Left to itself, Go collects an idle heap only every two minutes, and
// gives the pages it frees back to Windows slowly, keeping a heap's worth
// more than it uses; the renderer frees a canvas's texture only once the
// canvas is collected. So what a page or a view took stays counted
// against the app long after it goes. debug.FreeOSMemory collects at once
// and hands the free pages back: the app calls it when it is quiet.
const (
	// releaseDelay is how long after a heavy view goes (Now Playing
	// closed, the desk lyrics or the mini player shut) that the memory
	// goes back: past the frames that let go of it, and late enough that
	// turning it on and off again in quick turns pays once.
	releaseDelay = 1500 * time.Millisecond
	// hiddenDelay is how long after the window hides or minimizes: past
	// the two seconds after which its renderer frees its frame.
	hiddenDelay = 2500 * time.Millisecond
	// blurDelay is how long after the window loses the focus to another.
	blurDelay = 3 * time.Second
	// pageDelay is how long after the last change of page, browsing having
	// stopped there.
	pageDelay = 5 * time.Second
	// startupGrace leaves the first moments after launch free of GC trimming
	// and working-set shrinking so window/cover/font loading stays smooth.
	startupGrace = 10 * time.Second
	// trimGap throttles gentle foreground working-set trims.
	trimGap = 15 * time.Second
	// gentleWSHigh/gentleWSTarget bound active foreground working-set drift
	// without emptying the whole working set down to a few megabytes.
	gentleWSHigh       = 105 << 20
	gentleWSTarget     = 76 << 20
	gentleWSStepHigh   = 200 << 20
	gentleWSStepTarget = 150 << 20
	softCap            = 230 << 20
	// quietEvery is how often the app checks whether unused memory or excess
	// working-set pages should be released; mem-diag logs stay on a 30s cadence.
	quietEvery = 15 * time.Second
	// quietGap and eventGap are how long after memory last went back that
	// such a look, or a blur or page change, may send it back again.
	quietGap = 30 * time.Second
	eventGap = 10 * time.Second
	// quietWorth and eventWorth are the least memory that sending back
	// takes, for a look or for a blur or page change to do it.
	quietWorth         = 16 << 20
	eventWorth         = 10 << 20
	idleUnrelWorth     = 32 << 20
	defaultMemoryLimit = 384 << 20
	minimizeDeepDelay  = 10 * time.Second
)

// Package-level hooks & floor (kept off app struct to avoid copylocks in tests).
var (
	releaseLow       uint64 = 60 << 20
	heapKept         atomic.Uint64
	processWorkingSet = workingSet
	trimWorkingSetFn  = trimWorkingSetTo
)

// memRelease is when memory last went back, and the release on its way.
type memRelease struct {
	t            *time.Timer
	minTimer     *time.Timer
	pending      bool
	trimDue      bool
	backgrounded uint32 // atomic bool without noCopy so value copies in tests stay clean
	worth        uint64 // the least memory the release on its way needs to get back; 0, any
	last         time.Time
	lastTrim     time.Time
	lastDiag     time.Time
	count        int // how many times memory went back, for the mem scene
}

func (m *memRelease) setBackgrounded(v bool) {
	var n uint32
	if v {
		n = 1
	}
	atomic.StoreUint32(&m.backgrounded, n)
}

func (m *memRelease) isBackgrounded() bool {
	return atomic.LoadUint32(&m.backgrounded) != 0
}

// releaseSoon gives back the memory of a view just gone, once
// releaseDelay passes with no other release asked for. Call it on the
// main thread, as all of these.
func (a *app) releaseSoon() { a.releaseAfter(releaseDelay, 0) }

// releaseAfter gives back the memory the app no longer uses, once d
// passes with no other release asked for, if at least worth bytes of it
// would go (any for 0) and, unless worth is 0, eventGap passed since it
// last went back.
func (a *app) releaseAfter(d time.Duration, worth uint64) {
	m := &a.mem
	if m.pending {
		m.worth = min(m.worth, worth)
	} else {
		m.pending, m.worth = true, worth
	}
	if a.win == nil {
		// No window, no main thread to run it on: as in tests.
		return
	}
	if m.t == nil {
		m.t = time.AfterFunc(d, func() { mygo.RunOnMain(a.releaseDue) })
	} else {
		m.t.Reset(d)
	}
}

// inStartupGrace reports whether the app is still inside the initial startup
// window where foreground GC/working-set trimming would cause stutter.
func (a *app) inStartupGrace() bool {
	return !a.startupCache.bootStart.IsZero() && time.Since(a.startupCache.bootStart) < startupGrace
}

// releaseDue runs the release on its way, when its time comes.
func (a *app) releaseDue() {
	m := &a.mem
	if !m.pending {
		return
	}
	if a.inStartupGrace() && !m.isBackgrounded() {
		m.pending = false
		return
	}
	if a.npMoving() {
		// Opening or closing Now Playing allocates as it goes: once it
		// stops.
		if m.t != nil {
			m.t.Reset(time.Second)
		}
		return
	}
	m.pending = false
	if m.worth > 0 && (time.Since(m.last) < eventGap || reclaimable() < m.worth) {
		return
	}
	a.freeOSMemory()
}

// trimHigh keeps foreground resident memory from drifting high by asking
// Windows to trim only excess pages down to gentleWSTarget (in two steps if
// above gentleWSStepHigh). It skips startup, transitions, backgrounded state,
// and active video backdrops so playback and UI never stutter.
func (a *app) trimHigh() {
	m := &a.mem
	if a.inStartupGrace() || a.npMoving() || m.isBackgrounded() || a.hasActivePluginVideoBackdrop() || time.Since(m.lastTrim) < trimGap {
		return
	}
	ws := processWorkingSet()
	if ws == 0 || ws < gentleWSHigh {
		return
	}
	target := uint64(gentleWSTarget)
	if ws > gentleWSStepHigh {
		target = gentleWSStepTarget
	}
	if trimWorkingSetFn(target) {
		m.lastTrim = time.Now()
		return
	}
	if time.Since(m.last) >= quietGap {
		a.freeOSMemory()
		m.lastTrim = time.Now()
	}
}

// quietCheck gives back the memory piled up, unused, when quietEvery
// finds quietWorth of it quietGap after it last went back.
func (a *app) quietCheck() {
	a.syncSystemPowerSaver()
	ws := processWorkingSet()
	now := time.Now()
	if a.mem.lastDiag.IsZero() || now.Sub(a.mem.lastDiag) >= 30*time.Second {
		a.mem.lastDiag = now
		a.noteDisplay("30s")
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		var idleUnrel uint64
		if ms.HeapIdle > ms.HeapReleased {
			idleUnrel = ms.HeapIdle - ms.HeapReleased
		}
		diag.Note("mem-diag: goAllocMB=%.1f heapInuseMB=%.1f heapIdleMB=%.1f heapRelMB=%.1f idleUnrelMB=%.1f goHeapSysMB=%.1f goStackMB=%.1f goSysMB=%.1f wsMB=%.1f numGC=%d numG=%d",
			float64(ms.HeapAlloc)/(1<<20),
			float64(ms.HeapInuse)/(1<<20),
			float64(ms.HeapIdle)/(1<<20),
			float64(ms.HeapReleased)/(1<<20),
			float64(idleUnrel)/(1<<20),
			float64(ms.HeapSys)/(1<<20),
			float64(ms.StackSys)/(1<<20),
			float64(ms.Sys)/(1<<20),
			float64(ws)/(1<<20),
			ms.NumGC,
			runtime.NumGoroutine(),
		)
		maybeDumpHeapProfile()
	}
	if a.inStartupGrace() {
		return
	}
	if ws >= gentleWSHigh {
		a.trimHigh()
	}
	m := &a.mem
	if m.pending || a.npMoving() || time.Since(m.last) < quietGap || (!m.isBackgrounded() && ws > 0 && ws < releaseLow) {
		return
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	var idleUnrel uint64
	if ms.HeapIdle > ms.HeapReleased {
		idleUnrel = ms.HeapIdle - ms.HeapReleased
	}
	if reclaimable() < quietWorth && idleUnrel < idleUnrelWorth && ws < softCap {
		return
	}
	a.freeOSMemory()
}

func maybeDumpHeapProfile() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dir == "" {
		return
	}
	trig := filepath.Join(dir, "dump-heap.trigger")
	if _, err := os.Stat(trig); err != nil {
		return
	}
	_ = os.Remove(trig)
	outPath := filepath.Join(dir, "heap.pprof")
	go func() {
		runtime.GC()
		f, err := os.Create(outPath)
		if err != nil {
			diag.Note("mem-diag: heap profile create failed: %v", err)
			return
		}
		err = pprof.WriteHeapProfile(f)
		_ = f.Close()
		if err != nil {
			diag.Note("mem-diag: heap profile write failed: %v", err)
			return
		}
		diag.Note("mem-diag: wrote heap profile to %s", outPath)
	}()
}

// watchQuiet has quietCheck look every quietEvery for as long as the app
// runs.
func (a *app) watchQuiet() {
	// Set a soft memory limit with headroom for active lossless playback, 4K
	// video backdrops, and Analysis so GC does not thrash during transitions;
	// idle/hidden release paths keep resting memory low (respect explicit
	// GOMEMLIMIT/GOGC overrides).
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(defaultMemoryLimit)
	}
	go func() {
		for range time.Tick(quietEvery) {
			mygo.RunOnMain(a.quietCheck)
		}
	}()
}

// scheduleMinimizeDeepRelease promotes a window that stays minimized past
// minimizeDeepDelay to the full tray release path (views, furigana, LX cache,
// art trim, FreeOSMemory, and working-set trim).
func (a *app) scheduleMinimizeDeepRelease() {
	m := &a.mem
	if a.win == nil {
		return
	}
	if m.minTimer == nil {
		m.minTimer = time.AfterFunc(minimizeDeepDelay, func() {
			mygo.RunOnMain(func() {
				if m.isBackgrounded() {
					a.releaseHidden(true)
				}
			})
		})
	} else {
		m.minTimer.Reset(minimizeDeepDelay)
	}
}

func (a *app) cancelMinimizeDeepRelease() {
	if a.mem.minTimer != nil {
		a.mem.minTimer.Stop()
	}
	a.mem.trimDue = false
}

// releaseHidden lets go of what a hidden window has no use for, then gives
// the memory back: hidden to the tray (or minimized past minimizeDeepDelay),
// the covers asked for least recently beyond hiddenArtLimit too, and what the
// window drew (releaseViews). Newly minimized windows keep them briefly in
// case they are restored immediately.
func (a *app) releaseHidden(tray bool) {
	if a.pluginBackdrops != nil {
		a.pluginBackdrops.setHidden(true)
	}
	if tray {
		a.art.setHidden(true)
		a.releaseViews()
		lx.EvictLargeProgramCache()
		furigana.Unload()
		clear(a.furiganaCache)
		a.mem.trimDue = true
	}
	a.trimPageCaches()
	a.trimAutoCache()
	a.releaseAfter(hiddenDelay, 0)
}

// releaseViews lets go of what the window drew, each of it drawn again for
// what it shows when it is back: the backdrop Now Playing paints, the
// record's label and spectrogram, the window a theme change keeps for its
// reveal, and the gallery's previews, a megabyte each.
func (a *app) releaseViews() {
	a.backdropCache = backdropCache{}
	a.desk.lineCache = [2]deskLineCache{}
	clear(a.sweepLaid[:])
	clear(a.furiganaCache)
	a.an.drop()
	if r := a.reveal; r != nil && !r.applied.IsZero() {
		// The theme changed already: the reveal of a window out of sight
		// is over. One not yet applied stays, to apply it.
		a.reveal, r.old = nil, nil
	}
	clear(a.pageGallery.thumbs)
	clear(a.pageGallery.thumbSeen)
}

// hiddenArtLimit is how many bytes of covers the cache keeps while the
// window is hidden to the tray (artDisk keeps fetched bytes on disk).
const hiddenArtLimit = 2 << 20

// setHidden keeps the tray budget in effect even for covers that finish
// loading after the window has gone away.
func (c *artCache) setHidden(hidden bool) {
	c.limit = artLimit
	if hidden {
		c.limit = hiddenArtLimit
		if c.size > c.limit {
			c.trim(c.limit)
		}
	}
}

// npMoving reports whether Now Playing is opening or closing.
func (a *app) npMoving() bool { return a.npK > 0.001 && a.npK < 0.999 }

func (a *app) freeOSMemory() {
	bg := a.mem.isBackgrounded()
	if !bg {
		if a.inStartupGrace() {
			return
		}
		if ws := processWorkingSet(); ws > 0 && ws < releaseLow {
			return
		}
	}
	a.mem.last = time.Now()
	a.mem.count++
	trim := a.mem.trimDue && bg
	a.mem.trimDue = false
	// Off the main thread: collecting takes a few milliseconds that the
	// window's frames need not wait for. Only trim the Windows working set
	// if the window is still hidden or minimized once collection finishes.
	go func() {
		debug.FreeOSMemory()
		if objects, _, free, ok := heapNow(); ok {
			heapKept.Store(objects + free)
		}
		if trim && a.mem.isBackgrounded() {
			trimProcessWorkingSet()
		}
	}()
}

func heapNow() (objects, live, free uint64, ok bool) {
	s := []metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	metrics.Read(s)
	for _, x := range s {
		if x.Value.Kind() != metrics.KindUint64 {
			return 0, 0, 0, false
		}
	}
	return s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Uint64(), true
}

// reclaimable is how many bytes of the heap a collection would free and
// give back: the garbage made since the last one, the pages freed that Go
// still holds, and any growth past the heap size after the last release.
func reclaimable() uint64 {
	objects, live, free, ok := heapNow()
	if !ok {
		return 0
	}
	var garbage, grown uint64
	if objects > live {
		garbage = objects - live
	}
	if kept := heapKept.Load(); kept > 0 && objects+free > kept {
		grown = objects + free - kept
	}
	return max(garbage+free, grown)
}
