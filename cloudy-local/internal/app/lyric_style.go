package app

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type lyricColorPreset struct {
	id    string
	label string
	color ui.Color
}

var lyricColorPresets = []lyricColorPreset{
	{id: "white", label: "默认纯白", color: ui.RGB(255, 255, 255)},
	{id: "warm", label: "暖白", color: ui.RGB(255, 244, 224)},
	{id: "silver", label: "雾银", color: ui.RGB(218, 224, 234)},
	{id: "ice", label: "冰蓝", color: ui.RGB(204, 234, 255)},
	{id: "sakura", label: "樱粉", color: ui.RGB(255, 214, 229)},
	{id: "cover", label: "跟随封面"},
	{id: "ink", label: "深墨", color: ui.RGB(24, 28, 36)},
}

// npLyricTheme holds the resolved foreground, dim, translation, and optional
// contrast shadow colors used when painting Now Playing lyrics.
type npLyricTheme struct {
	base         ui.Color
	restAlpha    float32
	subColor     ui.Color
	sweepDim     ui.Color
	shadowColor  ui.Color
	shadowOffset float32
	onLight      bool
	adjusted     bool
}

func srgbChannelLin(v uint8) float64 {
	c := float64(v) / 255.0
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func colorLuminance(c ui.Color) float64 {
	return 0.2126*srgbChannelLin(c.R) + 0.7152*srgbChannelLin(c.G) + 0.0722*srgbChannelLin(c.B)
}

func contrastRatio(l1, l2 float64) float64 {
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// sampleImageRelativeLuma returns an average WCAG relative luminance [0, 1]
// sampled across img, or -1 if img is empty.
func sampleImageRelativeLuma(img image.Image) float64 {
	if img == nil {
		return -1
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return -1
	}
	stepX := max(1, w/24)
	stepY := max(1, h/24)
	var sum, n float64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x1000 {
				continue
			}
			// Convert straight 16-bit RGBA to 8-bit channels.
			rf := uint8((r * 255) / a)
			gf := uint8((g * 255) / a)
			bf := uint8((bl * 255) / a)
			sum += 0.2126*srgbChannelLin(rf) + 0.7152*srgbChannelLin(gf) + 0.0722*srgbChannelLin(bf)
			n++
		}
	}
	if n == 0 {
		return -1
	}
	return sum / n
}

func resolveLyricPresetColor(id string, art *artwork, fallback ui.Color) ui.Color {
	switch id {
	case "", "white":
		return ui.RGB(255, 255, 255)
	case "cover":
		base := fallback
		if art != nil && len(art.palette) > 0 {
			base = art.palette[0]
		}
		if base.A == 0 {
			return ui.RGB(255, 255, 255)
		}
		// Gently lift very dark cover colors so they don't disappear by default.
		if colorLuminance(base) < 0.35 {
			return base.Mix(white, 0.55)
		}
		return base.Mix(white, 0.25)
	default:
		for _, p := range lyricColorPresets {
			if p.id == id && p.id != "cover" {
				return p.color
			}
		}
		return ui.RGB(255, 255, 255)
	}
}

func (a *app) lyricWeight() int {
	switch a.settings.LyricWeight {
	case 500, 600, 700, 800, 900:
		return a.settings.LyricWeight
	default:
		return 800
	}
}

func (a *app) lyricLineHeight() float32 {
	if h := a.settings.LyricLineHeight; h >= 1.0 && h <= 2.2 {
		return float32(h)
	}
	return 1.25
}

func (a *app) lyricRestAlpha() float32 {
	if v := a.settings.LyricRestAlpha; v >= 0.12 && v <= 0.85 {
		return float32(v)
	}
	return 0.28
}

// resolveNowPlayingBackdropLuma estimates the composited luminance [0, 1] of
// what currently sits behind Now Playing lyrics.
func (a *app) resolveNowPlayingBackdropLuma(art *artwork, tint ui.Color) float64 {
	deep, fog := backdropColors(tint)
	baseLuma := 0.55*colorLuminance(deep) + 0.45*colorLuminance(fog)
	if a.pluginBackdrops != nil {
		if ent := a.pluginBackdrops.activeFor("nowplaying"); ent != nil {
			ent.mu.RLock()
			raw := ent.rawLuma
			has := ent.hasLuma
			ent.mu.RUnlock()
			if has && raw >= 0 {
				alpha := min(1.0, max(0.0, ent.spec.Opacity))
				dim := min(0.9, max(0.0, ent.spec.Dim))
				blended := baseLuma*(1-alpha) + raw*alpha
				// paintPluginBackdropEntry paints black with alpha = dim*alpha over the media.
				return blended * (1 - dim*alpha)
			}
		}
	}
	if art != nil && len(art.palette) >= 2 && colorLuminance(deep) < 0.05 {
		// Cover gradient uses a darkened tint at the bottom and fog near the top.
		return 0.65*colorLuminance(deep) + 0.35*colorLuminance(art.palette[1])
	}
	return baseLuma
}

