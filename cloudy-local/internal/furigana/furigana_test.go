package furigana

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"netease-music-mygo/internal/lyrics"
)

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
