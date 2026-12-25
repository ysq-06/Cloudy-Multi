// Package wordlyrics finds word-timed and bilingual lyrics across multiple
// sources: AMLL TTML (NetEase & QQ databases), cross-source NetEase/QQ, Kugou
// KRC multi-candidate lookup, and LRCLIB fallback.
package wordlyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"netease-music-mygo/internal/lyrics"
)

// A Song is what the lyrics are looked up by.
type Song struct {
	ID      int64 // NetEase's
	QQMid   string
	Name    string
	Artists []string
	Length  time.Duration
}

// Priority controls how Enhance ranks and selects external lyrics.
type Priority string

const (
	PriorityBilingualWord Priority = "bilingual-word" // 双语逐字优先（默认）
	PriorityBilingual     Priority = "bilingual"      // 双语优先
	PriorityWord          Priority = "word"           // 逐字优先
	PrioritySourceOnly    Priority = "source-only"    // 仅使用当前音源
)

// NormalizePriority returns p when valid, else PriorityBilingualWord.
func NormalizePriority(p string) Priority {
	switch Priority(p) {
	case PriorityBilingualWord, PriorityBilingual, PriorityWord, PrioritySourceOnly:
		return Priority(p)
	default:
		return PriorityBilingualWord
	}
}

// CrossSourceFunc resolves peer-catalog lyrics for s (NetEase <-> QQ) and may
// also enrich s with discovered peer IDs when available.
type CrossSourceFunc func(ctx context.Context, s *Song) ([]lyrics.Line, string)

// ExternalLyricFunc resolves lyrics for s from an external plugin lyric provider.
type ExternalLyricFunc func(ctx context.Context, s Song) ([]lyrics.Line, string, error)

var (
	extMu        sync.RWMutex
	extProviders = make(map[string]ExternalLyricFunc)
)

// RegisterExternalProvider mounts an external (plugin) lyric provider by id.
func RegisterExternalProvider(id string, fn ExternalLyricFunc) {
	if id == "" || fn == nil {
		return
	}
	extMu.Lock()
	extProviders[id] = fn
	extMu.Unlock()
}

// UnregisterExternalProvider removes a previously mounted external lyric provider.
func UnregisterExternalProvider(id string) {
	if id == "" {
		return
	}
	extMu.Lock()
	delete(extProviders, id)
	extMu.Unlock()
}

func externalProvidersSnapshot() []ExternalLyricFunc {
	extMu.RLock()
	out := make([]ExternalLyricFunc, 0, len(extProviders))
	for _, fn := range extProviders {
		out = append(out, fn)
	}
	extMu.RUnlock()
	return out
}

// Options controls multi-source lyric fetching, fusion, and ranking.
type Options struct {
	Priority      Priority
	AutoBilingual bool
	Base          []lyrics.Line
	CrossFetch    CrossSourceFunc
}

type candidate struct {
	lines      []lyrics.Line
	source     string
	confidence int
}

// client keeps a lookup short: it only stands in for lyrics already shown.
var client = &http.Client{Timeout: 8 * time.Second}

// DiagLog, if set, receives concise diagnostic messages for lyric enhancement.
var DiagLog func(format string, args ...any)

func diagf(format string, args ...any) {
	if DiagLog != nil {
		DiagLog(format, args...)
	}
}

// amllBases are where the AMLL TTML database's NetEase lyrics are read
// from: fast CN-reachable mirrors first, then raw GitHub as fallback.
var amllBases = []string{
	"https://gh-proxy.com/https://raw.githubusercontent.com/amll-dev/amll-ttml-db/main/ncm-lyrics/",
	"https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/ncm-lyrics/",
	"https://raw.githubusercontent.com/amll-dev/amll-ttml-db/main/ncm-lyrics/",
}

var amllQQBases = []string{
	"https://gh-proxy.com/https://raw.githubusercontent.com/amll-dev/amll-ttml-db/main/qq-lyrics/",
	"https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/qq-lyrics/",
	"https://raw.githubusercontent.com/amll-dev/amll-ttml-db/main/qq-lyrics/",
}

const (
	amllHostCooldownPeriod = 2 * time.Minute
	amllAttemptTimeout     = 3500 * time.Millisecond
	amllHedgeDelay         = 250 * time.Millisecond
)

// enhanceGraceWindow is how long Enhance keeps waiting for a higher-confidence
// source (such as AMLL) after a lower-confidence candidate already satisfies
// the target priority tier. Tests may shorten it.
var enhanceGraceWindow = 450 * time.Millisecond

