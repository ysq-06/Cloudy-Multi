package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/music"
)

// The download layout's presets as the settings name them, in the order of
// download.FolderPresets and download.NamePresets, and 自定义 after them.
var (
	downloadFolderLabels = []string{"不分类", "歌手", "歌手 / 专辑", "专辑", "自定义"}
	downloadNameLabels   = []string{
		"歌手 - 歌名",
		"歌名 - 歌手",
		"曲目号 - 歌名",
		"歌名",
		"歌手 - 歌名 - 音质",
		"歌名 - 歌手 - 音质",
		"自定义",
	}
	downloadSepPresets = []string{" - ", " _ ", " · ", "-"}
)

// downloadLayoutView is what the settings' layout rows hold between
// frames: which of the two the listener writes a template of.
type downloadLayoutView struct {
	customFolder, customName bool
	sepDraft                 string
	sepInited                bool
}

// downloadLayoutSample is the song the settings show a path of.
var downloadLayoutSample = music.Track{
	Name: "晴天", Artists: []music.Artist{{Name: "周杰伦"}}, Album: music.Album{Name: "叶惠美"}, No: 3, Disc: 1,
}

func downloadNameTokenLabel(tok string) string {
	switch tok {
	case "{artist}":
		return "歌手"
	case "{title}":
		return "歌名"
	case "{quality}":
		return "音质"
	default:
		return tok
	}
}

