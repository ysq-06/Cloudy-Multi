package app

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/download"
	"netease-music-mygo/internal/local"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/store"
	"netease-music-mygo/internal/store/legacy"
)

type downloadStreamFunc func(ctx context.Context, id, quality string) (*music.Stream, error)

func (f downloadStreamFunc) Stream(ctx context.Context, id, quality string) (*music.Stream, error) {
	return f(ctx, id, quality)
}

// fetchDownload saves a song; tests replace it.
var fetchDownload = func(ctx context.Context, tr music.Track, level, dir string, l download.Layout, progress download.Progress) (download.Item, error) {
	src := sourceExtensions(tr.Ref()).Download
	if src == nil && tr.Source == "qq" && nativeQQRef != nil {
		if nat := nativeQQRef(); nat != nil {
			if ext := nat.Ext(); ext != nil && ext.Download != nil {
				src = ext.Download
			}
		}
	}
	if src == nil {
		return download.Item{}, music.ErrUnsupported
	}
	f, err := download.FetchAs(ctx, src, tr, level, dir, l, progress)
	if err != nil {
		return download.Item{}, err
	}
	return download.Item{Track: tr, Path: f.Path, Level: f.Level, Size: f.Size, At: time.Now()}, nil
}

// canDownloadTrack reports whether Cloudy exposes download actions for tr.
func (a *app) canDownloadTrack(tr *music.Track) bool {
	if tr == nil || tr.ID == "" || tr.LocalPath != "" || tr.IsEpisode() || tr.Source == music.Local {
		return false
	}
	if tr.Source == music.NetEase {
		return true
	}
	if sourceExtensions(tr.Ref()).Download != nil {
		return true
	}
	if tr.Source == "qq" && ((nativeQQRef != nil && nativeQQRef() != nil) || installedSource("qq")) {
		return true
	}
	return a.settings.CrossSourceFallback && installedSource(tr.Source)
}

func (a *app) downloadLevelFor(tr music.Track) string {
	if tr.Source != "" && tr.Source != accountSource && tr.Source != music.Local {
		return a.qualityFor(tr.Source)
	}
	if level := strings.TrimSpace(a.settings.DownloadQuality); level != "" {
		if level == downloadQualityBest {
			return "jymaster"
		}
		return level
	}
	return a.downloadLevel()
}