// CleanQQMid strips composite "|mediamid" suffixes from QQ Music track IDs.
func CleanQQMid(id string) string {
	id = strings.TrimSpace(id)
	if mid, _, ok := strings.Cut(id, "|"); ok {
		return strings.TrimSpace(mid)
	}
	return id
}

var (
	amllMirrorMu       sync.Mutex
	amllHostCooldown   = map[string]time.Time{}
	amllPreferredHost  string
)

// kugouBase is Kugou's lyrics server; tests replace it.
var kugouBase = "http://lyrics.kugou.com"

// lrclibBase is LRCLIB's public lyric server; tests replace it.
var lrclibBase = "https://lrclib.net"

// errNone says a source has no lyrics for the song.
var errNone = errors.New("wordlyrics: none")

// Find returns word-timed lyrics of s, and where they are from ("AMLL",
// "酷狗"), or none. Lyrics whose words are all spread evenly are not
// returned: they are no better than NetEase's lines.
func Find(ctx context.Context, s Song) ([]lyrics.Line, string) {
	if s.ID > 0 {
		if lines, err := amll(ctx, s.ID); err == nil && len(lines) > 0 {
			return lines, "AMLL"
		}
	}
	if s.QQMid != "" {
		if lines, err := amllQQ(ctx, s.QQMid); err == nil && len(lines) > 0 {
			return lines, "AMLL-QQ"
		}
	}
	if s.Name != "" && s.Length > 0 {
		if lines, err := kugou(ctx, s); err == nil && len(lines) > 0 && lyrics.Uneven(lines) {
			return lines, "酷狗"
		}
	}
	return nil, ""
}

// Enhance concurrently queries available lyric sources, scores agreement with
// opts.Base, fuses word-timed lines with translations when needed, and returns
// an improved lyric set if it outranks opts.Base under opts.Priority.
func Enhance(ctx context.Context, s Song, opts Options) ([]lyrics.Line, string) {
	priority := NormalizePriority(string(opts.Priority))
	if priority == PrioritySourceOnly {
		return nil, ""
	}
	base := opts.Base
	baseHasWord := hasWordTimed(base)
	baseHasTrans := translationCoverage(base) >= 0.30
	needTrans := opts.AutoBilingual && NeedsBilingual(base)
	if len(base) > 0 && baseHasWord && (baseHasTrans || !needTrans) {
		return nil, ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	startedAt := time.Now()
	enhanceCtx, cancelEnhance := context.WithCancel(ctx)
	defer cancelEnhance()

	notifyCh := make(chan struct{}, 1)
	var mu sync.Mutex
	var pool []candidate
	add := func(lines []lyrics.Line, src string, conf int) {
		if len(lines) == 0 || lyrics.IsPlain(lines) {
			return
		}
		if len(base) > 0 && !lyrics.Agrees(lines, base) {
			return
		}
		mu.Lock()
		pool = append(pool, candidate{lines: lines, source: src, confidence: conf})
		mu.Unlock()
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	}

	// Cross-source fetch runs up-front or concurrently to potentially discover
	// peer NetEase ID / QQ Mid for AMLL databases.
	var wg sync.WaitGroup
	var crossDone sync.WaitGroup
	songCopy := s
	var songMu sync.Mutex

	if opts.CrossFetch != nil {
		wg.Add(1)
		crossDone.Add(1)
		go func() {
			defer wg.Done()
			defer crossDone.Done()
			cs := s
			if lines, src := opts.CrossFetch(enhanceCtx, &cs); len(lines) > 0 {
				add(lines, src, 12)
				songMu.Lock()
				if songCopy.ID <= 0 && cs.ID > 0 {
					songCopy.ID = cs.ID
				}
				if songCopy.QQMid == "" && cs.QQMid != "" {
					songCopy.QQMid = CleanQQMid(cs.QQMid)
				}
				songMu.Unlock()
			} else {
				songMu.Lock()
				if songCopy.ID <= 0 && cs.ID > 0 {
					songCopy.ID = cs.ID
				}
				if songCopy.QQMid == "" && cs.QQMid != "" {
					songCopy.QQMid = CleanQQMid(cs.QQMid)
				}
				songMu.Unlock()
			}
		}()
	}

	if s.ID > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if lines, err := amll(enhanceCtx, s.ID); err == nil && len(lines) > 0 {
				add(lines, "AMLL", 15)
			}
		}()
	}
	if mid := CleanQQMid(s.QQMid); mid != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if lines, err := amllQQ(enhanceCtx, mid); err == nil && len(lines) > 0 {
				add(lines, "AMLL-QQ", 15)
			}
		}()
	}
	if s.Name != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, lines := range kugouMulti(enhanceCtx, s, 3) {
				add(lines, "酷狗", 8)
			}
		}()
		// LRCLIB serves line-timed untranslated lyrics only, so skip it when
		// timed base lines already exist.
		if len(base) == 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if lines, err := lrclib(enhanceCtx, s); err == nil && len(lines) > 0 {
					add(lines, "LRCLIB", 5)
				}
			}()
		}
	}

	for _, extFn := range externalProvidersSnapshot() {
		extFn := extFn
		wg.Add(1)
		go func() {
			defer wg.Done()
			extCtx, extCancel := context.WithTimeout(enhanceCtx, 4*time.Second)
			defer extCancel()
			if lines, srcName, err := extFn(extCtx, s); err == nil && len(lines) > 0 {
				if srcName == "" {
					srcName = "扩展歌词源"
				}
				add(lines, srcName, 9)
			}
		}()
	}

	// If CrossFetch discovered a new NetEase ID or QQMid we didn't have at start,
	// query AMLL for that discovered ID before completing.
	if opts.CrossFetch != nil && (s.ID <= 0 || CleanQQMid(s.QQMid) == "") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			crossDone.Wait()
			if enhanceCtx.Err() != nil {
				return
			}
			songMu.Lock()
			discoveredID := songCopy.ID
			discoveredQQ := songCopy.QQMid
			songMu.Unlock()
			if s.ID <= 0 && discoveredID > 0 {
				if lines, err := amll(enhanceCtx, discoveredID); err == nil && len(lines) > 0 {
					add(lines, "AMLL", 15)
				}
			}
			if CleanQQMid(s.QQMid) == "" && discoveredQQ != "" {
				if lines, err := amllQQ(enhanceCtx, discoveredQQ); err == nil && len(lines) > 0 {
					add(lines, "AMLL-QQ", 15)
				}
			}
		}()
	}

	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(allDone)
	}()

	var graceTimer *time.Timer
	var graceC <-chan time.Time
	stopGrace := func() {
		if graceTimer != nil {
			if !graceTimer.Stop() {
				select {
				case <-graceTimer.C:
				default:
				}
			}
			graceTimer = nil
			graceC = nil
		}
	}

