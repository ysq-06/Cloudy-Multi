package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf16"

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
	path := filepath.Join(dir, "furigana", "ipa.dict")
	furigana.Init(path)
	if furigana.DictFileSize() <= 1024 {
		return
	}
	furigana.Preload(path, func(err error) {
		a.post(func() {
			if err != nil {
				a.furiganaState.errText = "词典加载失败：" + err.Error()
			} else {
				a.furiganaState.errText = ""
				clear(a.furiganaCache)
			}
		})
	})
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

	k.row("词典下载源", "自动模式优先尝试 jsDelivr / 国内镜像，可用时自动切换，不可用时回退 GitHub 官方源", func() {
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

func (a *app) furiganaRubies(words []lyrics.Word, font ui.Font, width, spacing float32, center bool) []furiganaRuby {
	var textBuf strings.Builder
	for _, wd := range words {
		textBuf.WriteString(wd.Text)
	}
	text := textBuf.String()
	spans := furigana.AnnotateLine(text)
	if len(spans) == 0 {
		return nil
	}
	key := sweepKey{
		text:       text,
		n:          len(words),
		width:      width,
		size:       font.Size,
		lineHeight: font.LineHeight,
		weight:     font.Weight,
		family:     font.Family,
		center:     center,
		spacing:    spacing,
	}
	if a.furiganaCache != nil {
		if got, ok := a.furiganaCache[key]; ok {
			return got
		}
	}

	shapeSpans := make([]ui.Span, len(words))
	for i, wd := range words {
		shapeSpans[i] = ui.Span{Text: wd.Text, LetterSpacing: spacing}
	}
	shape := ui.TextShape{Width: width}
	if center {
		shape.Align = ui.Center
	}
	lay := ui.ShapeRichTextWith(shapeSpans, font, shape)

	rubySize := furiganaRubySize(font.Size)
	rubyFont := ui.Font{Family: a.lyricFamily(), Size: rubySize, Weight: 600, LineHeight: 1.0}
	allRects := lay.SelectionRects(ui.TextInputRange{Start: 0, End: len(utf16.Encode([]rune(text)))})
	var rows []sweepRow
	for _, rect := range allRects {
		if rect.H <= 0 {
			continue
		}
		midY := rect.Y + rect.H/2
		found := -1
		for k, r := range rows {
			if abs32(r.y0+(r.y1-r.y0)/2-midY) < rect.H/4 {
				found = k
				break
			}
		}
		if found >= 0 {
			rows[found].y0 = min(rows[found].y0, rect.Y)
			rows[found].y1 = max(rows[found].y1, rect.Y+rect.H)
		} else {
			rows = append(rows, sweepRow{rect.Y, rect.Y + rect.H})
		}
	}
	rowAt := func(y float32) int {
		for k, r := range rows {
			if y >= r.y0-1 && y <= r.y1+1 {
				return k
			}
		}
		return 0
	}

	out := make([]furiganaRuby, 0, len(spans))
	for _, sp := range spans {
		rects := lay.SelectionRects(ui.TextInputRange{Start: sp.UTF16Start, End: sp.UTF16End})
		if len(rects) == 0 {
			continue
		}
		box := rects[0]
		for _, r := range rects[1:] {
			if r.W > box.W {
				box = r
			}
		}
		if box.W <= 0 || box.H <= 0 {
			continue
		}
		rl := ui.ShapeText(sp.Reading, rubyFont, 0)
		rw, _ := rl.Size()
		out = append(out, furiganaRuby{
			x:      box.X + (box.W-rw)/2,
			y:      box.Y - rubySize*1.08,
			midX:   box.X + box.W/2,
			row:    rowAt(box.Y + box.H/2),
			layout: rl,
		})
	}

	if a.furiganaCache == nil {
		a.furiganaCache = make(map[sweepKey][]furiganaRuby)
	}
	if len(a.furiganaCache) >= 128 {
		clear(a.furiganaCache)
	}
	a.furiganaCache[key] = out
	return out
}

func (a *app) paintLineFurigana(p *ui.Painter, at ui.Point, rW float32, l lyrics.Line, st linesStyle, on bool, sungRow int, sungX float32) {
	if !st.furigana || len(l.Words) == 0 {
		return
	}
	rubies := a.furiganaRubies(l.Words, a.sweepFont(st), rW+0.5, npLyricSpacing, st.center)
	if len(rubies) == 0 {
		return
	}
	ox := at.X
	if st.center {
		ox -= 0.25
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
		p.TextLayout(rb.layout, ox+rb.x, at.Y+rb.y, color)
	}
}