func (a *app) shouldFallbackDownload(tr music.Track, err error) bool {
	if err == nil || !a.settings.CrossSourceFallback {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return tr.Source != music.NetEase || errors.Is(err, music.ErrUnsupported)
}

func (a *app) preferBestDownload(tr music.Track) bool {
	if !a.settings.CrossSourceFallback {
		return false
	}
	if !a.settings.LXQualityBestMatch && a.settings.DownloadQuality != downloadQualityBest {
		return false
	}
	if tr.Source != music.NetEase {
		return true
	}
	return sourceExtensions(tr.Ref()).Download != nil
}

func (a *app) fetchDownloadFallback(ctx context.Context, tr music.Track, level, dir string, l download.Layout, progress download.Progress) (download.Item, error) {
	m := a.ensureMediaBridge()
	m.rememberTracks([]music.Track{tr})
	src := downloadStreamFunc(func(sCtx context.Context, id, quality string) (*music.Stream, error) {
		return m.resolveStream(sCtx, music.Ref{Source: tr.Source, ID: id}, quality, false)
	})
	f, err := download.FetchAs(ctx, src, tr, level, dir, l, progress)
	if err != nil {
		return download.Item{}, err
	}
	return download.Item{Track: tr, Path: f.Path, Level: f.Level, Size: f.Size, At: time.Now()}, nil
}

func downloadLevelLabel(level string) string {
	switch normalizeQualityTier(level) {
	case "jymaster":
		return "超清母带"
	case "hires":
		return "Hi-Res"
	case "lossless":
		return "无损"
	case "exhigh":
		return "极高"
	case "higher":
		return "较高"
	case "standard":
		return "标准"
	default:
		return ""
	}
}

// downloadLayout is how downloads go in the download folder, as the
// settings say (#83).
func (a *app) downloadLayout() download.Layout {
	return download.Layout{Folder: a.settings.DownloadDirs, Name: a.settings.DownloadName}
}

// chooseFolder asks for a folder, under title; tests replace it.
var chooseFolder = func(parent *mygo.Window, title, start string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            parent,
		Title:             title,
		DefaultPath:       start,
		ButtonLabel:       "选择",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// chooseDownloadFolder asks for the folder downloaded songs are kept in;
// tests replace it.
var chooseDownloadFolder = func(parent *mygo.Window, start string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            parent,
		Title:             "选择下载歌曲文件夹",
		DefaultPath:       start,
		ButtonLabel:       "选择",
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// songKey names a download by its song.
type songKey struct{}

func (songKey) key(tr music.Track) string { return tr.Ref().Key() }

// defaultDownloadFolder is where songs go until the listener names another
// folder: Cloudy Downloads among their music.
func (a *app) defaultDownloadFolder() string {
	dir, err := mygo.App.Path(mygo.PathMusic)
	if err != nil || dir == "" {
		dir = os.Getenv("USERPROFILE")
	}
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "Cloudy Downloads")
}

// downloadFolder is where downloaded songs are kept.
func (a *app) downloadFolder() string {
	if dir := strings.TrimSpace(a.settings.DownloadFolder); dir != "" {
		return dir
	}
	return a.defaultDownloadFolder()
}

// downloadStore is where the index of downloaded songs is kept.
func (a *app) downloadStore() download.Store {
	if a.dl.index == "" {
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			a.dl.index = filepath.Join(dir, "downloads.json")
		}
	}
	return download.Store{Path: a.dl.index}
}

// ensureDownloadFolder makes the folder downloaded songs are kept in, and
// returns it.
func (a *app) ensureDownloadFolder() (string, error) {
	dir := a.downloadFolder()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dir, err
	}
	return dir, nil
}

// setDownloadFolder changes where downloaded songs go. An empty path goes
// back to Cloudy Downloads among the listener's music.
func (a *app) setDownloadFolder(dir string) {
	dir = strings.Trim(strings.TrimSpace(dir), `"`)
	if dir != "" {
		if !filepath.IsAbs(dir) {
			if abs, err := filepath.Abs(dir); err == nil {
				dir = abs
			}
		}
		dir = filepath.Clean(dir)
		if folderRoot(dir) {
			a.toast = "不能把整块磁盘当作下载文件夹"
			a.dl.pathDraft = a.downloadFolder()
			a.redraw()
			return
		}
	}
	next := a.settings
	next.DownloadFolder = dir
	if err := next.save(); err != nil {
		a.toast = "无法写入设置，下载位置未更改"
		a.dl.pathDraft = a.downloadFolder()
		a.redraw()
		return
	}
	a.settings.DownloadFolder = dir
	a.dl.pathDraft = a.downloadFolder()
	a.dl.loaded, a.dl.items, a.dl.err = false, nil, ""
	a.dl.rev++
	a.loadDownloads(true)
	a.redraw()
}

// loadDownloads reads what was saved, and, when asked, reads the folder too
// for files put there by hand. A missing or broken index is rebuilt from the
// folder rather than taking the songs away.
func (a *app) loadDownloads(scan bool) {
	if a.dl.loaded && !scan {
		return
	}
	dir, err := a.ensureDownloadFolder()
	if err != nil {
		a.dl.loaded, a.dl.err = true, "无法打开下载文件夹"
		return
	}
	if a.dl.artDir == "" {
		if cache, e := mygo.App.Path(mygo.PathCache); e == nil {
			a.dl.artDir = filepath.Join(cache, "download-covers")
		}
	}
	a.dl.err = ""
	store := a.downloadStore()
	_, statErr := os.Stat(store.Path)
	missing := os.IsNotExist(statErr)
	items, err := store.Load()
	broken := err != nil && !os.IsNotExist(err)
	if broken {
		items = nil
	}
	if scan || broken || missing {
		a.scanDownloadsLater(dir, items)
		return
	}
	items = existingDownloads(items)
	sortDownloads(items)
	a.dl.items = items
	a.noteDownloads()
	a.dl.loaded = true
	a.fixDownloads()
}

