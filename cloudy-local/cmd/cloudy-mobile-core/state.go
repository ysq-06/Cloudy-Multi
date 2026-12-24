package main

import (
	"context"
	"encoding/json"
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

	"netease-music-mygo/internal/netease"
	"netease-music-mygo/internal/source/lx"
	"netease-music-mygo/internal/source/multi"
	"netease-music-mygo/internal/source/qq"
)

type mobileSettings struct {
	SourceQuality        map[string]string `json:"sourceQuality,omitempty"`
	Quality              string            `json:"quality"`
	QQQuality            string            `json:"qqQuality"`
	SearchSource         string            `json:"searchSource"`
	CrossSourceFallback  bool              `json:"crossSourceFallback"`
	DimVIPTracks         bool              `json:"dimVipTracks"`
	NeteaseSourceEnabled bool              `json:"neteaseSourceEnabled"`
	QQSourceEnabled      bool              `json:"qqSourceEnabled"`
	LXSourceEnabled      bool              `json:"lxSourceEnabled"`
	LXManualHealthCheck  bool              `json:"lxManualHealthCheck"`
	LXQualityBestMatch   bool              `json:"lxQualityBestMatch"`
	LXMirrorURL          string            `json:"lxMirrorUrl"`
	SourceOrder          []string          `json:"sourceOrder"`
}

type config struct {
	mobileSettings
	Entries []lx.Entry `json:"lxSources"`
}

func validMode(mode string) bool {
	return mode == multi.ModeAll || mode == multi.ModeQQ || mode == multi.ModeNetease
}

func validQuality(level string) bool {
	switch level {
	case "standard", "higher", "exhigh", "lossless", "hires", "best", "jymaster":
		return true
	}
	return false
}

func (m mobileSettings) valid() bool {
	for id, level := range m.SourceQuality {
		if strings.TrimSpace(id) == "" || !validQuality(level) {
			return false
		}
	}
	return validMode(m.SearchSource) && validQuality(m.Quality) &&
		(m.QQQuality == "best" || m.QQQuality == "standard" || m.QQQuality == "exhigh" || m.QQQuality == "lossless")
}

type authStatus struct {
	NeteaseSignedIn bool   `json:"neteaseSignedIn"`
	NeteaseUID      int64  `json:"neteaseUid"`
	NeteaseNickname string `json:"neteaseNickname"`
	NeteaseAvatar   string `json:"neteaseAvatar"`
	QQSignedIn      bool   `json:"qqSignedIn"`
}

type lxHealth struct {
	Checking    bool   `json:"checking"`
	Checked     bool   `json:"checked"`
	OK          bool   `json:"ok"`
	Label       string `json:"label"`
	ResolvedURL string `json:"resolvedUrl"`
}