waitLoop:
	for {
		select {
		case <-ctx.Done():
			cancelEnhance()
			stopGrace()
			return nil, ""
		case <-allDone:
			stopGrace()
			break waitLoop
		case <-notifyCh:
			mu.Lock()
			satisfied, highConf := enhanceTargetReady(pool, base, priority, opts.AutoBilingual)
			mu.Unlock()
			if highConf {
				cancelEnhance()
				stopGrace()
				break waitLoop
			}
			if satisfied && graceTimer == nil {
				graceTimer = time.NewTimer(enhanceGraceWindow)
				graceC = graceTimer.C
			}
		case <-graceC:
			cancelEnhance()
			stopGrace()
			break waitLoop
		}
	}

	// Snapshot pool under mu so unwinding goroutines cannot race with fusion/ranking.
	mu.Lock()
	snapPool := slices.Clone(pool)
	mu.Unlock()
	elapsedMs := time.Since(startedAt).Milliseconds()
	baseTransCov := translationCoverage(base)
	if len(snapPool) == 0 {
		diagf("lyrics-enhance: song=%q id=%d qq=%q prio=%s base(n=%d,word=%v,trans=%.0f%%) pool=0 winner=\"\" reason=no-candidate ms=%d",
			s.Name, s.ID, CleanQQMid(s.QQMid), priority, len(base), baseHasWord, baseTransCov*100, elapsedMs)
		return nil, ""
	}

	// Dual-source fusion: combine the strongest word-timed candidate (or Base)
	// with the strongest translated candidate when one has words and another has translations.
	var bestWord, bestTrans *candidate
	if len(base) > 0 && baseHasWord {
		b := candidate{lines: base, source: "当前源", confidence: 10}
		bestWord = &b
	}
	if len(base) > 0 && baseHasTrans {
		b := candidate{lines: base, source: "当前源", confidence: 10}
		bestTrans = &b
	}
	for i := range snapPool {
		c := &snapPool[i]
		if hasWordTimed(c.lines) && (bestWord == nil || candidateWordRank(*c) > candidateWordRank(*bestWord)) {
			bestWord = c
		}
		if translationCoverage(c.lines) >= 0.20 && (bestTrans == nil || candidateTransRank(*c) > candidateTransRank(*bestTrans)) {
			bestTrans = c
		}
	}
	if bestWord != nil && bestTrans != nil && translationCoverage(bestWord.lines) < 0.30 {
		fused := lyrics.KeepTranslations(slices.Clone(bestWord.lines), bestTrans.lines)
		if cov := translationCoverage(fused); cov > translationCoverage(bestWord.lines) {
			snapPool = append(snapPool, candidate{
				lines:      fused,
				source:     bestWord.source + "+" + bestTrans.source,
				confidence: max(bestWord.confidence, bestTrans.confidence) + 2,
			})
		}
	}

	// Also allow candidates lacking base's own translations/romanizations to inherit them.
	if len(base) > 0 {
		for i := range snapPool {
			snapPool[i].lines = lyrics.KeepTranslations(slices.Clone(snapPool[i].lines), base)
		}
	}

	baseScore := scoreLines(base, 10, priority, opts.AutoBilingual)
	if len(base) == 0 {
		baseScore = -1
	}

	var best *candidate
	bestScore := baseScore
	for i := range snapPool {
		c := &snapPool[i]
		sc := scoreLines(c.lines, c.confidence, priority, opts.AutoBilingual)
		// Under PriorityWord with AutoBilingual off, still don't replace existing
		// timed lines if candidate isn't strictly better.
		if sc > bestScore {
			bestScore = sc
			best = c
		}
	}
	if best == nil {
		diagf("lyrics-enhance: song=%q id=%d qq=%q prio=%s base(n=%d,word=%v,trans=%.0f%%,score=%d) pool=%d winner=\"\" reason=base-outranks ms=%d",
			s.Name, s.ID, CleanQQMid(s.QQMid), priority, len(base), baseHasWord, baseTransCov*100, baseScore, len(snapPool), elapsedMs)
		return nil, ""
	}
	// If PriorityWord and AutoBilingual is false, ensure we didn't downgrade word timing
	// merely because a line-timed source came from another provider.
	if priority == PriorityWord && !opts.AutoBilingual && baseHasWord && !hasWordTimed(best.lines) {
		diagf("lyrics-enhance: song=%q id=%d qq=%q prio=%s base(n=%d,word=%v,trans=%.0f%%) pool=%d winner=\"\" reason=word-downgrade-guard ms=%d",
			s.Name, s.ID, CleanQQMid(s.QQMid), priority, len(base), baseHasWord, baseTransCov*100, len(snapPool), elapsedMs)
		return nil, ""
	}
	diagf("lyrics-enhance: song=%q id=%d qq=%q prio=%s base(n=%d,word=%v,trans=%.0f%%,score=%d) pool=%d winner=%q(word=%v,trans=%.0f%%,score=%d) reason=ok ms=%d",
		s.Name, s.ID, CleanQQMid(s.QQMid), priority, len(base), baseHasWord, baseTransCov*100, baseScore, len(snapPool),
		best.source, hasWordTimed(best.lines), translationCoverage(best.lines)*100, bestScore, elapsedMs)
	return best.lines, best.source
}

