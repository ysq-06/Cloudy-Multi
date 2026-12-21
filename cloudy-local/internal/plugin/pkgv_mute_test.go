package plugin

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func TestPrepareMutedScenePkgOn3397124719(t *testing.T) {
	pkgPath := `D:\Steam\steamapps\workshop\content\431960\3397124719\scene.pkg`
	origFI, err := os.Stat(pkgPath)
	if err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	cacheDir := t.TempDir()
	mutedPath, count, err := PrepareMutedScenePkg(pkgPath, cacheDir)
	if err != nil {
		t.Fatalf("PrepareMutedScenePkg: %v", err)
	}
	if count == 0 || mutedPath == pkgPath {
		t.Fatalf("expected patched muted package, got path=%q count=%d", mutedPath, count)
	}
	mutedFI, err := os.Stat(mutedPath)
	if err != nil {
		t.Fatal(err)
	}
	if mutedFI.Size() != origFI.Size() {
		t.Fatalf("muted pkg size %d != original size %d", mutedFI.Size(), origFI.Size())
	}

	// Re-open the muted package and confirm every audio object is startsilent=true & volume=0.
	f, err := os.Open(mutedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, entries, dataBase, err := readPKGVIndex(f, mutedFI.Size())
	if err != nil {
		t.Fatal(err)
	}
	var sceneEntry *pkgvEntry
	for i := range entries {
		if strings.EqualFold(entries[i].name, "scene.json") {
			sceneEntry = &entries[i]
			break
		}
	}
	if sceneEntry == nil {
		t.Fatal("missing scene.json in muted pkg")
	}
	if _, err := f.Seek(int64(dataBase+sceneEntry.offset), io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, sceneEntry.size)
	if _, err := io.ReadFull(f, buf); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf), &parsed); err != nil {
		t.Fatalf("muted scene.json invalid JSON: %v", err)
	}
	visited, verifyCnt := 0, 0
	var check func(any, int)
	check = func(n any, d int) {
		if n == nil || d > maxMuteWalkDepth {
			return
		}
		visited++
		switch v := n.(type) {
		case map[string]any:
			if snd, ok := v["sound"]; ok {
				switch snd.(type) {
				case string, []any:
					verifyCnt++
					if v["startsilent"] != true || v["volume"] != float64(0) {
						t.Fatalf("audio object not muted: startsilent=%v volume=%v", v["startsilent"], v["volume"])
					}
				}
			}
			for _, c := range v {
				check(c, d+1)
			}
		case []any:
			for _, c := range v {
				check(c, d+1)
			}
		}
	}
	check(parsed, 0)
	if verifyCnt != count {
		t.Fatalf("verifyCnt=%d != mutedCount=%d", verifyCnt, count)
	}
	t.Logf("muted 3397124719/scene.pkg OK: %d audio object(s) silenced, size preserved (%d B)", count, mutedFI.Size())
}
