// Package multi 把多个音乐源接到 Cloudy 现有的界面上。
//
// 界面仍然只认 netease.Track / netease.Stream，这里负责两头翻译：
// 搜索时把各源的结果装成 netease.SearchResult，播放和歌词再按 ID 找回原源。
//
// 之所以这样做，是因为 internal/app 里有 200 个文件直接用 netease 的类型；
// 一次全改风险太大，先用这一层把链路打通，再逐步把视图换到 music.Provider 上。
package multi

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"netease-music-mygo/internal/music"
	ncm "netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/netease"
	"netease-music-mygo/internal/source/qq"
)

// Bridge 持有各源，并把"不是网易云"的曲目登记到一张表里。
//
// 登记是必须的：QQ 的曲目 ID 是 14 位字符串（如 0042rlGx2WHBrG），
// 装不进 netease.Track.ID（int64），所以给它一个负数的合成 ID，
// 再用这张表换回原曲目。负数保证不会撞上网易云的正数 ID。
type Bridge struct {
	providers []music.Provider

	mu          sync.RWMutex
	tracks      map[int64]music.Track
	playlists   map[int64]music.Playlist
	searchCache map[string]cachedSearch
	// qqLevel 读界面的「QQ 音乐音质」，nil 时用 defaultQQLevel。
	qqLevel func() string
	// searchMode 决定搜索时问哪些源：all / netease / qq。
	searchMode string
}

// SearchMode 是搜索页的源开关：聚合、只看网易云、只看 QQ。
const (
	ModeAll     = "all"
	ModeNetease = "netease"
	ModeQQ      = "qq"
)

// cachedSearch 是短时间内的搜索结果。QQ 服务端会按 IP 限流，
// 同一个词反复搜没必要每次都把各源问一遍。
type cachedSearch struct {
	at     time.Time
	result ncm.SearchResult
}

const searchCacheTTL = 5 * time.Minute

// Default 建一个带网易云与 QQ 的桥。
func Default() *Bridge {
	return New(
		netease.New(),
		qq.New(qqCookie()),
	)
}

// New 用给定的源建桥，测试可以注入假的源。
// 第一个源被当作"主源"：其它类型的搜索（专辑、歌手等）只问它。
func New(providers ...music.Provider) *Bridge {
	return &Bridge{
		providers:   providers,
		tracks:      make(map[int64]music.Track),
		playlists:   make(map[int64]music.Playlist),
		searchCache: make(map[string]cachedSearch),
		searchMode:  ModeAll,
	}
}

// Sources 列出接进来的源，按顺序。
func (b *Bridge) Sources() []music.Source {
	out := make([]music.Source, 0, len(b.providers))
	for _, p := range b.providers {
		out = append(out, p.Name())
	}
	return out
}

