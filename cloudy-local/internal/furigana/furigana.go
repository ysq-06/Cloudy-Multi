// Package furigana generates hiragana readings (furigana) aligned to kanji
// substrings in Japanese lyrics using an externally downloaded kagome IPA dict.
package furigana

import (
	"errors"
	"os"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"github.com/ikawaha/kagome/v2/tokenizer"

	"netease-music-mygo/internal/lyrics"
)

// Span represents one contiguous kanji run within a line and its hiragana reading.
type Span struct {
	UTF16Start int
	UTF16End   int
	Base       string
	Reading    string
}

const maxCachedLines = 2048

var (
	mu             sync.RWMutex
	dictPath       string
	tokInst        furiganaEngine
	loadAttempted  bool
	loadPending    bool
	loadGeneration uint64
	cache          = make(map[string][]Span)
)

// Init sets the path of the optional external dictionary file (e.g. ipa.dict).
// It does not force loading into memory until AnnotateLine runs or Reload is called.
func Init(path string) {
	mu.Lock()
	var old furiganaEngine
	if dictPath != path {
		dictPath = path
		old = tokInst
		tokInst = nil
		loadAttempted = false
		loadPending = false
		loadGeneration++
		clear(cache)
	}
	mu.Unlock()
	if old != nil {
		_ = old.close()
	}
}

// DictPath returns the configured path of the external dictionary file.
func DictPath() string {
	mu.RLock()
	defer mu.RUnlock()
	return dictPath
}

// Ready reports whether the furigana dictionary is loaded or present on disk.
func Ready() bool {
	mu.RLock()
	tok := tokInst
	pending := loadPending
	attempted := loadAttempted
	p := dictPath
	mu.RUnlock()
	if tok != nil || pending {
		return true
	}
	if attempted {
		return false
	}
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 1024
}

// Loaded reports whether the tokenizer dictionary is currently resident in memory.
func Loaded() bool {
	mu.RLock()
	ok := tokInst != nil
	mu.RUnlock()
	return ok
}

// Unload drops the resident tokenizer (unmapping flat dict if mapped) and cached
// spans while keeping dictionary files on disk for fast lazy reload.
func Unload() {
	mu.Lock()
	old := tokInst
	tokInst = nil
	loadAttempted = false
	loadPending = false
	loadGeneration++
	clear(cache)
	mu.Unlock()
	if old != nil {
		_ = old.close()
	}
}