// downloadLayoutRows are the settings of how downloads go in the download
// folder: in folders of their artist or album, and what they are called,
// a preset or a template of the listener's own (#83).
func (a *app) downloadLayoutRows(k *settingsKit) {
	c, ink, s, v := k.c, k.ink, &a.settings, &a.dlLayout
	chosen := func(value string, presets, labels []string, custom bool) string {
		if i := slices.Index(presets, value); i >= 0 && !custom {
			return labels[i]
		}
		return labels[len(labels)-1]
	}
	name := s.DownloadName
	if name == "" {
		name = download.DefaultName
	}
	if !v.sepInited {
		v.sepInited = true
		if _, sep, ok := download.ParseNameTemplate(name); ok {
			v.sepDraft = sep
		} else {
			v.sepDraft = " - "
		}
	}
	k.row("按文件夹整理", "新下载的歌曲放进歌手、专辑的子文件夹", func() {
		k.choose("download-folder-layout", "按文件夹整理", chosen(s.DownloadDirs, download.FolderPresets, downloadFolderLabels, v.customFolder), downloadFolderLabels, func(i int) {
			v.customFolder = i == len(download.FolderPresets)
			if !v.customFolder {
				s.DownloadDirs = download.FolderPresets[i]
			}
			a.changed()
		})
	})
	k.row("文件名", a.downloadLayoutSays(), func() {
		k.choose("download-name-layout", "文件名", chosen(name, download.NamePresets, downloadNameLabels, v.customName), downloadNameLabels, func(i int) {
			v.customName = i == len(download.NamePresets)
			if !v.customName {
				s.DownloadName = download.NamePresets[i]
				if i == 0 {
					s.DownloadName = ""
				}
				if _, sep, ok := download.ParseNameTemplate(download.NamePresets[i]); ok {
					v.sepDraft = sep
				}
			}
			a.changed()
		})
	})
	field := func(key, label, placeholder string, value *string, width float32, onChange func()) {
		box := ui.Row(c.Key(key)).Width(width).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).Background(ink.hover)
		box.Children(func() {
			in := ui.TextInputBase(c.Key("input"), value).Grow(1).MinWidth(0).FontSize(12.5).
				Font("Cascadia Mono, Consolas, monospace").Label(label).Placeholder(placeholder)
			if in.Changed() {
				if onChange != nil {
					onChange()
				}
				a.changed()
			}
		})
	}
	k.sub("文件夹模板", "用 / 分出下一层文件夹", v.customFolder, func() {
		field("download-folder-template", "文件夹模板", "{artist}/{album}", &s.DownloadDirs, 260, nil)
	})
	order, sep, structured := download.ParseNameTemplate(name)
	showBuilder := v.customName || structured
	k.sub("标注顺序", "调整歌名、歌手、音质的排列顺序", showBuilder, func() {
		if !structured {
			order = []string{"{artist}", "{title}"}
			sep = v.sepDraft
		}
		applyOrder := func(next []string) {
			tmpl := download.BuildNameTemplate(next, sep)
			if tmpl == download.DefaultName {
				s.DownloadName = ""
			} else {
				s.DownloadName = tmpl
			}
			a.changed()
		}
		ui.Row(c.Key("dl-name-order")).Gap(6).AlignItems(ui.Center).Children(func() {
			for i, tok := range order {
				i, tok := i, tok
				ui.Row(c.Key("tok-"+tok)).Height(30).Padding(0, 6, 0, 8).Gap(4).Radius(8).Background(ink.hover).AlignItems(ui.Center).Children(func() {
					if i > 0 {
						if ui.ButtonBase(c.Key("left")).Size(18, 22).Radius(4).Center().Label(downloadNameTokenLabel(tok) + " 左移").Children(func() {
							ui.Text(c, "‹").FontSize(14).TextColor(ink.muted)
						}).Clicked() {
							next := slices.Clone(order)
							next[i-1], next[i] = next[i], next[i-1]
							applyOrder(next)
						}
					}
					ui.Text(c, downloadNameTokenLabel(tok)).FontSize(12.5).FontWeight(600).TextColor(ink.text).SingleLine()
					if i+1 < len(order) {
						if ui.ButtonBase(c.Key("right")).Size(18, 22).Radius(4).Center().Label(downloadNameTokenLabel(tok) + " 右移").Children(func() {
							ui.Text(c, "›").FontSize(14).TextColor(ink.muted)
						}).Clicked() {
							next := slices.Clone(order)
							next[i], next[i+1] = next[i+1], next[i]
							applyOrder(next)
						}
					}
				})
			}
			hasQuality := slices.Contains(order, "{quality}")
			qLabel := "+ 音质"
			if hasQuality {
				qLabel = "− 音质"
			}
			if settingButton(c.Key("toggle-quality"), ink, qLabel, nil, hasQuality, false).Label("切换音质标注").Clicked() {
				var next []string
				if hasQuality {
					next = slices.DeleteFunc(slices.Clone(order), func(x string) bool { return x == "{quality}" })
				} else {
					next = append(slices.Clone(order), "{quality}")
				}
				applyOrder(next)
			}
		})
	})
	k.sub("连接符", "用于连接歌名、歌手与音质（支持自定义字符）", showBuilder, func() {
		ui.Row(c.Key("dl-name-sep")).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, preset := range downloadSepPresets {
				preset := preset
				label := strings.ReplaceAll(preset, " ", "␣")
				if settingButton(c.Key("sep-"+preset), ink, label, nil, v.sepDraft == preset, false).Label("连接符 " + preset).Clicked() {
					v.sepDraft = preset
					if structured {
						tmpl := download.BuildNameTemplate(order, preset)
						if tmpl == download.DefaultName {
							s.DownloadName = ""
						} else {
							s.DownloadName = tmpl
						}
						a.changed()
					}
				}
			}
			field("download-name-sep", "自定义连接符", " - ", &v.sepDraft, 84, func() {
				if structured {
					tmpl := download.BuildNameTemplate(order, v.sepDraft)
					if tmpl == download.DefaultName {
						s.DownloadName = ""
					} else {
						s.DownloadName = tmpl
					}
				}
			})
		})
	})
	k.sub("文件名模板", "可用 {title} 歌名、{artist} 歌手、{quality} 音质、{album} 专辑、{track} 曲目号、{disc} 碟号", v.customName, func() {
		field("download-name-template", "文件名模板", download.DefaultName, &s.DownloadName, 260, func() {
			if _, nextSep, ok := download.ParseNameTemplate(s.DownloadName); ok {
				v.sepDraft = nextSep
			}
		})
	})
}

// downloadLayoutSays is the file name row's description: where a song goes
// as the layout stands.
func (a *app) downloadLayoutSays() string {
	sample := a.downloadLayout().RelPathWithQuality(downloadLayoutSample, "flac", "FLAC")
	sample = strings.ReplaceAll(sample, string(filepath.Separator), " / ")
	return "新下载的歌会存成 " + sample + "，已经下载的不会移动"
}
