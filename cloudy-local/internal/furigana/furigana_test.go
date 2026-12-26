package furigana

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ikawaha/kagome/v2/tokenizer"
	"netease-music-mygo/internal/lyrics"
)

// Preload keeps archive loading off the lyric-rendering path.
func TestPreloadDefersTokenizerLoad(t *testing.T) {
	oldLoader := tokenizerLoader
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	tokenizerLoader = func(string) (*tokenizer.Tokenizer, error) {
		close(started)
		<-release
		return &tokenizer.Tokenizer{}, nil
	}
	t.Cleanup(func() {
		unblock()
		tokenizerLoader = oldLoader
		Init("")
	})

	Init("test-dictionary")
	done := make(chan error, 1)
	Preload("test-dictionary", func(err error) { done <- err })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("preload did not start")
	}
	if !Ready() {
		t.Fatal("dictionary should be marked ready while its tokenizer loads")
	}
	if spans := AnnotateLine("東京"); len(spans) != 0 {
		t.Fatalf("annotation should wait for preload to finish, got %+v", spans)
	}

	select {
	case err := <-done:
		t.Fatalf("preload returned before the loader was released: %v", err)
	default:
	}
	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("preload did not finish")
	}
	if !Ready() {
		t.Fatal("dictionary should be ready after preload")
	}
}

func TestIsJapaneseLyrics(t *testing.T) {
	ja := []lyrics.Line{
		{Text: "夜に駆ける"},
		{Text: "騒がしい日々に笑えない君に"},
	}
	if !IsJapaneseLyrics(ja) {
		t.Fatal("expected Japanese lyrics with kana to return true")
	}

	zh := []lyrics.Line{
		{Text: "故事的小黄花"},
		{Text: "从出生那年就飘着"},
	}
	if IsJapaneseLyrics(zh) {
		t.Fatal("expected Chinese lyrics without kana to return false")
	}

	yue := []lyrics.Line{
		{Text: "原谅我这一生不羁放纵爱自由"},
		{Text: "也会怕有一天会跌倒嘅唔喺咁"},
	}
	if IsJapaneseLyrics(yue) {
		t.Fatal("expected Cantonese lyrics without kana to return false")
	}

	en := []lyrics.Line{
		{Text: "Never gonna give you up"},
	}
	if IsJapaneseLyrics(en) {
		t.Fatal("expected English lyrics to return false")
	}
}

func TestExtractKanjiSpans(t *testing.T) {
	cases := []struct {
		surface string
		reading string
		want    []struct {
			base, reading string
			start, end    int
		}
	}{
		{
			surface: "食べる",
			reading: "たべる",
			want: []struct {
				base, reading string
				start, end    int
			}{
				{"食", "た", 0, 1},
			},
		},
		{
			surface: "美しい",
			reading: "うつくしい",
			want: []struct {
				base, reading string
				start, end    int
			}{
				{"美", "うつく", 0, 1},
			},
		},
		{
			surface: "振り返る",
			reading: "ふりかえる",
			want: []struct {
				base, reading string
				start, end    int
			}{
				{"振", "ふ", 0, 1},
				{"返", "かえ", 2, 3},
			},
		},
		{
			surface: "お休み",
			reading: "おやすみ",
			want: []struct {
				base, reading string
				start, end    int
			}{
				{"休", "やす", 1, 2},
			},
		},
	}

	for _, tc := range cases {
		var got []Span
		extractKanjiSpans([]rune(tc.surface), toHiraganaRunes([]rune(tc.reading)), 0, &got)
		if len(got) != len(tc.want) {
			t.Fatalf("%q/%q len=%d (%+v), want %d (%+v)", tc.surface, tc.reading, len(got), got, len(tc.want), tc.want)
		}
		for i, w := range tc.want {
			if got[i].Base != w.base || got[i].Reading != w.reading || got[i].UTF16Start != w.start || got[i].UTF16End != w.end {
				t.Errorf("%q[%d] = %+v, want %+v", tc.surface, i, got[i], w)
			}
		}
	}
}