// scanDownloadsLater reads the folder away from the window, which shows
// what the index knew meanwhile, and how far the reading has come: a
// folder of thousands of songs, NetEase's own, takes a minute.
func (a *app) scanDownloadsLater(dir string, indexed []download.Item) {
	a.dl.scanGen++
	gen := a.dl.scanGen
	known := existingDownloads(slices.Clone(indexed))
	sortDownloads(known)
	a.dl.items, a.dl.loaded = known, true
	a.noteDownloads()
	count := &scanCount{}
	a.dl.scanned = count
	artDir := a.dl.artDir
	run := func() ([]download.Item, error) {
		return scanDownloadFolder(dir, indexed, artDir, func(n, all int) {
			count.all.Store(int64(all))
			count.done.Store(int64(n))
		})
	}
	finish := func(items []download.Item, err error) {
		if gen != a.dl.scanGen {
			return // another folder, or another scan, since
		}
		a.dl.scanning = 0
		if err != nil {
			a.dl.err = "无法读取下载文件夹"
		}
		// What finished downloading while the folder was read stays.
		have := make(map[string]bool, len(items))
		for _, it := range items {
			have[downloadPathKey(it.Path)] = true
		}
		for _, it := range a.dl.items {
			if !have[downloadPathKey(it.Path)] && pathWithin(dir, it.Path) {
				items = append(items, it)
			}
		}
		sortDownloads(items)
		a.dl.items = items
		a.noteDownloads()
		a.fixDownloads()
		if err := a.saveDownloads(); err != nil {
			a.dl.err = "无法保存下载记录"
		}
	}
	a.dl.scanning = gen
	if a.win == nil {
		// No window to come back to (tests): at once.
		finish(run())
		return
	}
	go func() {
		items, err := run()
		a.post(func() { finish(items, err) })
	}()
}

// scanningDownloads reports whether the folder is being read, and how many
// of how many songs are.
func (a *app) scanningDownloads() (bool, int, int) {
	if a.dl.scanning == 0 || a.dl.scanning != a.dl.scanGen || a.dl.scanned == nil {
		return false, 0, 0
	}
	return true, int(a.dl.scanned.done.Load()), int(a.dl.scanned.all.Load())
}

// scanDownloadFolder reads the songs in dir, taking the details of those the
// index knows and reading the rest from their tags or names, one file at a
// time, its cover kept in artDir. It runs away from the window: it touches
// nothing of the app's. progress hears how many of how many it has read.
func scanDownloadFolder(dir string, indexed []download.Item, artDir string, progress func(done, all int)) ([]download.Item, error) {
	byPath := make(map[string]download.Item, len(indexed))
	for _, it := range indexed {
		byPath[downloadPathKey(it.Path)] = it
	}
	paths, err := local.Paths(dir)
	if err != nil {
		return existingDownloads(slices.Clone(indexed)), err
	}
	out := make([]download.Item, 0, len(paths)+len(indexed))
	seen := make(map[string]bool, len(paths))
	for n, path := range paths {
		if progress != nil && n%16 == 0 {
			progress(n, len(paths))
		}
		key := downloadPathKey(path)
		it, ok := byPath[key]
		info, statErr := os.Stat(path)
		// Another app wrote its tags since it was read: read again (#347).
		changed := ok && statErr == nil && !it.ModTime.IsZero() && !it.ModTime.Equal(info.ModTime())
		if ok && !changed && downloadComplete(it.Track) && (it.Numbered || it.Tagged) && (it.Tagged || it.Matched || it.Keyed) && it.Grouped {
			// The index says all there is: the file need not be read.
			seen[key] = true
			it.Path = path
		} else {
			s, err := local.Read(path)
			if err != nil {
				continue
			}
			seen[key] = true
			switch {
			case !ok || changed && it.Level == "":
				// A file of the listener's, or one whose tags they changed:
				// what its tags say now. Found on NetEase before, it is
				// found again, by them (fixDownloads).
				was := it
				it = download.Item{Track: downloadFileTrack(*s, artDir), Path: path, Numbered: true, Keyed: true, Grouped: true}
				it.Size, it.At = was.Size, was.At
				// Downloaded by Cloudy, it says which song it is.
				it.Tagged = it.Track.Source != music.Local
			default:
				it.Path = path
				it.Track = downloadDetails(it.Track, *s)
				if it.Track.Source == music.Local {
					// NetEase's own app says which song it is.
					it.Track = legacy.Tagged(it.Track, s.Ref)
				}
				it.Numbered, it.Keyed, it.Grouped = true, true, true
			}
			if statErr == nil {
				it.ModTime = info.ModTime()
			}
		}
		if statErr == nil {
			if it.Size == 0 {
				it.Size = info.Size()
			}
			if it.At.IsZero() {
				it.At = info.ModTime()
			}
		}
		out = append(out, it)
	}
	if progress != nil {
		progress(len(paths), len(paths))
	}
	// A file the scanner could not read still belongs to the listener if
	// the index knows it: keep it listed, so playback can report the fault.
	for _, it := range indexed {
		key := downloadPathKey(it.Path)
		if seen[key] {
			continue
		}
		if _, err := os.Stat(it.Path); err == nil && pathWithin(dir, it.Path) {
			out = append(out, it)
		}
	}
	return out, nil
}

