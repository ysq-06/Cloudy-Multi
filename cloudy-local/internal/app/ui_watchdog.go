package app

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/diag"
)

type uiStallWatchdog struct {
	interval  time.Duration
	threshold time.Duration
	cooldown  time.Duration
	probe     func(func())
	dumpStack func() []byte
	logf      func(string, ...any)

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func newUIStallWatchdog(interval, threshold, cooldown time.Duration, probe func(func()), dumpStack func() []byte, logf func(string, ...any)) *uiStallWatchdog {
	return &uiStallWatchdog{
		interval:  interval,
		threshold: threshold,
		cooldown:  cooldown,
		probe:     probe,
		dumpStack: dumpStack,
		logf:      logf,
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
	}
}

func (w *uiStallWatchdog) start() {
	go w.run()
}

func (w *uiStallWatchdog) stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
}

func (w *uiStallWatchdog) run() {
	defer close(w.doneCh)
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	pong := make(chan struct{}, 1)
	var lastDump time.Time

	for {
		select {
		case <-w.stopCh:
			return
		case <-ticker.C:
		}

		// Clear any stale reply before issuing the next heartbeat.
		select {
		case <-pong:
		default:
		}

		sentMono := time.Now()
		sentWall := sentMono.Round(0)
		w.probe(func() {
			select {
			case pong <- struct{}{}:
			default:
			}
		})

		timer := time.NewTimer(w.threshold)
		select {
		case <-pong:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-w.stopCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-timer.C:
		}

		mono := time.Since(sentMono)
		wall := time.Now().Round(0).Sub(sentWall)
		// Skip false alarms caused by OS sleep/hibernate clock jumps.
		sleepJump := wall-mono > 5*time.Second
		if !sleepJump && (lastDump.IsZero() || time.Since(lastDump) >= w.cooldown) {
			lastDump = time.Now()
			stack := extractMainGoroutineStack(w.dumpStack(), 10)
			w.logf("ui-stall: main-thread unresponsive waited=%dms goroutines=%d stack=%s", mono.Milliseconds(), runtime.NumGoroutine(), stack)
		}

		select {
		case <-pong:
			if !sleepJump {
				w.logf("ui-stall: main-thread recovered after=%dms", time.Since(sentMono).Milliseconds())
			}
		case <-w.stopCh:
			return
		}
	}
}

func captureAllStacks() []byte {
	for size := 64 << 10; size <= 256<<10; size *= 2 {
		buf := make([]byte, size)
		n := runtime.Stack(buf, true)
		if n < size {
			return buf[:n]
		}
	}
	buf := make([]byte, 256<<10)
	n := runtime.Stack(buf, true)
	return buf[:n]
}

// extractMainGoroutineStack formats goroutine 1 (or the first thread-locked
// goroutine) into compact basename frames for diagnostic logging.
func extractMainGoroutineStack(all []byte, maxFrames int) string {
	if len(all) == 0 || maxFrames <= 0 {
		return "unavailable"
	}
	blocks := bytes.Split(all, []byte("\n\n"))
	var target string
	for _, b := range blocks {
		s := strings.TrimSpace(string(b))
		if strings.HasPrefix(s, "goroutine 1 [") {
			target = s
			break
		}
	}
	if target == "" {
		for _, b := range blocks {
			s := strings.TrimSpace(string(b))
			first, _, _ := strings.Cut(s, "\n")
			if strings.Contains(first, "locked to thread") {
				target = s
				break
			}
		}
	}
	if target == "" {
		return "unavailable"
	}

	lines := strings.Split(target, "\n")
	if len(lines) == 0 {
		return "unavailable"
	}
	parts := make([]string, 0, maxFrames+1)
	parts = append(parts, strings.TrimSpace(lines[0]))

	frames := 0
	for i := 1; i < len(lines) && frames < maxFrames; i++ {
		fnLine := strings.TrimSpace(lines[i])
		if fnLine == "" || strings.HasPrefix(fnLine, "created by ") {
			continue
		}
		if strings.HasSuffix(fnLine, ")") {
			if idx := strings.LastIndexByte(fnLine, '('); idx >= 0 {
				fnLine = fnLine[:idx]
			}
		}
		loc := ""
		if i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if strings.HasPrefix(next, "/") || (len(next) >= 3 && next[1] == ':' && (next[2] == '/' || next[2] == '\\')) || strings.Contains(next, ".go:") {
				i++
				if sp := strings.IndexByte(next, ' '); sp >= 0 {
					next = next[:sp]
				}
				loc = filepath.Base(next)
			}
		}
		if loc != "" {
			parts = append(parts, fnLine+"("+loc+")")
		} else {
			parts = append(parts, fnLine)
		}
		frames++
	}
	return strings.Join(parts, " | ")
}

func (a *app) startUIWatchdog() {
	if isolatedProfile || a.watchdog != nil {
		return
	}
	w := newUIStallWatchdog(
		1500*time.Millisecond,
		3000*time.Millisecond,
		30*time.Second,
		mygo.RunOnMain,
		captureAllStacks,
		diag.Note,
	)
	a.watchdog = w
	w.start()
}

func (a *app) stopUIWatchdog() {
	if a.watchdog != nil {
		a.watchdog.stop()
	}
}