func TestDownloadDictAutoMirrorFallback(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "mirror unavailable", http.StatusBadGateway)
	}))
	defer failSrv.Close()

	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("mock-valid-dict-bytes"))
	}))
	defer goodSrv.Close()

	oldSources := DictSources
	oldValidator := dictValidator
	oldLoader := dictLoader
	t.Cleanup(func() {
		DictSources = oldSources
		dictValidator = oldValidator
		dictLoader = oldLoader
	})

	DictSources = []DictSource{
		{ID: "auto", Label: "自动", URL: ""},
		{ID: "m1", Label: "失效镜像1", URL: failSrv.URL + "/ipa.dict"},
		{ID: "m2", Label: "可用镜像2", URL: goodSrv.URL + "/ipa.dict"},
	}
	dictValidator = func(string) error { return nil }
	dictLoader = func(string) error { return nil }

	dest := filepath.Join(t.TempDir(), "furigana", "ipa.dict")
	used, err := DownloadDict(t.Context(), dest, "auto", nil)
	if err != nil {
		t.Fatalf("DownloadDict auto fallback failed: %v", err)
	}
	if used != "m2" {
		t.Fatalf("used source = %q, want m2", used)
	}
	b, err := os.ReadFile(dest)
	if err != nil || string(b) != "mock-valid-dict-bytes" {
		t.Fatalf("downloaded file mismatch: %q, err=%v", string(b), err)
	}
}

// Unload drops the resident tokenizer and invalidates any in-flight preload
// while keeping the configured dictionary file on disk ready for lazy reload.
func TestUnloadClearsResidentTokenizerAndStopsStalePreload(t *testing.T) {
	oldLoader := tokenizerLoader
	t.Cleanup(func() {
		tokenizerLoader = oldLoader
		Init("")
	})

	dictFile := filepath.Join(t.TempDir(), "ipa.dict")
	if err := os.WriteFile(dictFile, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	Init(dictFile)
	if Loaded() {
		t.Fatal("Init should not load dictionary into memory")
	}
	if !Ready() {
		t.Fatal("Ready should report true when dictionary file exists on disk")
	}

	tokenizerLoader = func(string) (*tokenizer.Tokenizer, error) {
		return &tokenizer.Tokenizer{}, nil
	}
	if err := LoadFile(dictFile); err != nil {
		t.Fatal(err)
	}
	if !Loaded() {
		t.Fatal("expected Loaded() true after LoadFile")
	}

	Unload()
	if Loaded() {
		t.Fatal("expected Loaded() false after Unload")
	}
	if !Ready() {
		t.Fatal("expected Ready() true after Unload while file remains on disk")
	}

	started := make(chan struct{})
	release := make(chan struct{})
	tokenizerLoader = func(string) (*tokenizer.Tokenizer, error) {
		close(started)
		<-release
		return &tokenizer.Tokenizer{}, nil
	}
	done := make(chan error, 1)
	Preload(dictFile, func(err error) { done <- err })
	<-started
	Unload()
	close(release)
	<-done
	if Loaded() {
		t.Fatal("stale preload must not restore tokenizer after Unload")
	}

	// Synchronous lazy load (via ensureTokenizerLoaded/AnnotateLine) must also
	// discard a stale engine if Unload runs while loadEngine is in flight.
	syncStarted := make(chan struct{})
	syncRelease := make(chan struct{})
	syncDone := make(chan struct{})
	tokenizerLoader = func(string) (*tokenizer.Tokenizer, error) {
		close(syncStarted)
		<-syncRelease
		return &tokenizer.Tokenizer{}, nil
	}
	go func() {
		defer close(syncDone)
		_ = ensureTokenizerLoaded()
	}()
	<-syncStarted
	Unload()
	close(syncRelease)
	<-syncDone
	if Loaded() {
		t.Fatal("stale synchronous load must not restore tokenizer after Unload")
	}
}

func TestDownloadDictStalledBodyAndManualSource(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer slow.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("mock archive")) }))
	defer good.Close()
	old, validate, load := DictSources, dictValidator, dictLoader
	defer func() { DictSources, dictValidator, dictLoader = old, validate, load }()
	DictSources = []DictSource{{ID: "auto"}, {ID: "slow", URL: slow.URL}, {ID: "good", URL: good.URL}}
	dictValidator = func(string) error { return nil }
	dictLoader = func(string) error { return nil }
	path := filepath.Join(t.TempDir(), "test.dict")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if id, err := DownloadDict(ctx, path, "auto", nil); err != nil || id != "good" {
		t.Fatal(id, err)
	}
	manual, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if _, err := DownloadDict(manual, path, "slow", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "mock archive" {
		t.Fatal(err)
	}
}
