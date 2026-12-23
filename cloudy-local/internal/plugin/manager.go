package plugin

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	music "netease-music-mygo/internal/legacymusic"
	refmusic "netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/wordlyrics"
)

// PluginStatus represents the lifecycle state of a discovered plugin.
type PluginStatus string

const (
	StatusDiscovered   PluginStatus = "discovered"
	StatusLoaded       PluginStatus = "loaded" // loaded but lazy-waiting activation
	StatusEnabled      PluginStatus = "enabled"
	StatusDisabled     PluginStatus = "disabled"
	StatusIncompatible PluginStatus = "incompatible"
	StatusQuarantined  PluginStatus = "quarantined"
	StatusError        PluginStatus = "error"
)

const quarantineFailureLimit = 3

// PluginInfo is an immutable snapshot of a plugin's state for UI & diagnostics.
type PluginInfo struct {
	Manifest   Manifest
	Dir        string
	Status     PluginStatus
	LastError  string
	FailCount  int
	Sources    []SourceContribution
	Provenance PluginProvenance
	LoadedAt   time.Time
}

// SourceCardInfo summarizes a music source contributed by an installed plugin.
type SourceCardInfo struct {
	PluginID     string
	PluginStatus PluginStatus
	Source       SourceContribution
	Active       bool
}

// ManagerConfig configures the plugin manager lifecycle and bridge integration.
type ManagerConfig struct {
	HostVersion      string
	Host             *HostBridge
	PluginsDir       string
	DataDir          string
	Bridge               *multi.Bridge
	RefSources           *refmusic.Sources
	CanRegisterRefSource func(id string) bool
	AllowLoopback        bool
	DisableNetwork   bool
	HTTPClient       HTTPDoer
	CallTimeout      time.Duration
	BundledIDs       []string
	DisabledIDs      []string
	Configs          map[string]map[string]any
	OnSourcesChanged func()
}

type managedPlugin struct {
	info           PluginInfo
	rt             *Runtime
	mygoRt         *MyGoRuntime
	userDisabled   bool
	sourcesMounted []music.Source
	mountedDescs   map[music.Source]SourceContribution
	config         map[string]any
}

type authRegistration struct {
	pluginID string
	adapter  AuthAdapter
}

// Manager discovers, validates, activates, isolates, and disposes plugins cleanly.
type Manager struct {
	mu               sync.RWMutex
	cfg              ManagerConfig
	bus              *EventBus
	plugins          map[string]*managedPlugin
	order            []string
	auths            map[string]authRegistration
	commands         map[string]commandRegistration
	trackActions     map[string]trackActionRegistration
	onSourcesChanged func()

	playerMu   sync.RWMutex
	playerSnap PlayerSnapshot
}

// NewManager creates a Plugin Manager wired to cfg.Bridge (optional).
func NewManager(cfg ManagerConfig) *Manager {
	if cfg.HostVersion == "" {
		cfg.HostVersion = CurrentHostVersion
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultCallTimeout
	}
	cfg.BundledIDs = slices.Clone(cfg.BundledIDs)
	cfg.DisabledIDs = slices.Clone(cfg.DisabledIDs)
	m := &Manager{
		cfg:              cfg,
		bus:              NewEventBus(),
		plugins:          make(map[string]*managedPlugin),
		auths:            make(map[string]authRegistration),
		commands:         make(map[string]commandRegistration),
		trackActions:     make(map[string]trackActionRegistration),
		onSourcesChanged: cfg.OnSourcesChanged,
	}
	if cfg.Bridge != nil {
		cfg.Bridge.SetActivationHook(func(event string) {
			m.ActivateByEvent(event)
		})
	}
	return m
}

// SetOnSourcesChanged registers a callback invoked whenever mounted plugin sources change.
func (m *Manager) SetOnSourcesChanged(fn func()) {
	m.mu.Lock()
	m.onSourcesChanged = fn
	m.mu.Unlock()
}

