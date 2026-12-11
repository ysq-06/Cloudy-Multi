package qq

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestBrowserLoginWaitsForDelayedEndpoint(t *testing.T) {
	probes := 0
	const old = "uin=o1; qm_keyst=old"
	const fresh = "uin=o1; qm_keyst=new"
	got, err := waitBrowserLogin(context.Background(), time.Second, time.Millisecond, time.Millisecond, old,
		func(context.Context) ([]cdpTarget, error) {
			probes++
			if probes <= 2 {
				return nil, errors.New("launcher exited; endpoint not ready yet")
			}
			return []cdpTarget{{Type: "page", URL: "https://y.qq.com/"}}, nil
		}, func([]cdpTarget) (string, time.Time, error) {
			if probes == 3 {
				return old, time.Time{}, nil
			}
			return fresh, time.Time{}, nil
		})
	if err != nil || got.Cookie != fresh || probes != 4 {
		t.Fatalf("expected delayed handoff and a fresh session; probes %d, err %v", probes, err)
	}
}

func TestBrowserLoginStartupComparedWithClosure(t *testing.T) {
	for _, ready := range []bool{false, true} {
		first := true
		want := ErrBrowserStartup
		if ready {
			want = ErrLoginWindowClosed
		}
		_, err := waitBrowserLogin(context.Background(), 20*time.Millisecond, time.Millisecond, time.Millisecond, "", func(context.Context) ([]cdpTarget, error) {
			if ready && first {
				first = false
				return nil, nil
			}
			return nil, errors.New("fixture")
		}, func([]cdpTarget) (string, time.Time, error) { return "", time.Time{}, nil })
		if !errors.Is(err, want) {
			t.Fatalf("ready=%t: got %v, want %v", ready, err, want)
		}
	}
}

func TestBrowserLoginFallbackIsBoundedAndIsolated(t *testing.T) {
	base := filepath.Join(t.TempDir(), "qq-login")
	for _, initial := range []error{ErrBrowserStartup, ErrLoginWindowClosed, context.Canceled} {
		var paths []string
		_, err := loginWithStartupFallback(context.Background(), "browser.exe", base, func(_ context.Context, _, profile string) (Session, error) {
			paths = append(paths, profile)
			return Session{}, initial
		})
		if !errors.Is(err, initial) || paths[0] != base {
			t.Fatalf("got %v with %v", err, paths)
		}
		if initial == ErrBrowserStartup {
			if len(paths) != 2 || paths[1] != base+"-recovery" {
				t.Fatalf("bad fallback: %v", paths)
			}
		} else if len(paths) != 1 {
			t.Fatalf("unexpected retry: %v", paths)
		}
	}
}
