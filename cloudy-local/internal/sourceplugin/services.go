package plugin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MoeForge/moejs"

	"netease-music-mygo/internal/music"
)

// ErrSecretNotFound is what the keyring adapter returns for an absent key.
var ErrSecretNotFound = errors.New("plugin secret not found")

type Secrets interface {
	Get(key string) ([]byte, error)
	Set(key string, v []byte) error
	Delete(key string) error
}
type PlayerState struct {
	Track      music.Ref `json:"track"`
	PositionMS int64     `json:"positionMs"`
	Playing    bool      `json:"playing"`
}

// Secrets and PlayerState run on the event loop. They must not block or
// call back into the plugin. Emit runs asynchronously on a separate goroutine.
type Host struct {
	Sources *music.Sources
	// Register lets the host keep a reserved source installed but inactive.
	Register    func(*Plugin) bool
	Secrets     Secrets
	PlayerState func() PlayerState
	Emit        func(pluginID, topic string, data json.RawMessage)
	Language    func() string
}

func (p *Plugin) services(v *vm, h map[string]any) {
	for _, name := range p.manifest.Cloudy.Services {
		switch name {
		case "secrets":
			if p.host.Secrets != nil {
				h[name] = map[string]any{"get": v.native(p.secret("get")), "set": v.native(p.secret("set")), "remove": v.native(p.secret("remove"))}
			}
		case "upload":
			h[name] = map[string]any{"info": v.native(p.uploadService(v, false)), "post": v.native(p.uploadService(v, true))}
		case "files":
			h[name] = map[string]any{"read": v.native(p.file(false)), "write": v.native(p.file(true)), "readUpload": v.native(v.readUpload)}
		case "playerState":
			if p.host.PlayerState != nil {
				h[name] = v.native(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
					b, err := json.Marshal(p.host.PlayerState())
					if err != nil {
						return moejs.Undefined(), err
					}
					return v.rt.ParseJSON(b)
				})
			}
		case "audioClip":
			h[name] = v.native(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), music.ErrUnsupported
			})
		case "emit":
			if p.host.Emit != nil {
				h[name] = v.native(func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
					b, err := v.rt.AppendJSON(nil, moejs.Arg(a, 1))
					if err == nil {
						p.emit(event{moejs.Arg(a, 0).String(), b})
					}
					return moejs.Undefined(), err
				})
			}
		}
	}
}

// SecretKey gives the host the same key as host.secrets for a migration.
func (p *Plugin) SecretKey(name string) string {
	prefix := "plugin:" + p.manifest.ID + ":" + filepath.Base(p.data) + ":"
	if p.localInstall != "" {
		prefix = "local:" + p.localInstall + ":" + prefix
	}
	return prefix + name
}

func (p *Plugin) secret(op string) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		name := moejs.Arg(a, 0).String()
		key := p.SecretKey(name)
		s := p.host.Secrets
		switch op {
		case "set":
			if err := p.rememberSecret(name); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Undefined(), s.Set(key, []byte(moejs.Arg(a, 1).String()))
		case "remove":
			return moejs.Undefined(), s.Delete(key)
		}
		b, err := s.Get(key)
		if errors.Is(err, ErrSecretNotFound) {
			return moejs.Undefined(), nil
		}
		if b == nil {
			return moejs.Undefined(), err
		}
		return moejs.String(string(b)), err
	}
}

// Keep files apart from granted.json and the host's other records.
func (p *Plugin) file(write bool) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		name := moejs.Arg(a, 0).String()
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			return moejs.Undefined(), fs.ErrInvalid
		}
		data, err := os.OpenRoot(p.data)
		if err != nil {
			return moejs.Undefined(), err
		}
		defer data.Close()
		if err = data.MkdirAll("files", 0700); err != nil {
			return moejs.Undefined(), err
		}
		root, err := data.OpenRoot("files")
		if err != nil {
			return moejs.Undefined(), err
		}
		defer root.Close()
		if write {
			if err = root.MkdirAll(filepath.Dir(name), 0700); err == nil {
				err = root.WriteFile(name, []byte(moejs.Arg(a, 1).String()), 0600)
			}
			return moejs.Undefined(), err
		}
		b, err := root.ReadFile(name)
		return moejs.String(string(b)), err
	}
}

// Only the song the caller picked can be read, and only during upload.
func (v *vm) readUpload(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
	u, ok := v.uploads[moejs.Arg(a, 0).String()]
	if !ok || u.modern || !u.begin() {
		return moejs.Undefined(), fs.ErrPermission
	}
	defer u.workers.Done()
	defer u.busy.Store(false)
	var offset int64
	if err := v.rt.ToGoInto(moejs.Arg(a, 1), &offset); err != nil {
		return moejs.Undefined(), err
	}
	buf := make([]byte, 256<<10)
	n, err := io.NewSectionReader(u.file, 0, u.initial.Size()).ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return moejs.Undefined(), err
	}
	if n > 0 {
		u.report(offset + int64(n))
	}
	return moejs.String(base64.StdEncoding.EncodeToString(buf[:n])), nil
}

type event struct {
	topic string
	data  json.RawMessage
}

func (p *Plugin) emit(e event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	select {
	case p.events <- e:
	default:
		log.Printf("plugin %s: event queue full, dropping %s", p.manifest.ID, e.topic)
	}
}

// Keyrings cannot enumerate a plugin's keys. Keep names only, before writing
// any value, so even an interrupted write can be cleaned up.
func (p *Plugin) secretNames() ([]string, error) {
	b, err := os.ReadFile(filepath.Join(p.data, "secret-names.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	err = json.Unmarshal(b, &names)
	return names, err
}

func (p *Plugin) rememberSecret(name string) error {
	p.secretMu.Lock()
	defer p.secretMu.Unlock()
	names, err := p.secretNames()
	if err != nil || slices.Contains(names, name) {
		return err
	}
	return p.writeJSON("secret-names.json", append(names, name))
}

// ClearData follows a successful Remove, after all calls have stopped.
// Delete only this origin's data. Migrated logins predate the names file.
func (p *Plugin) ClearData() error {
	names, err := p.secretNames()
	if err != nil {
		return err
	}
	if p.host.Secrets != nil {
		if !slices.Contains(names, "session") {
			names = append(names, "session")
		}
		for _, name := range names {
			if err := p.host.Secrets.Delete(p.SecretKey(name)); err != nil && !errors.Is(err, ErrSecretNotFound) {
				return err
			}
		}
	}
	return os.RemoveAll(p.data)
}
