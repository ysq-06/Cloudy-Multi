// Package lyrics 负责把 LRC 文本解析成带时间轴的歌词。
//
// 两个源的歌词最终都是 LRC（网易云给 lrc，QQ 给 Base64 的 lrc），
// 所以解析只写一份，源那边只负责取回文本。
package lrc

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/legacymusic"
)

// Parse 把 LRC 文本解析成歌词。没有任何时间标签时返回空结构而不是错误：
// 纯音乐、只有标题的歌词都属于正常情况。
func Parse(raw string) (*music.Lyrics, error) {
	out := &music.Lyrics{}
	var offset time.Duration

	type row struct {
		at   time.Duration
		text string
		seq  int
	}
	var rows []row
	seq := 0

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		rest := line
		var stamps []time.Duration

		// 行首可能连着好几个标签：[00:10.00][01:20.00]副歌
		for {
			tag, after, ok := cutTag(rest)
			if !ok {
				break
			}
			rest = after
			if at, ok := parseStamp(tag); ok {
				stamps = append(stamps, at)
				continue
			}
			// [offset:-500] 作用于全文；其余元信息（ti/ar/al/by）直接忽略。
			if key, val, ok := strings.Cut(tag, ":"); ok && strings.TrimSpace(key) == "offset" {
				if ms, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
					offset = time.Duration(ms) * time.Millisecond
				}
			}
		}

		text := strings.TrimSpace(rest)
		if text == "" {
			continue
		}
		for _, at := range stamps {
			rows = append(rows, row{at: at, text: text, seq: seq})
			seq++
		}
	}

	// 源给的顺序不一定按时间；同一时间保持原顺序，避免两句对调。
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at < rows[j].at })

	out.Lines = make([]music.LyricLine, 0, len(rows))
	for _, r := range rows {
		at := r.at + offset
		if at < 0 {
			at = 0
		}
		out.Lines = append(out.Lines, music.LyricLine{At: at, Text: r.text})
	}
	return out, nil
}

// AttachTranslation 把翻译轨按时间并进主歌词的 Trans 字段。
// 翻译不该单独成行，否则时间轴会翻倍；先按精确时间戳匹配，未命中时在 ±150ms 内就近对齐。
func AttachTranslation(l *music.Lyrics, raw string) {
	if l == nil || strings.TrimSpace(raw) == "" {
		return
	}
	tr, err := Parse(raw)
	if err != nil || tr == nil {
		return
	}
	filtered := make([]music.LyricLine, 0, len(tr.Lines))
	for _, ln := range tr.Lines {
		txt := strings.TrimSpace(ln.Text)
		if txt == "" || txt == "//" {
			continue
		}
		ln.Text = txt
		filtered = append(filtered, ln)
	}
	if len(filtered) == 0 {
		return
	}
	usedIdx := make([]bool, len(filtered))
	// Pass 1: exact timestamp match.
	byAt := make(map[time.Duration][]int, len(filtered))
	for idx, ln := range filtered {
		byAt[ln.At] = append(byAt[ln.At], idx)
	}
	for i := range l.Lines {
		list, ok := byAt[l.Lines[i].At]
		if !ok {
			continue
		}
		for _, idx := range list {
			if !usedIdx[idx] {
				l.Lines[i].Trans = filtered[idx].Text
				usedIdx[idx] = true
				break
			}
		}
	}
	// Pass 2: fuzzy match within ±1500ms for lines whose translation timestamps drift.
	const maxDrift = 1500 * time.Millisecond
	for i := range l.Lines {
		if l.Lines[i].Trans != "" {
			continue
		}
		bestIdx := -1
		bestDiff := maxDrift + 1
		for idx, ln := range filtered {
			if usedIdx[idx] {
				continue
			}
			diff := ln.At - l.Lines[i].At
			if diff < 0 {
				diff = -diff
			}
			if diff <= maxDrift && diff < bestDiff {
				bestDiff = diff
				bestIdx = idx
			}
		}
		if bestIdx >= 0 {
			l.Lines[i].Trans = filtered[bestIdx].Text
			usedIdx[bestIdx] = true
		}
	}
}

// cutTag 取出行首的 [tag]，返回标签内容与剩余部分。
func cutTag(s string) (tag, rest string, ok bool) {
	if !strings.HasPrefix(s, "[") {
		return "", s, false
	}
	i := strings.IndexByte(s, ']')
	if i < 0 {
		return "", s, false
	}
	return s[1:i], s[i+1:], true
}

// parseStamp 解析 [mm:ss]、[mm:ss.x]、[mm:ss.xx]、[mm:ss.xxx]，
// 也接受用冒号分隔毫秒的老写法 [mm:ss:xx]。毫秒段按位数补齐到三位。
func parseStamp(tag string) (time.Duration, bool) {
	parts := strings.Split(tag, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	minutes, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, false
	}

	secPart := strings.TrimSpace(parts[1])
	fracPart := ""
	if i := strings.IndexByte(secPart, '.'); i >= 0 {
		fracPart = secPart[i+1:]
		secPart = secPart[:i]
	}
	if len(parts) == 3 {
		fracPart = parts[2]
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(secPart))
	if err != nil {
		return 0, false
	}

	millis := 0
	if fracPart = strings.TrimSpace(fracPart); fracPart != "" {
		if len(fracPart) > 3 {
			fracPart = fracPart[:3]
		}
		for len(fracPart) < 3 {
			fracPart += "0"
		}
		v, err := strconv.Atoi(fracPart)
		if err != nil {
			return 0, false
		}
		millis = v
	}

	return time.Duration(minutes)*time.Minute +
		time.Duration(seconds)*time.Second +
		time.Duration(millis)*time.Millisecond, true
}
