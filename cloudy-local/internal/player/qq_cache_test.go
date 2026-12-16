package player

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQQQualityCache(t *testing.T) {
	c := &Cache{dir: t.TempDir()}
	const id = -1234
	key := filepath.Join(c.dir, cacheKey(id, "exhigh"))
	put := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(key+".mp3", "mp3")
	put(key+".json", `{"size":3,"type":"mp3","level":"exhigh"}`)
	if r, _, ok := c.lookupLevel(id, "exhigh", "qq"); ok {
		r.Close()
		t.Fatal("不能采用旧侧车的未经确认音质")
	}
	put(key+".json", `{"size":3,"type":"mp3","level":"exhigh","source":"qq"}`)
	if r, _, ok := c.lookupLevel(id, "standard", "qq"); ok {
		r.Close()
		t.Fatal("QQ 128k 不应命中 320k 缓存")
	}
	if r, s, ok := c.lookupLevel(id, "exhigh", "qq"); !ok || s.Level != "exhigh" {
		t.Fatalf("QQ 320k 正常缓存未命中：%+v", s)
	} else {
		r.Close()
	}

	c.DropTrack(id)
	if r, _, ok := c.lookupLevel(id, "exhigh", "qq"); ok {
		r.Close()
		t.Fatal("DropTrack 后不应继续命中旧缓存")
	}
}