func enhanceTargetReady(pool []candidate, base []lyrics.Line, priority Priority, autoBilingual bool) (satisfied, highConf bool) {
	needTrans := autoBilingual && NeedsBilingual(base)
	hasWord := len(base) > 0 && hasWordTimed(base)
	hasTrans := len(base) > 0 && translationCoverage(base) >= 0.30
	highWordConf := false
	for i := range pool {
		c := &pool[i]
		if hasWordTimed(c.lines) {
			hasWord = true
			if c.confidence >= 15 {
				highWordConf = true
			}
		}
		if translationCoverage(c.lines) >= 0.30 {
			hasTrans = true
		}
	}
	switch priority {
	case PriorityBilingual:
		if needTrans {
			satisfied = hasTrans
		} else {
			satisfied = hasWord
		}
		highConf = satisfied && hasWord && highWordConf
	case PriorityWord:
		satisfied = hasWord && (!autoBilingual || !needTrans || hasTrans)
		highConf = satisfied && highWordConf
	default: // PriorityBilingualWord
		satisfied = hasWord && (!needTrans || hasTrans)
		highConf = satisfied && highWordConf
	}
	return satisfied, highConf
}

func candidateWordRank(c candidate) int {
	return c.confidence*10 + boolInt(lyrics.Uneven(c.lines))*5 + boolInt(translationCoverage(c.lines) >= 0.3)*2
}

