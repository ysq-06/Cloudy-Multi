package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

type parsedPlaylistLink struct {
	Source      string // "netease", "qq", or "bilibili"
	SourceLabel string
	PlaylistID  string
	RawURL      string
}

type resolvedPlaylistImport struct {
	Source      string
	SourceLabel string
	PlaylistID  string
	Name        string
	CoverURL    string
	Tracks      []music.Track
}

var (
	reURLInText       = regexp.MustCompile(`https?://[^\s\r\n"'<>]+`)
	rePathTrailingNum = regexp.MustCompile(`/playlist/(\d+)`)
	reDigitsOnly      = regexp.MustCompile(`^\d{5,}$`)
	reBilibiliBV      = regexp.MustCompile(`\b(BV[0-9A-Za-z]{8,14})\b`)
)

// parsePlaylistLink extracts a NetEase, QQ Music playlist ID or Bilibili BV ID from a URL or share text.
// Short share links (e.g. 163cn.tv / c6.y.qq.com / b23.tv) are resolved by following HTTP redirects.
func parsePlaylistLink(ctx context.Context, rawInput string) (parsedPlaylistLink, error) {
	input := strings.TrimSpace(rawInput)
	if input == "" {
		return parsedPlaylistLink{}, errors.New("请输入歌单或视频链接")
	}
	candidate := input
	if m := reURLInText.FindString(input); m != "" {
		candidate = strings.TrimRight(m, ".,;!?)]}，。；！？）】》")
	}
	if parsed, ok := parseDirectPlaylistURL(candidate); ok {
		return parsed, nil
	}
	if m := reBilibiliBV.FindStringSubmatch(input); len(m) == 2 && !strings.HasPrefix(strings.ToLower(candidate), "http") {
		return parsedPlaylistLink{
			Source:      "bilibili",
			SourceLabel: "哔哩哔哩",
			PlaylistID:  m[1],
			RawURL:      input,
		}, nil
	}
	if strings.HasPrefix(strings.ToLower(candidate), "http://") || strings.HasPrefix(strings.ToLower(candidate), "https://") {
		if finalURL, err := resolveRedirectURL(ctx, candidate); err == nil && finalURL != "" && finalURL != candidate {
			if parsed, ok := parseDirectPlaylistURL(finalURL); ok {
				return parsed, nil
			}
		}
	}
	return parsedPlaylistLink{}, errors.New("无法识别该链接，目前支持网易云歌单、QQ 音乐歌单与 B 站视频 BV 链接")
}

func parseDirectPlaylistURL(raw string) (parsedPlaylistLink, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return parsedPlaylistLink{}, false
	}
	host := strings.ToLower(u.Hostname())
	q := u.Query()
	fragPath := u.Fragment
	if idx := strings.IndexByte(fragPath, '?'); idx >= 0 {
		if fq, err := url.ParseQuery(fragPath[idx+1:]); err == nil {
			for k, vals := range fq {
				if q.Get(k) == "" && len(vals) > 0 {
					q.Set(k, vals[0])
				}
			}
		}
		fragPath = fragPath[:idx]
	}
	fullPath := u.Path + " " + fragPath

	switch {
	case strings.Contains(host, "163.com"):
		id := firstNumericParam(q, "id")
		if id == "" {
			if m := rePathTrailingNum.FindStringSubmatch(fullPath); len(m) == 2 {
				id = m[1]
			}
		}
		if id != "" && (strings.Contains(strings.ToLower(fullPath), "playlist") || q.Get("id") != "") {
			return parsedPlaylistLink{
				Source:      music.NetEase,
				SourceLabel: "网易云音乐",
				PlaylistID:  id,
				RawURL:      raw,
			}, true
		}
	case strings.Contains(host, "qq.com"):
		id := firstNumericParam(q, "id", "disstid", "tid")
		if id == "" {
			if m := rePathTrailingNum.FindStringSubmatch(fullPath); len(m) == 2 {
				id = m[1]
			}
		}
		if id == "" {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) >= 2 && reDigitsOnly.MatchString(parts[len(parts)-1]) {
				prev := strings.ToLower(parts[len(parts)-2])
				if prev == "playlist" || prev == "details" || prev == "taoge" {
					id = parts[len(parts)-1]
				}
			}
		}
		if id != "" {
			return parsedPlaylistLink{
				Source:      "qq",
				SourceLabel: "QQ 音乐",
				PlaylistID:  id,
				RawURL:      raw,
			}, true
		}
	case strings.Contains(host, "bilibili.com"):
		if m := reBilibiliBV.FindStringSubmatch(raw); len(m) == 2 {
			return parsedPlaylistLink{
				Source:      "bilibili",
				SourceLabel: "哔哩哔哩",
				PlaylistID:  m[1],
				RawURL:      raw,
			}, true
		}
	}
	return parsedPlaylistLink{}, false
}

func firstNumericParam(q url.Values, keys ...string) string {
	for _, k := range keys {
		v := strings.TrimSpace(q.Get(k))
		if v != "" && reDigitsOnly.MatchString(v) {
			return v
		}
	}
	return ""
}

func resolveRedirectURL(ctx context.Context, raw string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		return resp.Request.URL.String(), nil
	}
	return raw, nil
}

