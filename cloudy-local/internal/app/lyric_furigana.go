package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/lyrics"
)

type furiganaDownloadState struct {
	downloading bool
	cancel      context.CancelFunc
	sourceLabel string
	downloaded  int64
	total       int64
	errText     string
}

type furiganaRuby struct {
	x, y, midX float32
	row        int
	layout     *ui.TextLayout
}

func (a *app) initFurigana() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dir == "" {
		return
	}
	// Configure the path only; load the ~88 MB kagome IPA dictionary lazily
	// when LyricFurigana is enabled and Japanese lyrics are actually displayed.
	furigana.Init(filepath.Join(dir, "furigana", "ipa.dict"))
}

func (a *app) ensureFuriganaLoaded() bool {
	if furigana.Loaded() {
		return true
	}
	path := furigana.DictPath()
	if path == "" || furigana.DictFileSize() <= 1024 {
		return false
	}
	furigana.Preload(path, func(err error) {
		a.post(func() {
			if err != nil {
				a.furiganaState.errText = "词典加载失败：" + err.Error()
			} else {
				a.furiganaState.errText = ""
				clear(a.furiganaCache)
			}
			a.redraw()
		})
	})
	return false
}

func (a *app) startFuriganaDownload() {
	if a.furiganaState.downloading {
		return
	}
	dictPath := furigana.DictPath()
	if dictPath == "" {
		a.initFurigana()
		dictPath = furigana.DictPath()
	}
	if dictPath == "" {
		a.furiganaState.errText = "无法确定用户数据目录"
		a.redraw()
		return
	}
	srcID := furigana.NormalizeSource(a.settings.FuriganaDictSource)
	ctx, cancel := context.WithCancel(context.Background())
	a.furiganaState = furiganaDownloadState{
		downloading: true,
		cancel:      cancel,
		sourceLabel: furigana.SourceLabel(srcID),
	}
	a.redraw()

	go func() {
		used, err := furigana.DownloadDict(ctx, dictPath, srcID, func(label string, dl, total int64) {
			a.post(func() {
				if !a.furiganaState.downloading {
					return
				}
				a.furiganaState.sourceLabel = label
				a.furiganaState.downloaded = dl
				a.furiganaState.total = total
				a.redraw()
			})
		})
		a.post(func() {
			a.furiganaState.downloading = false
			a.furiganaState.cancel = nil
			if err != nil {
				if ctx.Err() == context.Canceled {
					a.furiganaState.errText = "已取消下载"
				} else {
					a.furiganaState.errText = err.Error()
				}
				a.redraw()
				return
			}
			a.furiganaState.errText = ""
			clear(a.furiganaCache)
			a.toast = fmt.Sprintf("日语分词词典已就绪（%s）", furigana.SourceLabel(used))
			a.redraw()
		})
	}()
}

func (a *app) cancelFuriganaDownload() {
	if a.furiganaState.downloading && a.furiganaState.cancel != nil {
		a.furiganaState.cancel()
	}
}

func (a *app) deleteFuriganaDict() {
	a.cancelFuriganaDownload()
	if err := furigana.RemoveDict(); err != nil {
		a.toast = "删除日语词典失败：" + err.Error()
	} else {
		a.furiganaState.errText = ""
		clear(a.furiganaCache)
		a.toast = "已删除日语分词词典"
	}
	a.redraw()
}

func furiganaDictDesc(st *furiganaDownloadState, ready bool, diskSize int64) string {
	switch {
	case st != nil && st.downloading:
		if st.total > 0 {
			pct := min(100, int(st.downloaded*100/st.total))
			return fmt.Sprintf("正在下载 %s / %s（%d%%）", megabytes(st.downloaded), megabytes(st.total), pct)
		}
		return fmt.Sprintf("正在下载 %s…", megabytes(st.downloaded))
	case ready:
		return "已下载，占用 " + megabytes(diskSize)
	case st != nil && st.errText != "":
		return "无法使用：" + st.errText
	default:
		return "未下载，约 11.2 MB"
	}
}

func (a *app) settingsFuriganaRows(k *settingsKit) {
	s := &a.settings
	st := &a.furiganaState
	ready := furigana.Ready()
	desc := furiganaDictDesc(st, ready, furigana.DictFileSize())
	if st.downloading && st.sourceLabel != "" {
		desc = st.sourceLabel + " · " + desc
	}

	k.rowOf(settingRow{
		label: "日语分词词典",
		desc:  desc,
		keep:  true,
		warn:  !st.downloading && !ready && st.errText != "",
		tip:   "下载轻量日语分词词典后，可离线为日语歌词自动标注汉字假名",
	}, func() {
		switch {
		case st.downloading:
			if k.button("furigana-dict", "取消", nil, false, false).Clicked() {
				a.cancelFuriganaDownload()
			}
		case ready:
			k.confirm("furigana-dict", "删除", false, a.deleteFuriganaDict)
		default:
			if k.button("furigana-dict", "下载", nil, false, false).Clicked() {
				a.startFuriganaDownload()
			}
		}
	})

	k.row("词典下载源", "自动模式并发检查镜像，稍后加入 GitHub 直连。下载停滞或校验失败时自动换源。", func() {
		labels := make([]string, 0, len(furigana.DictSources))
		chosen := furigana.DictSources[0].Label
		cur := furigana.NormalizeSource(s.FuriganaDictSource)
		for _, src := range furigana.DictSources {
			labels = append(labels, src.Label)
			if src.ID == cur {
				chosen = src.Label
			}
		}
		k.choose("furigana-dict-source", "词典下载源", chosen, labels, func(i int) {
			s.FuriganaDictSource = furigana.DictSources[i].ID
			a.changed()
		})
	})
}

