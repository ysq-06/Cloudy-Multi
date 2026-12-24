package multi

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
)

// A failed source frees one slot; a winner cancels the rest without penalising them.
func TestMobileRaceWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := new(Bridge)
		var started, active, canceled atomic.Int32
		out := b.mobileRace(t.Context(), []string{"slow", "bad", "slow2", "winner", "never"}, 3, mobileResult{}, func(ctx context.Context, s string) mobileResult {
			started.Add(1)
			if active.Add(1) > 3 {
				t.Error("exceeded concurrency")
			}
			defer active.Add(-1)
			switch s {
			case "bad":
				time.Sleep(time.Second)
				return mobileResult{source: s, err: errors.New("failed")}
			case "winner":
				return mobileResult{source: s, stream: &ncm.Stream{Level: "exhigh"}}
			}
			<-ctx.Done()
			canceled.Add(1)
			return mobileResult{source: s, err: ctx.Err()}
		})
		synctest.Wait()
		if out.source != "winner" || started.Load() != 4 || canceled.Load() != 2 || b.lxFails["bad"].consecutive != 1 || len(b.lxFails) != 1 {
			t.Fatalf("result %v started %d canceled %d failures %v", out, started.Load(), canceled.Load(), b.lxFails)
		}
	})
}

// A partial result survives the overall deadline. A canceled request never opens a circuit.
func TestMobileRaceBudgetAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := new(Bridge)
		start := time.Now()
		out := b.mobileRace(t.Context(), []string{"ok", "timeout", "slow", "other", "a", "b", "c"}, 6, mobileResult{}, func(ctx context.Context, s string) mobileResult {
			if s == "ok" {
				return mobileResult{source: s, stream: &ncm.Stream{Level: "lossless"}}
			}
			<-ctx.Done()
			return mobileResult{source: s, err: ctx.Err()}
		})
		if out.source != "ok" || time.Since(start) != 8*time.Second {
			t.Fatalf("got %v after %v", out, time.Since(start))
		}
		b.MobileFailure("x", context.Canceled)
		b.MobileFailure("x", context.DeadlineExceeded)
		if b.isLXCircuitOpen("x") {
			t.Fatal("one failure triggered cooldown")
		}
		b.MobileFailure("x", ncm.ErrUnavailable)
		if b.MobileCooldownSeconds("x") != 300 {
			t.Fatal("two failures must cool down")
		}
		time.Sleep(5 * time.Minute)
		if b.isLXCircuitOpen("x") {
			t.Fatal("cooldown did not expire")
		}
		b.MobileFailure("x", ncm.ErrUnavailable)
		b.recordLXSuccess("x")
		if b.lxFails["x"].consecutive != 0 {
			t.Fatal("success failed to reset")
		}
	})
}

// The HTTP bridge declares no master or 192k tier; choose the closest lower tier.
func TestMobileDeclaredQuality(t *testing.T) {
	e := lx.Entry{Enabled: true}
	for request, want := range map[string]string{"jymaster": "hires", "higher": "standard", "exhigh": "exhigh", "lossless": "lossless"} {
		if got := mobileLXLevel(t.Context(), e, "netease", request); got != want {
			t.Fatalf("%s -> %s, want %s", request, got, want)
		}
	}
}

// Manual skips must target the failed player URL even if a newer request recorded another source.
func TestMobileRouteInvalidation(t *testing.T) {
	b := new(Bridge)
	b.recordRoute(PlaybackRoute{TrackID: 7, SourceID: "prefetched"})
	b.PinTrackSource(7, "playing", "lossless")
	b.SkipMobileSource(7, "playing")
	skip := b.skippedSourcesFor(7)
	if !skip["playing"] || skip["prefetched"] {
		t.Fatalf("wrong skip set: %v", skip)
	}
	if _, pinned := b.pinnedRouteFor(7); pinned {
		t.Fatal("stale pin")
	}
	b.PinTrackSource(7, "other", "standard")
	b.InvalidateMobileRoutes()
	if _, pinned := b.pinnedRouteFor(7); pinned || len(b.skippedSourcesFor(7)) > 0 {
		t.Fatal("old policy survived a settings update")
	}
}