// SearchPage 是 netease.SearchPage 的替代：
// 搜歌时把各源合并，其它类型仍然只问主源。
func (b *Bridge) SearchPage(query string, kind ncm.SearchType, limit, offset int) (ncm.SearchResult, error) {
	if len(b.providers) == 0 {
		return ncm.SearchResult{}, errors.New("multi: 没有可用的源")
	}
	b.mu.RLock()
	mode := b.searchMode
	b.mu.RUnlock()
	// 只有搜歌、且是第一页时才合并：音乐源的 Search 没有 offset，
	// 翻页与非歌曲类型继续交给 Cloudy 自己的搜索，避免重复插入结果。
	if kind != ncm.SearchSongs || offset > 0 {
		if mode == ModeAll {
			return ncm.SearchPage(query, kind, limit, offset)
		}
		// 单源模式下翻页：桥只缓存了第一页，后续页问对应源自己的搜索。
		if mode == ModeNetease {
			return ncm.SearchPage(query, kind, limit, offset)
		}
		return ncm.SearchResult{}, nil
	}

	// 开关只选一个源时，直接问那个源，不走合并。
	if mode == ModeNetease || mode == ModeQQ {
		return b.searchOne(query, mode, limit)
	}

	// 同一个词短时间内直接给上次的合并结果，省掉一次 QQ 请求。
	b.mu.RLock()
	cached, hit := b.searchCache[query]
	b.mu.RUnlock()
	if hit && time.Since(cached.at) < searchCacheTTL {
		return cached.result, nil
	}

	// 各源并发问，顺序按 providers 固定，结果才稳定。
	type outcome struct {
		tracks []music.Track
		err    error
	}
	outs := make([]outcome, len(b.providers))
	var wg sync.WaitGroup
	for i, p := range b.providers {
		wg.Add(1)
		go func(i int, p music.Provider) {
			defer wg.Done()
			tracks, err := p.Search(ctx(), query, music.KindSong, limit)
			outs[i] = outcome{tracks: tracks, err: err}
		}(i, p)
	}
	wg.Wait()

	var (
		perSource = make([][]music.Track, len(b.providers))
		errs      []string
		ok        int
	)
	for i, p := range b.providers {
		if outs[i].err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", p.Name(), outs[i].err))
			continue
		}
		ok++
		perSource[i] = outs[i].tracks
	}
	if ok == 0 {
		return ncm.SearchResult{}, fmt.Errorf("multi: 所有源都失败（%s）", strings.Join(errs, "；"))
	}
	merged := ncm.SearchResult{Songs: b.interleave(perSource)}
	merged.Total = len(merged.Songs)
	// 只在所有源都成功时缓存。把「QQ 被限流时的单源结果」缓存 5 分钟，
	// 等于让界面在冷却结束后依然看不到 QQ，这正是聚合最不能接受的。
	if len(errs) == 0 {
		b.mu.Lock()
		b.searchCache[query] = cachedSearch{
			at:     time.Now(),
			result: ncm.SearchResult{Songs: append([]ncm.Track(nil), merged.Songs...), Total: merged.Total},
		}
		b.mu.Unlock()
	}
	return merged, nil
}

// sourceRun 是每个源在交错结果里连排几条。
const sourceRun = 2

// interleave 把各源的结果交错排列：每个源连排 sourceRun 条。
//
// 不分流的话，网易云一次给 60 条、QQ 给 15 条，QQ 的结果会全部落在
// 第 60 条之后——界面上根本翻不到，等于没合并。
// 2+2 让 QQ 的原唱（如周杰伦版《晴天》）排到第 3 条，而不是被网易云的
// 翻唱版挤到更后面。
func (b *Bridge) interleave(perSource [][]music.Track) []ncm.Track {
	idx := make([]int, len(perSource))
	out := make([]ncm.Track, 0, 64)
	for {
		progressed := false
		for i := range perSource {
			for k := 0; k < sourceRun && idx[i] < len(perSource[i]); k++ {
				out = append(out, b.convert(perSource[i][idx[i]]))
				idx[i]++
				progressed = true
			}
		}
		if !progressed {
			return out
		}
	}
}

// Stream 取播放地址。登记过的曲目走它原来的源，其余交给网易云。
func (b *Bridge) Stream(ctx context.Context, id int64, level string) (*ncm.Stream, error) {
	t, ok := b.lookup(id)
	if !ok {
		return ncm.SongURLContext(ctx, id, level)
	}
	p := b.providerOf(t.Source)
	if p == nil {
		return nil, fmt.Errorf("multi: 没有 %s 这个源", t.Source)
	}
	s, err := p.Stream(ctx, t, qualityOf(b.levelFor(t.Source, level)))
	if err != nil {
		return nil, mapErr(err)
	}
	return &ncm.Stream{URL: s.URL, Type: s.Format, Level: level}, nil
}