// downloadComplete reports whether an index entry has all downloadDetails
// would fill from the file.
func downloadComplete(tr music.Track) bool {
	return tr.Name != "" && len(tr.Artists) > 0 && tr.Album.Name != "" && tr.Duration > 0
}

// downloadDetails fills what an index entry left empty from the file's tags.
func downloadDetails(tr music.Track, s local.Song) music.Track {
	if tr.Name == "" {
		tr.Name = s.Title
	}
	if len(tr.Artists) == 0 {
		artist := strings.TrimSpace(s.Artist)
		if artist == "" {
			artist = "未知歌手"
		}
		tr.Artists = []music.Artist{{Name: artist}}
	}
	if tr.Album.Name == "" {
		tr.Album.Name = s.Album
	}
	if tr.Album.TagArtist == "" {
		tr.Album.TagArtist = s.AlbumArtist
	}
	if tr.Duration <= 0 {
		tr.Duration = s.Duration.Milliseconds()
	}
	numberTrack(&tr, s)
	return tr
}

// numberTrack gives tr the track and disc numbers of its file's tags,
// where it has none of its own.
func numberTrack(tr *music.Track, s local.Song) {
	if tr.No == 0 {
		tr.No = s.Track
	}
	if tr.Disc == 0 {
		tr.Disc = s.Disc
	}
}

// existingDownloads keeps those of items whose file is still there.
func existingDownloads(items []download.Item) []download.Item {
	out := items[:0]
	for _, it := range items {
		if _, err := os.Stat(it.Path); err == nil {
			out = append(out, it)
		}
	}
	return out
}

func sortDownloads(items []download.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].At.Equal(items[j].At) {
			return items[i].Path < items[j].Path
		}
		return items[i].At.After(items[j].At)
	})
}

