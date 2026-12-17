package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/multi"
)

type playlistLinkImportState struct {
	open      bool
	targetID  int64
	rawLink   string
	resolving bool
	errMsg    string
	gen       uint64
	resolved  *multi.ResolvedPlaylistImport
	selected  map[int]bool
	filter    string
	createNew bool
	newName   string
	scroll    ui.ScrollState
}

func (a *app) openPlaylistLinkImport(targetID int64) {
	a.linkImport = playlistLinkImportState{
		open:     true,
		targetID: targetID,
		gen:      a.linkImport.gen + 1,
		selected: make(map[int]bool),
	}
	a.redraw()
}

func (a *app) startResolvePlaylistLink() {
	d := &a.linkImport
	raw := strings.TrimSpace(d.rawLink)
	if raw == "" || d.resolving {
		return
	}
	d.resolving = true
	d.errMsg = ""
	d.resolved = nil
	d.selected = make(map[int]bool)
	d.filter = ""
	d.gen++
	gen := d.gen
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		defer cancel()
		res, err := multiBridge.ResolvePlaylistLink(ctx, raw)
		a.post(func() {
			if gen != a.linkImport.gen {
				return
			}
			a.linkImport.resolving = false
			if err != nil {
				a.linkImport.errMsg = err.Error()
				a.redraw()
				return
			}
			a.linkImport.resolved = res
			a.linkImport.newName = res.Name
			sel := make(map[int]bool, len(res.Tracks))
			for i := range res.Tracks {
				sel[i] = true
			}
			a.linkImport.selected = sel
			a.linkImport.scroll.Y = 0
			a.redraw()
		})
	}()
}

func (a *app) linkImportSelectedTracks() []netease.Track {
	d := &a.linkImport
	if d.resolved == nil {
		return nil
	}
	out := make([]netease.Track, 0, len(d.selected))
	for i, tr := range d.resolved.Tracks {
		if d.selected[i] {
			out = append(out, tr)
		}
	}
	return out
}

func (a *app) confirmPlaylistLinkImport() {
	d := &a.linkImport
	if d.resolved == nil || d.resolving {
		return
	}
	chosen := a.linkImportSelectedTracks()
	if len(chosen) == 0 {
		d.errMsg = "请至少勾选一首歌曲"
		return
	}
	targetID := d.targetID
	if d.createNew || !multiBridge.IsLocalPlaylist(targetID) {
		name := strings.TrimSpace(d.newName)
		if name == "" {
			name = strings.TrimSpace(d.resolved.Name)
		}
		if name == "" {
			name = "导入的聚合歌单"
		}
		pl, err := multiBridge.CreateLocalPlaylist(name)
		if err != nil {
			d.errMsg = "创建聚合歌单失败：" + err.Error()
			return
		}
		targetID = pl.ID
		if d.resolved.CoverURL != "" {
			_ = multiBridge.SetLocalPlaylistCover(targetID, d.resolved.CoverURL)
		}
	}
	added, err := multiBridge.AddToLocalPlaylist(targetID, chosen...)
	if err != nil && err != netease.ErrInPlaylist {
		d.errMsg = "导入歌曲失败：" + err.Error()
		return
	}
	d.open = false
	delete(a.playlists, targetID)
	a.open(route{page: pagePlaylist, id: targetID})
	if added == 0 {
		a.toast = "所选歌曲均已在聚合歌单中"
	} else {
		a.toast = fmt.Sprintf("已从%s导入 %d 首歌曲到聚合歌单", d.resolved.SourceLabel, added)
	}
	a.redraw()
}