// levelFor 决定某个源实际用哪档音质。
//
// 两个源的可选档位不是一回事：网易云有 lossless/hires，QQ 最高只到 320k
// 的无损是加密容器。共用一个设置会让「无损」在 QQ 侧静默降级却看不出来，
// 所以 QQ 有自己的一档。
func (b *Bridge) levelFor(src music.Source, level string) string {
	if src == "qq" {
		if b.qqLevel != nil {
			if v := b.qqLevel(); v != "" {
				return v
			}
		}
		return defaultQQLevel
	}
	return level
}

// defaultQQLevel 是 QQ 侧的默认音质：320k。没有绿钻时取流会自己退到 128k。
const defaultQQLevel = "exhigh"

// SetQQCookie 换掉 QQ 的登录态，登录成功后调用，不必重建桥或重启程序。
// SetSearchMode 切换搜索页的源：聚合、只看网易云、只看 QQ。
// 换模式时清掉搜索缓存，免得拿到上一次模式的合并结果。
func (b *Bridge) SetSearchMode(mode string) {
	b.mu.Lock()
	b.searchMode = mode
	b.searchCache = make(map[string]cachedSearch)
	b.mu.Unlock()
}

// searchOne 在单源模式下只问一个源，把中性曲目翻回界面要的类型。
// 网易云的 ID 原样透传，QQ 的仍要登记成负数合成 ID。
func (b *Bridge) searchOne(query, mode string, limit int) (ncm.SearchResult, error) {
	var want music.Source = "qq"
	if mode == ModeNetease {
		want = "netease"
	}
	for _, p := range b.providers {
		// 非歌曲类型本就交给主源；这里只处理歌曲。
		if p.Name() != want {
			continue
		}
		tracks, err := p.Search(ctx(), query, music.KindSong, limit)
		if err != nil {
			return ncm.SearchResult{}, err
		}
		out := make([]ncm.Track, 0, len(tracks))
		for _, t := range tracks {
			out = append(out, b.convert(t))
		}
		return ncm.SearchResult{Songs: out, Total: len(out)}, nil
	}
	return ncm.SearchResult{}, fmt.Errorf("multi: 没有 %s 这个源", want)
}

func (b *Bridge) SetQQCookie(cookie string) {
	// 登录态变了，之前以匿名身份搜到的结果不能再复用。
	b.mu.Lock()
	b.searchCache = make(map[string]cachedSearch)
	b.mu.Unlock()
	for _, p := range b.providers {
		if c, ok := p.(*qq.Client); ok {
			c.SetCookie(cookie)
		}
	}
}

// SetQQLevel 让界面把「QQ 音乐音质」这个设置接进来。传 nil 恢复默认。
func (b *Bridge) SetQQLevel(fn func() string) {
	b.mu.Lock()
	b.qqLevel = fn
	b.mu.Unlock()
}

// Lyrics 取歌词。登记过的曲目走它原来的源，其余交给网易云。
// 播放器要的是 LRC 原文，所以这里把解析过的行重新渲染成 LRC。
func (b *Bridge) Lyrics(id int64) (ncm.LyricTexts, error) {
	t, ok := b.lookup(id)
	if !ok {
		return ncm.LyricsWithRoman(id)
	}
	p := b.providerOf(t.Source)
	if p == nil {
		return ncm.LyricTexts{}, fmt.Errorf("multi: 没有 %s 这个源", t.Source)
	}
	ly, err := p.Lyrics(ctx(), t)
	if err != nil {
		return ncm.LyricTexts{}, mapErr(err)
	}
	if ly == nil || len(ly.Lines) == 0 {
		return ncm.LyricTexts{}, nil
	}
	return ncm.LyricTexts{
		LRC:         renderLRC(ly, false),
		Translation: renderLRC(ly, true),
	}, nil
}

// 这两个做成变量，测试可以不碰网络。
var (
	nativeCharts   = ncm.Charts
	nativePlaylist = ncm.PlaylistDetail
)

// playlistTrackLimit 是一个歌单最多取多少首。Cloudy 自己也是取前若干首，
// 超出的部分它同样拿不到。
const playlistTrackLimit = 500

