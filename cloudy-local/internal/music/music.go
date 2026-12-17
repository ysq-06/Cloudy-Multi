// Package music 是三个源共用的中性模型。
//
// 界面与播放器只认这里的类型，不认识网易云、QQ 音乐或酷狗的字段。
// 换源、加源都不应该动 internal/app 里的任何视图代码。
package music

import (
	"context"
	"errors"
	"time"
)

// Quality 是请求的音质档位，具体能拿到什么由各源自己的权限决定。
type Quality int

const (
	QualityStandard Quality = iota // 128k 上下
	QualityHigh                    // 320k
	QualityLossless                // FLAC，源支持且账号有权限才有
	QualityHiRes                   // Hi-Res / 超清母带（>= 24bit）
)

func (q Quality) String() string {
	switch q {
	case QualityHigh:
		return "320k"
	case QualityLossless:
		return "无损"
	case QualityHiRes:
		return "Hi-Res"
	default:
		return "标准"
	}
}

// Source 是一个源的名字，如 "netease"、"qq"、"kugou"。
type Source string

// Track 是一首歌。ID 只在所属源内唯一。
type Track struct {
	Source   Source
	ID       string
	Name     string
	Artists  []string
	Album    string
	Duration time.Duration
	Cover    string // 封面地址，可能为空
	// Extra 留给源的私有字段（hash、media_mid、album_id 等），
	// 上层不解释它，只原样传回同一个源。
	Extra map[string]string
}

// Playlist 是歌单、专辑或任何"一组歌"。
type Playlist struct {
	Source Source
	ID     string
	Name   string
	Cover  string
	Count  int
	Owner  string
	// Update 是更新频率说明（如"每日更新"），榜单才有。
	Update string
	// Preview 是榜单卡片上展示的前几首，没有就是空。
	Preview []PreviewLine
}

// PreviewLine 是榜单卡片上的一行：歌名与歌手。
type PreviewLine struct {
	Name   string
	Artist string
}

// Stream 是一个可播放的地址。
type Stream struct {
	URL     string
	Format  string // mp3 / flac / m4a
	Quality Quality
	Bitrate int
	Size    int64
	// Expires 为零值时表示不适用。
	Expires time.Time
	// IsPreview 标记该音频流仅为试听片段（不可长期缓存，跨源可用时应继续优选完整版）。
	IsPreview bool
	// Headers 为播放/下载请求附带的自定义 HTTP 请求头（如 B 站音频 CDN 所需的 Referer）。
	Headers map[string]string
}

// Lyrics 是歌词，按行给出，逐字信息放在 Words 里。
type Lyrics struct {
	Lines []LyricLine
}

type LyricLine struct {
	At    time.Duration
	Text  string
	Trans string // 翻译，可能为空
	Roma  string // 音译 / 罗马音，可能为空
	// Words 是行内的逐字时间，没有就是整行。
	Words []LyricWord
}

type LyricWord struct {
	At       time.Duration
	Duration time.Duration
	Text     string
}

// Kind 是搜索的类型。
type Kind int

const (
	KindSong Kind = iota
	KindAlbum
	KindArtist
	KindPlaylist
)

var (
	// ErrNotSupported 表示这个源不支持这个操作。
	// 这些文本会直接显示在界面上（播放器把错误原样画在标题下方），
	// 所以不要带包名前缀。
	ErrNotSupported = errors.New("这个源暂不支持该操作")
	// ErrNeedLogin 表示要先登录。
	ErrNeedLogin = errors.New("这个源需要先登录")
	// ErrNoPermission 表示登录了但账号没有这个音质或这首曲子的权限。
	ErrNoPermission = errors.New("账号没有这首歌的权限")
)

// Provider 是一个音乐源。所有方法都应尊重 ctx 的取消。
type Provider interface {
	// Name 是源的短名，用于日志与设置。
	Name() Source

	// Search 搜索歌曲、专辑、歌手或歌单。
	Search(ctx context.Context, query string, kind Kind, limit int) ([]Track, error)

	// Stream 取一首歌的播放地址。拿不到时返回 ErrNeedLogin 或 ErrNoPermission。
	Stream(ctx context.Context, t Track, q Quality) (*Stream, error)

	// Lyrics 取歌词，没有歌词时返回空结构而不是错误。
	Lyrics(ctx context.Context, t Track) (*Lyrics, error)

	// Playlists 取当前用户的歌单；未登录返回 ErrNeedLogin。
	Playlists(ctx context.Context) ([]Playlist, error)

	// PlaylistTracks 取一个歌单里的歌。
	PlaylistTracks(ctx context.Context, p Playlist) ([]Track, error)
}

// SearchPageResult carries paginated search results returned by PagedSearchProvider.
type SearchPageResult struct {
	Items   []Track
	Total   int
	HasMore bool
}

// PagedSearchProvider is an optional interface for sources supporting offset-based
// paginated search with total/hasMore metadata.
type PagedSearchProvider interface {
	SearchPaged(ctx context.Context, query string, kind Kind, limit, offset int) (SearchPageResult, error)
}

// PlaylistSource 是可选能力：能描述一个歌单并一次给出其中曲目。
// 不实现它的源，PlaylistTracks 仍然可用，但拿不到歌单信息。
type PlaylistSource interface {
	Playlist(ctx context.Context, id string, limit int) (*Playlist, []Track, error)
}

// ChartSource 是可选能力：源有公开榜单。
type ChartSource interface {
	Charts(ctx context.Context) ([]Playlist, error)
}

// Auth 是可选能力：有的源要扫码，有的要在 WebView 里登录。
type Auth interface {
	// LoggedIn 报告当前是否已经登录。
	LoggedIn() bool
	// LoginURL 返回需要打开的登录页；不需要网页登录时返回空。
	LoginURL() string
	// SetCookies 由 WebView 或扫码流程在登录完成后调用。
	SetCookies(raw string) error
	// Logout 清掉登录态。
	Logout() error
}