func candidateTransRank(c candidate) int {
	cov := int(translationCoverage(c.lines) * 100)
	return c.confidence*100 + cov
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func hasWordTimed(lines []lyrics.Line) bool {
	sung, timed := 0, 0
	for _, l := range lines {
		if strings.TrimSpace(l.Text) == "" || lyrics.IsCredit(l.Text) {
			continue
		}
		sung++
		if l.Timed {
			timed++
		}
	}
	if sung == 0 {
		for _, l := range lines {
			if l.Timed {
				return true
			}
		}
		return false
	}
	return timed*2 >= sung
}

func translationCoverage(lines []lyrics.Line) float64 {
	sung, trans := 0, 0
	for _, l := range lines {
		if strings.TrimSpace(l.Text) == "" || lyrics.IsCredit(l.Text) {
			continue
		}
		sung++
		if strings.TrimSpace(l.Translation) != "" {
			trans++
		}
	}
	if sung == 0 {
		return 0
	}
	return float64(trans) / float64(sung)
}

func romanCoverage(lines []lyrics.Line) float64 {
	sung, rom := 0, 0
	for _, l := range lines {
		if strings.TrimSpace(l.Text) == "" || lyrics.IsCredit(l.Text) {
			continue
		}
		sung++
		if strings.TrimSpace(l.Roman) != "" {
			rom++
		}
	}
	if sung == 0 {
		return 0
	}
	return float64(rom) / float64(sung)
}

func scoreLines(lines []lyrics.Line, confidence int, priority Priority, autoBilingual bool) int {
	if len(lines) == 0 {
		return 0
	}
	word := hasWordTimed(lines)
	trans := translationCoverage(lines) >= 0.30
	roman := romanCoverage(lines) >= 0.30

	var tier int
	switch priority {
	case PriorityBilingual:
		switch {
		case word && trans:
			tier = 4000
		case trans:
			tier = 3600
		case word:
			tier = 2000
		default:
			tier = 1000
		}
	case PriorityWord:
		if autoBilingual && word && trans {
			tier = 4000
		} else if word {
			tier = 3500
			if trans {
				tier += 300
			}
		} else if trans {
			tier = 2200
		} else {
			tier = 1000
		}
	default: // PriorityBilingualWord
		switch {
		case word && trans:
			tier = 4000
		case word:
			// Never let a line-timed-only translation suppress genuine word-by-word timing.
			tier = 3300
		case trans:
			tier = 2900
		default:
			tier = 1000
		}
	}
	if roman {
		tier += 40
	}
	return tier + confidence
}

const cantoneseMarkers = "嘅喺唔咗佢咁啲冇嚟睇嘢搵乜係嗰諗啩㗎咩啫喇喂喎嘞"

// NeedsBilingual reports whether lines are mostly foreign-language or Cantonese
// while lacking Chinese translation coverage.
func NeedsBilingual(lines []lyrics.Line) bool {
	if len(lines) == 0 || lyrics.IsPlain(lines) {
		return false
	}
	sung := 0
	need := 0
	trans := 0
	for _, l := range lines {
		text := strings.TrimSpace(l.Text)
		if text == "" || lyrics.IsCredit(text) {
			continue
		}
		sung++
		if strings.TrimSpace(l.Translation) != "" {
			trans++
		}
		if lineNeedsTranslation(text) {
			need++
		}
	}
	if sung == 0 {
		return false
	}
	if float64(trans)/float64(sung) >= 0.30 {
		return false
	}
	return float64(need)/float64(sung) >= 0.25
}

func lineNeedsTranslation(text string) bool {
	total := 0
	latin := 0
	hasKanaOrHangul := false
	hasCantonese := false
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsNumber(r) {
			continue
		}
		total++
		switch {
		case (r >= 0x3040 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7AF) || (r >= 0x1100 && r <= 0x11FF) || (r >= 0x3130 && r <= 0x318F) || (r >= 0xFFA0 && r <= 0xFFDC):
			hasKanaOrHangul = true
		case unicode.In(r, unicode.Latin):
			latin++
		case strings.ContainsRune(cantoneseMarkers, r):
			hasCantonese = true
		}
	}
	if hasKanaOrHangul || hasCantonese {
		return true
	}
	return total >= 3 && float64(latin)/float64(total) >= 0.50
}

func get(ctx context.Context, u string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	res, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return b, res.StatusCode, err
}

func amll(ctx context.Context, id int64) ([]lyrics.Line, error) {
	return amllFromBases(ctx, amllBases, fmt.Sprintf("%d.ttml", id))
}

func amllQQ(ctx context.Context, mid string) ([]lyrics.Line, error) {
	mid = CleanQQMid(mid)
	if mid == "" {
		return nil, errNone
	}
	return amllFromBases(ctx, amllQQBases, mid+".ttml")
}

func baseHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.ToLower(u.Host)
}

func isLoopbackHost(host string) bool {
	return strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "[::1]") || strings.HasPrefix(host, "localhost")
}

