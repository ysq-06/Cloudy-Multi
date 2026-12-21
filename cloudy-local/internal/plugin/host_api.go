package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"netease-music-mygo/internal/legacymusic"
)

type HostTrack struct {
	ID            int64             `json:"id"`
	IDStr         string            `json:"idStr,omitempty"`
	Source        string            `json:"source"`
	SourceTrackID string            `json:"sourceTrackId"`
	Name          string            `json:"name"`
	Artists       []string          `json:"artists"`
	Album         string            `json:"album"`
	Cover         string            `json:"cover"`
	DurationMs    int64             `json:"durationMs"`
	Extra         map[string]string `json:"extra"`
}

type HostPlaylist struct {
	ID         int64  `json:"id"`
	IDStr      string `json:"idStr,omitempty"`
	Source     string `json:"source"`
	SourceID   string `json:"sourceId"`
	Name       string `json:"name"`
	Cover      string `json:"cover"`
	TrackCount int    `json:"trackCount"`
	Owner      string `json:"owner"`
	Local      bool   `json:"local"`
}

type HostSourceInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"` // builtin, lx, or plugin
	Active bool   `json:"active"`
}

type HostLyricLine struct {
	AtMs  int64  `json:"atMs"`
	Text  string `json:"text"`
	Trans string `json:"trans"`
	Roma  string `json:"roma"`
}

type HostRoute struct {
	Page  string `json:"page"`
	ID    int64  `json:"id"`
	IDStr string `json:"idStr,omitempty"`
	Query string `json:"query"`
	Kind  string `json:"kind"`
}

type HostSettingsSnapshot struct {
	Appearance          string `json:"appearance"`
	Dark                bool   `json:"dark"`
	Quality             string `json:"quality"`
	QQQuality           string `json:"qqQuality"`
	SearchSource        string `json:"searchSource"`
	HomeDailyMode       string `json:"homeDailyMode"`
	CrossSourceFallback bool   `json:"crossSourceFallback"`
	LyricFurigana       bool   `json:"lyricFurigana"`
}

type HostAppInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	APIVersion string `json:"apiVersion"`
	Platform   string `json:"platform"`
	Arch       string `json:"arch"`
	Locale     string `json:"locale"`
}

// HostBridge adapters are optional. Implementations must be safe to call from
// plugin workers and marshal UI work to the main thread themselves.
type HostBridge struct {
	PlayerControl *HostPlayerControl
	Library       *HostLibrary
	Catalog       *HostCatalog
	UI            *HostUI
	Settings      *HostSettings
	AppInfo       *HostAppInfo
	Backdrop      *HostBackdrop
	MediaFS       *HostMediaFS
}

type HostPlayerControl struct {
	Play          func() error
	Pause         func() error
	TogglePlay    func() error
	Next          func() error
	Prev          func() error
	Seek          func(int64) error
	SetVolume     func(float64) error
	SetShuffle    func(bool) error
	CycleRepeat   func() error
	JumpTo        func(int) error
	PlayTracks    func([]HostTrack, int) error
	AddToQueue    func([]HostTrack) (int, error)
	Queue         func() ([]HostTrack, int)
	Volume        func() float64
	PlayMode      func() string
	CurrentLyrics func() []HostLyricLine
}

type HostLibrary struct {
	Playlists                     func() []HostPlaylist
	LocalPlaylists                func() []HostPlaylist
	LocalPlaylistTracks           func(int64) []HostTrack
	RecentTracks                  func(int) []HostTrack
	IsLiked                       func(int64) bool
	CreateLocalPlaylist           func(string) (HostPlaylist, error)
	AddTracksToLocalPlaylist      func(int64, []HostTrack) (int, error)
	RemoveTracksFromLocalPlaylist func(int64, []int64) (int, error)
	DeleteLocalPlaylist           func(int64) error
}

type HostCatalog struct {
	Sources      func() []HostSourceInfo
	Search       func(ctx context.Context, query, source, kind string, limit, offset int) ([]HostTrack, int, error)
	ResolveTrack func(int64) (HostTrack, bool)
}

