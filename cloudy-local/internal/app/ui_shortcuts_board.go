package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Interactive keyboard shortcut visualizer ported from upstream A16 (#674)
// and embedded inside Cloudy Multi's 快捷键 card.

type boardKey struct {
	name, shown string
	span        int
}

var shortcutKeyBoard = func() [][]boardKey {
	plain := func(names string) []boardKey {
		var out []boardKey
		for _, n := range strings.Fields(names) {
			out = append(out, boardKey{n, n, 4})
		}
		return out
	}
	row := func(parts ...[]boardKey) []boardKey { return slices.Concat(parts...) }
	one := func(name, shown string, span int) []boardKey { return []boardKey{{name, shown, span}} }
	alt, super := "Alt", "Win"
	switch runtime.GOOS {
	case "darwin":
		alt, super = "Option", "Cmd"
	case "linux":
		super = "Super"
	}
	return [][]boardKey{
		row(plain("` 1 2 3 4 5 6 7 8 9 0 - ="), one("Backspace", "Back", 8)),
		row(one("Tab", "Tab", 6), plain("Q W E R T Y U I O P [ ]"), one("\\", "\\", 6)),
		row(one("", "Caps", 7), plain("A S D F G H J K L ; '"), one("Enter", "Enter", 9)),
		row(one("Shift", "Shift", 8), plain("Z X C V B N M , . /"), one("", "Fn", 4), one("Up", "↑", 4), one("Delete", "Del", 4)),
		row(one("Ctrl", "Ctrl", 5), one("Super", super, 5), one("Alt", alt, 5), one("Space", "Space", 25), one("Alt", alt, 4), one("", "Menu", 4),
			one("Left", "←", 4), one("Down", "↓", 4), one("Right", "→", 4)),
	}
}()

var shortcutCaps = map[string]string{
	"play": "播放", "next": "下一首", "prev": "上一首", "again": "再听",
	"volume-up": "音量+", "volume-down": "音量-", "mute": "静音",
	"like": "喜欢", "show": "窗口", "desk": "歌词", "desk-lock": "锁歌词",
}

func splitShortcutKeys(keys string) (mods, key string) {
	if i := strings.LastIndex(keys, "+"); i > 0 {
		return keys[:i], keys[i+1:]
	}
	return "", keys
}

func (a *app) shortcutLayers() []string {
	layers := []string{"Ctrl+Alt", "Ctrl+Alt+Shift"}
	alone := false
	for _, act := range shortcutActions {
		if act.id == "like" && !installedSource(accountSource) && !installedSource("qq") {
			continue
		}
		key, _ := a.shortcutShown(act)
		if key == "" {
			continue
		}
		mods, _ := splitShortcutKeys(key)
		if mods == "" {
			alone = true
		} else if !slices.Contains(layers, mods) {
			layers = append(layers, mods)
		}
	}
	if alone {
		layers = append(layers, "")
	}
	return layers
}

func shortcutLayerName(mods string) string {
	if mods == "" {
		return "单键"
	}
	return strings.ReplaceAll(mods, "+", " + ")
}

func (a *app) shortcutBoard(k *settingsKit) {
	if k.probe || k.searching {
		return
	}
	c, ink := k.c, k.ink
	layers := a.shortcutLayers()
	at := min(a.settingsView.shortcutLayer, len(layers)-1)
	if at < 0 {
		at = 0
	}
	mods := layers[at]
	heldMods := map[string]bool{}
	if mods != "" {
		for _, m := range strings.Split(mods, "+") {
			heldMods[strings.ToUpper(m)] = true
		}
	}
	bound := map[string]shortcutAction{}
	for _, act := range shortcutActions {
		key, _ := a.shortcutShown(act)
		if key == "" {
			continue
		}
		m, mainKey := splitShortcutKeys(key)
		if strings.EqualFold(m, mods) {
			bound[strings.ToUpper(mainKey)] = act
		}
	}
	accent := a.previewAccent(c)
	onAccent := a.previewOnAccent(c)
	ui.Column(c.Key("shortcut-board")).Padding(14, 14, 12, 14).Gap(10).
		Draw(func(p *ui.Painter, r ui.Rect) { a.barFill(p, r, ink, barFirst) }).Children(func() {
		ui.Row(c.Key("layer-tabs")).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "键位预览").FontSize(12.5).FontWeight(600).TextColor(ink.muted).Margin(0, 4, 0, 0)
			for i, l := range layers {
				active := i == at
				b := ui.ButtonBase(c.Key(i)).Height(24).PaddingX(10).Radius(999).FocusRing(false).
					Label(shortcutLayerName(l)).Selected(active).
					Background(pick2(active, accent, ink.hover.Alpha(0.5))).
					TextColor(pick2(active, onAccent, ink.text))
				b.Children(func() {
					ui.Text(c, shortcutLayerName(l)).FontSize(11.5).FontWeight(600).SingleLine()
				})
				if b.Clicked() {
					a.settingsView.shortcutLayer = i
				}
			}
		})
		ui.Column(c.Key("kb-rows")).Gap(4).Children(func() {
			for ri, row := range shortcutKeyBoard {
				ui.Row(c.Key(ri)).Gap(4).Children(func() {
					for ki, key := range row {
						up := strings.ToUpper(key.name)
						act, isBound := bound[up]
						isMod := key.name != "" && heldMods[up]
						bg := ink.text.Alpha(pick2(a.pal.dark, float32(0.06), 0.05))
						fg := ink.muted
						border := ink.line.Alpha(0.6)
						switch {
						case isBound:
							bg = accent
							fg = onAccent
							border = accent
						case isMod:
							bg = accent.Alpha(0.22)
							fg = accent
							border = accent.Alpha(0.5)
						}
						cell := ui.Column(c.Key(ki)).Grow(float32(key.span)).Basis(0).MinWidth(0).Height(30).
							Radius(6).Center().Background(bg).Border(1, border)
						if isBound {
							cell.Tooltip(fmt.Sprintf("%s：%s", shortcutLayerName(mods)+" + "+key.shown, act.label))
						}
						cell.Children(func() {
							ui.Text(c, key.shown).FontSize(pick2(isBound, float32(9.5), 10.5)).FontWeight(pick2(isBound || isMod, 700, 500)).
								TextColor(fg).SingleLine()
							if isBound {
								if cap := shortcutCaps[act.id]; cap != "" {
									ui.Text(c, cap).FontSize(8).TextColor(fg.Alpha(0.92)).SingleLine()
								}
							}
						})
					}
				})
			}
		})
	})
}