func orderAMLLBases(bases []string) []string {
	if len(bases) <= 1 {
		return bases
	}
	now := time.Now()
	amllMirrorMu.Lock()
	preferred := amllPreferredHost
	cooled := make(map[string]bool, len(bases))
	for _, b := range bases {
		h := baseHost(b)
		if h == "" || isLoopbackHost(h) {
			continue
		}
		if until, ok := amllHostCooldown[h]; ok {
			if now.Before(until) {
				cooled[h] = true
			} else {
				delete(amllHostCooldown, h)
			}
		}
	}
	amllMirrorMu.Unlock()

	var front, rest, late []string
	for _, b := range bases {
		h := baseHost(b)
		switch {
		case cooled[h]:
			late = append(late, b)
		case preferred != "" && h == preferred:
			front = append(front, b)
		default:
			rest = append(rest, b)
		}
	}
	out := make([]string, 0, len(bases))
	out = append(out, front...)
	out = append(out, rest...)
	out = append(out, late...)
	return out
}

func markAMLLHostSuccess(base string) {
	h := baseHost(base)
	if h == "" || isLoopbackHost(h) {
		return
	}
	amllMirrorMu.Lock()
	delete(amllHostCooldown, h)
	amllPreferredHost = h
	amllMirrorMu.Unlock()
}

func markAMLLHostFailure(base string) {
	h := baseHost(base)
	if h == "" || isLoopbackHost(h) {
		return
	}
	amllMirrorMu.Lock()
	amllHostCooldown[h] = time.Now().Add(amllHostCooldownPeriod)
	if amllPreferredHost == h {
		amllPreferredHost = ""
	}
	amllMirrorMu.Unlock()
}

func fetchAMLLSingle(ctx context.Context, base, suffix string) ([]lyrics.Line, int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, amllAttemptTimeout)
	defer cancel()
	b, code, err := get(reqCtx, base+suffix)
	if err != nil {
		if ctx.Err() == nil {
			markAMLLHostFailure(base)
		}
		return nil, 0, err
	}
	if code >= 500 || code == 403 || code == 429 {
		markAMLLHostFailure(base)
		return nil, code, errNone
	}
	if code != http.StatusOK {
		return nil, code, errNone
	}
	markAMLLHostSuccess(base)
	return lyrics.ParseTTML(b), code, nil
}

func amllFromBases(ctx context.Context, bases []string, suffix string) ([]lyrics.Line, error) {
	ordered := orderAMLLBases(bases)
	if len(ordered) == 0 {
		return nil, errNone
	}
	if len(ordered) == 1 {
		lines, _, err := fetchAMLLSingle(ctx, ordered[0], suffix)
		if err != nil {
			return nil, err
		}
		return lines, nil
	}

	// Hedge across active mirrors with a brief stagger so a slow or blocked host
	// cannot consume the entire parent deadline across consecutive songs.
	raceCtx, cancelRace := context.WithCancel(ctx)
	defer cancelRace()

	type attemptRes struct {
		lines []lyrics.Line
		code  int
		err   error
	}
	resCh := make(chan attemptRes, len(ordered))
	var activeWG sync.WaitGroup
	launch := func(base string) {
		activeWG.Add(1)
		go func() {
			defer activeWG.Done()
			lines, code, err := fetchAMLLSingle(raceCtx, base, suffix)
			resCh <- attemptRes{lines: lines, code: code, err: err}
		}()
	}

	launch(ordered[0])
	launched := 1
	received := 0
	var hedgeTimer *time.Timer
	var hedgeC <-chan time.Time
	if launched < len(ordered) {
		hedgeTimer = time.NewTimer(amllHedgeDelay)
		defer hedgeTimer.Stop()
		hedgeC = hedgeTimer.C
	}

	for received < len(ordered) {
		select {
		case <-ctx.Done():
			cancelRace()
			return nil, ctx.Err()
		case <-hedgeC:
			if launched < len(ordered) {
				launch(ordered[launched])
				launched++
			}
			if launched < len(ordered) {
				hedgeTimer.Reset(amllHedgeDelay)
			} else {
				hedgeC = nil
			}
		case res := <-resCh:
			received++
			if res.err == nil && len(res.lines) > 0 {
				cancelRace()
				return res.lines, nil
			}
			if launched < len(ordered) {
				launch(ordered[launched])
				launched++
				if hedgeTimer != nil {
					if !hedgeTimer.Stop() {
						select {
						case <-hedgeTimer.C:
						default:
						}
					}
					if launched < len(ordered) {
						hedgeTimer.Reset(amllHedgeDelay)
					} else {
						hedgeC = nil
					}
				}
			}
			if received >= launched && launched >= len(ordered) {
				return nil, errNone
			}
		}
	}
	return nil, errNone
}