func findMountedBilibiliSource() (music.Source, string) {
	for _, s := range sources.All() {
		id := s.Info().ID
		if id == "bilibili" || strings.Contains(strings.ToLower(id), "bilibili") {
			return s, id
		}
	}
	return nil, ""
}

func resolvePlaylistLink(ctx context.Context, rawInput string) (*resolvedPlaylistImport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	parsed, err := parsePlaylistLink(ctx, rawInput)
	if err != nil {
		return nil, err
	}
	switch parsed.Source {
	case music.NetEase, "qq":
		src, err := sources.Of(music.Ref{Source: parsed.Source, ID: parsed.PlaylistID})
		if err != nil {
			return nil, fmt.Errorf("%s 音源未启用，无法解析歌单", parsed.SourceLabel)
		}
		pl, err := src.Playlist(ctx, parsed.PlaylistID)
		if err != nil {
			return nil, fmt.Errorf("获取%s歌单失败：%w", parsed.SourceLabel, err)
		}
		if pl == nil || len(pl.Tracks) == 0 {
			return nil, fmt.Errorf("该%s歌单为空或无权访问", parsed.SourceLabel)
		}
		music.FromSource(parsed.Source, pl.Tracks)
		return &resolvedPlaylistImport{
			Source:      parsed.Source,
			SourceLabel: parsed.SourceLabel,
			PlaylistID:  parsed.PlaylistID,
			Name:        strings.TrimSpace(pl.Name),
			CoverURL:    strings.TrimSpace(pl.ImageURL),
			Tracks:      pl.Tracks,
		}, nil
	case "bilibili":
		src, srcID := findMountedBilibiliSource()
		if src == nil {
			return nil, errors.New("哔哩哔哩插件音源未启用，请在设置→插件中启用官方多音源扩展与哔哩哔哩")
		}
		res, err := src.Search(ctx, parsed.PlaylistID, music.SearchTracks, 10, 0)
		if err != nil {
			return nil, fmt.Errorf("解析 B 站视频失败：%w", err)
		}
		if res == nil || len(res.Tracks) == 0 {
			return nil, errors.New("未找到该 B 站视频对应的音频")
		}
		music.FromSource(srcID, res.Tracks)
		name := "B 站 " + parsed.PlaylistID
		if n := strings.TrimSpace(res.Tracks[0].Name); n != "" {
			name = n
		}
		cover := strings.TrimSpace(res.Tracks[0].Album.ImageURL)
		return &resolvedPlaylistImport{
			Source:      srcID,
			SourceLabel: "哔哩哔哩",
			PlaylistID:  parsed.PlaylistID,
			Name:        name,
			CoverURL:    cover,
			Tracks:      res.Tracks,
		}, nil
	default:
		return nil, errors.New("暂不支持该歌单来源")
	}
}

type playlistLinkImportState struct {
	open      bool
	targetID  string
	rawLink   string
	resolving bool
	errMsg    string
	gen       uint64
	resolved  *resolvedPlaylistImport
	selected  map[int]bool
	filter    string
	createNew bool
	newName   string
	scroll    ui.ScrollState
}

func (a *app) openPlaylistLinkImport(targetID string) {
	if strings.TrimSpace(targetID) == "" {
		targetID = defaultAggPlaylistID
	}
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
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := resolvePlaylistLink(ctx, raw)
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

func (a *app) linkImportSelectedTracks() []music.Track {
	d := &a.linkImport
	if d.resolved == nil {
		return nil
	}
	out := make([]music.Track, 0, len(d.selected))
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
	targetID := strings.TrimSpace(d.targetID)
	if targetID == "" {
		targetID = defaultAggPlaylistID
	}
	if d.createNew {
		name := strings.TrimSpace(d.newName)
		if name == "" {
			name = strings.TrimSpace(d.resolved.Name)
		}
		if name == "" {
			name = "导入的聚合歌单"
		}
		pl, err := a.aggStore().Create(a.aggFallbackDir(), name)
		if err != nil {
			d.errMsg = "创建聚合歌单失败：" + err.Error()
			return
		}
		targetID = pl.ID
		if d.resolved.CoverURL != "" {
			_ = a.aggStore().SetCover(a.aggFallbackDir(), targetID, d.resolved.CoverURL)
		}
	}
	added, err := a.aggStore().AddTracks(a.aggFallbackDir(), targetID, chosen...)
	if err != nil && !errors.Is(err, music.ErrInPlaylist) {
		d.errMsg = "导入歌曲失败：" + err.Error()
		return
	}
	d.open = false
	a.refreshAggPlaylistCache(targetID)
	a.open(route{page: pagePlaylist, ref: aggRef(targetID)})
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
		dialogHeader(c, ink, "从链接导入歌单", "支持网易云音乐、QQ 音乐歌单与 B 站视频 BV 链接", func() { d.open = false })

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
				listBox := ui.Box(c.Key("link-tracks-box")).Height(260).Radius(14).
					Background(p.hover).Border(1, ink.muted.Alpha(0.18))
				listBox.Children(func() {
					ui.Scroll(c.Key("link-tracks-scroll")).TrackScroll(&d.scroll).Fill().Padding(6).Gap(2).Children(func() {
						shown := 0
						for i, tr := range res.Tracks {
							artistStr := tr.ArtistNames()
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
								a.cover(c, tr.Album.ImageURL, 64, 28, 5)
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