func (m *Manager) emitSourcesChanged() {
	m.mu.RLock()
	fn := m.onSourcesChanged
	m.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// EventBus returns the host plugin event bus.
func (m *Manager) EventBus() *EventBus { return m.bus }

// PluginsDir returns the configured local plugins directory.
func (m *Manager) PluginsDir() string { return m.cfg.PluginsDir }

// ScanAndLoad scans cfg.PluginsDir (subdirectories containing manifest.json),
// validates manifests & host compatibility, runs `onLoad`, and activates plugins
// whose activationEvents match startup (`onStartup` / `*`).
func (m *Manager) ScanAndLoad() error {
	if m.cfg.PluginsDir == "" {
		return errors.New("plugin: PluginsDir is empty")
	}
	entries, err := os.ReadDir(m.cfg.PluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		dir := filepath.Join(m.cfg.PluginsDir, ent.Name())
		_, errManifest := os.Stat(filepath.Join(dir, "manifest.json"))
		_, errMyGo := os.Stat(filepath.Join(dir, "plugin.json"))
		if errManifest != nil && errMyGo != nil {
			continue
		}
		_ = m.LoadDir(dir)
	}
	return nil
}

func parseDirManifest(dir string) (Manifest, error) {
	manifestPath := filepath.Join(dir, "manifest.json")
	if _, err := os.Stat(manifestPath); err == nil {
		return ParseManifest(manifestPath)
	}
	mygoPath := filepath.Join(dir, "plugin.json")
	if _, err := os.Stat(mygoPath); err == nil {
		_, m, err := ParseMyGoManifest(mygoPath)
		return m, err
	}
	return ParseManifest(manifestPath)
}

// LoadDir loads a single plugin directory into the manager.
func (m *Manager) LoadDir(dir string) error {
	manifest, err := parseDirManifest(dir)
	if err != nil {
		id := filepath.Base(dir)
		m.mu.Lock()
		m.upsertLocked(id, &managedPlugin{
			info: PluginInfo{
				Manifest:  Manifest{ID: id, Name: id, Version: "0.0.0"},
				Dir:       dir,
				Status:    StatusError,
				LastError: err.Error(),
			},
		})
		m.mu.Unlock()
		return err
	}

	m.mu.RLock()
	disabled := slices.Contains(m.cfg.DisabledIDs, manifest.ID)
	m.mu.RUnlock()

	mp := &managedPlugin{
		info: PluginInfo{
			Manifest:   manifest,
			Dir:        dir,
			Status:     StatusDiscovered,
			Sources:    append([]SourceContribution(nil), manifest.Contributes.Sources...),
			Provenance: resolveHostProvenance(m.cfg.DataDir, m.cfg.BundledIDs, manifest),
		},
		userDisabled: disabled,
		config:       maps.Clone(m.cfg.Configs[manifest.ID]),
	}

	if err := CheckHostCompatibility(manifest, m.cfg.HostVersion); err != nil {
		mp.info.Status = StatusIncompatible
		mp.info.LastError = err.Error()
		m.mu.Lock()
		m.upsertLocked(manifest.ID, mp)
		m.mu.Unlock()
		return err
	}

	m.mu.Lock()
	// Clean up previous instance cleanly if reloading.
	if prev, ok := m.plugins[manifest.ID]; ok && (prev.rt != nil || prev.mygoRt != nil) {
		prevRt := prev.rt
		prevMyGo := prev.mygoRt
		m.mu.Unlock()
		m.unloadRuntime(prevRt)
		if prevMyGo != nil {
			prevMyGo.Close()
		}
		m.mu.Lock()
	}
	m.upsertLocked(manifest.ID, mp)
	m.mu.Unlock()

	if disabled {
		m.mu.Lock()
		mp.info.Status = StatusDisabled
		m.mu.Unlock()
		return nil
	}

	if !manifest.ActivationOnStartup() {
		m.mu.Lock()
		mp.info.Status = StatusLoaded
		m.mu.Unlock()
		return nil
	}
	return m.activatePlugin(manifest.ID)
}

func (m *Manager) upsertLocked(id string, mp *managedPlugin) {
	if _, exists := m.plugins[id]; !exists {
		m.order = append(m.order, id)
	}
	m.plugins[id] = mp
}

// ActivateByEvent activates any lazy plugins in StatusLoaded whose activationEvents
// match `event` (e.g., "onSearch", "onSource:kugou").
func (m *Manager) ActivateByEvent(event string) {
	if event == "" {
		return
	}
	m.mu.RLock()
	var targets []string
	for _, id := range m.order {
		mp := m.plugins[id]
		if mp == nil || mp.userDisabled || mp.info.Status != StatusLoaded {
			continue
		}
		if mp.info.Manifest.MatchesActivation(event) {
			targets = append(targets, id)
		}
	}
	m.mu.RUnlock()

	for _, id := range targets {
		if err := m.activatePlugin(id); err != nil {
			log.Printf("[plugin] lazy activate %s on %s failed: %v", id, event, err)
		}
	}
}

func (m *Manager) activatePlugin(id string) error {
	m.mu.Lock()
	mp, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	if mp.info.Status == StatusIncompatible || mp.info.Status == StatusQuarantined {
		err := fmt.Errorf("plugin %q is %s", id, mp.info.Status)
		m.mu.Unlock()
		return err
	}
	if mp.info.Status == StatusEnabled && (mp.rt != nil || mp.mygoRt != nil) {
		m.mu.Unlock()
		return nil
	}
	manifest := mp.info.Manifest
	dir := mp.info.Dir
	mp.userDisabled = false
	m.mu.Unlock()

	registerSrcFn := func(p music.Provider) Disposable {
		wrapped := &isolatedProvider{mgr: m, pluginID: manifest.ID, inner: p}
		desc := SourceContribution{ID: string(p.Name()), Name: string(p.Name())}
		if dp, ok := p.(interface{ Descriptor() SourceContribution }); ok {
			desc = dp.Descriptor()
		}
		if m.cfg.Bridge != nil {
			m.cfg.Bridge.RegisterProvider(wrapped)
		}
		allowRef := m.cfg.RefSources != nil && (m.cfg.CanRegisterRefSource == nil || m.cfg.CanRegisterRefSource(string(p.Name())))
		if allowRef {
			m.cfg.RefSources.Set(NewRefSourceAdapter(wrapped, desc))
		}
		m.mu.Lock()
		if cur := m.plugins[manifest.ID]; cur != nil {
			if cur.mountedDescs == nil {
				cur.mountedDescs = make(map[music.Source]SourceContribution)
			}
			if _, mounted := cur.mountedDescs[p.Name()]; !mounted {
				cur.sourcesMounted = append(cur.sourcesMounted, p.Name())
			}
			cur.mountedDescs[p.Name()] = desc
		}
		m.mu.Unlock()
		m.emitSourcesChanged()
		return DisposableFunc(func() {
			if m.cfg.Bridge != nil {
				m.cfg.Bridge.UnregisterProvider(p.Name())
			}
			if allowRef {
				m.cfg.RefSources.Remove(string(p.Name()))
			}
			m.mu.Lock()
			changed := false
			if cur := m.plugins[manifest.ID]; cur != nil {
				prevLen := len(cur.sourcesMounted)
				cur.sourcesMounted = slices.DeleteFunc(cur.sourcesMounted, func(s music.Source) bool { return s == p.Name() })
				delete(cur.mountedDescs, p.Name())
				changed = len(cur.sourcesMounted) != prevLen
			}
			m.mu.Unlock()
			if changed {
				m.emitSourcesChanged()
			}
		})
	}

	if manifest.CompatFormat == "mygo" {
		mr, err := NewMyGoRuntime(RuntimeOptions{
			Manifest:       manifest,
			Dir:            dir,
			DataDir:        m.cfg.DataDir,
			HostVersion:    m.cfg.HostVersion,
			Config:         &managerConfigView{mgr: m, pluginID: manifest.ID},
			AllowLoopback:  m.cfg.AllowLoopback,
			DisableNetwork: m.cfg.DisableNetwork,
			CallTimeout:    m.cfg.CallTimeout,
			RegisterSrc:    registerSrcFn,
		})
		if err != nil {
			m.recordFailure(id, err)
			return err
		}
		m.mu.Lock()
		if cur, exists := m.plugins[id]; exists {
			cur.mygoRt = mr
			cur.info.Status = StatusEnabled
			cur.info.LastError = ""
			cur.info.FailCount = 0
			cur.info.LoadedAt = time.Now()
		} else {
			m.mu.Unlock()
			mr.Close()
			return nil
		}
		m.mu.Unlock()
		m.bus.Emit("plugin:enabled", map[string]any{"id": id})
		return nil
	}

	rt, err := NewRuntime(RuntimeOptions{
		Manifest:            manifest,
		Dir:                 dir,
		DataDir:             m.cfg.DataDir,
		HostVersion:         m.cfg.HostVersion,
		Host:                m.cfg.Host,
		RegisterCommand:     m.registerCommand,
		RegisterTrackAction: m.registerTrackAction,
		EventBus:            m.bus,
		Config:              &managerConfigView{mgr: m, pluginID: manifest.ID},
		Player:              m,
		AllowLoopback:       m.cfg.AllowLoopback,
		DisableNetwork:      m.cfg.DisableNetwork,
		HTTPClient:          m.cfg.HTTPClient,
		CallTimeout:         m.cfg.CallTimeout,
		RegisterSrc:         registerSrcFn,
		RegisterLyrics: func(regID string, fn wordlyrics.ExternalLyricFunc) Disposable {
			wordlyrics.RegisterExternalProvider(regID, fn)
			return DisposableFunc(func() {
				wordlyrics.UnregisterExternalProvider(regID)
			})
		},
		RegisterImp: func(regID string, fn multi.URLImporterFunc) Disposable {
			if m.cfg.Bridge != nil {
				m.cfg.Bridge.RegisterURLImporter(regID, fn)
			}
			return DisposableFunc(func() {
				if m.cfg.Bridge != nil {
					m.cfg.Bridge.UnregisterURLImporter(regID)
				}
			})
		},
		RegisterAuth: func(sourceID string, adapter AuthAdapter) Disposable {
			m.mu.Lock()
			m.auths[sourceID] = authRegistration{pluginID: manifest.ID, adapter: adapter}
			m.mu.Unlock()
			return DisposableFunc(func() {
				m.mu.Lock()
				if cur, ok := m.auths[sourceID]; ok && cur.pluginID == manifest.ID {
					delete(m.auths, sourceID)
				}
				m.mu.Unlock()
			})
		},
	})
	if err != nil {
		m.recordFailure(id, err)
		return err
	}

	hookCtx, cancel := context.WithTimeout(context.Background(), m.cfg.CallTimeout)
	err = rt.CallHook(hookCtx, "onLoad")
	cancel()
	if err != nil {
		rt.Close()
		m.recordFailure(id, err)
		return err
	}

	enableCtx, enableCancel := context.WithTimeout(context.Background(), m.cfg.CallTimeout)
	err = rt.CallHook(enableCtx, "onEnable")
	enableCancel()
	if err != nil {
		rt.Close()
		m.recordFailure(id, err)
		return err
	}

	m.mu.Lock()
	if cur, exists := m.plugins[id]; exists {
		cur.rt = rt
		cur.info.Status = StatusEnabled
		cur.info.LastError = ""
		cur.info.FailCount = 0
		cur.info.LoadedAt = time.Now()
	} else {
		m.mu.Unlock()
		rt.Close()
		return nil
	}
	m.mu.Unlock()
	m.bus.Emit("plugin:enabled", map[string]any{"id": id})
	return nil
}

// Enable enables a disabled, loaded, or quarantined plugin (resetting quarantine counter).
func (m *Manager) Enable(id string) error {
	m.mu.Lock()
	mp, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	if mp.info.Status == StatusIncompatible {
		err := fmt.Errorf("plugin %q incompatible: %s", id, mp.info.LastError)
		m.mu.Unlock()
		return err
	}
	mp.userDisabled = false
	mp.info.FailCount = 0
	m.cfg.DisabledIDs = slices.DeleteFunc(m.cfg.DisabledIDs, func(s string) bool { return s == id })
	if mp.info.Status == StatusQuarantined || mp.info.Status == StatusError {
		mp.info.Status = StatusDisabled
	}
	m.mu.Unlock()
	return m.activatePlugin(id)
}

// Disable cleanly invokes onDisable + disposes all Disposables + tears down the runtime.
func (m *Manager) Disable(id string) error {
	m.mu.Lock()
	mp, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	mp.userDisabled = true
	if !slices.Contains(m.cfg.DisabledIDs, id) {
		m.cfg.DisabledIDs = append(m.cfg.DisabledIDs, id)
	}
	rt := mp.rt
	mygoRt := mp.mygoRt
	mp.rt = nil
	mp.mygoRt = nil
	mp.info.Status = StatusDisabled
	m.mu.Unlock()

	if rt != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = rt.CallHook(ctx, "onDisable")
		cancel()
		rt.Bag().DisposeAll()
		ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
		_ = rt.CallHook(ctx2, "onUnload")
		cancel2()
		rt.Close()
	}
	if mygoRt != nil {
		mygoRt.Close()
	}
	m.bus.Emit("plugin:disabled", map[string]any{"id": id})
	return nil
}