type kugouCandidate struct {
	ID        string `json:"id"`
	AccessKey string `json:"accesskey"`
	Song      string `json:"song"`
	Singer    string `json:"singer"`
	Duration  int64  `json:"duration"`
}

func kugou(ctx context.Context, s Song) ([]lyrics.Line, error) {
	cs, err := searchKugou(ctx, s)
	if err != nil {
		return nil, err
	}
	c := pick(cs, s)
	if c == nil {
		return nil, errNone
	}
	return downloadKugou(ctx, *c, s)
}

func kugouMulti(ctx context.Context, s Song, limit int) [][]lyrics.Line {
	cs, err := searchKugou(ctx, s)
	if err != nil {
		return nil
	}
	picked := pickAll(cs, s, limit)
	if len(picked) == 0 {
		return nil
	}
	if len(picked) == 1 {
		if lines, err := downloadKugou(ctx, picked[0], s); err == nil && len(lines) > 0 {
			return [][]lyrics.Line{lines}
		}
		return nil
	}
	dlCtx, cancelDL := context.WithCancel(ctx)
	defer cancelDL()
	results := make([][]lyrics.Line, len(picked))
	var wg sync.WaitGroup
	for i, c := range picked {
		i, c := i, c
		wg.Add(1)
		go func() {
			defer wg.Done()
			lines, err := downloadKugou(dlCtx, c, s)
			if err != nil || len(lines) == 0 {
				return
			}
			results[i] = lines
			if hasWordTimed(lines) && lyrics.Uneven(lines) && translationCoverage(lines) >= 0.30 {
				cancelDL()
			}
		}()
	}
	wg.Wait()
	out := make([][]lyrics.Line, 0, len(picked))
	for _, lines := range results {
		if len(lines) > 0 {
			out = append(out, lines)
		}
	}
	return out
}

func searchKugou(ctx context.Context, s Song) ([]kugouCandidate, error) {
	query := func(kw string) ([]kugouCandidate, error) {
		q := url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"pc"}, "keyword": {kw}, "hash": {""}}
		if s.Length > 0 {
			q.Set("duration", fmt.Sprint(s.Length.Milliseconds()))
		}
		b, code, err := get(ctx, kugouBase+"/search?"+q.Encode())
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			return nil, errNone
		}
		var res struct {
			Candidates []kugouCandidate `json:"candidates"`
		}
		if err := json.Unmarshal(b, &res); err != nil {
			return nil, err
		}
		return res.Candidates, nil
	}

	keyword := s.Name
	if len(s.Artists) > 0 {
		keyword = strings.Join(s.Artists, "、") + " - " + s.Name
	}
	cs, err := query(keyword)
	if err != nil {
		return nil, err
	}
	if len(cs) > 0 {
		return cs, nil
	}
	// Fallback query: primary artist + base title when Kugou returned zero
	// candidates for multi-artist or versioned titles.
	if len(s.Artists) > 1 || strings.ContainsAny(s.Name, "([（【-") {
		altKW := cleanSearchTitle(s.Name)
		if len(s.Artists) > 0 {
			altKW = strings.TrimSpace(s.Artists[0]) + " " + altKW
		}
		altKW = strings.TrimSpace(altKW)
		if altKW != "" && altKW != keyword {
			if altCS, altErr := query(altKW); altErr == nil && len(altCS) > 0 {
				return altCS, nil
			}
		}
	}
	return cs, nil
}

func downloadKugou(ctx context.Context, c kugouCandidate, s Song) ([]lyrics.Line, error) {
	q := url.Values{"ver": {"1"}, "client": {"pc"}, "id": {c.ID}, "accesskey": {c.AccessKey}, "fmt": {"krc"}, "charset": {"utf8"}}
	b, code, err := get(ctx, kugouBase+"/download?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, errNone
	}
	var dl struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(b, &dl); err != nil || dl.Content == "" {
		return nil, errNone
	}
	text, err := lyrics.DecodeKRC(dl.Content)
	if err != nil {
		return nil, err
	}
	return trimKugou(lyrics.ParseKRC(text), s), nil
}

// trimKugou leaves out the line Kugou's lyrics open with, "artist - name",
// and the note on who translated them that stands as the first translation.
func trimKugou(lines []lyrics.Line, s Song) []lyrics.Line {
	if len(lines) > 0 && strings.Contains(lines[0].Text, " - ") && strings.Contains(fold(lines[0].Text), fold(s.Name)) {
		lines = lines[1:]
	}
	for i := range lines {
		if t := lines[i].Translation; strings.Contains(t, "翻译由") || strings.Contains(t, "大模型") {
			lines[i].Translation = ""
		}
	}
	return lines
}

