package plugin

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/legacymusic"
)

const (
	maxCommandsPerPlugin     = 16
	maxTrackActionsPerPlugin = 16
)

type PluginCommand struct {
	FullID, PluginID, ID, Title, Description string
	Run                                      func(context.Context) error
}

type PluginTrackAction struct {
	FullID, PluginID, ID, Label string
	Run                         func(context.Context, HostTrack) error
}

type commandRegistration struct{ *PluginCommand }
type trackActionRegistration struct{ *PluginTrackAction }

func (m *Manager) registerCommand(cmd PluginCommand) Disposable {
	m.mu.Lock()
	m.commands[cmd.FullID] = commandRegistration{&cmd}
	m.mu.Unlock()
	return DisposableFunc(func() {
		m.mu.Lock()
		if m.commands[cmd.FullID].PluginCommand == &cmd {
			delete(m.commands, cmd.FullID)
		}
		m.mu.Unlock()
	})
}

func (m *Manager) registerTrackAction(action PluginTrackAction) Disposable {
	m.mu.Lock()
	m.trackActions[action.FullID] = trackActionRegistration{&action}
	m.mu.Unlock()
	return DisposableFunc(func() {
		m.mu.Lock()
		if m.trackActions[action.FullID].PluginTrackAction == &action {
			delete(m.trackActions, action.FullID)
		}
		m.mu.Unlock()
	})
}

// Commands returns a stable snapshot ordered by fully qualified ID.
func (m *Manager) Commands() []PluginCommand {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PluginCommand, 0, len(m.commands))
	for _, id := range slices.Sorted(maps.Keys(m.commands)) {
		out = append(out, *m.commands[id].PluginCommand)
	}
	return out
}

func (m *Manager) RunCommand(ctx context.Context, fullID string) error {
	m.mu.RLock()
	cmd, ok := m.commands[fullID]
	m.mu.RUnlock()
	if !ok {
		return music.ErrNotSupported
	}
	return cmd.Run(ctx)
}

// TrackActions returns a stable snapshot ordered by fully qualified ID.
func (m *Manager) TrackActions() []PluginTrackAction {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PluginTrackAction, 0, len(m.trackActions))
	for _, id := range slices.Sorted(maps.Keys(m.trackActions)) {
		out = append(out, *m.trackActions[id].PluginTrackAction)
	}
	return out
}

func (m *Manager) RunTrackAction(ctx context.Context, fullID string, track HostTrack) error {
	m.mu.RLock()
	action, ok := m.trackActions[fullID]
	m.mu.RUnlock()
	if !ok {
		return music.ErrNotSupported
	}
	return action.Run(ctx, track)
}

func (r *Runtime) bindCommands(vm *goja.Runtime, ui *goja.Object) {
	bind := r.hostBinder(vm, ui, PermUICommands)
	pluginID := r.opts.Manifest.ID
	type descriptor struct{ ID, Title, Description, Label string }
	parse := func(c goja.FunctionCall) (descriptor, *goja.Object) {
		desc := hostArg[descriptor](vm, c.Argument(0))
		desc.ID = strings.TrimSpace(desc.ID)
		if desc.ID == "" {
			panic(vm.NewTypeError("descriptor.id is required"))
		}
		if _, ok := goja.AssertFunction(c.Argument(1)); !ok {
			panic(vm.NewTypeError("callback function required"))
		}
		// Use the existing timeout and promise handling for adapter calls.
		target := vm.NewObject()
		_ = target.Set("run", c.Argument(1))
		return desc, target
	}
	track := func(d Disposable, onDispose func()) *goja.Object {
		if d == nil {
			panic(hostError(vm, music.ErrNotSupported))
		}
		dispose := sync.OnceFunc(func() {
			d.Dispose()
			if onDispose != nil {
				onDispose()
			}
		})
		r.bag.Add(DisposableFunc(dispose))
		obj := vm.NewObject()
		_ = obj.Set("dispose", dispose)
		return obj
	}
	bind("registerCommand", r.opts.RegisterCommand != nil, func(c goja.FunctionCall) (any, error) {
		desc, target := parse(c)
		if strings.TrimSpace(desc.Title) == "" {
			panic(vm.NewTypeError("descriptor.title is required"))
		}
		fullID := pluginID + ":" + desc.ID
		r.timerMu.Lock()
		if r.activeCommands == nil {
			r.activeCommands = make(map[string]bool)
		}
		if !r.activeCommands[fullID] && len(r.activeCommands) >= maxCommandsPerPlugin {
			r.timerMu.Unlock()
			return nil, ErrQuotaExceeded
		}
		r.activeCommands[fullID] = true
		r.timerMu.Unlock()

		reg := r.opts.RegisterCommand(PluginCommand{
			FullID: fullID, PluginID: pluginID, ID: desc.ID, Title: desc.Title, Description: desc.Description,
			Run: func(ctx context.Context) error {
				_, err := r.CallObjectMethod(ctx, target, "run")
				return err
			},
		})
		return track(reg, func() {
			r.timerMu.Lock()
			delete(r.activeCommands, fullID)
			r.timerMu.Unlock()
		}), nil
	})
	bind("registerTrackAction", r.opts.RegisterTrackAction != nil, func(c goja.FunctionCall) (any, error) {
		desc, target := parse(c)
		if strings.TrimSpace(desc.Label) == "" {
			panic(vm.NewTypeError("descriptor.label is required"))
		}
		fullID := pluginID + ":" + desc.ID
		r.timerMu.Lock()
		if r.activeActions == nil {
			r.activeActions = make(map[string]bool)
		}
		if !r.activeActions[fullID] && len(r.activeActions) >= maxTrackActionsPerPlugin {
			r.timerMu.Unlock()
			return nil, ErrQuotaExceeded
		}
		r.activeActions[fullID] = true
		r.timerMu.Unlock()

		reg := r.opts.RegisterTrackAction(PluginTrackAction{
			FullID: fullID, PluginID: pluginID, ID: desc.ID, Label: desc.Label,
			Run: func(ctx context.Context, t HostTrack) error {
				_, err := r.CallObjectMethod(ctx, target, "run", hostValue(t))
				return err
			},
		})
		return track(reg, func() {
			r.timerMu.Lock()
			delete(r.activeActions, fullID)
			r.timerMu.Unlock()
		}), nil
	})
}