// Uninstall removes only a registered package. Stage it outside the scanner's
// direct children before releasing the runtime. Settings and data stay intact.
func (m *Manager) Uninstall(id string) error {
	m.mu.Lock()
	mp := m.plugins[id]
	if mp == nil || m.cfg.PluginsDir == "" || slices.Contains(m.cfg.BundledIDs, id) {
		m.mu.Unlock()
		return errors.New("插件不存在或由应用内置")
	}
	root := filepath.Clean(m.cfg.PluginsDir)
	dir := filepath.Clean(mp.info.Dir)
	if filepath.Dir(dir) != root || dir == root || !filepath.IsLocal(filepath.Base(dir)) {
		m.mu.Unlock()
		return errors.New("插件目录不在安装目录内")
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		m.mu.Unlock()
		return errors.New("插件目录不存在或为链接")
	}
	manifest, err := parseDirManifest(dir)
	if err != nil || manifest.ID != id {
		m.mu.Unlock()
		return errors.New("插件清单已变化，请重新扫描")
	}
	stage, err := os.MkdirTemp(root, ".uninstall-")
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if err = os.Rename(dir, filepath.Join(stage, "package")); err != nil {
		_ = os.Remove(stage)
		m.mu.Unlock()
		return err
	}
	delete(m.plugins, id)
	m.order = slices.DeleteFunc(m.order, func(key string) bool { return key == id })
	m.mu.Unlock()
	m.unloadRuntime(mp.rt)
	if mp.mygoRt != nil {
		mp.mygoRt.Close()
	}
	m.emitSourcesChanged()
	if err := os.RemoveAll(stage); err != nil {
		log.Printf("plugin %s uninstalled, temporary files remain: %v", id, err)
	}
	return nil
}