// PlaylistDetail 打开一个歌单。QQ 的歌单走它自己的接口，
// 其余交给网易云。
func (b *Bridge) PlaylistDetail(id int64) (*ncm.Playlist, error) {
	p, ok := b.playlist(id)
	if !ok {
		return nativePlaylist(id)
	}
	src := b.providerOf(p.Source)
	ps, capable := src.(music.PlaylistSource)
	if !capable {
		return nil, music.ErrNotSupported
	}
	detail, tracks, err := ps.Playlist(ctx(), p.ID, playlistTrackLimit)
	if err != nil {
		return nil, mapErr(err)
	}
	out := b.convertPlaylist(*detail)
	for _, t := range tracks {
		out.Tracks = append(out.Tracks, b.convert(t))
	}
	return out, nil
}

// Charts 返回网易云的榜单，再接上其它源有的榜单。
// QQ 的 id 是 topid，会和网易云的榜单 id 冲突，所以同样用负数合成。
func (b *Bridge) Charts() ([]ncm.Playlist, error) {
	native, nativeErr := nativeCharts()
	out := append([]ncm.Playlist(nil), native...)
	for _, p := range b.providers {
		cs, capable := p.(music.ChartSource)
		if !capable {
			continue
		}
		charts, err := cs.Charts(ctx())
		if err != nil {
			continue // 一个源没有榜单不影响别的
		}
		for _, ch := range charts {
			out = append(out, *b.convertPlaylist(ch))
		}
	}
	if len(out) == 0 && nativeErr != nil {
		return nil, nativeErr
	}
	return out, nil
}

// convertPlaylist 把中性歌单装成界面认的 netease.Playlist。
func (b *Bridge) convertPlaylist(p music.Playlist) *ncm.Playlist {
	id := b.playlistID(p)
	preview := make([]ncm.ChartLine, 0, len(p.Preview))
	for _, line := range p.Preview {
		preview = append(preview, ncm.ChartLine{First: line.Name, Second: line.Artist})
	}
	name := p.Name
	if p.Source != "netease" && name != "" {
		name += " · " + strings.ToUpper(string(p.Source))
	}
	return &ncm.Playlist{
		ID:         id,
		Name:       name,
		CoverURL:   p.Cover,
		PicURL:     p.Cover,
		TrackCount: p.Count,
		UpdateFreq: p.Update,
		Preview:    preview,
	}
}

// playlistID 与 idOf 同理：网易云的用原值，别的源给负数并登记。
func (b *Bridge) playlistID(p music.Playlist) int64 {
	if p.Source == "netease" {
		var id int64
		if _, err := fmt.Sscan(p.ID, &id); err == nil {
			return id
		}
	}
	id := synthID("playlist:"+string(p.Source), p.ID)
	b.mu.Lock()
	b.playlists[id] = p
	b.mu.Unlock()
	return id
}

func (b *Bridge) playlist(id int64) (music.Playlist, bool) {
	b.mu.RLock()
	p, ok := b.playlists[id]
	b.mu.RUnlock()
	return p, ok
}

// Track 返回登记过的曲目，供需要源信息的调用方使用。
func (b *Bridge) Track(id int64) (music.Track, bool) { return b.lookup(id) }

func (b *Bridge) primary() music.Provider { return b.providers[0] }

func (b *Bridge) providerOf(s music.Source) music.Provider {
	for _, p := range b.providers {
		if p.Name() == s {
			return p
		}
	}
	return nil
}

