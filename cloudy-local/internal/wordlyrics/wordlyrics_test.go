package wordlyrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"netease-music-mygo/internal/lyrics"
)

func TestPick(t *testing.T) {
	s := Song{Name: "晴天 (Live)", Artists: []string{"周杰伦"}, Length: 269 * time.Second}
	cs := []kugouCandidate{
		{ID: "1", AccessKey: "k", Song: "晴天", Singer: "别人", Duration: 269000},
		{ID: "2", AccessKey: "k", Song: "晴天", Singer: "周杰伦", Duration: 280000},
		{ID: "3", AccessKey: "k", Song: "晴 天", Singer: "周杰伦、杨瑞代", Duration: 270500},
	}
	if c := pick(cs, s); c == nil || c.ID != "3" {
		t.Fatalf("picked %+v, want 3", c)
	}
	if pick(cs[:2], s) != nil {
		t.Fatal("picked one of another artist or length")
	}
}

// TestKugouFeaturedArtist checks that a featured artist can match a Kugou candidate.
func TestKugouFeaturedArtist(t *testing.T) {
	const title = "クリームソーダとシャンデリア"
	for _, tt := range []struct {
		name   string
		suffix string
		singer string
		match  bool
	}{
		{"feat", " (feat. ねんね)", "ねんね", true},
		{"ft", "（FT. A、B / C & ねんね, D，E; F）", "ねんね", true},
		{"featuring", " featuring A; ねんね", "ねんね", true},
		{"unrelated", " (feat. ねんね)", "別人", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := Song{Name: title + tt.suffix, Artists: []string{"mei"}, Length: 222 * time.Second}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				switch r.URL.Path {
				case "/search":
					if got, want := q.Get("keyword"), "mei - "+s.Name; got != want {
						t.Errorf("keyword = %q, want %q", got, want)
					}
					json.NewEncoder(w).Encode(map[string][]kugouCandidate{
						"candidates": {{ID: "1", AccessKey: "k", Song: s.Name, Singer: tt.singer, Duration: 222040}},
					})
				case "/download":
					if !tt.match || q.Get("id") != "1" || q.Get("accesskey") != "k" {
						t.Errorf("unexpected download: %v", q)
					}
					// One KRC line with three words of different lengths.
					w.Write([]byte(`{"content":"a3JjMTjb6kFqAkSX4AYEonvjvlhydbBG7kmo848w9R/45GiY2hC478Son19KLrFUtWpuC1ZJrA=="}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			base := kugouBase
			kugouBase = server.URL
			defer func() { kugouBase = base }()

			lines, err := kugou(context.Background(), s)
			if !tt.match {
				if err != errNone || len(lines) != 0 {
					t.Fatalf("kugou = %v, %v, want no match", lines, err)
				}
				return
			}
			if err != nil || len(lines) != 1 || lines[0].Text != "クリー" || !lyrics.Uneven(lines) {
				t.Fatalf("kugou = %v, %v, want word-timed lyrics", lines, err)
			}
		})
	}
}

func TestTrimKugou(t *testing.T) {
	s := Song{Name: "晴天"}
	lines := trimKugou(lyricsOf("周杰伦 - 晴天", "故事的小黄花"), s)
	if len(lines) != 1 || lines[0].Text != "故事的小黄花" {
		t.Fatalf("lines = %+v", lines)
	}
}

func lyricsOf(texts ...string) []lyrics.Line {
	var out []lyrics.Line
	for _, t := range texts {
		out = append(out, lyrics.Line{Text: t})
	}
	return out
}

func TestNeedsBilingual(t *testing.T) {
	ja := []lyrics.Line{
		{Text: "夜に駆ける", Words: []lyrics.Word{{Text: "夜"}}},
		{Text: "騒がしい日々に笑えない君に"},
		{Text: "思い付く限り眩しい明日を"},
	}
	if !NeedsBilingual(ja) {
		t.Fatal("Japanese lyrics without translation should need bilingual enhancement")
	}
	jaTranslated := []lyrics.Line{
		{Text: "夜に駆ける", Translation: "向夜晚奔去"},
		{Text: "騒がしい日々に笑えない君に", Translation: "给在喧嚣日子里笑不出来的你"},
	}
	if NeedsBilingual(jaTranslated) {
		t.Fatal("already-translated Japanese lyrics should not trigger NeedsBilingual")
	}
	yue := []lyrics.Line{
		{Text: "今天我 寒夜里看雪飘过"},
		{Text: "怀着冷却了的心窝漂远方"},
		{Text: "原谅我这一生不羁放纵爱自由"},
		{Text: "也会怕有一天会跌倒嘅唔喺咁"},
	}
	if !NeedsBilingual(yue) {
		t.Fatal("Cantonese lyrics with colloquial markers should need bilingual enhancement")
	}
	zhMandarin := []lyrics.Line{
		{Text: "故事的小黄花"},
		{Text: "从出生那年就飘着"},
		{Text: "童年的荡秋千"},
		{Text: "随记忆一直晃到现在"},
	}
	if NeedsBilingual(zhMandarin) {
		t.Fatal("Mandarin lyrics should not trigger NeedsBilingual")
	}
}

func TestEnhanceFusionAndPriority(t *testing.T) {
	// Disable external network calls in this unit test.
	oldAMLL, oldAMLLQQ, oldKugou, oldLRCLIB := amllBases, amllQQBases, kugouBase, lrclibBase
	t.Cleanup(func() {
		amllBases, amllQQBases, kugouBase, lrclibBase = oldAMLL, oldAMLLQQ, oldKugou, oldLRCLIB
	})

	// Serve word-timed untranslated TTML from mock AMLL, and synced bilingual via CrossFetch.
	amllSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.Write([]byte(`<tt xmlns="http://www.w3.org/ns/ttml"><body><div><p begin="00:01.000" end="00:05.000"><span begin="00:01.000" end="00:02.000">Hello </span><span begin="00:02.000" end="00:05.000">world</span></p><p begin="00:06.000" end="00:10.000"><span begin="00:06.000" end="00:07.500">Good </span><span begin="00:07.500" end="00:10.000">night</span></p></div></body></tt>`))
	}))
	defer amllSrv.Close()
	amllBases = []string{amllSrv.URL + "/"}
	amllQQBases = nil

	emptySrv := httptest.NewServer(http.NotFoundHandler())
	defer emptySrv.Close()
	kugouBase = emptySrv.URL
	lrclibBase = emptySrv.URL

	baseLineTimed := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, Text: "Hello world"},
		{At: 6 * time.Second, End: 10 * time.Second, Text: "Good night"},
	}
	crossTranslated := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, Text: "Hello world", Translation: "你好世界"},
		{At: 6 * time.Second, End: 10 * time.Second, Text: "Good night", Translation: "晚安"},
	}

	s := Song{ID: 42, Name: "Hello world", Length: 120 * time.Second}

	// source-only returns nil
	if got, _ := Enhance(context.Background(), s, Options{
		Priority:      PrioritySourceOnly,
		AutoBilingual: true,
		Base:          baseLineTimed,
		CrossFetch:    func(context.Context, *Song) ([]lyrics.Line, string) { return crossTranslated, "cross" },
	}); got != nil {
		t.Fatalf("source-only got %+v, want nil", got)
	}

	// bilingual-word fuses AMLL word-timing with CrossFetch translations!
	got, src := Enhance(context.Background(), s, Options{
		Priority:      PriorityBilingualWord,
		AutoBilingual: true,
		Base:          baseLineTimed,
		CrossFetch:    func(context.Context, *Song) ([]lyrics.Line, string) { return crossTranslated, "cross" },
	})
	if len(got) != 2 || !got[0].Timed || got[0].Translation != "你好世界" || got[1].Translation != "晚安" {
		t.Fatalf("expected fused bilingual word-timed lyrics, got src=%q lines=%+v", src, got)
	}

	// Under bilingual-word, genuine word-timed lyrics must beat a line-timed-only
	// translated base even when the translated base cannot transfer translations.
	baseTranslatedNoWords := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, Text: "Hello world", Translation: "你好世界"},
		{At: 6 * time.Second, End: 10 * time.Second, Text: "Good night", Translation: "晚安"},
	}
	if scoreLines(amllSampleLines(), 15, PriorityBilingualWord, true) <= scoreLines(baseTranslatedNoWords, 10, PriorityBilingualWord, true) {
		t.Fatalf("expected genuine word-timed score (%d) > line-timed-only translation score (%d)",
			scoreLines(amllSampleLines(), 15, PriorityBilingualWord, true),
			scoreLines(baseTranslatedNoWords, 10, PriorityBilingualWord, true))
	}
}

func amllSampleLines() []lyrics.Line {
	return []lyrics.Line{
		{
			At: time.Second, End: 5 * time.Second, Text: "Hello world", Timed: true,
			Words: []lyrics.Word{
				{Text: "Hello ", Start: time.Second, End: 2 * time.Second},
				{Text: "world", Start: 2 * time.Second, End: 5 * time.Second},
			},
		},
		{
			At: 6 * time.Second, End: 10 * time.Second, Text: "Good night", Timed: true,
			Words: []lyrics.Word{
				{Text: "Good ", Start: 6 * time.Second, End: 7500 * time.Millisecond},
				{Text: "night", Start: 7500 * time.Millisecond, End: 10 * time.Second},
			},
		},
	}
}

func TestLRCLIBSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]lrclibItem{{
			TrackName:    "Test Song",
			ArtistName:   "Tester",
			Duration:     200.5,
			SyncedLyrics: "[00:01.00]First line\n[00:05.00]Second line",
		}})
	}))
	defer srv.Close()
	old := lrclibBase
	lrclibBase = srv.URL
	defer func() { lrclibBase = old }()

	lines, err := lrclib(context.Background(), Song{Name: "Test Song", Artists: []string{"Tester"}, Length: 201 * time.Second})
	if err != nil || len(lines) != 2 || lines[0].Text != "First line" {
		t.Fatalf("lrclib got lines=%+v err=%v", lines, err)
	}
}

func TestAMLLMirrorHedgingOvercomesBlockedFirstHost(t *testing.T) {
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer stalled.Close()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<tt xmlns="http://www.w3.org/ns/ttml"><body><div><p begin="00:01.000" end="00:02.000"><span begin="00:01.000" end="00:01.200">Hype </span><span begin="00:01.200" end="00:02.000">Boy</span></p></div></body></tt>`))
	}))
	defer healthy.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	lines, err := amllFromBases(ctx, []string{stalled.URL + "/", healthy.URL + "/"}, "123.ttml")
	if err != nil || len(lines) != 1 || !lines[0].Timed || lines[0].Text != "Hype Boy" {
		t.Fatalf("expected healthy mirror to win hedge race before blocked mirror timeout, got lines=%+v err=%v", lines, err)
	}
}