// Reload reloads plugin id from disk while preserving whether the user disabled it.
func (m *Manager) Reload(id string) error {
	m.mu.Lock()
	mp, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	dir := mp.info.Dir
	rt := mp.rt
	mygoRt := mp.mygoRt
	mp.rt = nil
	mp.mygoRt = nil
	m.mu.Unlock()

	if rt != nil {
		m.unloadRuntime(rt)
	}
	if mygoRt != nil {
		mygoRt.Close()
	}
	return m.LoadDir(dir)
}

// ClearPluginData deletes persisted KV storage, encrypted credentials, and active memory caches for plugin id.
func (m *Manager) ClearPluginData(id string) error {
	if !mygoIDRegexp.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("%w: invalid plugin id %q", ErrInvalidManifest, id)
	}
	m.mu.RLock()
	mp := m.plugins[id]
	var rt *Runtime
	var mygoRt *MyGoRuntime
	if mp != nil {
		rt = mp.rt
		mygoRt = mp.mygoRt
	}
	dataDir := m.cfg.DataDir
	m.mu.RUnlock()

	if rt != nil {
		if err := rt.storage.Clear(); err != nil {
			return err
		}
		if err := rt.secrets.Clear(); err != nil {
			return err
		}
		if rt.cache != nil {
			rt.cache.Clear()
		}
	}
	if mygoRt != nil {
		if err := mygoRt.storage.Clear(); err != nil {
			return err
		}
		if err := mygoRt.secrets.Clear(); err != nil {
			return err
		}
	}
	if err := newStorage(dataDir, id).Clear(); err != nil {
		return err
	}
	if err := newSecretStore(dataDir, id).Clear(); err != nil {
		return err
	}
	return nil
}

