package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func fillSVG(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

// Branded vector icons for built-in / community music source and utility plugins.
var (
	// NetEase Cloud Music: vinyl disc swirl + center note dot
	pluginIconNetEase = strokeSVG(`<circle cx="12" cy="12" r="8.8"/><circle cx="12" cy="12.5" r="3.4"/><path d="M12 12.5V6.6c0-1.6 1.2-2.7 2.7-2.4"/>`, "1.9")
	// QQ Music: iconic beamed note inside rounded circle
	pluginIconQQ = fillSVG(`<path d="M15.8 5.2v8.9a3.1 3.1 0 1 1-1.9-2.85V8.1l-5.3 1.35v6.15a3.1 3.1 0 1 1-1.9-2.85V7.9c0-.5.34-.94.83-1.06l6.9-1.76a1.1 1.1 0 0 1 1.37 1.07Z"/>`)
	// Kugou Music: bold stylized K mark
	pluginIconKugou = strokeSVG(`<path d="M7.5 5v14"/><path d="M16.8 5.5 9.2 12l7.8 6.5"/>`, "2.6")
	// Bodian Music: concentric vinyl pulse rings + center dot
	pluginIconBodian = strokeSVG(`<circle cx="12" cy="12" r="8.8"/><circle cx="12" cy="12" r="4.8"/><circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none"/>`, "1.9")
	// fnOS Music: stylized waveform / NAS audio disc
	pluginIconFnOS = strokeSVG(`<rect x="4" y="4.5" width="16" height="15" rx="4"/><path d="M8.5 14v-4"/><path d="M12 15.8V8.2"/><path d="M15.5 13.5v-3"/>`, "2.0")
	// Bilibili: classic TV frame with twin antennas and eyes
	pluginIconBilibili = strokeSVG(`<rect x="3.5" y="7" width="17" height="12" rx="3.2"/><path d="M8 4l3 3M16 4l-3 3"/><path d="M8.5 12v2M15.5 12v2"/>`, "1.9")
	// LX Music: crisp six-branch snowflake
	pluginIconLX = strokeSVG(`<path d="M12 3.5v17M4.6 7.75l14.8 8.5M19.4 7.75l-14.8 8.5"/><path d="M9.7 5.5 12 7.4l2.3-1.9M9.7 18.5 12 16.6l2.3 1.9"/>`, "1.8")
	// FFmpeg: classic diagonal codec zigzag ribbon
	pluginIconFFmpeg = strokeSVG(`<path d="M4.5 6.5h4.2L4.5 11.2h6.8L4.5 17.5h4.8L19.5 6.5h-4.8L12 9.4"/>`, "2.2")
	// Wallpaper Engine backdrop: horizon screen + half disc
	pluginIconWallpaper = strokeSVG(`<circle cx="12" cy="12" r="8.8"/><path d="M3.5 12h17"/><path d="M6.2 16.2h11.6"/><path d="M8.5 8.5 12 6l3.5 2.5"/>`, "1.8")
	// Aurora backdrop: four-point sparkle
	pluginIconAurora = fillSVG(`<path d="M12 3.2c.6 4.7 3.1 7.2 7.8 7.8-4.7.6-7.2 3.1-7.8 7.8-.6-4.7-3.1-7.2-7.8-7.8 4.7-.6 7.2-3.1 7.8-7.8Z"/>`)
)

func pluginBadgeIcon(id string) *ui.SVG {
	switch id {
	case "netease":
		return pluginIconNetEase
	case "qq":
		return pluginIconQQ
	case "kugou":
		return pluginIconKugou
	case "bodian":
		return pluginIconBodian
	case "fnos":
		return pluginIconFnOS
	case "bilibili":
		return pluginIconBilibili
	case "lx":
		return pluginIconLX
	case "cloudy.media.ffmpeg":
		return pluginIconFFmpeg
	case "community.wallpaper-engine", "example.wallpaper-engine-backdrop":
		return pluginIconWallpaper
	case "example.aurora-backdrop":
		return pluginIconAurora
	default:
		if strings.Contains(id, "wallpaper") {
			return pluginIconWallpaper
		}
		if strings.Contains(id, "ffmpeg") {
			return pluginIconFFmpeg
		}
		return iconPuzzle
	}
}

func resolvePluginAuthor(id, rawAuthor string) string {
	a := strings.TrimSpace(rawAuthor)
	switch id {
	case "netease":
		if a == "" || strings.EqualFold(a, "Cloudy") {
			return "nya-owo"
		}
		return a
	case "qq", "kugou", "bodian", "fnos", "bilibili", "lx",
		"cloudy.media.ffmpeg", "community.wallpaper-engine",
		"example.wallpaper-engine-backdrop", "example.aurora-backdrop":
		if a == "" || a == "Cloudy Multi" || a == "Cloudy" {
			return "ysq-06"
		}
		return a
	default:
		if a == "" {
			return "社区插件"
		}
		return a
	}
}