func TestKoreanAndWordTimingGuards(t *testing.T) {
	if !lineNeedsTranslation("ㅋㅋ 너무 좋아") {
		t.Fatal("expected Hangul Compatibility Jamo line to require translation")
	}
	if !lineNeedsTranslation("사랑해 내 맘") {
		t.Fatal("expected Hangul line to require translation")
	}
	// Sparse single metadata/intro line marked Timed among 4 sung lines must not count as word-timed.
	sparse := []lyrics.Line{
		{Text: "작사: Hong", Timed: true, Words: []lyrics.Word{{Text: "작사: Hong", Start: 0, End: 500 * time.Millisecond}}},
		{Text: "One", Timed: false},
		{Text: "Two", Timed: false},
		{Text: "Three", Timed: false},
		{Text: "Four", Timed: false},
	}
	if hasWordTimed(sparse) {
		t.Fatal("sparse single timed credit line should not pass hasWordTimed")
	}
	// English line-timed lyrics populated by SpreadWords (unequal word durations, Timed=false)
	// must NEVER be mistaken for genuine word-by-word lyrics.
	spreadEnglish := []lyrics.Line{
		{At: time.Second, End: 5 * time.Second, Text: "I remember every single word", Timed: false, Words: lyrics.SpreadWords("I remember every single word", time.Second, 5*time.Second)},
		{At: 6 * time.Second, End: 10 * time.Second, Text: "Falling into endless midnight sky", Timed: false, Words: lyrics.SpreadWords("Falling into endless midnight sky", 6*time.Second, 10*time.Second)},
	}
	if hasWordTimed(spreadEnglish) {
		t.Fatal("SpreadWords line-timed English lyrics must not pass hasWordTimed")
	}

	// Kugou pickAll tolerates up to 8s length drift while ordering <=3s first.
	cs := []kugouCandidate{
		{ID: "loose", AccessKey: "k1", Song: "Hype Boy", Singer: "NewJeans", Duration: 185000},
		{ID: "tight", AccessKey: "k2", Song: "Hype Boy", Singer: "NewJeans", Duration: 180500},
	}
	picked := pickAll(cs, Song{Name: "Hype Boy", Artists: []string{"NewJeans"}, Length: 180 * time.Second}, 2)
	if len(picked) != 2 || picked[0].ID != "tight" || picked[1].ID != "loose" {
		t.Fatalf("expected tight first and 5s drift fallback second, got %+v", picked)
	}
}