// UnloadAll cleanly disables and tears down every active plugin (called on host shutdown).
func (m *Manager) UnloadAll() {
	m.mu.RLock()
	ids := append([]string(nil), m.order...)
	m.mu.RUnlock()
	for i := len(ids) - 1; i >= 0; i-- {
		m.mu.RLock()
		mp := m.plugins[ids[i]]
		var rt *Runtime
		var mygoRt *MyGoRuntime
		if mp != nil {
			rt = mp.rt
			mygoRt = mp.mygoRt
		}
		m.mu.RUnlock()
		if rt != nil {
			m.unloadRuntime(rt)
		}
		if mygoRt != nil {
			mygoRt.Close()
		}
	}
}

func (m *Manager) unloadRuntime(rt *Runtime) {
	if rt == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = rt.CallHook(ctx, "onDisable")
	cancel()
	rt.Bag().DisposeAll()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	_ = rt.CallHook(ctx2, "onUnload")
	cancel2()
	rt.Close()
}

// SetPluginConfig merges config values for id and notifies any `config.onChange` hooks.
func (m *Manager) SetPluginConfig(id string, updates map[string]any) {
	m.mu.Lock()
	mp, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	if mp.config == nil {
		mp.config = make(map[string]any)
	}
	for k, v := range updates {
		mp.config[k] = v
	}
	rt := mp.rt
	m.mu.Unlock()
	if rt != nil {
		rt.NotifyConfigChanged()
	}
}

