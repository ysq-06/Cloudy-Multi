package player

import (
	"os"
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestCacheSkipsPreview(t *testing.T) {
	c := &Cache{
		dir:   t.TempDir(),
		limit: 64 << 20,
	}
	if f := c.part(&netease.Stream{IsPreview: true, Size: 1024}); f != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		t.Fatal("expected Cache.part to return nil for preview stream")
	}
	f := c.part(&netease.Stream{IsPreview: false, Size: 1024})
	if f == nil {
		t.Fatal("expected Cache.part to allocate spool file for non-preview stream")
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
}