type lxEntryView struct {
	CooldownSeconds int      `json:"cooldownSeconds,omitempty"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	BaseURL         string   `json:"baseUrl"`
	IsJSBridge      bool     `json:"isJsBridge"`
	Enabled         bool     `json:"enabled"`
	Platforms       []string `json:"platforms"`
	Health          lxHealth `json:"health"`
}

type coreState struct {
	bridge *multi.Bridge
	path   string

	// Config snapshots are immutable once published, including their slices.
	mu     sync.RWMutex
	cfg    config
	health map[string]lxHealth
	wake   chan struct{}
	probes sync.Mutex

	searchMu sync.Mutex // SetSearchMode and SearchPage are one operation
	mode     string
	streamMu [32]sync.Mutex // pair each stream with its synchronous route callback
	routes   sync.Map

	// Session changes are serialized per provider. Status reads never wait on HTTP.
	neteaseMu      sync.Mutex
	qqMu           sync.Mutex
	profile        *netease.Profile
	neteaseSession bool
	qqSession      qq.Session
	restoreDone    chan struct{}
}

func newCoreState(dir string) (*coreState, error) {
	s := &coreState{
		path: filepath.Join(dir, "settings.json"), bridge: multi.Default(), mode: multi.ModeAll,
		health: make(map[string]lxHealth), wake: make(chan struct{}, 1),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	s.bridge.SetLocalPlaylistPath(filepath.Join(dir, "aggregated-playlists.json"))
	s.bridge.LocalPlaylists() // restore the QQ synthetic IDs before the first stream
	s.bridge.SetCrossSourceFallback(func() bool { return s.snapshot().CrossSourceFallback })
	s.bridge.SetQQLevel(func() string { return s.snapshot().QQQuality })
	s.bridge.SetSourcePolicy(s.sourcePolicy)
	s.bridge.SetFastSearch(true)
	s.bridge.SetOnRoute(func(route multi.PlaybackRoute) { s.routes.Store(route.TrackID, route) })
	return s, nil
}

func (s *coreState) start(ctx context.Context) {
	done := make(chan struct{})
	s.restoreDone = done
	s.neteaseMu.Lock()
	restored := netease.RestoreSession()
	if restored {
		s.mu.Lock()
		s.neteaseSession = true
		s.mu.Unlock()
		go func() {
			defer s.neteaseMu.Unlock()
			defer close(done)
			if p, err := netease.Account(); err == nil && p != nil {
				s.setProfile(p)
			} else if err == nil {
				s.setProfile(nil)
			}
		}()
	} else {
		s.neteaseMu.Unlock()
		close(done)
	}
	s.qqMu.Lock()
	s.setQQ(qq.LoadSession())
	s.qqMu.Unlock()
	go s.monitor(ctx)
}

func (s *coreState) setProfile(p *netease.Profile) {
	s.mu.Lock()
	s.profile = p
	s.neteaseSession = p != nil
	s.mu.Unlock()
}

func (s *coreState) setQQ(session qq.Session) {
	if session.Expired(time.Now()) {
		session = qq.Session{}
	}
	if session.ExpiresAt.IsZero() {
		s.bridge.SetQQCookie(session.Cookie)
	} else {
		s.bridge.SetQQSession(session)
	}
	s.mu.Lock()
	s.qqSession = session
	s.mu.Unlock()
}

func (s *coreState) status() authStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := authStatus{QQSignedIn: s.qqSession.Cookie != "" && !s.qqSession.Expired(time.Now())}
	if p := s.profile; p != nil {
		st.NeteaseSignedIn = true
		st.NeteaseUID, st.NeteaseNickname, st.NeteaseAvatar = p.UserID, p.Nickname, p.AvatarURL
	} else if s.neteaseSession {
		st.NeteaseSignedIn = true
	}
	return st
}

// waitRestore waits until the startup session check has run, so handlers that
// need the listener's profile and UID do not answer with a half-restored state.
func (s *coreState) waitRestore(ctx context.Context) {
	done := s.restoreDone
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
	}
}

func (s *coreState) snapshot() config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *coreState) load() error {
	defaults := config{mobileSettings: mobileSettings{
		Quality: "exhigh", QQQuality: "exhigh", SearchSource: multi.ModeAll,
		CrossSourceFallback: true, DimVIPTracks: true, LXQualityBestMatch: true,
		NeteaseSourceEnabled: true, QQSourceEnabled: true,
	}, Entries: []lx.Entry{}}
	for _, path := range []string{s.path, s.path + ".bak"} {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		c := defaults
		if json.Unmarshal(raw, &c) != nil || strings.TrimSpace(string(raw)) == "null" || !c.valid() {
			continue
		}
		c.SourceOrder = lx.NormalizeSourceOrder(c.SourceOrder, c.Entries)
		s.cfg = c
		for _, e := range c.Entries {
			if e.LastHealthOK != nil {
				s.health[e.ID] = lxHealth{
					Checked: true,
					OK:      *e.LastHealthOK,
					Label:   e.LastHealthLabel,
				}
			}
		}
		if path != s.path {
			return writeFileAtomic(s.path, raw)
		}
		return nil
	}
	defaults.SourceOrder = lx.NormalizeSourceOrder(nil, nil)
	s.cfg = defaults
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Commit disk and memory together. Never rotate a damaged file over a good backup.
func (s *coreState) saveLocked(c config) error {
	c.SourceOrder = lx.NormalizeSourceOrder(c.SourceOrder, c.Entries)
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(s.path); err == nil {
		if json.Valid(old) {
			if err := writeFileAtomic(s.path+".bak", old); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := writeFileAtomic(s.path, raw); err != nil {
		return err
	}
	s.cfg = c
	return nil
}

func (s *coreState) update(edit func(*config) error) (config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cfg
	c.SourceQuality = maps.Clone(c.SourceQuality)
	c.Entries = slices.Clone(c.Entries)
	c.SourceOrder = slices.Clone(c.SourceOrder)
	if err := edit(&c); err != nil {
		return config{}, err
	}
	old := s.cfg
	if err := s.saveLocked(c); err != nil {
		return config{}, err
	}
	s.bridge.InvalidateMobileRoutes()
	changed := c.LXMirrorURL != old.LXMirrorURL
	for _, e := range old.Entries {
		i := c.index(e.ID)
		if i < 0 || c.LXMirrorURL != old.LXMirrorURL || !sameSource(e, c.Entries[i]) {
			delete(s.health, e.ID)
			s.bridge.ResetLXCircuit(e.ID)
			changed = true
		}
	}
	if changed || len(c.Entries) != len(old.Entries) || old.LXManualHealthCheck != c.LXManualHealthCheck || old.LXSourceEnabled != c.LXSourceEnabled {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return s.cfg, nil
}

func sameSource(a, b lx.Entry) bool {
	return a.BaseURL == b.BaseURL && a.APIKey == b.APIKey && a.Script == b.Script
}

func (c config) index(id string) int {
	return slices.IndexFunc(c.Entries, func(e lx.Entry) bool { return e.ID == id })
}

func (c *config) upsert(e lx.Entry) string {
	i := c.index(e.ID)
	if i < 0 {
		i = slices.IndexFunc(c.Entries, func(old lx.Entry) bool {
			return e.Script != "" && old.Script != "" && old.Name == e.Name || e.BaseURL != "" && sameSource(old, e)
		})
	}
	if i >= 0 {
		old := c.Entries[i]
		e.ID = old.ID
		if len(e.Platforms) == 0 && sameSource(old, e) {
			e.Platforms = old.Platforms
		}
		c.Entries[i] = e
	} else {
		if e.ID == "" || e.ID == lx.SourceNetease || e.ID == lx.SourceQQ {
			for n := 1; ; n++ {
				e.ID = fmt.Sprintf("lx-%d", n)
				if c.index(e.ID) < 0 {
					break
				}
			}
		}
		c.Entries = append(c.Entries, e)
	}
	return e.ID
}

func (s *coreState) sourcePolicy() multi.SourcePolicy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cfg
	neteaseSignedIn := s.profile != nil
	qqSignedIn := s.qqSession.Cookie != "" && !s.qqSession.Expired(time.Now())
	hasEnabledLX := false
	p := multi.SourcePolicy{
		Order: c.SourceOrder, LXSources: c.Entries, LXEnabled: c.LXSourceEnabled,
		LXQualityBestMatch: c.LXQualityBestMatch, Unavailable: make(map[string]bool),
		ResolvedURLs: make(map[string]string), SupportedPlatforms: make(map[string][]string),
	}
	for _, e := range c.Entries {
		h := s.health[e.ID]
		unavail := h.Checked && !h.OK
		p.Unavailable[e.ID] = unavail
		p.ResolvedURLs[e.ID] = h.ResolvedURL
		p.SupportedPlatforms[e.ID] = e.Platforms
		if c.LXSourceEnabled && e.Enabled && !unavail {
			hasEnabledLX = true
		}
	}
	p.Unavailable[lx.SourceNetease] = !c.NeteaseSourceEnabled || (!neteaseSignedIn && hasEnabledLX)
	p.Unavailable[lx.SourceQQ] = !c.QQSourceEnabled || (!qqSignedIn && hasEnabledLX)
	return p
}

func (s *coreState) sources() ([]string, []lxEntryView) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	views := make([]lxEntryView, 0, len(s.cfg.Entries))
	for _, e := range s.cfg.Entries {
		views = append(views, lxEntryView{
			ID: e.ID, Name: e.Name, BaseURL: e.BaseURL, IsJSBridge: e.Script != "", Enabled: e.Enabled,
			Platforms: append([]string{}, e.Platforms...), Health: s.health[e.ID], CooldownSeconds: s.bridge.MobileCooldownSeconds(e.ID),
		})
	}
	return s.cfg.SourceOrder, views
}

func (s *coreState) monitor(ctx context.Context) {
	for {
		var tick <-chan time.Time
		if c := s.snapshot(); !c.LXManualHealthCheck && c.LXSourceEnabled && len(c.Entries) > 0 {
			if err := s.checkHealth(ctx, "", true); err != nil && ctx.Err() == nil {
				log.Printf("LX health: %v", err)
			}
			tick = time.After(10 * time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick:
		}
	}
}

func (s *coreState) checkHealth(ctx context.Context, id string, auto bool) error {
	s.probes.Lock()
	defer s.probes.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	c := s.cfg
	if auto && (c.LXManualHealthCheck || !c.LXSourceEnabled) {
		s.mu.Unlock()
		return nil
	}
	var targets []lx.Entry
	for _, e := range c.Entries {
		if id == "" || e.ID == id {
			targets = append(targets, e)
			h := s.health[e.ID]
			h.Checking = true
			s.health[e.ID] = h
		}
	}
	s.mu.Unlock()

	results := make([]lx.HealthResult, len(targets))
	var wg sync.WaitGroup
	for worker := range min(4, len(targets)) {
		wg.Go(func() {
			for i := worker; i < len(targets) && ctx.Err() == nil; i += 4 {
				results[i] = lx.CheckHealthWithMirrors(ctx, targets[i], c.LXMirrorURL)
			}
		})
	}
	wg.Wait()

	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	changed := false
	for i, e := range targets {
		j := next.index(e.ID)
		if j < 0 || c.LXMirrorURL != next.LXMirrorURL || !sameSource(next.Entries[j], e) {
			continue // deleted or replaced during the probe
		}
		h := s.health[e.ID]
		h.Checking = false
		if ctx.Err() == nil {
			r := results[i]
			label := r.Label
			if !r.OK && r.Err != "" {
				label = formatHealthFailureLabel(r.Err)
			}
			h = lxHealth{Checked: true, OK: r.OK, Label: label, ResolvedURL: r.ResolvedURL}
			if !auto && r.OK {
				s.bridge.ResetLXCircuit(e.ID)
			}
			ps := lx.NormalizePlatforms(r.Platforms)
			okVal := r.OK
			healthChanged := next.Entries[j].LastHealthOK == nil || *next.Entries[j].LastHealthOK != okVal || next.Entries[j].LastHealthLabel != label
			platChanged := r.OK && len(ps) > 0 && !slices.Equal(next.Entries[j].Platforms, ps)
			if healthChanged || platChanged {
				if !changed {
					next.Entries = slices.Clone(next.Entries)
					changed = true
				}
				next.Entries[j].LastHealthOK = &okVal
				next.Entries[j].LastHealthLabel = label
				if platChanged {
					next.Entries[j].Platforms = ps
				}
			}
		}
		s.health[e.ID] = h
	}
	if changed {
		return s.saveLocked(next)
	}
	return ctx.Err()
}

func formatHealthFailureLabel(errMsg string) string {
	lower := strings.ToLower(strings.TrimSpace(errMsg))
	switch {
	case strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timeout"):
		return "不可用 · 超时"
	case strings.Contains(lower, "no such host"):
		return "不可用 · DNS 失败"
	case strings.Contains(lower, "x509") || strings.Contains(lower, "tls"):
		return "不可用 · 证书错误"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "eof"):
		return "不可用 · 连接失败"
	default:
		cleaned := strings.TrimSpace(strings.TrimPrefix(errMsg, "lx: "))
		if cleaned == "" {
			return "不可用"
		}
		runes := []rune(cleaned)
		if len(runes) > 28 {
			cleaned = string(runes[:28]) + "…"
		}
		return "不可用 · " + cleaned
	}
}