// computeNPLyricTheme resolves lyric foreground, dim, translation, and optional
// contrast shadow colors for the given settings and background luminance.
func computeNPLyricTheme(colorPreset string, autoContrast bool, restAlpha float32, art *artwork, tint ui.Color, bgLuma float64) npLyricTheme {
	return computeNPLyricThemeWithBase(resolveLyricPresetColor(colorPreset, art, tint), autoContrast, restAlpha, bgLuma)
}

func computeNPLyricThemeWithBase(base ui.Color, autoContrast bool, restAlpha float32, bgLuma float64) npLyricTheme {
	if restAlpha <= 0 {
		restAlpha = 0.28
	}
	th := npLyricTheme{
		base:      base,
		restAlpha: restAlpha,
		subColor:  base.Alpha(0.72),
		sweepDim:  base.Alpha(0.38),
	}
	if !autoContrast {
		return th
	}

	lightInk := ui.RGB(248, 250, 255)
	darkInk := ui.RGB(22, 26, 34)
	curLuma := colorLuminance(base)
	curCR := contrastRatio(curLuma, bgLuma)

	switch {
	case bgLuma >= 0.56:
		// Bright background: switch light text to crisp dark ink + soft light halo.
		if curCR < 3.6 {
			th.base = darkInk
			th.adjusted = true
		}
		th.onLight = colorLuminance(th.base) < 0.35
		if th.onLight {
			th.shadowColor = white.Alpha(0.62)
			th.restAlpha = max(restAlpha, 0.40)
			th.subColor = th.base.Alpha(0.80)
			th.sweepDim = th.base.Alpha(0.45)
		} else {
			th.shadowColor = ui.RGBA(0, 0, 0, 0.55)
		}
		th.shadowOffset = 1.1
	case bgLuma <= 0.38:
		// Dark background: switch dark text to crisp light ink + gentle dark shadow.
		if curCR < 3.6 {
			th.base = lightInk
			th.adjusted = true
		}
		th.shadowColor = ui.RGBA(0, 0, 0, 0.50)
		th.shadowOffset = 1.2
		th.subColor = th.base.Alpha(0.76)
		th.sweepDim = th.base.Alpha(0.40)
	default:
		// Mid-tone / busy wallpaper (hardest for text legibility): pick stronger polarity + fuller soft shadow.
		if curCR < 4.5 {
			if contrastRatio(colorLuminance(darkInk), bgLuma) > contrastRatio(colorLuminance(lightInk), bgLuma) {
				th.base = darkInk
			} else {
				th.base = lightInk
			}
			th.adjusted = true
		}
		th.onLight = colorLuminance(th.base) < 0.35
		if th.onLight {
			th.shadowColor = white.Alpha(0.74)
			th.restAlpha = max(restAlpha, 0.44)
			th.subColor = th.base.Alpha(0.84)
			th.sweepDim = th.base.Alpha(0.46)
		} else {
			th.shadowColor = ui.RGBA(0, 0, 0, 0.68)
			th.restAlpha = max(restAlpha, 0.38)
			th.subColor = th.base.Alpha(0.82)
			th.sweepDim = th.base.Alpha(0.44)
		}
		th.shadowOffset = 1.3
	}
	return th
}

const addLyricColorPresetLabel = "新增颜色预设…"

func (a *app) allLyricColorPresets() []lyricColorPreset {
	out := make([]lyricColorPreset, 0, len(lyricColorPresets)+len(a.settings.CustomLyricColors))
	out = append(out, lyricColorPresets...)
	for _, cc := range a.settings.CustomLyricColors {
		id := strings.TrimSpace(cc.ID)
		if id == "" || strings.TrimSpace(cc.Hex) == "" {
			continue
		}
		name := strings.TrimSpace(cc.Name)
		if name == "" {
			name = cc.Hex
		}
		out = append(out, lyricColorPreset{id: id, label: name, color: ui.Hex(cc.Hex)})
	}
	return out
}