// List returns snapshots of all discovered plugins in scan order.
func (m *Manager) List() []PluginInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PluginInfo, 0, len(m.order))
	for _, id := range m.order {
		if mp := m.plugins[id]; mp != nil {
			out = append(out, mp.info)
		}
	}
	return out
}

// Sources returns UI card descriptors for all sources declared by discovered plugins.
func (m *Manager) Sources() []SourceCardInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SourceCardInfo
	for _, id := range m.order {
		mp := m.plugins[id]
		if mp == nil {
			continue
		}
		for _, sc := range mp.info.Sources {
			_, mounted := mp.mountedDescs[music.Source(sc.ID)]
			active := mp.info.Status == StatusEnabled && mounted
			out = append(out, SourceCardInfo{
				PluginID:     mp.info.Manifest.ID,
				PluginStatus: mp.info.Status,
				Source:       sc,
				Active:       active,
			})
		}
	}
	return out
}

// MountedSources returns ONLY the music sources that are currently actively mounted
// by enabled plugins via `cloudy.sources.register(...)`, preserving live runtime order.
func (m *Manager) MountedSources() []SourceCardInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SourceCardInfo
	for _, id := range m.order {
		mp := m.plugins[id]
		if mp == nil || mp.userDisabled {
			continue
		}
		if mp.info.Status == StatusDisabled || mp.info.Status == StatusQuarantined || mp.info.Status == StatusIncompatible {
			continue
		}
		for _, src := range mp.sourcesMounted {
			desc, ok := mp.mountedDescs[src]
			if !ok {
				desc = SourceContribution{ID: string(src), Name: string(src)}
				for _, decl := range mp.info.Sources {
					if music.Source(decl.ID) == src {
						desc = decl
						break
					}
				}
			}
			out = append(out, SourceCardInfo{
				PluginID:     mp.info.Manifest.ID,
				PluginStatus: mp.info.Status,
				Source:       desc,
				Active:       true,
			})
		}
	}
	return out
}