// pick is the first matching candidate; pickAll returns up to limit matching candidates.
func pick(cs []kugouCandidate, s Song) *kugouCandidate {
	all := pickAll(cs, s, 1)
	if len(all) == 0 {
		return nil
	}
	return &all[0]
}

func cleanSearchTitle(s string) string {
	if i := strings.IndexAny(s, "(（[【"); i > 0 {
		s = s[:i]
	}
	if i := strings.Index(s, " - "); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func baseTitleFold(s string) string {
	if i := strings.Index(s, " - "); i > 0 {
		s = s[:i]
	}
	return fold(s)
}

func pickAll(cs []kugouCandidate, s Song, limit int) []kugouCandidate {
	if limit <= 0 {
		return nil
	}
	name := fold(s.Name)
	baseName := baseTitleFold(s.Name)
	artists := append(featuredArtists(s.Name), s.Artists...)

	var tight, loose []kugouCandidate
	for i := range cs {
		c := &cs[i]
		if c.AccessKey == "" {
			continue
		}
		var absGap time.Duration
		hasDurationCheck := s.Length > 0 && c.Duration > 0
		if hasDurationCheck {
			gap := time.Duration(c.Duration)*time.Millisecond - s.Length
			if gap < 0 {
				absGap = -gap
			} else {
				absGap = gap
			}
			if absGap > 8*time.Second {
				continue
			}
		}
		titleMatched := fold(c.Song) == name
		if !titleMatched && baseName != "" && baseTitleFold(c.Song) == baseName && len(s.Artists) > 0 && c.Singer != "" && sharesArtist(c.Singer, artists) {
			titleMatched = true
		}
		if !titleMatched {
			continue
		}
		if len(s.Artists) > 0 && c.Singer != "" && !sharesArtist(c.Singer, artists) {
			continue
		}
		if hasDurationCheck && absGap <= 3*time.Second {
			tight = append(tight, *c)
		} else {
			loose = append(loose, *c)
		}
	}
	out := make([]kugouCandidate, 0, min(limit, len(tight)+len(loose)))
	out = append(out, tight...)
	if len(out) < limit {
		out = append(out, loose...)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

type lrclibItem struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

func lrclib(ctx context.Context, s Song) ([]lyrics.Line, error) {
	q := url.Values{"track_name": {s.Name}}
	if len(s.Artists) > 0 {
		q.Set("artist_name", s.Artists[0])
	}
	b, code, err := get(ctx, lrclibBase+"/api/search?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, errNone
	}
	var items []lrclibItem
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	name := fold(s.Name)
	artists := append(featuredArtists(s.Name), s.Artists...)
	for _, it := range items {
		if strings.TrimSpace(it.SyncedLyrics) == "" {
			continue
		}
		if fold(it.TrackName) != name {
			continue
		}
		if s.Length > 0 && it.Duration > 0 {
			dur := time.Duration(it.Duration * float64(time.Second))
			if gap := dur - s.Length; gap < -3*time.Second || gap > 3*time.Second {
				continue
			}
		}
		if len(s.Artists) > 0 && it.ArtistName != "" && !sharesArtist(it.ArtistName, artists) {
			continue
		}
		if lines := lyrics.FromText(it.SyncedLyrics); len(lines) > 0 && !lyrics.IsPlain(lines) {
			return lines, nil
		}
	}
	return nil, errNone
}

var featuringCredit = regexp.MustCompile(`(?i)[\s\p{Z}(（\[【](?:featuring[\s\p{Z}]+|(?:feat|ft)\.[\s\p{Z}]*)([^()（）\[\]【】]+)`)

func featuredArtists(title string) []string {
	match := featuringCredit.FindStringSubmatch(title)
	if match == nil {
		return nil
	}
	return strings.FieldsFunc(match[1], func(r rune) bool {
		return strings.ContainsRune("、/／&＆,，;；", r)
	})
}

func sharesArtist(singer string, artists []string) bool {
	got := fold(singer)
	for _, a := range artists {
		if f := fold(a); f != "" && strings.Contains(got, f) {
			return true
		}
	}
	return false
}

func fold(s string) string {
	s = strings.ToLower(s)
	if i := strings.IndexAny(s, "(（[【"); i > 0 {
		s = s[:i]
	}
	var b strings.Builder
	for _, r := range s {
		if utf8.ValidRune(r) && (unicode.IsLetter(r) || unicode.IsNumber(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