func TestPickAllDurationGuard(t *testing.T) {
	// When song length is known, a candidate without duration metadata must go to loose
	// and rank behind a duration-verified candidate within 3s.
	cs := []kugouCandidate{
		{ID: "no-dur", AccessKey: "k1", Song: "Track A", Singer: "Artist A", Duration: 0},
		{ID: "verified", AccessKey: "k2", Song: "Track A", Singer: "Artist A", Duration: 241000},
	}
	picked := pickAll(cs, Song{Name: "Track A", Artists: []string{"Artist A"}, Length: 240 * time.Second}, 2)
	if len(picked) != 2 || picked[0].ID != "verified" || picked[1].ID != "no-dur" {
		t.Fatalf("expected verified candidate ahead of Duration=0 candidate, got %+v", picked)
	}

	// When song length is unknown (0), a title+artist matched candidate still returns (in loose).
	pickedNoLen := pickAll(cs[:1], Song{Name: "Track A", Artists: []string{"Artist A"}, Length: 0}, 2)
	if len(pickedNoLen) != 1 || pickedNoLen[0].ID != "no-dur" {
		t.Fatalf("expected matched candidate to still return when s.Length==0, got %+v", pickedNoLen)
	}
}

func TestCleanQQMidAndEnhanceEarlyStopAndSkipLRCLIB(t *testing.T) {
	if got := CleanQQMid("000GFGA02Syvxk|003wgGRZ2YyY3q"); got != "000GFGA02Syvxk" {
		t.Fatalf("CleanQQMid = %q, want 000GFGA02Syvxk", got)
	}

	oldQQBases, oldKugou, oldLRCLIB, oldGrace := amllQQBases, kugouBase, lrclibBase, enhanceGraceWindow
	t.Cleanup(func() {
		amllQQBases, kugouBase, lrclibBase, enhanceGraceWindow = oldQQBases, oldKugou, oldLRCLIB, oldGrace
	})
	enhanceGraceWindow = 80 * time.Millisecond

	var requestedQQPath string
	amllSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedQQPath = r.URL.Path
		_, _ = w.Write([]byte(`<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata"><body><div><p begin="00:01.000" end="00:04.000"><span begin="00:01.000" end="00:02.000">だから</span><span begin="00:02.000" end="00:04.000">僕は</span><span ttm:role="x-translation">所以我</span></p></div></body></tt>`))
	}))
	defer amllSrv.Close()
	amllQQBases = []string{amllSrv.URL + "/"}

	var lrclibHits int
	lrclibSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lrclibHits++
		_, _ = w.Write([]byte(`[]`))
	}))
	defer lrclibSrv.Close()
	lrclibBase = lrclibSrv.URL

	kugouSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer kugouSrv.Close()
	kugouBase = kugouSrv.URL

	base := []lyrics.Line{
		{At: time.Second, End: 4 * time.Second, Text: "だから僕は"},
	}
	crossCancelled := make(chan struct{})
	start := time.Now()
	lines, src := Enhance(context.Background(), Song{
		QQMid:   "000GFGA02Syvxk|003wgGRZ2YyY3q",
		Name:    "だから僕は音楽を辞めた",
		Artists: []string{"ヨルシカ"},
		Length:  240 * time.Second,
	}, Options{
		Priority:      PriorityBilingualWord,
		AutoBilingual: true,
		Base:          base,
		CrossFetch: func(ctx context.Context, _ *Song) ([]lyrics.Line, string) {
			select {
			case <-time.After(3 * time.Second):
			case <-ctx.Done():
				close(crossCancelled)
			}
			return nil, ""
		},
	})
	elapsed := time.Since(start)
	if requestedQQPath != "/000GFGA02Syvxk.ttml" {
		t.Fatalf("amllQQ requested %q, want /000GFGA02Syvxk.ttml", requestedQQPath)
	}
	if len(lines) == 0 || src != "AMLL-QQ" {
		t.Fatalf("expected AMLL-QQ winner, got src=%q lines=%+v", src, lines)
	}
	if elapsed > time.Second {
		t.Fatalf("Enhance did not early-stop: elapsed=%v", elapsed)
	}
	if lrclibHits != 0 {
		t.Fatalf("LRCLIB should be skipped when base is non-empty, got %d hits", lrclibHits)
	}
	select {
	case <-crossCancelled:
	case <-time.After(time.Second):
		t.Fatal("slow CrossFetch context was not cancelled on early-stop")
	}

	// Empty base should still allow LRCLIB fallback.
	amllQQBases = nil
	kugouBase = lrclibSrv.URL
	_, _ = Enhance(context.Background(), Song{Name: "EmptyBase", Artists: []string{"Artist"}}, Options{
		Priority: PriorityBilingualWord,
		Base:     nil,
	})
	if lrclibHits == 0 {
		t.Fatal("expected LRCLIB to be queried when base is empty")
	}

	// Caller cancellation aborts Enhance immediately.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()
	startCancel := time.Now()
	gotCancel, _ := Enhance(ctx, Song{Name: "Cancelled"}, Options{
		Priority: PriorityBilingualWord,
		CrossFetch: func(cctx context.Context, _ *Song) ([]lyrics.Line, string) {
			<-cctx.Done()
			return nil, ""
		},
	})
	if len(gotCancel) != 0 || time.Since(startCancel) > time.Second {
		t.Fatalf("caller cancel did not abort promptly: lines=%d elapsed=%v", len(gotCancel), time.Since(startCancel))
	}
}