func (m *Manager) recordFailure(id string, err error) {
	if err == nil || IsBusinessError(err) {
		return
	}
	m.mu.Lock()
	mp := m.plugins[id]
	if mp == nil {
		m.mu.Unlock()
		return
	}
	mp.info.FailCount++
	mp.info.LastError = err.Error()
	quarantine := mp.info.FailCount >= quarantineFailureLimit
	var rt *Runtime
	var mygoRt *MyGoRuntime
	if quarantine {
		mp.info.Status = StatusQuarantined
		rt = mp.rt
		mygoRt = mp.mygoRt
		mp.rt = nil
		mp.mygoRt = nil
	} else if mp.info.Status != StatusEnabled {
		mp.info.Status = StatusError
	}
	m.mu.Unlock()

	if quarantine && (rt != nil || mygoRt != nil) {
		if rt != nil {
			m.unloadRuntime(rt)
		}
		if mygoRt != nil {
			mygoRt.Close()
		}
		log.Printf("[plugin] quarantined plugin %s after %d failures: %v", id, quarantineFailureLimit, err)
	}
}

func (m *Manager) recordSuccess(id string) {
	m.mu.Lock()
	if mp := m.plugins[id]; mp != nil && mp.info.FailCount > 0 {
		mp.info.FailCount = 0
		mp.info.LastError = ""
	}
	m.mu.Unlock()
}

type managerConfigView struct {
	mgr      *Manager
	pluginID string
}

func (v *managerConfigView) Get(key string) (any, bool) {
	v.mgr.mu.RLock()
	defer v.mgr.mu.RUnlock()
	mp := v.mgr.plugins[v.pluginID]
	if mp == nil || mp.config == nil {
		return nil, false
	}
	val, ok := mp.config[key]
	return val, ok
}

func (v *managerConfigView) All() map[string]any {
	v.mgr.mu.RLock()
	defer v.mgr.mu.RUnlock()
	mp := v.mgr.plugins[v.pluginID]
	if mp == nil || mp.config == nil {
		return map[string]any{}
	}
	return maps.Clone(mp.config)
}

// isolatedProvider wraps PluginMusicProvider with panic recovery, error isolation,
// and automatic circuit-breaking on repeated fatal crashes/timeouts.
type isolatedProvider struct {
	mgr      *Manager
	pluginID string
	inner    music.Provider
}

func (p *isolatedProvider) Name() music.Source { return p.inner.Name() }

func (p *isolatedProvider) observe(err error) error {
	if err == nil {
		p.mgr.recordSuccess(p.pluginID)
		return nil
	}
	if IsBusinessError(err) {
		return err
	}
	if errors.Is(err, ErrPluginTimeout) || errors.Is(err, ErrPluginCrash) || errors.Is(err, ErrPluginClosed) {
		p.mgr.recordFailure(p.pluginID, err)
	}
	return err
}

func (p *isolatedProvider) Search(ctx context.Context, query string, kind music.Kind, limit int) (tracks []music.Track, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	tracks, err = p.inner.Search(ctx, query, kind, limit)
	return tracks, p.observe(err)
}

func (p *isolatedProvider) Stream(ctx context.Context, t music.Track, q music.Quality) (st *music.Stream, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	st, err = p.inner.Stream(ctx, t, q)
	return st, p.observe(err)
}

func (p *isolatedProvider) Lyrics(ctx context.Context, t music.Track) (ly *music.Lyrics, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	ly, err = p.inner.Lyrics(ctx, t)
	return ly, p.observe(err)
}

func (p *isolatedProvider) Playlists(ctx context.Context) (pls []music.Playlist, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	pls, err = p.inner.Playlists(ctx)
	return pls, p.observe(err)
}

// Snapshot returns the most recent playback snapshot published by the host.
func (m *Manager) Snapshot() PlayerSnapshot {
	m.playerMu.RLock()
	snap := m.playerSnap
	m.playerMu.RUnlock()
	return snap
}

// UpdatePlayerSnapshot pushes playback state changes to any enabled `player:read` plugins.
func (m *Manager) UpdatePlayerSnapshot(next PlayerSnapshot) {
	m.playerMu.Lock()
	prev := m.playerSnap
	changed := prev != next
	trackChanged := prev.TrackID != next.TrackID
	m.playerSnap = next
	m.playerMu.Unlock()
	if !changed {
		return
	}
	for _, rt := range m.enabledRuntimes() {
		rt.NotifyPlayerSnapshot(trackChanged, next)
	}
}