// DictFileSize returns the size in bytes of the dictionary file on disk, or 0 if absent.
func DictFileSize() int64 {
	mu.RLock()
	p := dictPath
	mu.RUnlock()
	if p == "" {
		return 0
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}

// LoadFile opens and validates an external zipped kagome dictionary at path,
// compiling or mapping its pointer-free flat cache for subsequent calls.
func LoadFile(path string) error {
	eng, err := loadEngine(path)
	if err != nil {
		return err
	}
	mu.Lock()
	old := tokInst
	dictPath = path
	tokInst = eng
	loadAttempted = true
	loadPending = false
	loadGeneration++
	clear(cache)
	mu.Unlock()
	if old != nil {
		_ = old.close()
	}
	return nil
}

// Preload initializes the tokenizer off the UI thread. While it runs,
// AnnotateLine returns no spans rather than loading the archive during drawing.
func Preload(path string, done func(error)) {
	mu.Lock()
	if path == "" {
		path = dictPath
	}
	if path == "" {
		mu.Unlock()
		if done != nil {
			done(errors.New("未指定日语词典路径"))
		}
		return
	}
	var old furiganaEngine
	if dictPath != path {
		dictPath = path
		old = tokInst
		tokInst = nil
		loadAttempted = false
		loadPending = false
		loadGeneration++
		clear(cache)
	}
	if tokInst != nil {
		mu.Unlock()
		if old != nil {
			_ = old.close()
		}
		if done != nil {
			done(nil)
		}
		return
	}
	if loadPending {
		mu.Unlock()
		if old != nil {
			_ = old.close()
		}
		return
	}
	loadPending = true
	loadAttempted = true
	generation := loadGeneration
	mu.Unlock()
	if old != nil {
		_ = old.close()
	}

	go func() {
		eng, err := loadEngine(path)
		var drop furiganaEngine
		mu.Lock()
		if loadGeneration == generation && dictPath == path {
			if err == nil {
				drop = tokInst
				tokInst = eng
			}
			loadPending = false
			clear(cache)
		} else {
			drop = eng
		}
		mu.Unlock()
		if drop != nil {
			_ = drop.close()
		}
		if done != nil {
			done(err)
		}
	}()
}

// RemoveDict unloads the tokenizer, clears cached spans, and removes both the
// downloaded zip dictionary and its compiled flat cache file on disk.
func RemoveDict() error {
	mu.Lock()
	p := dictPath
	old := tokInst
	tokInst = nil
	loadAttempted = false
	loadPending = false
	loadGeneration++
	clear(cache)
	mu.Unlock()
	if old != nil {
		_ = old.close()
	}
	if p == "" {
		return nil
	}
	_ = os.Remove(flatDictPath(p))
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// tokenizerLoader is overridden by unit tests; nil uses the default mmap flat-dict loader.
var tokenizerLoader func(string) (*tokenizer.Tokenizer, error)

func loadEngine(path string) (furiganaEngine, error) {
	if tokenizerLoader != nil {
		tok, err := tokenizerLoader(path)
		if err != nil {
			return nil, err
		}
		return kagomeEngine{tok: tok}, nil
	}
	return openFlatOrCompile(path)
}

func activeTokenizerLocked() furiganaEngine {
	return tokInst
}

func ensureTokenizerLoaded() furiganaEngine {
	mu.Lock()
	if tokInst != nil || loadAttempted || loadPending || dictPath == "" {
		tok := tokInst
		mu.Unlock()
		return tok
	}
	p := dictPath
	generation := loadGeneration
	loadPending = true
	loadAttempted = true
	mu.Unlock()

	// Lazily load once from disk on first use.
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() <= 1024 {
		mu.Lock()
		if loadGeneration == generation && dictPath == p {
			loadPending = false
		}
		mu.Unlock()
		return nil
	}
	loaded, err := loadEngine(p)
	var drop furiganaEngine
	mu.Lock()
	if loadGeneration == generation && dictPath == p {
		loadPending = false
		if err == nil {
			if tokInst == nil {
				tokInst = loaded
			} else {
				drop = loaded
			}
		}
	} else {
		drop = loaded
	}
	res := tokInst
	mu.Unlock()
	if drop != nil {
		_ = drop.close()
	}
	return res
}

// IsJapaneseLyrics reports whether lines contain Japanese kana characters
// (Hiragana or Katakana), ensuring pure Chinese/Cantonese/English lyrics are
// never annotated with Japanese furigana.
func IsJapaneseLyrics(lines []lyrics.Line) bool {
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t == "" || lyrics.IsCredit(t) {
			continue
		}
		if HasKana(t) {
			return true
		}
	}
	return false
}

// HasKana reports whether s contains Hiragana or Katakana characters.
func HasKana(s string) bool {
	for _, r := range s {
		if isKana(r) {
			return true
		}
	}
	return false
}

// HasKanji reports whether s contains at least one Kanji / iteration mark.
func HasKanji(s string) bool {
	for _, r := range s {
		if isKanji(r) {
			return true
		}
	}
	return false
}

func isKana(r rune) bool {
	return (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF)
}

func isKanji(r rune) bool {
	return unicode.In(r, unicode.Han) || r == '々'
}

func toHiraganaRune(r rune) rune {
	if r >= 0x30A1 && r <= 0x30F6 {
		return r - 0x60
	}
	return r
}

func toHiraganaRunes(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = toHiraganaRune(r)
	}
	return out
}

func runesContainKanji(rs []rune) bool {
	for _, r := range rs {
		if isKanji(r) {
			return true
		}
	}
	return false
}