func (a *app) resolveLyricPresetColorFor(id string, art *artwork, fallback ui.Color) ui.Color {
	for _, cc := range a.settings.CustomLyricColors {
		if cc.ID == id && strings.TrimSpace(cc.Hex) != "" {
			return ui.Hex(cc.Hex)
		}
	}
	return resolveLyricPresetColor(id, art, fallback)
}

type lyricColorPick struct {
	open       bool
	color      ui.Color
	name       string
	forTaskbar bool
}

func (a *app) openLyricColorPicker(forTaskbar bool) {
	d := &a.settingsView.lyricColorDraft
	initial := ui.RGB(255, 255, 255)
	if forTaskbar {
		if fg, _, _ := a.taskbarColors(); fg.A > 0 {
			initial = ui.RGB(fg.R, fg.G, fg.B)
		}
	} else if a.settings.LyricColor != "" {
		c := a.resolveLyricPresetColorFor(a.settings.LyricColor, nil, white)
		initial = ui.RGB(c.R, c.G, c.B)
	}
	*d = lyricColorPick{open: true, color: initial, name: "", forTaskbar: forTaskbar}
	a.redraw()
}

// lyricColorDialog reuses the same ui.ColorPicker experience as the theme accent
// picker (ui_accent.go), adding a custom name + save action without altering
// accentDialog itself.
func (a *app) lyricColorDialog(c *ui.Context) {
	d := &a.settingsView.lyricColorDraft
	p := a.pal
	ink := a.inkOn(false)
	a.dialog(c, "lyric-color-picker", 0.35, &d.open, func(panel ui.Element) {
		a.pane(panel, 20, false)
		panel.Width(324).Padding(20).Gap(14).TextColor(ink.text)
		ui.Text(c, "新增颜色预设").FontSize(17).FontWeight(700)
		picker := ui.ColorPicker(c, &d.color)
		if picker.Changed() {
			d.color.A = 255
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(24, 24).Radius(999).Background(ui.RGB(d.color.R, d.color.G, d.color.B)).Border(1, ink.line)
			ui.TextInput(c.Key("lc-preset-name"), &d.name).Placeholder("颜色名称（如：薄荷绿）").Grow(1).MinWidth(0).FontSize(13)
		})
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			if settingButton(c.Key("lc-cancel"), ink, "取消", nil, false, false).Clicked() {
				d.open = false
			}
			if pillButton(c.Key("lc-save"), nil, "保存预设", p.accent, p.onAccent).Clicked() {
				hex := hexOf(ui.RGB(d.color.R, d.color.G, d.color.B))
				name := strings.TrimSpace(d.name)
				if name == "" {
					name = hex
				}
				id := fmt.Sprintf("custom:%d", time.Now().UnixNano())
				a.settings.CustomLyricColors = append(a.settings.CustomLyricColors, customColorPreset{
					ID:   id,
					Name: name,
					Hex:  hex,
				})
				if d.forTaskbar {
					a.settings.TaskbarColorMode = id
					a.applyTaskbarLyrics()
				} else {
					a.settings.LyricColor = id
				}
				d.open = false
				a.changed()
				a.toast = "已保存颜色预设「" + name + "」"
				a.redraw()
			}
		})
	})
}

func (a *app) npLyricTheme(art *artwork) npLyricTheme {
	tint := a.backdropCache.tint
	bgLuma := a.resolveNowPlayingBackdropLuma(art, tint)
	return computeNPLyricThemeWithBase(a.resolveLyricPresetColorFor(a.settings.LyricColor, art, tint), a.settings.LyricAutoContrast, a.lyricRestAlpha(), bgLuma)
}

func paintTextLayoutShadow(p *ui.Painter, lay *ui.TextLayout, x, y float32, th npLyricTheme) {
	if lay == nil || th.shadowColor.A == 0 || th.shadowOffset <= 0 {
		return
	}
	d := th.shadowOffset
	c := th.shadowColor.Alpha(float32(th.shadowColor.A) / 255.0 * 0.45)
	p.TextLayout(lay, x-d, y, c)
	p.TextLayout(lay, x+d, y, c)
	p.TextLayout(lay, x, y-d*0.7, c)
	p.TextLayout(lay, x, y+d*1.1, th.shadowColor)
}
