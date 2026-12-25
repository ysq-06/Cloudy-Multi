package app

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExtractMainGoroutineStack(t *testing.T) {
	sample := strings.Join([]string{
		"goroutine 7 [chan receive]:",
		"runtime.gopark(...)",
		"\t/go/src/runtime/proc.go:402",
		"",
		"goroutine 1 [running, locked to thread]:",
		"netease-music-mygo/internal/app.(*app).view(0x1, 0x2)",
		"\tD:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/internal/app/ui_main.go:84 +0x123",
		"github.com/egoist/mygo/ui.(*engine).runFrame(0x3)",
		"\tD:/Cloudy-Multi/cloudy-multi-repo/mygo-local/ui/runtime.go:598 +0x66c",
		"main.main()",
		"\tD:/Cloudy-Multi/cloudy-multi-repo/cloudy-local/main.go:17 +0x57",
		"",
		"goroutine 9 [IO wait]:",
		"net/http.(*Transport).dialConn(...)",
		"\t/go/src/net/http/transport.go:100",
	}, "\n")

	got := extractMainGoroutineStack([]byte(sample), 2)
	if !strings.HasPrefix(got, "goroutine 1 [running, locked to thread]: | ") {
		t.Fatalf("unexpected header: %q", got)
	}
	if !strings.Contains(got, "netease-music-mygo/internal/app.(*app).view(ui_main.go:84)") {
		t.Fatalf("missing view frame: %q", got)
	}
	if !strings.Contains(got, "github.com/egoist/mygo/ui.(*engine).runFrame(runtime.go:598)") {
		t.Fatalf("missing runFrame: %q", got)
	}
	if strings.Contains(got, "main.main") {
		t.Fatalf("maxFrames=2 should exclude 3rd frame: %q", got)
	}
	if strings.Contains(got, "dialConn") || strings.Contains(got, "runtime.gopark") {
		t.Fatalf("should ignore other goroutines: %q", got)
	}
}

func TestUIWatchdogLogsStallAndRecovery(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	var probes atomic.Int32
	unblock := make(chan struct{})
	stalled := make(chan struct{})
	recovered := make(chan struct{})

	w := newUIStallWatchdog(
		15*time.Millisecond,
		30*time.Millisecond,
		5*time.Second,
		func(fn func()) {
			if probes.Add(1) == 2 {
				go func() {
					<-unblock
					fn()
				}()
				return
			}
			fn()
		},
		func() []byte {
			return []byte("goroutine 1 [running, locked to thread]:\nnetease-music-mygo/internal/app.slow(0x0)\n\tD:/repo/slow.go:42 +0x10\n")
		},
		func(format string, args ...any) {
			mu.Lock()
			msg := format
			if strings.Contains(msg, "unresponsive") {
				select {
				case <-stalled:
				default:
					close(stalled)
				}
			}
			if strings.Contains(msg, "recovered") {
				select {
				case <-recovered:
				default:
					close(recovered)
				}
			}
			logs = append(logs, msg)
			mu.Unlock()
		},
	)
	w.start()

	select {
	case <-stalled:
	case <-time.After(2 * time.Second):
		w.stop()
		t.Fatal("expected ui-stall unresponsive log")
	}

	close(unblock)

	select {
	case <-recovered:
	case <-time.After(2 * time.Second):
		w.stop()
		t.Fatal("expected ui-stall recovered log")
	}

	w.stop()
	select {
	case <-w.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not exit after stop")
	}

	mu.Lock()
	defer mu.Unlock()
	unrespCount := 0
	for _, l := range logs {
		if strings.Contains(l, "unresponsive") {
			unrespCount++
		}
	}
	if unrespCount != 1 {
		t.Fatalf("expected 1 unresponsive log, got %d (%v)", unrespCount, logs)
	}
}

func TestUIWatchdogHealthyLogsNothing(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	var probes atomic.Int32
	doneProbes := make(chan struct{})

	w := newUIStallWatchdog(
		10*time.Millisecond,
		80*time.Millisecond,
		time.Second,
		func(fn func()) {
			fn()
			if probes.Add(1) >= 4 {
				select {
				case <-doneProbes:
				default:
					close(doneProbes)
				}
			}
		},
		func() []byte { return nil },
		func(format string, args ...any) {
			mu.Lock()
			logs = append(logs, format)
			mu.Unlock()
		},
	)
	w.start()

	select {
	case <-doneProbes:
	case <-time.After(2 * time.Second):
		w.stop()
		t.Fatal("expected healthy watchdog probes")
	}

	w.stop()
	select {
	case <-w.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not exit after stop")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(logs) != 0 {
		t.Fatalf("expected zero logs for healthy UI thread, got %v", logs)
	}
}