// convert 把中性曲目装成界面认的 netease.Track，并登记合成 ID。
func (b *Bridge) convert(t music.Track) ncm.Track {
	id := b.idOf(t)
	artists := make([]ncm.Artist, 0, len(t.Artists))
	for _, name := range t.Artists {
		artists = append(artists, ncm.Artist{Name: name})
	}
	// 界面上没有"来自哪个源"的位置，暂时把源名缀在专辑后面，
	// 否则两个源的结果混在一起分不出来。等 UI 有空位再拿掉。
	album := t.Album
	if t.Source != "netease" {
		// 专辑名经常是空的，那就只写源名，否则这一行会全空、
		// 看不出这首歌来自哪个源。
		if album == "" {
			album = strings.ToUpper(string(t.Source))
		} else {
			album += " · " + strings.ToUpper(string(t.Source))
		}
	}
	return ncm.Track{
		ID:       id,
		Name:     t.Name,
		Artists:  artists,
		Album:    ncm.Album{Name: album, PicURL: t.Cover},
		Duration: t.Duration.Milliseconds(),
		// Fee 不知道就报 0：界面上不会给 QQ 曲目乱标 VIP。
		// 真播不了时 Stream 会返回 ErrUnavailable。
		Fee: 0,
	}
}

// idOf 给曲目一个稳定的 ID，并登记反向映射。
//
// 网易云的 ID 本来就是数字，直接用原值，不要合成——否则历史、收藏里
// 存着的旧 ID 会失效。
func (b *Bridge) idOf(t music.Track) int64 {
	if t.Source == "netease" {
		var id int64
		if _, err := fmt.Sscan(t.ID, &id); err == nil {
			return id
		}
	}
	id := synth(t.Source, t.ID)
	b.mu.Lock()
	b.tracks[id] = t
	b.mu.Unlock()
	return id
}

func (b *Bridge) lookup(id int64) (music.Track, bool) {
	b.mu.RLock()
	t, ok := b.tracks[id]
	b.mu.RUnlock()
	return t, ok
}

// synth 由 "源:ID" 算出一个负数 ID。同一个曲目每次算出来都一样，
// 所以同一次会话里翻页、重新搜索都不会错位。
func synth(source music.Source, id string) int64 {
	return synthID(string(source), id)
}

// synthID 由 "命名空间:ID" 算出一个负数 ID。
func synthID(space, id string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(space + ":" + id))
	v := int64(h.Sum64() & 0x3FFF_FFFF_FFFF_FFFF) // 留 62 位，避开符号位
	if v == 0 {
		v = 1
	}
	return -v
}

func qualityOf(level string) music.Quality {
	switch level {
	case "lossless", "hires":
		return music.QualityLossless
	case "exhigh", "higher":
		return music.QualityHigh
	default:
		return music.QualityStandard
	}
}

// mapErr 把契约里的错误翻成播放器认识的。
func mapErr(err error) error {
	switch {
	case errors.Is(err, music.ErrNoPermission):
		return ncm.ErrUnavailable
	case errors.Is(err, music.ErrNeedLogin):
		return ncm.ErrNotSignedIn
	default:
		return err
	}
}

// renderLRC 把解析过的行重新写成 LRC。withTrans 为真时只输出有翻译的行，
// 播放器会把它当作翻译轨。
func renderLRC(ly *music.Lyrics, withTrans bool) string {
	var b strings.Builder
	for _, ln := range ly.Lines {
		text := ln.Text
		if withTrans {
			if ln.Trans == "" {
				continue
			}
			text = ln.Trans
		}
		b.WriteString(stamp(ln.At))
		b.WriteString(text)
		b.WriteByte('\n')
	}
	return b.String()
}

func stamp(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	m := int(d / time.Minute)
	s := d - time.Duration(m)*time.Minute
	return fmt.Sprintf("[%02d:%05.2f]", m, s.Seconds())
}

func ctx() context.Context { return context.Background() }

// qqCookie 取 QQ 的凭据：先看环境变量，再看本地文件。
//
// 没有凭据时就以匿名身份搜索，服务端会按 IP 限流（返回 2001），
// 此时桥只返回网易云的结果——不会让整个搜索失败。
func qqCookie() string {
	if v := strings.TrimSpace(os.Getenv("MUSIC3_QQ_COOKIE")); v != "" {
		return v
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "music3", "qq-cookie"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