func (a *app) playlistLinkImportDialog(c *ui.Context) {
	d := &a.linkImport
	p := a.pal
	a.dialog(c, "playlist-link-import", 0.35, &d.open, func(panel ui.Element) {
		a.dialogPane(panel, 26, false)
		panel.Width(580).TextColor(a.inkOn(false).text)
		ink := a.inkOn(false)
		dialogHeader(c, ink, "从链接导入歌单", "支持网易云音乐、QQ 音乐歌单及扩展插件链接（如 B 站视频 BV 号）", func() { d.open = false })

		ui.Column(c).Padding(0, 28).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("link-input"), &d.rawLink).
					Placeholder("粘贴网易云 / QQ 歌单链接或 B 站视频 BV 链接…").
					Label("歌单链接").FontSize(13).Grow(1).AutoFocus()
				if in.Submitted() {
					a.startResolvePlaylistLink()
				}
				btnLabel := "识别"
				if d.resolving {
					btnLabel = "识别中…"
				}
				if primaryButton(c.Key("resolve"), btnLabel, nil, p, strings.TrimSpace(d.rawLink) == "" || d.resolving).Clicked() {
					a.startResolvePlaylistLink()
				}
			})

			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12.5).TextColor(ui.Hex("#e05d5d"))
			}

			if res := d.resolved; res != nil {
				selCount := 0
				for i := range res.Tracks {
					if d.selected[i] {
						selCount++
					}
				}
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, fmt.Sprintf("%s · %s（已选 %d / %d 首）", res.SourceLabel, res.Name, selCount, len(res.Tracks))).
						FontSize(12.5).FontWeight(600).TextColor(ink.text).Grow(1).SingleLine()
					if settingButton(c.Key("sel-all"), ink, "全选", nil, false, false).Clicked() {
						for i := range res.Tracks {
							d.selected[i] = true
						}
					}
					if settingButton(c.Key("sel-none"), ink, "全不选", nil, false, false).Clicked() {
						d.selected = make(map[int]bool)
					}
				})

				ui.TextInput(c.Key("link-filter"), &d.filter).
					Placeholder("按歌名 / 歌手筛选微调…").
					Label("筛选歌曲").FontSize(12.5)

				q := strings.ToLower(strings.TrimSpace(d.filter))
				listBox := ui.Box(c.Key("link-tracks-box")).Height(260).Radius(12).
					Background(p.hover).Border(1, ink.muted.Alpha(0.18))
				listBox.Children(func() {
					ui.Scroll(c.Key("link-tracks-scroll")).TrackScroll(&d.scroll).Fill().Padding(6).Gap(2).Children(func() {
						shown := 0
						for i, tr := range res.Tracks {
							artistStr := artistsText(tr.Artists)
							if q != "" {
								if !strings.Contains(strings.ToLower(tr.Name), q) &&
									!strings.Contains(strings.ToLower(artistStr), q) &&
									!strings.Contains(strings.ToLower(tr.Album.Name), q) {
									continue
								}
							}
							shown++
							idx := i
							checked := d.selected[idx]
							row := ui.ButtonBase(c.Key(fmt.Sprintf("lt-%d", idx))).Height(40).PaddingX(8).Gap(8).
								Radius(8).AlignItems(ui.Center).FocusRing(false)
							if row.Hovered() {
								row.Background(p.press)
							}
							row.Children(func() {
								mark := "☐"
								markColor := ink.muted
								if checked {
									mark = "☑"
									markColor = p.accent
								}
								ui.Text(c, mark).FontSize(14).TextColor(markColor).Shrink(0)
								a.cover(c, tr.Album.PicURL, 64, 28, 5)
								ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
									ui.Text(c, tr.Name).FontSize(12.5).FontWeight(500).TextColor(ink.text).SingleLine()
									sub := artistStr
									if tr.Album.Name != "" {
										sub += " · " + tr.Album.Name
									}
									ui.Text(c, sub).FontSize(11).TextColor(ink.muted).SingleLine()
								})
							})
							if row.Clicked() {
								d.selected[idx] = !checked
							}
						}
						if shown == 0 {
							ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
								ui.Text(c, "没有匹配的歌曲").FontSize(12.5).TextColor(ink.muted)
							})
						}
					})
				})

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					modeCur := settingButton(c.Key("mode-cur"), ink, "导入到当前聚合歌单", nil, !d.createNew, false)
					if modeCur.Clicked() {
						d.createNew = false
					}
					modeNew := settingButton(c.Key("mode-new"), ink, "新建聚合歌单导入", nil, d.createNew, false)
					if modeNew.Clicked() {
						d.createNew = true
					}
				})
				if d.createNew {
					ui.TextInput(c.Key("link-new-name"), &d.newName).
						Placeholder("新聚合歌单名称").Label("新聚合歌单名称").FontSize(13)
				}
			}
		})

		selTotal := len(a.linkImportSelectedTracks())
		okLabel := "确认导入"
		if selTotal > 0 {
			okLabel = fmt.Sprintf("确认导入 (%d 首)", selTotal)
		}
		dialogFooter(c, func() {
			if settingButton(c.Key("cancel"), ink, "取消", nil, false, false).Clicked() {
				d.open = false
			}
			if primaryButton(c.Key("ok"), okLabel, nil, p, d.resolved == nil || selTotal == 0 || d.resolving).Clicked() {
				a.confirmPlaylistLinkImport()
			}
		})
	})
}

func artistsText(artists []netease.Artist) string {
	if len(artists) == 0 {
		return ""
	}
	names := make([]string, 0, len(artists))
	for _, ar := range artists {
		if ar.Name != "" {
			names = append(names, ar.Name)
		}
	}
	return strings.Join(names, " / ")
}