type HostUI struct {
	Toast         func(string)
	GetRoute      func() HostRoute
	Navigate      func(HostRoute) error
	SetNowPlaying func(bool) error
}

type HostSettings struct{ Snapshot func() HostSettingsSnapshot }

func optionalHost[T any](adapter *T) T {
	if adapter != nil {
		return *adapter
	}
	var empty T
	return empty
}

// Copy through JSON so JS sees camelCase fields and cannot mutate host state.
// UseNumber preserves 64-bit integer IDs (e.g. negative synthetic multi-source IDs)
// that would otherwise lose low bits if decoded as float64.
func hostValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		panic(err)
	}
	return normalizeJSONNumbers(out)
}

func normalizeJSONNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if !strings.ContainsAny(string(x), ".eE") {
			if n, err := x.Int64(); err == nil {
				return n
			}
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return string(x)
	case []any:
		for i, item := range x {
			x[i] = normalizeJSONNumbers(item)
		}
		return x
	case map[string]any:
		for k, item := range x {
			x[k] = normalizeJSONNumbers(item)
		}
		return x
	default:
		return v
	}
}

func hostID(vm *goja.Runtime, v goja.Value) int64 {
	if s, ok := v.Export().(string); ok {
		if id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return id
		}
		panic(vm.NewTypeError("invalid id string %q", s))
	}
	return v.ToInteger()
}

func hostIDs(vm *goja.Runtime, v goja.Value) []int64 {
	raw, err := json.Marshal(v.Export())
	if err != nil || string(raw) == "null" {
		panic(vm.NewTypeError("invalid argument, expected id array"))
	}
	var items []any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&items); err != nil {
		panic(vm.NewTypeError("invalid argument, expected id array"))
	}
	out := make([]int64, 0, len(items))
	for _, it := range items {
		switch x := it.(type) {
		case string:
			id, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
			if err != nil {
				panic(vm.NewTypeError("invalid id string %q", x))
			}
			out = append(out, id)
		case json.Number:
			id, err := x.Int64()
			if err != nil {
				panic(vm.NewTypeError("invalid id number %q", string(x)))
			}
			out = append(out, id)
		default:
			panic(vm.NewTypeError("invalid id element %T", it))
		}
	}
	return out
}

func normalizeHostTracks(tracks []HostTrack) []HostTrack {
	for i := range tracks {
		if tracks[i].IDStr != "" {
			if id, err := strconv.ParseInt(strings.TrimSpace(tracks[i].IDStr), 10, 64); err == nil {
				tracks[i].ID = id
			}
		} else if tracks[i].ID != 0 {
			tracks[i].IDStr = strconv.FormatInt(tracks[i].ID, 10)
		}
	}
	return tracks
}

func hostList[T any](items []T) any {
	if items == nil {
		return []any{}
	}
	return hostValue(items)
}

func hostArg[T any](vm *goja.Runtime, v goja.Value) T {
	var arg T
	raw, err := json.Marshal(v.Export())
	if err != nil || string(raw) == "null" || json.Unmarshal(raw, &arg) != nil {
		panic(vm.NewTypeError("invalid argument, expected %T", arg))
	}
	return arg
}

func hostError(vm *goja.Runtime, err error) *goja.Object {
	e := vm.NewTypeError("%s", err.Error())
	if errors.Is(err, music.ErrNotSupported) {
		_ = e.Set("code", "NOT_SUPPORTED")
	}
	return e
}

// Check permissions before inspecting arguments or exposing adapter availability.
func (r *Runtime) hostBinder(vm *goja.Runtime, obj *goja.Object, permission string) func(string, bool, func(goja.FunctionCall) (any, error)) {
	return func(name string, supported bool, fn func(goja.FunctionCall) (any, error)) {
		_ = obj.Set(name, func(call goja.FunctionCall) goja.Value {
			if !r.opts.Manifest.HasPermission(permission) {
				panic(vm.NewTypeError("%s: %s", ErrPermissionDenied, permission))
			}
			if !supported {
				panic(hostError(vm, music.ErrNotSupported))
			}
			value, err := fn(call)
			if err != nil {
				panic(hostError(vm, err))
			}
			if value == nil {
				return goja.Undefined()
			}
			return vm.ToValue(value)
		})
	}
}