// downloadPathKey compares paths as the system does: Windows ignores case,
// the others do not.
func downloadPathKey(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// pathWithin reports whether path is in dir or one of its folders.
func pathWithin(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// saveDownloads keeps the index, and says whether it could.
func (a *app) saveDownloads() error {
	return a.downloadStore().Save(a.dl.items)
}

// downloadTracks are the downloaded songs as the player queues them: each
// one plays from its file, whatever NetEase would say of the song now.
func (a *app) downloadTracks() []music.Track {
	// Made again only when the downloads changed: a fresh slice each frame
	// also kept the search and the sort of the page from being cached.
	if a.dl.tracks != nil && a.dl.tracksRev == a.dl.rev && len(a.dl.tracks) == len(a.dl.items) {
		return a.dl.tracks
	}
	a.dl.tracks, a.dl.tracksRev = fileTracks(a.dl.items), a.dl.rev
	return a.dl.tracks
}

// Files play from disk even if the online copy requires a subscription.
func fileTracks(items []download.Item) []music.Track {
	tracks := make([]music.Track, len(items))
	for i, it := range items {
		tracks[i] = legacy.FromFile(it.Track, it.Path)
	}
	return tracks
}

// downloadBytes is how much the downloaded songs take.
func (a *app) downloadBytes() int64 {
	var total int64
	for _, it := range a.dl.items {
		if it.Size > 0 {
			total += it.Size
			continue
		}
		if info, err := os.Stat(it.Path); err == nil {
			total += info.Size()
		}
	}
	return total
}

// noteDownloads tells the player where the downloaded songs are, after
// a.dl.items changed: a song downloaded plays from its file wherever it is
// started from.
func (a *app) noteDownloads() {
	a.dl.rev++
	a.applyOwnCovers(a.dl.items)
	a.dl.files.Store(downloadFiles(a.dl.items))
	a.noteLocalFiles()
}

// noteDownloadsAtStart reads the index of downloads off the window, for the
// player to know them before the downloads page is first opened. What the
// page reads, if it comes first, stays.
func (a *app) noteDownloadsAtStart() {
	store := a.downloadStore()
	go func() {
		items, err := store.Load()
		if err != nil {
			return
		}
		a.dl.files.CompareAndSwap(nil, downloadFiles(items))
	}()
}

// downloadFiles is the file of each song of a source in items, by the
// song, the first of each.
func downloadFiles(items []download.Item) map[music.Ref]string {
	files := make(map[music.Ref]string, len(items))
	for _, it := range items {
		if ref := it.Track.Ref(); it.Track.Source != music.Local && files[ref] == "" {
			files[ref] = it.Path
		}
	}
	return files
}

// downloadedFile is where the song ref was downloaded to, or "". It is
// safe on any goroutine.
func (a *app) downloadedFile(ref music.Ref) string {
	if files, ok := a.dl.files.Load().(map[music.Ref]string); ok {
		return files[ref]
	}
	return ""
}

// downloaded reports whether the song is already saved.
func (a *app) downloaded(ref music.Ref) bool {
	for _, it := range a.dl.items {
		if it.Track.Ref() == ref {
			if _, err := os.Stat(it.Path); err == nil {
				return true
			}
		}
	}
	return false
}

func (a *app) fetchDownloadPinned(ctx context.Context, tr music.Track, opt sourceQualityOption, dir string, l download.Layout, progress download.Progress) (download.Item, error) {
	src, err := sources.Of(music.Ref{Source: opt.SourceID})
	if (err != nil || src == nil || !src.Can("stream")) && opt.SourceID == "qq" && nativeQQRef != nil {
		if nat := nativeQQRef(); nat != nil {
			src, err = nat, nil
		}
	}
	if err != nil || src == nil || !src.Can("stream") {
		return download.Item{}, music.ErrNoSource
	}
	trackID := cleanPeerTrackID(opt.SourceID, opt.TrackID)
	if trackID == "" {
		trackID = cleanPeerTrackID(tr.Source, tr.ID)
	}
	reqQ := opt.RawLevel
	if reqQ == "" {
		reqQ = opt.Level
	}
	dlSrc := downloadStreamFunc(func(sCtx context.Context, _ string, quality string) (*music.Stream, error) {
		q := reqQ
		if q == "" {
			q = quality
		}
		return src.Stream(sCtx, trackID, q)
	})
	f, err := download.FetchAs(ctx, dlSrc, tr, reqQ, dir, l, progress)
	if err != nil {
		return download.Item{}, err
	}
	return download.Item{Track: tr, Path: f.Path, Level: f.Level, Size: f.Size, At: time.Now()}, nil
}

// startDownloadWithOption queues tr to download from the exact source & quality
// picked by the listener from the download menu.
func (a *app) startDownloadWithOption(tr music.Track, opt sourceQualityOption) {
	if tr.LocalPath != "" || tr.IsEpisode() || tr.Source == music.Local {
		return
	}
	opt.TrackID = cleanPeerTrackID(opt.SourceID, opt.TrackID)
	a.enqueueDownload(tr, &opt)
}

// startDownload adds a song to what is downloaded, or says why it cannot.
func (a *app) startDownload(tr music.Track) {
	a.enqueueDownload(tr, nil)
}

func (a *app) enqueueDownload(tr music.Track, opt *sourceQualityOption) {
	if tr.LocalPath != "" || tr.IsEpisode() || tr.Source == music.Local {
		return
	}
	if tr.Unavailable {
		a.toast = "这首歌暂时没有下载权限"
		a.redraw()
		return
	}
	if index := a.downloadStore().Path; !legacy.Storable(tr) && store.Path(index) == index {
		// The index is still in the old format, which can't hold the song:
		// with it in, none of the downloads would be saved.
		a.toast = "下载记录还是旧格式，暂时只能下载网易云的歌"
		a.redraw()
		return
	}
	a.loadDownloads(false)
	if a.downloaded(tr.Ref()) {
		a.toast = "这首歌已经下载过了"
		a.redraw()
		return
	}
	q := &a.dl.queue
	if cur, ok := q.current(); ok && cur.Ref() == tr.Ref() {
		a.toast = "这首歌正在下载"
		a.redraw()
		return
	}
	if !q.add(tr) {
		a.toast = "这首歌已经在下载队列里"
		a.redraw()
		return
	}
	if opt != nil {
		if a.dl.pinned == nil {
			a.dl.pinned = make(map[music.Ref]sourceQualityOption)
		}
		a.dl.pinned[tr.Ref()] = *opt
	} else {
		delete(a.dl.pinned, tr.Ref())
	}
	a.toast = "已加入下载：" + tr.Name
	a.pumpDownload()
	a.saveDownloadQueue()
	a.redraw()
}

// pumpDownload starts the next song queued, unless one is downloading.
func (a *app) pumpDownload() {
	q := &a.dl.queue
	if q.running != nil || len(q.waiting) == 0 {
		return
	}
	dir, err := a.ensureDownloadFolder()
	if err != nil {
		// A drive not plugged in, as one may be: every song waits among
		// those that failed, to be tried again.
		a.toast = "无法创建下载文件夹"
		for _, tr := range q.waiting {
			q.fail(tr, "无法创建下载文件夹")
		}
		q.waiting = nil
		return
	}
	tr, _ := q.next()
	pinOpt, hasPin := a.dl.pinned[tr.Ref()]
	level, layout := a.downloadLevelFor(tr), a.downloadLayout()
	if hasPin && pinOpt.Level != "" {
		level = pinOpt.Level
	}
	q.run(tr, a.post, a.postQuiet(a.downloadProgressShown), func(ctx context.Context, progress func(done, size int64)) func() {
		var item download.Item
		var err error
		bestFirst := !hasPin && a.preferBestDownload(tr)
		usedFallback := false
		switch {
		case hasPin:
			item, err = a.fetchDownloadPinned(ctx, tr, pinOpt, dir, layout, progress)
		case bestFirst:
			usedFallback = true
			item, err = a.fetchDownloadFallback(ctx, tr, level, dir, layout, progress)
			if err != nil && !errors.Is(err, context.Canceled) {
				if pItem, pErr := fetchDownload(ctx, tr, level, dir, layout, progress); pErr == nil {
					item, err = pItem, nil
					usedFallback = false
				}
			}
		default:
			item, err = fetchDownload(ctx, tr, level, dir, layout, progress)
			if err != nil && a.shouldFallbackDownload(tr, err) {
				usedFallback = true
				if fbItem, fbErr := a.fetchDownloadFallback(ctx, tr, level, dir, layout, progress); fbErr == nil {
					item, err = fbItem, nil
				} else {
					err = fbErr
				}
			}
		}
		if hasPin {
			diag.Note("download: track=%q src=%s pin=%s:%s want=%s got=%s size=%d err=%v", tr.Name, tr.Source, pinOpt.SourceID, pinOpt.Level, level, item.Level, item.Size, err)
		} else {
			diag.Note("download: track=%q src=%s want=%s got=%s size=%d bestFirst=%v fallback=%v err=%v", tr.Name, tr.Source, level, item.Level, item.Size, bestFirst, usedFallback, err)
		}
		if err == nil {
			item.Tagged = tagDownload(item)
		}
		return func() { a.finishDownload(item, err) }
	})
}

// downloadProgressShown reports whether how far the song downloading has
// come is on screen: on the downloads page, or in the queue's window.
func (a *app) downloadProgressShown() bool {
	return a.dl.view.open || a.route.page == pageDownloads && !a.nowPlaying
}

// finishDownload lists what arrived, or says why it did not, and starts the
// next one queued.
func (a *app) finishDownload(item download.Item, err error) {
	tr := a.dl.queue.finish()
	switch {
	case err == nil && !pathWithin(a.downloadFolder(), item.Path):
		// The folder was changed meanwhile: the song is in the one before,
		// which the list is not of any more.
		a.toast = "已下载到之前的文件夹：" + item.Track.Name
	case err == nil:
		// It takes the place of the record of its file, and of one of the
		// same song whose file was deleted by hand (#86 downloads it again):
		// else the song is listed twice.
		keep := make([]download.Item, 0, len(a.dl.items)+1)
		keep = append(keep, item)
		for _, it := range a.dl.items {
			if downloadPathKey(it.Path) == downloadPathKey(item.Path) {
				continue
			}
			if item.Track.Source != music.Local && it.Track.Ref() == item.Track.Ref() {
				if _, err := os.Stat(it.Path); err != nil {
					continue
				}
			}
			keep = append(keep, it)
		}
		a.dl.items = keep
		a.noteDownloads()
		sortDownloads(a.dl.items)
		a.dl.loaded = true
		if saveErr := a.saveDownloads(); saveErr != nil {
			a.toast = "已下载：" + item.Track.Name + "，但下载记录没有保存"
		} else if lbl := downloadLevelLabel(item.Level); lbl != "" {
			a.toast = fmt.Sprintf("已下载：%s（%s）", item.Track.Name, lbl)
		} else {
			a.toast = "已下载：" + item.Track.Name
		}
	case errors.Is(err, context.Canceled):
		a.toast = "已取消下载"
	case errors.Is(err, music.ErrNoCopyright):
		a.toast = "这首歌暂无版权，不能下载"
		a.dl.queue.fail(tr, "暂无版权")
	case errors.Is(err, music.ErrUnavailable):
		a.toast = "这首歌暂时不能下载"
		a.dl.queue.fail(tr, "没有下载权限")
	default:
		a.toast = "下载失败：" + err.Error()
		a.dl.queue.fail(tr, err.Error())
	}
	a.pumpDownload()
	a.saveDownloadQueue()
	a.redraw()
}

// cancelDownload stops the song being saved and goes on with the queue.
func (a *app) cancelDownload() {
	if !a.dl.queue.stop() {
		return
	}
	a.toast = "已取消下载"
	a.pumpDownload()
	a.saveDownloadQueue()
	a.redraw()
}

// pickDownloadFolder asks for another folder, and reads it once chosen.
func (a *app) pickDownloadFolder() {
	start := a.downloadFolder()
	go func() {
		dir, err := chooseDownloadFolder(a.win, start)
		if err != nil || dir == "" {
			return
		}
		a.post(func() { a.setDownloadFolder(dir) })
	}()
}

func (a *app) openDownloadFolder() {
	dir, err := a.ensureDownloadFolder()
	if err == nil {
		err = mygo.Shell.OpenPath(dir)
	}
	if err != nil {
		a.toast = "无法打开下载文件夹"
	}
}

// folderRoot reports whether dir is a whole volume: reading or filling one
// of those is never what the listener meant.
func folderRoot(dir string) bool {
	if vol := filepath.VolumeName(dir); vol != "" {
		return filepath.Clean(dir) == filepath.Clean(vol+string(filepath.Separator))
	}
	return filepath.Clean(dir) == string(filepath.Separator)
}

// downloadFileTrack is the song a file is, its cover kept in artDir.
func downloadFileTrack(s local.Song, artDir string) music.Track {
	tr := music.Track{
		ID:        strconv.FormatInt(downloadFileID(s.Path), 10),
		Source:    music.Local,
		Name:      s.Title,
		Duration:  s.Duration.Milliseconds(),
		LocalPath: s.Path,
	}
	if tr.Name == "" {
		tr.Name = strings.TrimSuffix(filepath.Base(s.Path), filepath.Ext(s.Path))
	}
	artist := strings.TrimSpace(s.Artist)
	if artist == "" {
		artist = "未知歌手"
	}
	tr.Artists = []music.Artist{{Name: artist}}
	tr.Album.Name = strings.TrimSpace(s.Album)
	if tr.Album.Name == "" {
		tr.Album.Name = "未知专辑"
	}
	tr.Album.TagArtist = s.AlbumArtist
	if cover := downloadCover(s, artDir); cover != "" {
		tr.Album.ImageURL = cover
	}
	numberTrack(&tr, s)
	// Downloaded by Cloudy: the NetEase song, with its lyrics and menu. One
	// of another source is a file of the listener's until the app has
	// sources.
	return legacy.Tagged(tr, s.Ref)
}

// downloadFileID names a file apart from NetEase's songs: a hash of its
// path, below zero, the same each time the folder is read.
func downloadFileID(path string) int64 { return local.FileID(path) }

// downloadCover keeps s's embedded cover in dir, or the cache's folder for
// them when dir is empty, and returns its path.
func downloadCover(s local.Song, dir string) string {
	if len(s.Picture) == 0 {
		return ""
	}
	if dir == "" {
		cache, err := mygo.App.Path(mygo.PathCache)
		if err != nil {
			return ""
		}
		dir = filepath.Join(cache, "download-covers")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	h := fnv.New64a()
	h.Write(s.Picture)
	h.Write([]byte(s.PictureMIME))
	ext := ".jpg"
	switch {
	case strings.Contains(strings.ToLower(s.PictureMIME), "png"):
		ext = ".png"
	case strings.Contains(strings.ToLower(s.PictureMIME), "webp"):
		ext = ".webp"
	}
	path := filepath.Join(dir, fmt.Sprintf("%x%s", h.Sum64(), ext))
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := os.WriteFile(path, s.Picture, 0o600); err != nil {
		return ""
	}
	return path
}

// downloadedSongActions lists what can be done with a song whose file is
// here: its title or path copied, and its file shown in the file manager.
// songActions puts 下一首播放 before them.
func (a *app) downloadedSongActions(tr *music.Track) [][]menuAction {
	song := *tr
	groups := [][]menuAction{
		{
			{label: "复制歌名", icon: iconCopy, do: func() { copyText(tr.Name) }},
			{label: "复制文件路径", icon: iconCopy, do: func() { copyText(tr.LocalPath) }},
		},
		{{label: "在文件夹中显示", icon: iconFolder, do: func() { mygo.Shell.ShowItemInFolder(tr.LocalPath) }}},
	}
	groups = append(groups, append([]menuAction{{label: "下载歌词", icon: iconLyrics, do: func() { a.openLyricDownload(song) }}}, a.ownLyricsActions(song)...))
	if tr.LocalPath != "" {
		groups = append(groups, a.ownCoverActions(ownSongKey(tr.LocalPath), tr.LocalPath))
	}
	// Only what Cloudy downloaded: the listener's own music stays theirs.
	if a.inDownloads(tr.LocalPath) {
		groups = append(groups, []menuAction{{label: "从本地删除", icon: iconTrash, danger: true, do: func() { a.confirmDeleteDownload(*tr) }}})
	}
	return groups
}
