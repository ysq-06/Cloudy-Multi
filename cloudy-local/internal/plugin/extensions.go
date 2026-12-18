package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/wordlyrics"
)

// PlayerSnapshot is a read-only view of the host playback state exposed to `player:read` plugins.
type PlayerSnapshot struct {
	TrackID    int64  `json:"trackId"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	Source     string `json:"source"`
	DurationMs int64  `json:"durationMs"`
	PositionMs int64  `json:"positionMs"`
	Playing    bool   `json:"playing"`
	Loading    bool   `json:"loading"`
	Paused     bool   `json:"paused"`
}

// PlayerSnapshotAccessor reads current host playback state safely.
type PlayerSnapshotAccessor interface {
	Snapshot() PlayerSnapshot
}

// PluginAuthStatus summarizes authentication state exposed by an AuthAdapter.
type PluginAuthStatus struct {
	SourceID       string `json:"sourceId"`
	LoggedIn       bool   `json:"loggedIn"`
	AccountName    string `json:"accountName,omitempty"`
	AvatarURL      string `json:"avatarUrl,omitempty"`
	SupportsCookie bool   `json:"supportsCookie,omitempty"`
	SupportsQR     bool   `json:"supportsQr,omitempty"`
	Error          string `json:"error,omitempty"`
}

// QRSession describes an active QR login session returned by a plugin auth adapter.
type QRSession struct {
	URL            string `json:"url"`
	Ticket         string `json:"ticket"`
	PollIntervalMs int    `json:"pollIntervalMs,omitempty"`
}

// QRPollResult describes one poll response from a plugin auth adapter.
type QRPollResult struct {
	Done        bool   `json:"done"`
	Status      string `json:"status,omitempty"` // "waiting" | "scanned" | "confirmed" | "expired"
	AccountName string `json:"accountName,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	Message     string `json:"message,omitempty"`
}

// AuthAdapter bridges plugin authentication handlers to host settings UI.
type AuthAdapter interface {
	GetStatus(ctx context.Context) (PluginAuthStatus, error)
	SetCookie(ctx context.Context, rawCookie string) error
	StartQR(ctx context.Context) (QRSession, error)
	PollQR(ctx context.Context, ticket string) (QRPollResult, error)
	Logout(ctx context.Context) error
}

// Extension registration hooks wired by Manager into RuntimeOptions.
type (
	RegisterLyricsFunc   func(id string, fn wordlyrics.ExternalLyricFunc) Disposable
	RegisterImporterFunc func(id string, fn multi.URLImporterFunc) Disposable
	RegisterAuthFunc     func(sourceID string, adapter AuthAdapter) Disposable
)

func (r *Runtime) makeCacheAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("get", func(key string) any {
		val, ok := r.cache.Get(key)
		if !ok {
			return goja.Undefined()
		}
		return val
	})
	_ = obj.Set("set", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			return goja.Undefined()
		}
		key := call.Arguments[0].String()
		val := call.Arguments[1].Export()
		var ttlMs int64
		if len(call.Arguments) > 2 && call.Arguments[2] != nil && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			ttlMs = call.Arguments[2].ToInteger()
		}
		r.cache.Set(key, val, ttlMs)
		return goja.Undefined()
	})
	_ = obj.Set("delete", func(key string) {
		r.cache.Delete(key)
	})
	_ = obj.Set("clear", func() {
		r.cache.Clear()
	})
	return obj
}

func (r *Runtime) makeSecretsAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	checkPerm := func() {
		if !r.opts.Manifest.HasPermission(PermSecretsLocal) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermSecretsLocal))
		}
	}
	_ = obj.Set("get", func(key string) any {
		checkPerm()
		val := r.secrets.Get(key)
		if val == "" {
			return goja.Undefined()
		}
		return val
	})
	_ = obj.Set("keys", func() []string {
		checkPerm()
		return r.secrets.Keys()
	})
	_ = obj.Set("has", func(key string) bool {
		checkPerm()
		return r.secrets.Has(key)
	})
	_ = obj.Set("set", func(key, val string) {
		checkPerm()
		if err := r.secrets.Set(key, val); err != nil {
			panic(vm.ToValue(err.Error()))
		}
	})
	_ = obj.Set("delete", func(key string) {
		checkPerm()
		if err := r.secrets.Delete(key); err != nil {
			panic(vm.ToValue(err.Error()))
		}
	})
	return obj
}

