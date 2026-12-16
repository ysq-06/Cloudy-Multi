package audio

import (
	"os"
	"testing"
	"time"
)

// The default output is the device the output took again once it gives
// it back: the system moves the default off a device in hog mode. Run
// with MYGO_AUDIO_LIVE set, as TestExclusiveLive.
func TestExclusiveDefaultLive(t *testing.T) {
	if os.Getenv("MYGO_AUDIO_LIVE") == "" {
		t.Skip("MYGO_AUDIO_LIVE unset")
	}
	mu.Lock()
	testMode = false
	mu.Unlock()
	before := defaultOutput()
	defer SetExclusive(false)
	SetExclusive(true)
	quiet := NewSound(sampleRate, 2, make([]float32, 2*sampleRate*5)).NewPlayer()
	defer quiet.Close()
	quiet.Play()
	f, ok := waitFormat(func(f Format) bool { return f.Exclusive || f.Shared != nil })
	if !ok || !f.Exclusive {
		t.Skipf("not exclusive: open=%v %+v", ok, f)
	}
	t.Logf("default while exclusive: %d, before: %d", defaultOutput(), before)
	SetExclusive(false)
	if _, ok := waitFormat(func(f Format) bool { return !f.Exclusive && f.Shared == nil }); !ok {
		t.Fatal("not shared again")
	}
	for range 100 {
		if defaultOutput() == before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("default output %d, not %d as before", defaultOutput(), before)
}