func countKanji(rs []rune) int {
	n := 0
	for _, r := range rs {
		if isKanji(r) {
			n++
		}
	}
	return n
}

func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		n += utf16.RuneLen(r)
	}
	return n
}

// AnnotateLine returns kanji-to-hiragana furigana spans for text, stripping okurigana
// and returning cached slices when called repeatedly for the same line.
func AnnotateLine(text string) []Span {
	if text == "" || !HasKanji(text) {
		return nil
	}
	mu.RLock()
	if cached, ok := cache[text]; ok {
		mu.RUnlock()
		return cached
	}
	tok := activeTokenizerLocked()
	var tokens []furiganaToken
	if tok != nil {
		// Hold RLock across tokenization so Unload never unmaps an active flat dict.
		tokens = tok.tokenize(text)
	}
	mu.RUnlock()

	if tok == nil {
		if ensureTokenizerLoaded() == nil {
			return nil
		}
		mu.RLock()
		tok = activeTokenizerLocked()
		if tok != nil {
			tokens = tok.tokenize(text)
		}
		mu.RUnlock()
		if tok == nil {
			return nil
		}
	}

	var spans []Span
	u16Pos := 0
	for _, tk := range tokens {
		sf := []rune(tk.surface)
		sfU16 := utf16Len(sf)
		if !tk.dummy && runesContainKanji(sf) && tk.reading != "" && tk.reading != "*" {
			rd := toHiraganaRunes([]rune(tk.reading))
			if len(rd) > 0 && !slicesEqual(toHiraganaRunes(sf), rd) {
				extractKanjiSpans(sf, rd, u16Pos, &spans)
			}
		}
		u16Pos += sfU16
	}

	mu.Lock()
	if len(cache) >= maxCachedLines {
		clear(cache)
	}
	cache[text] = spans
	mu.Unlock()
	return spans
}

func slicesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// extractKanjiSpans trims matching prefix/suffix okurigana and splits around any
// internal kana character (e.g. 振り返 -> 振:ふ + 返:かえ) so only kanji runs get spans.
func extractKanjiSpans(sf, rd []rune, baseU16 int, out *[]Span) {
	// Trim matching leading kana.
	for len(sf) > 0 && len(rd) > 0 && !isKanji(sf[0]) {
		if toHiraganaRune(sf[0]) != rd[0] {
			break
		}
		baseU16 += utf16.RuneLen(sf[0])
		sf = sf[1:]
		rd = rd[1:]
	}
	// Trim matching trailing kana (okurigana).
	for len(sf) > 0 && len(rd) > 0 && !isKanji(sf[len(sf)-1]) {
		if toHiraganaRune(sf[len(sf)-1]) != rd[len(rd)-1] {
			break
		}
		sf = sf[:len(sf)-1]
		rd = rd[:len(rd)-1]
	}
	if len(sf) == 0 || len(rd) == 0 || !runesContainKanji(sf) {
		return
	}

	// Look for an internal non-kanji kana anchor inside sf to split compound tokens cleanly.
	splitIdx := -1
	for i, r := range sf {
		if isKana(r) {
			splitIdx = i
			break
		}
	}
	if splitIdx >= 0 {
		anchor := toHiraganaRune(sf[splitIdx])
		leftMin := countKanji(sf[:splitIdx])
		rightMin := countKanji(sf[splitIdx+1:])
		for j := leftMin; j+1+rightMin <= len(rd); j++ {
			if rd[j] == anchor {
				extractKanjiSpans(sf[:splitIdx], rd[:j], baseU16, out)
				nextU16 := baseU16 + utf16Len(sf[:splitIdx+1])
				extractKanjiSpans(sf[splitIdx+1:], rd[j+1:], nextU16, out)
				return
			}
		}
	}

	// Only emit when all remaining runes in sf are kanji (avoid noisy partial mismatches).
	if countKanji(sf) == len(sf) {
		*out = append(*out, Span{
			UTF16Start: baseU16,
			UTF16End:   baseU16 + utf16Len(sf),
			Base:       string(sf),
			Reading:    string(rd),
		})
	}
}