// NotifyQueueChanged forwards queue updates to enabled plugins.
func (m *Manager) NotifyQueueChanged(queueLen int) {
	for _, rt := range m.enabledRuntimes() {
		rt.NotifyQueueChanged(queueLen)
	}
}

func (m *Manager) enabledRuntimes() []*Runtime {
	m.mu.RLock()
	var rts []*Runtime
	for _, id := range m.order {
		if mp := m.plugins[id]; mp != nil && mp.rt != nil && mp.info.Status == StatusEnabled {
			rts = append(rts, mp.rt)
		}
	}
	m.mu.RUnlock()
	return rts
}

// HasAuth reports whether sourceID currently has a registered plugin auth adapter.
func (m *Manager) HasAuth(sourceID string) bool {
	m.mu.RLock()
	_, ok := m.auths[sourceID]
	m.mu.RUnlock()
	return ok
}

func (m *Manager) authFor(sourceID string) (AuthAdapter, string, bool) {
	m.mu.RLock()
	reg, ok := m.auths[sourceID]
	m.mu.RUnlock()
	return reg.adapter, reg.pluginID, ok
}

// AuthStatus queries the current account authentication status for sourceID.
func (m *Manager) AuthStatus(ctx context.Context, sourceID string) (PluginAuthStatus, error) {
	ad, _, ok := m.authFor(sourceID)
	if !ok {
		return PluginAuthStatus{SourceID: sourceID}, music.ErrNotSupported
	}
	return ad.GetStatus(ctx)
}

// SetAuthCookie passes a raw cookie string to sourceID's plugin auth adapter.
func (m *Manager) SetAuthCookie(ctx context.Context, sourceID, rawCookie string) error {
	ad, _, ok := m.authFor(sourceID)
	if !ok {
		return music.ErrNotSupported
	}
	return ad.SetCookie(ctx, rawCookie)
}

// StartAuthQR initiates QR-code login for sourceID when supported.
func (m *Manager) StartAuthQR(ctx context.Context, sourceID string) (QRSession, error) {
	ad, _, ok := m.authFor(sourceID)
	if !ok {
		return QRSession{}, music.ErrNotSupported
	}
	return ad.StartQR(ctx)
}

// PollAuthQR checks QR-code login progress for sourceID.
func (m *Manager) PollAuthQR(ctx context.Context, sourceID, ticket string) (QRPollResult, error) {
	ad, _, ok := m.authFor(sourceID)
	if !ok {
		return QRPollResult{}, music.ErrNotSupported
	}
	return ad.PollQR(ctx, ticket)
}

// LogoutAuth clears plugin credentials for sourceID.
func (m *Manager) LogoutAuth(ctx context.Context, sourceID string) error {
	ad, _, ok := m.authFor(sourceID)
	if !ok {
		return music.ErrNotSupported
	}
	return ad.Logout(ctx)
}

func (p *isolatedProvider) PlaylistTracks(ctx context.Context, pl music.Playlist) (tracks []music.Track, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	tracks, err = p.inner.PlaylistTracks(ctx, pl)
	return tracks, p.observe(err)
}

func (p *isolatedProvider) SearchPaged(ctx context.Context, query string, kind music.Kind, limit, offset int) (res music.SearchPageResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	if paged, ok := p.inner.(music.PagedSearchProvider); ok {
		res, err = paged.SearchPaged(ctx, query, kind, limit, offset)
		return res, p.observe(err)
	}
	if offset > 0 {
		return music.SearchPageResult{}, nil
	}
	items, err := p.inner.Search(ctx, query, kind, limit)
	return music.SearchPageResult{Items: items}, p.observe(err)
}

func (p *isolatedProvider) Charts(ctx context.Context) (pls []music.Playlist, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = p.observe(fmt.Errorf("%w: %v", ErrPluginCrash, r))
		}
	}()
	cs, ok := p.inner.(music.ChartSource)
	if !ok {
		return nil, music.ErrNotSupported
	}
	pls, err = cs.Charts(ctx)
	return pls, p.observe(err)
}