func (r *Runtime) makeLyricsAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("registerProvider", func(call goja.FunctionCall) goja.Value {
		if !r.opts.Manifest.HasPermission(PermLyricsRegister) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermLyricsRegister))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("lyrics.registerProvider(descriptor, adapter) requires 2 arguments"))
		}
		var desc LyricContribution
		if raw, err := json.Marshal(call.Arguments[0].Export()); err == nil {
			_ = json.Unmarshal(raw, &desc)
		}
		desc.ID = strings.TrimSpace(desc.ID)
		if desc.ID == "" {
			panic(vm.NewTypeError("lyrics.registerProvider: descriptor.id is required"))
		}
		adapterObj := call.Arguments[1].ToObject(vm)
		if adapterObj == nil {
			panic(vm.NewTypeError("lyrics.registerProvider: adapter must be an object"))
		}
		if r.opts.RegisterLyrics == nil {
			d := vm.NewObject()
			_ = d.Set("dispose", func() {})
			return d
		}
		srcName := strings.TrimSpace(desc.Name)
		if srcName == "" {
			srcName = desc.ID
		}
		regID := r.opts.Manifest.ID + ":" + desc.ID
		fn := r.buildExternalLyricFunc(srcName, adapterObj)
		disp := r.opts.RegisterLyrics(regID, fn)
		r.bag.Add(disp)

		d := vm.NewObject()
		_ = d.Set("dispose", func() {
			if disp != nil {
				disp.Dispose()
			}
		})
		return d
	})
	return obj
}

func (r *Runtime) buildExternalLyricFunc(sourceName string, adapterObj *goja.Object) wordlyrics.ExternalLyricFunc {
	return func(ctx context.Context, s wordlyrics.Song) ([]lyrics.Line, string, error) {
		val, err := r.CallObjectMethod(ctx, adapterObj, "getLyrics", map[string]any{
			"id":         s.ID,
			"qqMid":      s.QQMid,
			"name":       s.Name,
			"artists":    s.Artists,
			"durationMs": s.Length.Milliseconds(),
		})
		if err != nil || val == nil {
			return nil, "", err
		}
		raw, err := json.Marshal(val)
		if err != nil {
			return nil, "", err
		}
		ly, err := parseJSLyricsPayload(raw)
		if err != nil || ly == nil || len(ly.Lines) == 0 {
			return nil, "", err
		}
		return toInternalLyricsLines(ly), sourceName, nil
	}
}

func (r *Runtime) makeImportersAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("register", func(call goja.FunctionCall) goja.Value {
		if !r.opts.Manifest.HasPermission(PermImporterRegister) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermImporterRegister))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("importers.register(descriptor, adapter) requires 2 arguments"))
		}
		var desc ImporterContribution
		if raw, err := json.Marshal(call.Arguments[0].Export()); err == nil {
			_ = json.Unmarshal(raw, &desc)
		}
		desc.ID = strings.TrimSpace(desc.ID)
		if desc.ID == "" {
			panic(vm.NewTypeError("importers.register: descriptor.id is required"))
		}
		adapterObj := call.Arguments[1].ToObject(vm)
		if adapterObj == nil {
			panic(vm.NewTypeError("importers.register: adapter must be an object"))
		}
		if r.opts.RegisterImp == nil {
			d := vm.NewObject()
			_ = d.Set("dispose", func() {})
			return d
		}
		regID := r.opts.Manifest.ID + ":" + desc.ID
		fn := r.buildURLImporterFunc(desc, adapterObj)
		disp := r.opts.RegisterImp(regID, fn)
		r.bag.Add(disp)

		d := vm.NewObject()
		_ = d.Set("dispose", func() {
			if disp != nil {
				disp.Dispose()
			}
		})
		return d
	})
	return obj
}