func (r *Runtime) bindPlayerHost(vm *goja.Runtime, obj *goja.Object) {
	p := optionalHost(optionalHost(r.opts.Host).PlayerControl)
	read := r.hostBinder(vm, obj, PermPlayerRead)
	read("getQueue", p.Queue != nil, func(goja.FunctionCall) (any, error) {
		items, index := p.Queue()
		return map[string]any{"items": hostList(items), "index": index}, nil
	})
	read("getVolume", p.Volume != nil, func(goja.FunctionCall) (any, error) { return p.Volume(), nil })
	read("getPlayMode", p.PlayMode != nil, func(goja.FunctionCall) (any, error) { return p.PlayMode(), nil })
	read("getLyrics", p.CurrentLyrics != nil, func(goja.FunctionCall) (any, error) { return hostList(p.CurrentLyrics()), nil })
	control := r.hostBinder(vm, obj, PermPlayerControl)
	for name, fn := range map[string]func() error{"play": p.Play, "pause": p.Pause, "togglePlay": p.TogglePlay, "next": p.Next, "prev": p.Prev, "cycleRepeat": p.CycleRepeat} {
		control(name, fn != nil, func(goja.FunctionCall) (any, error) { return nil, fn() })
	}
	control("seek", p.Seek != nil, func(c goja.FunctionCall) (any, error) { return nil, p.Seek(c.Argument(0).ToInteger()) })
	control("setVolume", p.SetVolume != nil, func(c goja.FunctionCall) (any, error) { return nil, p.SetVolume(c.Argument(0).ToFloat()) })
	control("setShuffle", p.SetShuffle != nil, func(c goja.FunctionCall) (any, error) { return nil, p.SetShuffle(c.Argument(0).ToBoolean()) })
	control("jumpTo", p.JumpTo != nil, func(c goja.FunctionCall) (any, error) { return nil, p.JumpTo(int(c.Argument(0).ToInteger())) })
	control("playTracks", p.PlayTracks != nil, func(c goja.FunctionCall) (any, error) {
		return nil, p.PlayTracks(normalizeHostTracks(hostArg[[]HostTrack](vm, c.Argument(0))), int(c.Argument(1).ToInteger()))
	})
	control("addToQueue", p.AddToQueue != nil, func(c goja.FunctionCall) (any, error) {
		return p.AddToQueue(normalizeHostTracks(hostArg[[]HostTrack](vm, c.Argument(0))))
	})
}

func (r *Runtime) bindLibrary(vm *goja.Runtime, obj *goja.Object, lib HostLibrary) {
	read := r.hostBinder(vm, obj, PermLibraryRead)
	read("getPlaylists", lib.Playlists != nil, func(goja.FunctionCall) (any, error) { return hostList(lib.Playlists()), nil })
	read("getLocalPlaylists", lib.LocalPlaylists != nil, func(goja.FunctionCall) (any, error) { return hostList(lib.LocalPlaylists()), nil })
	read("getLocalPlaylistTracks", lib.LocalPlaylistTracks != nil, func(c goja.FunctionCall) (any, error) {
		return hostList(lib.LocalPlaylistTracks(hostID(vm, c.Argument(0)))), nil
	})
	read("getRecentTracks", lib.RecentTracks != nil, func(c goja.FunctionCall) (any, error) {
		return hostList(lib.RecentTracks(int(c.Argument(0).ToInteger()))), nil
	})
	read("isLiked", lib.IsLiked != nil, func(c goja.FunctionCall) (any, error) { return lib.IsLiked(hostID(vm, c.Argument(0))), nil })
	write := r.hostBinder(vm, obj, PermLibraryWrite)
	write("createLocalPlaylist", lib.CreateLocalPlaylist != nil, func(c goja.FunctionCall) (any, error) {
		pl, err := lib.CreateLocalPlaylist(c.Argument(0).String())
		return hostValue(pl), err
	})
	write("addToLocalPlaylist", lib.AddTracksToLocalPlaylist != nil, func(c goja.FunctionCall) (any, error) {
		return lib.AddTracksToLocalPlaylist(hostID(vm, c.Argument(0)), normalizeHostTracks(hostArg[[]HostTrack](vm, c.Argument(1))))
	})
	write("removeFromLocalPlaylist", lib.RemoveTracksFromLocalPlaylist != nil, func(c goja.FunctionCall) (any, error) {
		return lib.RemoveTracksFromLocalPlaylist(hostID(vm, c.Argument(0)), hostIDs(vm, c.Argument(1)))
	})
	write("deleteLocalPlaylist", lib.DeleteLocalPlaylist != nil, func(c goja.FunctionCall) (any, error) {
		return nil, lib.DeleteLocalPlaylist(hostID(vm, c.Argument(0)))
	})
}

