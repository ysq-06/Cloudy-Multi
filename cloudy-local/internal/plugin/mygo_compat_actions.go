package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

func (m *Manager) mygoRuntimeOf(pluginID string) *MyGoRuntime {
	m.mu.RLock()
	mp := m.plugins[pluginID]
	var mr *MyGoRuntime
	if mp != nil {
		mr = mp.mygoRt
	}
	m.mu.RUnlock()
	return mr
}

// HasMyGoExport reports whether a loaded mygo-compat plugin exports name.
func (m *Manager) HasMyGoExport(pluginID, name string) bool {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return false
	}
	return mr.exports[name]
}

// MyGoSignInMethods returns declared signInMethods for a loaded mygo-compat plugin.
func (m *Manager) MyGoSignInMethods(pluginID string) []MyGoSignInMethod {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return nil
	}
	return append([]MyGoSignInMethod(nil), mr.mg.Cloudy.SignInMethods...)
}

// CallMyGoAction invokes a mygo-compat plugin's exported action({ key }) handler.
func (m *Manager) CallMyGoAction(ctx context.Context, pluginID, key string) (string, error) {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return "", music.ErrNotSupported
	}
	raw, err := mr.CallExport(ctx, "action", map[string]any{"key": key})
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "undefined" {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, nil
	}
	return trimmed, nil
}

// CallMyGoSetSetting notifies a mygo-compat plugin's setSetting({ key, value }) export.
func (m *Manager) CallMyGoSetSetting(ctx context.Context, pluginID, key, value string) error {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil || !mr.exports["setSetting"] {
		return nil
	}
	_, err := mr.CallExport(ctx, "setSetting", map[string]any{"key": key, "value": value})
	if errors.Is(err, music.ErrNotSupported) {
		return nil
	}
	return err
}

// CallMyGoAccount queries account() on a loaded mygo-compat plugin.
func (m *Manager) CallMyGoAccount(ctx context.Context, pluginID string) (PluginAuthStatus, error) {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return PluginAuthStatus{SourceID: pluginID}, music.ErrNotSupported
	}
	raw, err := mr.CallExport(ctx, "account", map[string]any{})
	if err != nil {
		if errors.Is(err, music.ErrNotSupported) {
			return PluginAuthStatus{SourceID: pluginID}, nil
		}
		return PluginAuthStatus{SourceID: pluginID, Error: err.Error()}, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "undefined" {
		return PluginAuthStatus{SourceID: pluginID, LoggedIn: false}, nil
	}
	var acct struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		ImageURL string `json:"imageUrl"`
	}
	if err := json.Unmarshal(raw, &acct); err != nil {
		return PluginAuthStatus{SourceID: pluginID, Error: err.Error()}, err
	}
	if strings.TrimSpace(acct.ID) == "" && strings.TrimSpace(acct.Name) == "" {
		return PluginAuthStatus{SourceID: pluginID, LoggedIn: false}, nil
	}
	return PluginAuthStatus{
		SourceID:    pluginID,
		LoggedIn:    true,
		AccountName: acct.Name,
		AvatarURL:   acct.ImageURL,
	}, nil
}

// CallMyGoSignIn runs signIn({ method, signal }) on a loaded mygo-compat plugin,
// streaming QR/scan prompts to onPrompt until completion or ctx cancellation.
func (m *Manager) CallMyGoSignIn(ctx context.Context, pluginID, method string, onPrompt func(MyGoSignInPrompt)) (PluginAuthStatus, error) {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return PluginAuthStatus{SourceID: pluginID}, music.ErrNotSupported
	}
	mr.signInMu.Lock()
	mr.onSignInPrompt = onPrompt
	mr.signInMu.Unlock()
	defer func() {
		mr.signInMu.Lock()
		mr.onSignInPrompt = nil
		mr.signInMu.Unlock()
	}()
	args := map[string]any{}
	if strings.TrimSpace(method) != "" {
		args["method"] = strings.TrimSpace(method)
	}
	raw, err := mr.CallExport(ctx, "signIn", args)
	if err != nil {
		return PluginAuthStatus{SourceID: pluginID, Error: err.Error()}, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" && trimmed != "null" && trimmed != "undefined" {
		var acct struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			ImageURL string `json:"imageUrl"`
		}
		if json.Unmarshal(raw, &acct) == nil && (acct.ID != "" || acct.Name != "") {
			return PluginAuthStatus{
				SourceID:    pluginID,
				LoggedIn:    true,
				AccountName: acct.Name,
				AvatarURL:   acct.ImageURL,
			}, nil
		}
	}
	return m.CallMyGoAccount(ctx, pluginID)
}

// CallMyGoSignOut runs signOut() on a loaded mygo-compat plugin.
func (m *Manager) CallMyGoSignOut(ctx context.Context, pluginID string) error {
	mr := m.mygoRuntimeOf(pluginID)
	if mr == nil {
		return music.ErrNotSupported
	}
	_, err := mr.CallExport(ctx, "signOut", map[string]any{})
	if errors.Is(err, music.ErrNotSupported) {
		return nil
	}
	return err
}