type jsImportedPlaylist struct {
	Matched     bool      `json:"matched"`
	Source      string    `json:"source"`
	SourceLabel string    `json:"sourceLabel"`
	PlaylistID  string    `json:"playlistId"`
	Name        string    `json:"name"`
	Cover       string    `json:"cover"`
	Tracks      []jsTrack `json:"tracks"`
}

func (r *Runtime) buildURLImporterFunc(desc ImporterContribution, adapterObj *goja.Object) multi.URLImporterFunc {
	return func(ctx context.Context, rawInput string) (*multi.ResolvedURLImport, bool, error) {
		if canVal, err := r.CallObjectMethod(ctx, adapterObj, "canHandle", rawInput); err == nil {
			if can, ok := canVal.(bool); ok && !can {
				return nil, false, nil
			}
		} else if !errors.Is(err, music.ErrNotSupported) {
			return nil, false, nil
		}

		val, err := r.CallObjectMethod(ctx, adapterObj, "resolve", rawInput)
		if err != nil {
			if errors.Is(err, music.ErrNotSupported) {
				return nil, false, nil
			}
			// Structured NOT_FOUND inside importer may mean link wasn't targeted or item missing.
			var pe *PluginError
			if errors.As(err, &pe) && pe.Code == ErrCodeNotFound {
				return nil, true, err
			}
			return nil, true, err
		}
		if val == nil {
			return nil, false, nil
		}
		raw, err := json.Marshal(val)
		if err != nil {
			return nil, true, err
		}
		var res jsImportedPlaylist
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, true, err
		}
		if !res.Matched && len(res.Tracks) == 0 {
			return nil, false, nil
		}
		src := strings.TrimSpace(res.Source)
		if src == "" {
			src = desc.ID
		}
		label := strings.TrimSpace(res.SourceLabel)
		if label == "" {
			label = desc.Name
		}
		tracks := make([]music.Track, 0, len(res.Tracks))
		for _, it := range res.Tracks {
			if strings.TrimSpace(it.ID) == "" || strings.TrimSpace(it.Name) == "" {
				continue
			}
			tracks = append(tracks, music.Track{
				Source:   music.Source(src),
				ID:       strings.TrimSpace(it.ID),
				Name:     strings.TrimSpace(it.Name),
				Artists:  it.Artists,
				Album:    strings.TrimSpace(it.Album),
				Duration: time.Duration(it.DurationMs) * time.Millisecond,
				Cover:    strings.TrimSpace(it.Cover),
				Extra:    it.Extra,
			})
		}
		return &multi.ResolvedURLImport{
			Source:      src,
			SourceLabel: label,
			PlaylistID:  res.PlaylistID,
			Name:        res.Name,
			CoverURL:    res.Cover,
			Tracks:      tracks,
		}, true, nil
	}
}

func (r *Runtime) makeAuthAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("register", func(call goja.FunctionCall) goja.Value {
		if !r.opts.Manifest.HasPermission(PermAuthRegister) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermAuthRegister))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("auth.register(sourceId, adapter) requires 2 arguments"))
		}
		srcID := strings.TrimSpace(call.Arguments[0].String())
		if srcID == "" {
			panic(vm.NewTypeError("auth.register: sourceId is required"))
		}
		if !r.declaresSource(srcID) {
			panic(vm.ToValue(fmt.Errorf("%w: source %q is not declared in manifest contributes.sources", ErrPermissionDenied, srcID).Error()))
		}
		adapterObj := call.Arguments[1].ToObject(vm)
		if adapterObj == nil {
			panic(vm.NewTypeError("auth.register: adapter must be an object"))
		}
		if r.opts.RegisterAuth == nil {
			d := vm.NewObject()
			_ = d.Set("dispose", func() {})
			return d
		}
		bridge := &jsAuthAdapter{rt: r, sourceID: srcID, adapter: adapterObj}
		disp := r.opts.RegisterAuth(srcID, bridge)
		r.bag.Add(disp)

		d := vm.NewObject()
		_ = d.Set("dispose", func() {
			if disp != nil {
				disp.Dispose()
			}
		})
		return d
	})
	return obj
}