func (r *Runtime) bindHostAPIs(vm *goja.Runtime, cloudy *goja.Object) {
	h := optionalHost(r.opts.Host)
	group := func(name string) *goja.Object {
		obj := vm.NewObject()
		_ = cloudy.Set(name, obj)
		return obj
	}
	r.bindLibrary(vm, group("library"), optionalHost(h.Library))
	cat := optionalHost(h.Catalog)
	catalog := r.hostBinder(vm, group("catalog"), PermCatalogRead)
	catalog("getSources", cat.Sources != nil, func(goja.FunctionCall) (any, error) { return hostList(cat.Sources()), nil })
	catalog("resolveTrack", cat.ResolveTrack != nil, func(c goja.FunctionCall) (any, error) {
		track, ok := cat.ResolveTrack(hostID(vm, c.Argument(0)))
		if !ok {
			return goja.Null(), nil
		}
		return hostValue(track), nil
	})
	catalog("search", cat.Search != nil, func(c goja.FunctionCall) (any, error) {
		return r.catalogSearch(vm, cat, hostArg[searchOptions](vm, c.Argument(0))), nil
	})
	u := optionalHost(h.UI)
	ui := group("ui")
	notify := r.hostBinder(vm, ui, PermUINotify)
	notify("toast", u.Toast != nil, func(c goja.FunctionCall) (any, error) { u.Toast(c.Argument(0).String()); return nil, nil })
	nav := r.hostBinder(vm, ui, PermUINavigate)
	nav("getRoute", u.GetRoute != nil, func(goja.FunctionCall) (any, error) { return hostValue(u.GetRoute()), nil })
	nav("navigate", u.Navigate != nil, func(c goja.FunctionCall) (any, error) {
		hr := hostArg[HostRoute](vm, c.Argument(0))
		if hr.IDStr != "" {
			id, err := strconv.ParseInt(strings.TrimSpace(hr.IDStr), 10, 64)
			if err != nil {
				panic(vm.NewTypeError("invalid route.idStr %q", hr.IDStr))
			}
			hr.ID = id
		}
		return nil, u.Navigate(hr)
	})
	nav("setNowPlaying", u.SetNowPlaying != nil, func(c goja.FunctionCall) (any, error) { return nil, u.SetNowPlaying(c.Argument(0).ToBoolean()) })
	r.bindCommands(vm, ui)
	r.bindBackdropAndMediaFS(vm, cloudy, ui)
	s := optionalHost(h.Settings)
	settings := r.hostBinder(vm, group("settings"), PermSettingsRead)
	settings("getSnapshot", s.Snapshot != nil, func(goja.FunctionCall) (any, error) { return hostValue(s.Snapshot()), nil })
	_ = group("app").Set("getInfo", func() any {
		info := optionalHost(h.AppInfo)
		if info.Name == "" {
			info.Name = "Cloudy Multi"
		}
		if info.Version == "" {
			info.Version = r.opts.HostVersion
		}
		if info.Version == "" {
			info.Version = CurrentHostVersion
		}
		if info.APIVersion == "" {
			info.APIVersion = CurrentAPIVersion
		}
		if info.Platform == "" {
			info.Platform = runtime.GOOS
		}
		if info.Arch == "" {
			info.Arch = runtime.GOARCH
		}
		return hostValue(info)
	})
}