func furiganaRubySize(baseSize float32) float32 {
	return min(max(baseSize*0.38, 10), 15)
}

func furiganaTopPad(baseSize float32) float32 {
	return min(max(baseSize*0.44, 12), 18)
}

func (a *app) canShowFurigana(lines []lyrics.Line) bool {
	if !a.settings.LyricFurigana || !furigana.Ready() || !furigana.IsJapaneseLyrics(lines) {
		return false
	}
	return a.ensureFuriganaLoaded()
}

// A single reading can span several rich text runs, or even wrap. Anchor
// each fragment to the union of its base glyphs on the same visual row.
func layoutRubies(lay *sweepLayout, spans []furigana.Span) []furiganaRuby {
	var out []furiganaRuby
	size := furiganaRubySize(lay.key.size)
	for _, sp := range spans {
		var boxes []ui.Rect
		for _, r := range lay.layout.SelectionRects(ui.TextInputRange{Start: sp.UTF16Start, End: sp.UTF16End}) {
			if r.W <= 0 || r.H <= 0 {
				continue
			}
			boxes = append(boxes, r)
		}
		sort.SliceStable(boxes, func(i, j int) bool { return boxes[i].Y < boxes[j].Y })
		rows := boxes[:0]
		for _, r := range boxes {
			if n := len(rows); n > 0 && lay.rowOf(rows[n-1].Y+rows[n-1].H/2) == lay.rowOf(r.Y+r.H/2) {
				b := &rows[n-1]
				end := max(b.X+b.W, r.X+r.W)
				b.X = min(b.X, r.X)
				b.W = end - b.X
			} else {
				rows = append(rows, r)
			}
		}
		reading := []rune(sp.Reading)
		var total, used float32
		for _, b := range rows {
			total += b.W
		}
		start := 0
		for i, b := range rows {
			used += b.W
			end := int(used/total*float32(len(reading)) + 0.5)
			if len(reading) >= len(rows) {
				end = max(start+1, min(end, len(reading)-(len(rows)-i-1)))
			}
			if end <= start {
				continue
			}
			part := string(reading[start:end])
			start = end
			font := ui.Font{Family: lay.key.family, Size: size, Weight: 600, LineHeight: 1}
			rl := ui.ShapeText(part, font, 0)
			rw, _ := rl.Size()
			if rw > b.W && rw > 0 {
				font.Size *= b.W / rw
				rl = ui.ShapeText(part, font, 0)
				rw, _ = rl.Size()
			}
			mid := b.X + b.W/2
			leading := max(float32(0), (b.H-lay.key.size)/2)
			out = append(out, furiganaRuby{x: mid - rw/2, y: b.Y + leading - font.Size - 1, midX: mid, row: lay.rowOf(b.Y + b.H/2), layout: rl})
		}
	}
	return out
}

// Use the same retained layout for the base text and the annotation, also
// when a line is not being sung or has only a line-level timestamp.
func (a *app) paintAnnotatedLine(p *ui.Painter, r ui.Rect, l lyrics.Line, st linesStyle, color ui.Color) {
	words := l.Words
	if len(words) == 0 {
		words = []lyrics.Word{{Text: l.Text}}
	}
	lay := a.sweepFor(words, a.sweepFont(st), r.W+0.5, npLyricSpacing, st.center)
	at := ui.Point{X: r.X, Y: r.Y}
	if st.center {
		at.X -= 0.25
	}
	p.TextLayout(lay.layout, at.X, at.Y, color)
	a.paintLineFurigana(p, at, lay, false, -1, 0)
}

func (a *app) paintLineFurigana(p *ui.Painter, at ui.Point, lay *sweepLayout, on bool, sungRow int, sungX float32) {
	rubies, ok := a.furiganaCache[lay.key]
	if !ok {
		rubies = layoutRubies(lay, furigana.AnnotateLine(lay.key.text))
		if a.furiganaCache == nil {
			a.furiganaCache = make(map[sweepKey][]furiganaRuby)
		}
		if len(a.furiganaCache) >= 128 {
			clear(a.furiganaCache)
		}
		a.furiganaCache[lay.key] = rubies
	}
	for _, rb := range rubies {
		color := white.Alpha(0.78)
		if on {
			if sungRow > rb.row || (sungRow == rb.row && sungX >= rb.midX) {
				color = white.Alpha(0.95)
			} else {
				color = white.Alpha(0.45)
			}
		}
		p.TextLayout(rb.layout, at.X+rb.x, at.Y+rb.y, color)
	}
}