type jsAuthAdapter struct {
	rt       *Runtime
	sourceID string
	adapter  *goja.Object
}

func (a *jsAuthAdapter) GetStatus(ctx context.Context) (PluginAuthStatus, error) {
	val, err := a.rt.CallObjectMethod(ctx, a.adapter, "getStatus")
	if err != nil {
		if errors.Is(err, music.ErrNotSupported) {
			return PluginAuthStatus{SourceID: a.sourceID}, nil
		}
		return PluginAuthStatus{SourceID: a.sourceID, Error: err.Error()}, err
	}
	var st PluginAuthStatus
	if raw, err := json.Marshal(val); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	st.SourceID = a.sourceID
	return st, nil
}

func (a *jsAuthAdapter) SetCookie(ctx context.Context, rawCookie string) error {
	_, err := a.rt.CallObjectMethod(ctx, a.adapter, "setCookie", rawCookie)
	return err
}

func (a *jsAuthAdapter) StartQR(ctx context.Context) (QRSession, error) {
	val, err := a.rt.CallObjectMethod(ctx, a.adapter, "startQrLogin")
	if err != nil || val == nil {
		return QRSession{}, err
	}
	var res QRSession
	if raw, mErr := json.Marshal(val); mErr == nil {
		_ = json.Unmarshal(raw, &res)
	}
	return res, nil
}

func (a *jsAuthAdapter) PollQR(ctx context.Context, ticket string) (QRPollResult, error) {
	val, err := a.rt.CallObjectMethod(ctx, a.adapter, "pollQrLogin", ticket)
	if err != nil || val == nil {
		return QRPollResult{}, err
	}
	var res QRPollResult
	if raw, mErr := json.Marshal(val); mErr == nil {
		_ = json.Unmarshal(raw, &res)
	}
	return res, nil
}

func (a *jsAuthAdapter) Logout(ctx context.Context) error {
	_, err := a.rt.CallObjectMethod(ctx, a.adapter, "logout")
	if errors.Is(err, music.ErrNotSupported) {
		return nil
	}
	return err
}

func (r *Runtime) makePlayerAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	checkPerm := func() {
		if !r.opts.Manifest.HasPermission(PermPlayerRead) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermPlayerRead))
		}
	}
	snapshotMap := func(snap PlayerSnapshot) map[string]any {
		return map[string]any{
			"trackId":    snap.TrackID,
			"title":      snap.Title,
			"artist":     snap.Artist,
			"album":      snap.Album,
			"source":     snap.Source,
			"durationMs": snap.DurationMs,
			"positionMs": snap.PositionMs,
			"playing":    snap.Playing,
			"loading":    snap.Loading,
			"paused":     snap.Paused,
		}
	}
	_ = obj.Set("getCurrentTrack", func() any {
		checkPerm()
		if r.opts.Player == nil {
			return goja.Null()
		}
		snap := r.opts.Player.Snapshot()
		if snap.TrackID == 0 && snap.Title == "" {
			return goja.Null()
		}
		return snapshotMap(snap)
	})
	_ = obj.Set("getState", func() any {
		checkPerm()
		if r.opts.Player == nil {
			return snapshotMap(PlayerSnapshot{})
		}
		return snapshotMap(r.opts.Player.Snapshot())
	})
	listen := func(name string, list *[]playerListener) {
		_ = obj.Set(name, func(call goja.FunctionCall) goja.Value {
			checkPerm()
			if len(call.Arguments) == 0 {
				return goja.Undefined()
			}
			cb, ok := goja.AssertFunction(call.Arguments[0])
			if !ok {
				panic(vm.NewTypeError("player.%s: function required", name))
			}
			id := r.addPlayerListener(list, cb)
			d := vm.NewObject()
			_ = d.Set("dispose", func() { r.removePlayerListener(list, id) })
			return d
		})
	}
	listen("onTrackChange", &r.playerTrackCbs)
	listen("onStateChange", &r.playerStateCbs)
	listen("onQueueChange", &r.playerQueueCbs)
	r.bindPlayerHost(vm, obj)
	return obj
}