func (r *Runtime) capabilityList() []string {
	h := optionalHost(r.opts.Host)
	caps := []string{
		"api:1.0",
		"api:1.1",
		"api:1.2",
		"api:1.3",
	}
	if !r.opts.DisableNetwork {
		if _, blocked := r.httpClient.(blockedHTTPClient); !blocked {
			caps = append(caps, "http")
		}
	}
	caps = append(caps,
		"crypto",
		"storage",
		"secrets",
		"cache",
		"config",
		"events",
		"timers",
		"app:info",
	)
	if r.opts.RegisterSrc != nil {
		caps = append(caps, "sources")
	}
	if r.opts.RegisterLyrics != nil {
		caps = append(caps, "lyrics")
	}
	if r.opts.RegisterImp != nil {
		caps = append(caps, "importers")
	}
	if r.opts.RegisterAuth != nil {
		caps = append(caps, "auth")
	}
	if r.opts.Player != nil || h.PlayerControl != nil {
		caps = append(caps, "player:read")
	}
	if h.PlayerControl != nil && (h.PlayerControl.Play != nil || h.PlayerControl.PlayTracks != nil || h.PlayerControl.SetVolume != nil) {
		caps = append(caps, "player:control")
	}
	if h.Library != nil {
		if h.Library.Playlists != nil || h.Library.LocalPlaylists != nil || h.Library.RecentTracks != nil {
			caps = append(caps, "library:read")
		}
		if h.Library.CreateLocalPlaylist != nil || h.Library.AddTracksToLocalPlaylist != nil {
			caps = append(caps, "library:write")
		}
	}
	if h.Catalog != nil && (h.Catalog.Sources != nil || h.Catalog.Search != nil || h.Catalog.ResolveTrack != nil) {
		caps = append(caps, "catalog:read")
	}
	if h.UI != nil {
		if h.UI.Toast != nil {
			caps = append(caps, "ui:notify")
		}
		if h.UI.GetRoute != nil || h.UI.Navigate != nil || h.UI.SetNowPlaying != nil {
			caps = append(caps, "ui:navigate")
		}
	}
	if r.opts.RegisterCommand != nil || r.opts.RegisterTrackAction != nil {
		caps = append(caps, "ui:commands")
	}
	if h.Settings != nil && h.Settings.Snapshot != nil {
		caps = append(caps, "settings:read")
	}
	if h.Backdrop != nil && h.Backdrop.SetBackdrop != nil {
		caps = append(caps, "ui:backdrop")
	}
	if h.MediaFS != nil && h.MediaFS.AllowedRoots != nil {
		caps = append(caps, "fs:media.read")
	}
	return caps
}

func (r *Runtime) makeCapabilitiesAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("list", func() []string {
		return r.capabilityList()
	})
	_ = obj.Set("has", func(name string) bool {
		want := strings.TrimSpace(name)
		if want == "" {
			return false
		}
		for _, c := range r.capabilityList() {
			if c == want {
				return true
			}
		}
		return false
	})
	return obj
}

type searchOptions struct {
	Query, Source, Kind string
	Limit, Offset       int
}

func (r *Runtime) catalogSearch(vm *goja.Runtime, cat HostCatalog, opts searchOptions) *goja.Promise {
	p, resolve, reject := vm.NewPromise()
	parent := r.activeCallCtx
	if parent == nil {
		parent = r.lifecycleCtx
	}
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(r.lifecycleCtx, cancel)
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	if opts.Kind == "" {
		opts.Kind = "song"
	}
	go func() {
		defer cancel()
		defer stop()
		tracks, total, err := cat.Search(ctx, opts.Query, opts.Source, opts.Kind, opts.Limit, max(0, opts.Offset))
		_ = r.postAsync(func(vm *goja.Runtime) {
			if err != nil {
				_ = reject(hostError(vm, err))
				return
			}
			_ = resolve(map[string]any{"items": hostList(tracks), "total": total})
		})
	}()
	return p
}
