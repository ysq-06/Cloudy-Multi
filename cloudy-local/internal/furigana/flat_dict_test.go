package furigana

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// TestFlatDictMatchesKagomeAndStaysOffHeap compiles a real ipa.dict (when present
// locally) into a pointer-free mmap flat dictionary, verifies exact reading/token
// parity with kagome/v2 on representative Japanese lyrics, and measures Go heap
// delta after mmap loading.
func TestFlatDictMatchesKagomeAndStaysOffHeap(t *testing.T) {
	srcDict := os.Getenv("FURIGANA_TEST_DICT")
	if srcDict == "" {
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			cand := filepath.Join(lad, "Cloudy-Installed", "app", "furigana", "ipa.dict")
			if _, err := os.Stat(cand); err == nil {
				srcDict = cand
			}
		}
	}
	if srcDict == "" {
		t.Skip("no local ipa.dict available; set FURIGANA_TEST_DICT to run parity test")
	}

	lines := []string{
		"夜に駆ける",
		"東京の空の下で君と歩いた",
		"振り返るたびに涙が溢れる",
		"桜舞い散る記憶の中で",
		"僕らの声は響き続ける",
		"愛してるよ、ずっとそばにいる",
		"知らない街で見た青い春",
	}

	kTok, err := openKagomeTokenizer(srcDict)
	if err != nil {
		t.Fatalf("openKagomeTokenizer: %v", err)
	}
	kEng := kagomeEngine{tok: kTok}
	want := make([][]furiganaToken, len(lines))
	for i, line := range lines {
		want[i] = kEng.tokenize(line)
	}
	kTok = nil
	kEng = kagomeEngine{}

	// Copy srcDict into a temp dir so we never touch the user's installed folder.
	raw, err := os.ReadFile(srcDict)
	if err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	tmpZip := filepath.Join(tmpDir, "ipa.dict")
	if err := os.WriteFile(tmpZip, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	raw = nil

	dstFlat := flatDictPath(tmpZip)
	if err := compileFlatDict(tmpZip, dstFlat); err != nil {
		t.Fatalf("compileFlatDict: %v", err)
	}
	fi, err := os.Stat(dstFlat)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("compiled flat dict: %s (%.2f MB)", filepath.Base(dstFlat), float64(fi.Size())/(1<<20))

	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	start := time.Now()
	fd, err := openFlatDict(dstFlat, tmpZip)
	if err != nil {
		t.Fatalf("openFlatDict: %v", err)
	}
	elapsed := time.Since(start)
	defer fd.close()

	for i, line := range lines {
		got := fd.tokenize(line)
		if !reflect.DeepEqual(got, want[i]) {
			t.Errorf("line %q mismatch:\n got: %+v\nwant: %+v", line, got, want[i])
		}
	}

	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	var delta int64
	if after.HeapAlloc >= before.HeapAlloc {
		delta = int64(after.HeapAlloc - before.HeapAlloc)
	} else {
		delta = -int64(before.HeapAlloc - after.HeapAlloc)
	}
	t.Logf("mmap open=%v heapBefore=%.2f MB heapAfter=%.2f MB delta=%.2f KB",
		elapsed, float64(before.HeapAlloc)/(1<<20), float64(after.HeapAlloc)/(1<<20), float64(delta)/1024)
	if delta > 1<<20 {
		t.Errorf("expected mmap flat dict Go heap delta < 1 MB, got %.2f MB", float64(delta)/(1<<20))
	}

	// Ensure stale header is rejected cleanly.
	if _, err := parseFlatDictHeader(fd.mf, fi.Size()+1, 0); err == nil {
		t.Error("expected stale flat dict header rejection")
	}
}