// NotifyQueueChanged delivers the new queue length on the VM thread.
func (r *Runtime) NotifyQueueChanged(queueLen int) {
	r.timerMu.Lock()
	cbs := append([]playerListener(nil), r.playerQueueCbs...)
	r.timerMu.Unlock()
	if len(cbs) == 0 {
		return
	}
	_ = r.postAsync(func(vm *goja.Runtime) {
		for _, cb := range cbs {
			_, _ = cb.fn(goja.Undefined(), vm.ToValue(queueLen))
		}
	})
}

type playerListener struct {
	id uint64
	fn goja.Callable
}

func (r *Runtime) addPlayerListener(list *[]playerListener, fn goja.Callable) uint64 {
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	r.listenerSeq++
	id := r.listenerSeq
	*list = append(*list, playerListener{id: id, fn: fn})
	return id
}

func (r *Runtime) removePlayerListener(list *[]playerListener, id uint64) {
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	cur := *list
	for i := range cur {
		if cur[i].id == id {
			*list = append(cur[:i], cur[i+1:]...)
			return
		}
	}
}

// NotifyPlayerSnapshot delivers track/state updates to `player:read` listeners on the VM thread.
func (r *Runtime) NotifyPlayerSnapshot(trackChanged bool, snap PlayerSnapshot) {
	if r.closed.Load() || !r.opts.Manifest.HasPermission(PermPlayerRead) {
		return
	}
	r.timerMu.Lock()
	var trackCbs, stateCbs []playerListener
	if trackChanged {
		trackCbs = append([]playerListener(nil), r.playerTrackCbs...)
	}
	stateCbs = append([]playerListener(nil), r.playerStateCbs...)
	r.timerMu.Unlock()
	if len(trackCbs) == 0 && len(stateCbs) == 0 {
		return
	}
	_ = r.postAsync(func(vm *goja.Runtime) {
		val := vm.ToValue(map[string]any{
			"trackId":    snap.TrackID,
			"title":      snap.Title,
			"artist":     snap.Artist,
			"album":      snap.Album,
			"source":     snap.Source,
			"durationMs": snap.DurationMs,
			"positionMs": snap.PositionMs,
			"playing":    snap.Playing,
			"loading":    snap.Loading,
			"paused":     snap.Paused,
		})
		for _, cb := range trackCbs {
			_, _ = cb.fn(goja.Undefined(), val)
		}
		for _, cb := range stateCbs {
			_, _ = cb.fn(goja.Undefined(), val)
		}
	})
}

func toInternalLyricsLines(ly *music.Lyrics) []lyrics.Line {
	if ly == nil || len(ly.Lines) == 0 {
		return nil
	}
	out := make([]lyrics.Line, 0, len(ly.Lines))
	for _, ln := range ly.Lines {
		words := make([]lyrics.Word, 0, len(ln.Words))
		for _, w := range ln.Words {
			end := w.At + w.Duration
			if w.Duration <= 0 {
				end = 0
			}
			words = append(words, lyrics.Word{
				Text:  w.Text,
				Start: w.At,
				End:   end,
			})
		}
		out = append(out, lyrics.Line{
			At:          ln.At,
			Text:        ln.Text,
			Translation: ln.Trans,
			Roman:       ln.Roma,
			Words:       words,
			Timed:       len(words) > 0,
		})
	}
	return out
}

// Keep unused sync import checked cleanly if needed elsewhere; guard compilation cleanly.
var _ sync.Locker = (*sync.Mutex)(nil)
