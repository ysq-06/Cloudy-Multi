package plugin

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/legacymusic/lrc"
)

const mygoMemoryLimit = 256 << 20

// MyGoPermissions declares network and process capabilities requested by a `plugin.json` module.
type MyGoPermissions struct {
	Network []string     `json:"network,omitempty"`
	Process MyGoPrograms `json:"process,omitempty"`
}

// MyGoPrograms handles upstream's `"process": true | ["bin/..."]` JSON encoding.
type MyGoPrograms []string

func (ps *MyGoPrograms) UnmarshalJSON(b []byte) error {
	var all bool
	if err := json.Unmarshal(b, &all); err == nil {
		*ps = nil
		if all {
			*ps = MyGoPrograms{"*"}
		}
		return nil
	}
	var names []string
	if err := json.Unmarshal(b, &names); err != nil {
		return errors.New("plugin.json: process must be a string list or boolean")
	}
	*ps = names
	return nil
}

// MyGoRequestHeaders describes host-injected headers declared in `plugin.json`.
type MyGoRequestHeaders struct {
	Hosts   []string          `json:"hosts"`
	Kinds   []string          `json:"kinds,omitempty"`
	Headers map[string]string `json:"headers"`
}

// MyGoSettingOption mirrors upstream's option entry inside `plugin.json`.
type MyGoSettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// MyGoSetting mirrors upstream's setting entry inside `plugin.json`.
type MyGoSetting struct {
	Key     string              `json:"key"`
	Label   string              `json:"label"`
	Help    string              `json:"help,omitempty"`
	Type    string              `json:"type,omitempty"`
	Button  string              `json:"button,omitempty"`
	Accept  []string            `json:"accept,omitempty"`
	Options []MyGoSettingOption `json:"options,omitempty"`
}

// MyGoSignInMethod mirrors `cloudy.signInMethods` in `plugin.json`.
type MyGoSignInMethod struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// MyGoSignInPrompt mirrors `host.signInPrompt` payloads during plugin sign-in.
type MyGoSignInPrompt struct {
	QR      string `json:"qr,omitempty"`
	QRImage string `json:"qrImage,omitempty"`
	Text    string `json:"text,omitempty"`
	Name    string `json:"name,omitempty"`
	Avatar  string `json:"avatar,omitempty"`
	Scanned bool   `json:"scanned,omitempty"`
}

var mygoIDRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}[a-z0-9]$`)

// MyGoQuality describes a quality option declared in `plugin.json` `cloudy.qualities`.
type MyGoQuality struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// MyGoCloudyMeta captures optional `cloudy` metadata in `plugin.json`.
type MyGoCloudyMeta struct {
	API           int                `json:"api,omitempty"`
	MinVersion    string             `json:"minVersion,omitempty"`
	Color         string             `json:"color,omitempty"`
	SignInMethods []MyGoSignInMethod `json:"signInMethods,omitempty"`
	Qualities     []MyGoQuality      `json:"qualities,omitempty"`
	Services      []string           `json:"services,omitempty"`
	Claims        string             `json:"claims,omitempty"`
}

// MyGoManifest represents an upstream mygo-music / nya-owo/cloudy `plugin.json` descriptor.
type MyGoManifest struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Version        string               `json:"version,omitempty"`
	Description    string               `json:"description,omitempty"`
	Author         string               `json:"author,omitempty"`
	Playback       string               `json:"playback,omitempty"`
	Main           string               `json:"main,omitempty"`
	Icon           string               `json:"icon,omitempty"`
	MinAppVersion  string               `json:"minAppVersion,omitempty"`
	Permissions    MyGoPermissions      `json:"permissions,omitempty"`
	RequestHeaders []MyGoRequestHeaders `json:"requestHeaders,omitempty"`
	Settings       []MyGoSetting        `json:"settings,omitempty"`
	Cloudy         MyGoCloudyMeta       `json:"cloudy,omitempty"`
}

// ParseMyGoManifest reads `plugin.json` and adapts it into a Cloudy Manifest so it participates
// uniformly in scanning, permission disclosure, provenance, enable/disable, and cleanup.
func ParseMyGoManifest(path string) (MyGoManifest, Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return MyGoManifest{}, Manifest{}, err
	}
	var mg MyGoManifest
	if err := json.Unmarshal(raw, &mg); err != nil {
		return MyGoManifest{}, Manifest{}, fmt.Errorf("%w: parse plugin.json: %v", ErrInvalidManifest, err)
	}
	mg.ID = strings.TrimSpace(mg.ID)
	if !mygoIDRegexp.MatchString(mg.ID) || strings.Contains(mg.ID, "..") || strings.EqualFold(mg.ID, "local") {
		return MyGoManifest{}, Manifest{}, fmt.Errorf("%w: invalid plugin.json id %q", ErrInvalidManifest, mg.ID)
	}
	if strings.TrimSpace(mg.Name) == "" {
		mg.Name = mg.ID
	}
	if strings.TrimSpace(mg.Version) == "" {
		mg.Version = "1.0.0"
	}
	if strings.TrimSpace(mg.Main) == "" {
		mg.Main = "index.js"
	}
	if mg.Cloudy.API > 1 {
		return MyGoManifest{}, Manifest{}, fmt.Errorf("%w: unsupported cloudy api %d", ErrInvalidManifest, mg.Cloudy.API)
	}
	entryClean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(mg.Main))))
	if entryClean == "." || entryClean == "" || strings.HasPrefix(entryClean, "../") || strings.HasPrefix(entryClean, "/") {
		return MyGoManifest{}, Manifest{}, fmt.Errorf("%w: invalid main entry %q", ErrInvalidManifest, mg.Main)
	}

	var perms []string
	if len(mg.Permissions.Network) > 0 {
		perms = append(perms, PermNetworkHTTP)
	}
	perms = append(perms, PermSourceRegister, PermStorageLocal, PermSecretsLocal)

	var cfgSchema []ConfigField
	for _, st := range mg.Settings {
		if strings.TrimSpace(st.Key) == "" {
			continue
		}
		typ := "string"
		switch strings.ToLower(strings.TrimSpace(st.Type)) {
		case "boolean":
			typ = "boolean"
		case "password":
			typ = "secret"
		case "select":
			typ = "select"
		case "action":
			typ = "action"
		case "file":
			typ = "file"
		}
		var opts []ConfigOption
		for _, o := range st.Options {
			opts = append(opts, ConfigOption{Value: o.Value, Label: o.Label})
		}
		lbl := strings.TrimSpace(st.Label)
		if lbl == "" {
			lbl = st.Key
		}
		cfgSchema = append(cfgSchema, ConfigField{
			Key:         st.Key,
			Type:        typ,
			Label:       lbl,
			Description: st.Help,
			Button:      strings.TrimSpace(st.Button),
			Accept:      append([]string(nil), st.Accept...),
			Options:     opts,
		})
	}

	desc := strings.TrimSpace(mg.Description)
	if desc == "" {
		desc = "兼容 mygo-music / Cloudy 1.5.5 plugin.json 扩展音源"
	}
	var qualities []string
	for _, q := range mg.Cloudy.Qualities {
		if qid := strings.TrimSpace(q.ID); qid != "" && !slices.Contains(qualities, qid) {
			qualities = append(qualities, qid)
		}
	}
	if len(qualities) == 0 {
		qualities = []string{"standard", "high", "lossless"}
	}
	m := Manifest{
		SchemaVersion:    1,
		APIVersion:       CurrentAPIVersion,
		ID:               mg.ID,
		Name:             strings.TrimSpace(mg.Name),
		Version:          strings.TrimSpace(mg.Version),
		Description:      desc,
		Author:           strings.TrimSpace(mg.Author),
		Kind:             "community",
		Color:            strings.TrimSpace(mg.Cloudy.Color),
		ActivationEvents: []string{"onStartup"},
		Main:             entryClean,
		CompatFormat:     "mygo",
		Permissions:      perms,
		AllowedHosts:     append([]string(nil), mg.Permissions.Network...),
		ConfigSchema:     cfgSchema,
		Contributes: Contributions{
			Sources: []SourceContribution{{
				ID:           mg.ID,
				Name:         strings.TrimSpace(mg.Name),
				Label:        strings.ToUpper(mg.ID),
				Detail:       desc,
				Qualities:    qualities,
				Capabilities: []string{"search", "stream", "lyrics", "playlist"},
			}},
		},
	}
	return mg, m, nil
}

const mygoHelperBody = `
const fail = (e) => {
  const isObject = e !== null && typeof e === "object";
  const code = String((isObject && e.code) || "");
  bad(code, isObject ? String(e.message || "") : String(e));
};
try {
  const controller = new AbortController();
  Object.defineProperty(arg, "signal", {value: controller.signal});
  Promise.resolve(fn(arg)).then((r) => ok(r === undefined ? null : r), fail);
  return () => controller.abort();
} catch (e) {
  fail(e);
}
`

var mygoHelperScript = func() *moejs.Script {
	s, err := moejs.CompileFunction("mygo-host-call", "fn, arg, ok, bad", mygoHelperBody, moejs.FunctionOptions{})
	if err != nil {
		panic(err)
	}
	return s
}()

// MyGoRuntime runs an upstream `plugin.json` ESM/TS plugin inside an isolated MoeJS runtime + event loop.
type MyGoRuntime struct {
	opts        RuntimeOptions
	mg          MyGoManifest
	bag         *DisposableBag
	storage     *Storage
	secrets     *SecretStore
	rt          *moejs.Runtime
	loop        *eventloop.Loop
	api         *webapi.API
	helper      moejs.Value
	exports     map[string]bool
	stopped        chan struct{}
	closed         atomic.Bool
	callTimeout    time.Duration
	signInMu       sync.Mutex
	onSignInPrompt func(MyGoSignInPrompt)
}

// NewMyGoRuntime boots a MoeJS ES module runtime for a `plugin.json` plugin and mounts its source adapter.
func NewMyGoRuntime(opts RuntimeOptions) (*MyGoRuntime, error) {
	mgPath := filepath.Join(opts.Dir, "plugin.json")
	mg, _, err := ParseMyGoManifest(mgPath)
	if err != nil {
		return nil, err
	}
	entryPath := filepath.Join(opts.Dir, filepath.FromSlash(opts.Manifest.Main))
	srcBytes, err := os.ReadFile(entryPath)
	if err != nil {
		return nil, err
	}
	compile := moejs.Compile
	if strings.HasSuffix(strings.ToLower(opts.Manifest.Main), ".ts") {
		compile = moejs.CompileTS
	}
	mod, err := compile(opts.Manifest.Main, string(srcBytes))
	if err != nil {
		return nil, fmt.Errorf("plugin.json compile %s: %w", opts.Manifest.Main, err)
	}

	timeout := opts.CallTimeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}

	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: mygoMemoryLimit})
	loop, err := eventloop.New(rt, eventloop.Options{
		OnError: func(err error) { log.Printf("[plugin:%s][moejs] %v", opts.Manifest.ID, err) },
	})
	if err != nil {
		return nil, err
	}

	mr := &MyGoRuntime{
		opts:        opts,
		mg:          mg,
		bag:         &DisposableBag{},
		storage:     newStorage(opts.DataDir, opts.Manifest.ID),
		secrets:     newSecretStore(opts.DataDir, opts.Manifest.ID),
		rt:          rt,
		loop:        loop,
		exports:     make(map[string]bool),
		stopped:     make(chan struct{}),
		callTimeout: timeout,
	}

	webOpts := mr.buildWebOptions(opts, mg)
	api, err := webapi.Install(loop, webOpts)
	if err != nil {
		return nil, err
	}
	mr.api = api
	cleanupErr := func(e error) (*MyGoRuntime, error) {
		api.Close()
		loop.Terminate()
		return nil, e
	}

	if err := mr.installHostGlobals(); err != nil {
		return cleanupErr(err)
	}
	mr.helper, err = rt.RunScript(mygoHelperScript)
	if err != nil {
		return cleanupErr(err)
	}
	if err := rt.Load(mod); err != nil && !errors.Is(err, moejs.ErrModulePending) {
		return cleanupErr(fmt.Errorf("plugin.json load: %w", err))
	}
	for _, name := range mod.Exports() {
		mr.exports[name] = true
	}

	loop.Hold()
	go func() {
		loop.Run(nil)
		close(mr.stopped)
	}()

	if opts.RegisterSrc != nil && len(opts.Manifest.Contributes.Sources) > 0 {
		prov := newMyGoMusicProvider(mr, opts.Manifest.Contributes.Sources[0])
		if d := opts.RegisterSrc(prov); d != nil {
			mr.bag.Add(d)
		}
	}
	return mr, nil
}

func (mr *MyGoRuntime) Bag() *DisposableBag { return mr.bag }

func (mr *MyGoRuntime) Close() {
	if !mr.closed.CompareAndSwap(false, true) {
		return
	}
	mr.bag.DisposeAll()
	if mr.api != nil {
		mr.api.Close()
	}
	if mr.loop != nil {
		mr.loop.Terminate()
	}
	<-mr.stopped
}

func (mr *MyGoRuntime) buildWebOptions(opts RuntimeOptions, mg MyGoManifest) webapi.Options {
	if opts.DisableNetwork || len(mg.Permissions.Network) == 0 {
		return webapi.Options{}
	}
	var base http.RoundTripper = pluginSafeHTTPTransport
	if opts.AllowLoopback {
		base = pluginHTTPTransport
	}
	client := &http.Client{
		Transport: &mygoHeaderTransport{
			base: base,
			mr:   mr,
		},
	}
	wOpts := webapi.Options{Client: client}
	if slices.Contains(mg.Permissions.Network, "*") {
		return wOpts
	}
	hasDynamic := slices.ContainsFunc(mg.Permissions.Network, func(h string) bool {
		return strings.HasPrefix(h, "{setting:") && strings.HasSuffix(h, "}")
	})
	if !hasDynamic {
		wOpts.Allow = webapi.AllowHosts(mg.Permissions.Network...)
		return wOpts
	}
	wOpts.Allow = func(req *http.Request) error {
		var hosts []string
		for _, h := range mg.Permissions.Network {
			if key, ok := strings.CutPrefix(h, "{setting:"); ok {
				key = strings.TrimSuffix(key, "}")
				if mr.opts.Config != nil {
					if raw, exists := mr.opts.Config.Get(key); exists && raw != nil {
						s := strings.TrimSpace(fmt.Sprint(raw))
						if s != "" {
							if !strings.Contains(s, "://") {
								s = "http://" + s
							}
							if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
								hosts = append(hosts, u.Hostname())
							}
						}
					}
				}
				continue
			}
			hosts = append(hosts, h)
		}
		return webapi.AllowHosts(hosts...)(req)
	}
	return wOpts
}

func (mr *MyGoRuntime) installHostGlobals() error {
	logFn := func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = a.String()
		}
		log.Printf("[plugin:%s] %s", mr.opts.Manifest.ID, strings.Join(parts, " "))
		return moejs.Undefined(), nil
	}
	if err := mr.rt.SetGlobal("console", map[string]any{
		"log":   mr.rt.Function("log", 1, logFn),
		"info":  mr.rt.Function("info", 1, logFn),
		"warn":  mr.rt.Function("warn", 1, logFn),
		"error": mr.rt.Function("error", 1, logFn),
	}); err != nil {
		return err
	}

	hostObj := map[string]any{
		"platform": runtime.GOOS,
		"arch":     runtime.GOARCH,
		"dir":      mr.opts.Dir,
		"dataDir":  filepath.Join(mr.opts.DataDir, "mygo", mr.opts.Manifest.ID),
		"language": mr.rt.Function("language", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String("zh-CN"), nil
		}),
		"t": mr.rt.Function("t", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			return moejs.String(moejs.Arg(args, 0).String()), nil
		}),
		"signInPrompt": mr.rt.Function("signInPrompt", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			raw, err := mr.rt.AppendJSON(nil, moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), nil
			}
			var prompt MyGoSignInPrompt
			if json.Unmarshal(raw, &prompt) != nil {
				return moejs.Undefined(), nil
			}
			mr.signInMu.Lock()
			cb := mr.onSignInPrompt
			mr.signInMu.Unlock()
			if cb != nil {
				cb(prompt)
			}
			return moejs.Undefined(), nil
		}),
		"emit": mr.rt.Function("emit", 2, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		}),
		"setting": mr.rt.Function("setting", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key := moejs.Arg(args, 0).String()
			if mr.opts.Config == nil {
				return moejs.String(""), nil
			}
			v, ok := mr.opts.Config.Get(key)
			if !ok || v == nil {
				return moejs.String(""), nil
			}
			return moejs.String(fmt.Sprint(v)), nil
		}),
		"storage": map[string]any{
			"get": mr.rt.Function("get", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				v := mr.storage.Get(moejs.Arg(args, 0).String())
				if v == nil {
					return moejs.Undefined(), nil
				}
				raw, err := json.Marshal(v)
				if err != nil {
					return moejs.Undefined(), nil
				}
				val, err := mr.rt.ParseJSON(raw)
				if err != nil {
					return moejs.String(fmt.Sprint(v)), nil
				}
				return val, nil
			}),
			"set": mr.rt.Function("set", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				raw, err := mr.rt.AppendJSON(nil, moejs.Arg(args, 1))
				if err != nil {
					return moejs.Undefined(), err
				}
				var decoded any
				if err := json.Unmarshal(raw, &decoded); err != nil {
					return moejs.Undefined(), err
				}
				return moejs.Undefined(), mr.storage.Set(moejs.Arg(args, 0).String(), decoded)
			}),
			"remove": mr.rt.Function("remove", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), mr.storage.Delete(moejs.Arg(args, 0).String())
			}),
		},
		"secrets": map[string]any{
			"get": mr.rt.Function("get", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				key := moejs.Arg(args, 0).String()
				if !mr.secrets.Has(key) {
					return moejs.Undefined(), nil
				}
				return moejs.String(mr.secrets.Get(key)), nil
			}),
			"set": mr.rt.Function("set", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), mr.secrets.Set(moejs.Arg(args, 0).String(), moejs.Arg(args, 1).String())
			}),
			"remove": mr.rt.Function("remove", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), mr.secrets.Delete(moejs.Arg(args, 0).String())
			}),
		},
		"crypto": map[string]any{
			"md5": mr.rt.Function("md5", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				sum := md5.Sum([]byte(moejs.Arg(args, 0).String()))
				return moejs.String(hex.EncodeToString(sum[:])), nil
			}),
			"aesEcbEncrypt": mr.rt.Function("aesEcbEncrypt", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				out, err := mygoAesECBEncrypt([]byte(moejs.Arg(args, 0).String()), []byte(moejs.Arg(args, 1).String()))
				if err != nil {
					return moejs.Undefined(), err
				}
				return moejs.String(hex.EncodeToString(out)), nil
			}),
			"randomHex": mr.rt.Function("randomHex", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				n, _ := strconv.Atoi(strings.TrimSpace(moejs.Arg(args, 0).String()))
				if n <= 0 || n > 1024 {
					n = 16
				}
				buf := make([]byte, n)
				_, _ = rand.Read(buf)
				return moejs.String(hex.EncodeToString(buf)), nil
			}),
		},
	}
	return mr.rt.SetGlobal("host", hostObj)
}

func mygoAesECBEncrypt(plain, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	pad := bs - len(plain)%bs
	padded := make([]byte, len(plain)+pad)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(pad)
	}
	out := make([]byte, len(padded))
	for off := 0; off < len(padded); off += bs {
		block.Encrypt(out[off:off+bs], padded[off:off+bs])
	}
	return out, nil
}

type mygoHeaderTransport struct {
	base http.RoundTripper
	mr   *MyGoRuntime
}

var mygoHeaderPlaceholder = regexp.MustCompile(`\{(setting|storage):([^{}]+)\}`)

func (t *mygoHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	if t.mr != nil && req.URL != nil {
		host := strings.ToLower(req.URL.Hostname())
		for _, rule := range t.mr.mg.RequestHeaders {
			// Skip image/audio-only header rules on general fetch API requests.
			if len(rule.Kinds) > 0 {
				continue
			}
			if !mygoRuleMatchesHost(rule, host, t.mr.opts.Config) {
				continue
			}
			for k, v := range rule.Headers {
				if strings.EqualFold(k, "host") || strings.EqualFold(k, "content-length") {
					continue
				}
				if filled, ok := t.fillHeader(v); ok && cloned.Header.Get(k) == "" {
					cloned.Header.Set(k, filled)
				}
			}
		}
	}
	return t.base.RoundTrip(cloned)
}

func (t *mygoHeaderTransport) fillHeader(val string) (string, bool) {
	ok := true
	filled := mygoHeaderPlaceholder.ReplaceAllStringFunc(val, func(m string) string {
		parts := mygoHeaderPlaceholder.FindStringSubmatch(m)
		var v string
		switch parts[1] {
		case "setting":
			if t.mr.opts.Config != nil {
				if raw, exists := t.mr.opts.Config.Get(parts[2]); exists && raw != nil {
					v = fmt.Sprint(raw)
				}
			}
		case "storage":
			if val := t.mr.storage.Get(parts[2]); val != nil {
				if s, ok := val.(string); ok {
					v = s
				} else if raw, err := json.Marshal(val); err == nil {
					v = string(raw)
				}
			}
		}
		if v == "" {
			ok = false
		}
		return v
	})
	if strings.ContainsAny(filled, "\r\n") {
		return "", false
	}
	return filled, ok
}

func mygoRuleMatchesHost(rule MyGoRequestHeaders, host string, cfg ConfigAccessor) bool {
	for _, h := range rule.Hosts {
		if key, ok := strings.CutPrefix(h, "{setting:"); ok && cfg != nil {
			key = strings.TrimSuffix(key, "}")
			if val, exists := cfg.Get(key); exists && val != nil {
				raw := strings.TrimSpace(fmt.Sprint(val))
				if raw != "" {
					if !strings.Contains(raw, "://") {
						raw = "http://" + raw
					}
					if u, err := url.Parse(raw); err == nil && strings.EqualFold(u.Hostname(), host) {
						return true
					}
				}
			}
			continue
		}
		h = strings.ToLower(strings.TrimSpace(h))
		if h == host || (strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:])) {
			return true
		}
	}
	return false
}

func (mr *MyGoRuntime) CallExport(ctx context.Context, method string, params any) ([]byte, error) {
	if mr.closed.Load() {
		return nil, ErrPluginClosed
	}
	if !mr.exports[method] {
		return nil, music.ErrNotSupported
	}
	rawParams, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, cancel = context.WithTimeout(ctx, mr.callTimeout)
		defer cancel()
	}

	type answer struct {
		json []byte
		err  error
	}
	ch := make(chan answer, 1)
	var abortFn moejs.Value

	okPosted := mr.loop.RunOnLoop(func(rt *moejs.Runtime) {
		fn, ok := rt.Export(method)
		if !ok || !fn.IsObject() {
			ch <- answer{err: music.ErrNotSupported}
			return
		}
		arg, perr := rt.ParseJSON(rawParams)
		if perr != nil {
			ch <- answer{err: perr}
			return
		}
		var once sync.Once
		okFn := rt.Function("ok", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, jerr := rt.AppendJSON(nil, moejs.Arg(args, 0))
			once.Do(func() { ch <- answer{json: out, err: jerr} })
			return moejs.Undefined(), nil
		})
		badFn := rt.Function("bad", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			err := mapMyGoError(moejs.Arg(args, 0).String(), moejs.Arg(args, 1).String())
			once.Do(func() { ch <- answer{err: err} })
			return moejs.Undefined(), nil
		})
		var callErr error
		abortFn, callErr = rt.CallFunction(mr.helper, moejs.Undefined(), fn, arg, okFn, badFn)
		if callErr != nil {
			once.Do(func() { ch <- answer{err: callErr} })
		}
	})
	if !okPosted {
		return nil, ErrPluginClosed
	}

	select {
	case ans := <-ch:
		return ans.json, ans.err
	case <-ctx.Done():
		mr.loop.RunOnLoop(func(rt *moejs.Runtime) {
			if abortFn.IsObject() {
				_, _ = rt.CallFunction(abortFn, moejs.Undefined())
			}
		})
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ErrPluginTimeout
		}
		return nil, ctx.Err()
	case <-mr.stopped:
		return nil, ErrPluginClosed
	}
}

func mapMyGoError(code, msg string) error {
	switch strings.TrimSpace(code) {
	case "signIn":
		return NewPluginError(ErrCodeAuthRequired, msg, 0)
	case "setup":
		return NewPluginError(ErrCodeInvalidArgument, msg, 0)
	case "unsupported":
		return music.ErrNotSupported
	case "noCopyright", "unavailable", "noStream", "refused":
		return NewPluginError(ErrCodeCopyrightRestricted, msg, 0)
	case "rateLimited":
		return NewPluginError(ErrCodeRateLimited, msg, 0)
	case "timeout":
		return context.DeadlineExceeded
	default:
		if msg == "" {
			return errors.New("plugin error")
		}
		return errors.New(msg)
	}
}

// MyGoMusicProvider adapts a `plugin.json` module's exported functions to `music.Provider`.
type MyGoMusicProvider struct {
	mr   *MyGoRuntime
	desc SourceContribution
}

func newMyGoMusicProvider(mr *MyGoRuntime, desc SourceContribution) *MyGoMusicProvider {
	return &MyGoMusicProvider{mr: mr, desc: desc}
}

func (p *MyGoMusicProvider) Name() music.Source             { return music.Source(p.desc.ID) }
func (p *MyGoMusicProvider) Descriptor() SourceContribution { return p.desc }

type mygoArtist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type mygoAlbum struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"imageUrl"`
}

// mygoExtraMap decodes plugin extra metadata while tolerating numeric and
// boolean values (for example NetEase extra.fee: 1) without failing the whole
// search or playlist response.
type mygoExtraMap map[string]string

func (m *mygoExtraMap) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*m = nil
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if len(raw) == 0 {
		*m = nil
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		switch val := v.(type) {
		case string:
			out[k] = val
		case json.Number:
			out[k] = val.String()
		case bool:
			out[k] = strconv.FormatBool(val)
		}
	}
	if len(out) == 0 {
		*m = nil
		return nil
	}
	*m = out
	return nil
}

type mygoTrack struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Artists  []mygoArtist `json:"artists"`
	Album    mygoAlbum    `json:"album"`
	Duration int64        `json:"duration"`
	Extra    mygoExtraMap `json:"extra,omitempty"`
}

type mygoSearchResult struct {
	Tracks []mygoTrack `json:"tracks"`
	More   bool        `json:"more"`
	Total  int         `json:"total"`
}

type mygoStream struct {
	URL     string            `json:"url"`
	Type    string            `json:"type"`
	Format  string            `json:"format"`
	Quality string            `json:"quality"`
	BitRate int               `json:"bitRate"`
	Bitrate int               `json:"bitrate"`
	Size    int64             `json:"size"`
	Headers map[string]string `json:"headers"`
}

type mygoLyrics struct {
	LRC         string `json:"lrc"`
	Translation string `json:"translation"`
	Lines       []struct {
		Start       int64  `json:"start"`
		Text        string `json:"text"`
		Translation string `json:"translation"`
		Words       []struct {
			Start int64  `json:"start"`
			End   int64  `json:"end"`
			Text  string `json:"text"`
		} `json:"words"`
	} `json:"lines"`
}

type mygoPlaylist struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	ImageURL string      `json:"imageUrl"`
	Owner    string      `json:"owner"`
	Count    int         `json:"trackCount"`
	Tracks   []mygoTrack `json:"tracks"`
}

func (p *MyGoMusicProvider) Search(ctx context.Context, query string, kind music.Kind, limit int) ([]music.Track, error) {
	res, err := p.SearchPaged(ctx, query, kind, limit, 0)
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

func (p *MyGoMusicProvider) SearchPaged(ctx context.Context, query string, kind music.Kind, limit, offset int) (music.SearchPageResult, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	sk := "tracks"
	switch kind {
	case music.KindAlbum:
		sk = "albums"
	case music.KindArtist:
		sk = "artists"
	case music.KindPlaylist:
		sk = "playlists"
	}
	raw, err := p.mr.CallExport(ctx, "search", map[string]any{
		"query":  query,
		"kind":   sk,
		"limit":  limit,
		"offset": offset,
	})
	if err != nil {
		return music.SearchPageResult{}, err
	}
	var sr mygoSearchResult
	if err := json.Unmarshal(raw, &sr); err != nil {
		return music.SearchPageResult{}, err
	}
	return music.SearchPageResult{
		Items:   convertMyGoTracks(p.Name(), sr.Tracks),
		Total:   sr.Total,
		HasMore: sr.More,
	}, nil
}

func convertMyGoTracks(src music.Source, in []mygoTrack) []music.Track {
	out := make([]music.Track, 0, len(in))
	for _, t := range in {
		id := strings.TrimSpace(t.ID)
		name := strings.TrimSpace(t.Name)
		if id == "" || name == "" {
			continue
		}
		artists := make([]string, 0, len(t.Artists))
		for _, a := range t.Artists {
			if n := strings.TrimSpace(a.Name); n != "" {
				artists = append(artists, n)
			}
		}
		out = append(out, music.Track{
			Source:   src,
			ID:       id,
			Name:     name,
			Artists:  artists,
			Album:    strings.TrimSpace(t.Album.Name),
			Duration: time.Duration(t.Duration) * time.Millisecond,
			Cover:    strings.TrimSpace(t.Album.ImageURL),
			Extra:    t.Extra,
		})
	}
	return out
}

func (p *MyGoMusicProvider) Stream(ctx context.Context, t music.Track, q music.Quality) (*music.Stream, error) {
	raw, err := p.mr.CallExport(ctx, "stream", map[string]any{
		"id":      t.ID,
		"quality": qualityString(q),
	})
	if err != nil {
		return nil, err
	}
	var st mygoStream
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	streamURL := strings.TrimSpace(st.URL)
	if streamURL == "" {
		return nil, music.ErrNoPermission
	}
	format := strings.ToLower(strings.TrimSpace(st.Format))
	if format == "" {
		format = strings.ToLower(strings.TrimSpace(st.Type))
	}
	if format == "" {
		format = "mp3"
	}
	br := st.BitRate
	if br == 0 {
		br = st.Bitrate
	}
	headers := st.Headers
	if p.mr != nil && len(p.mr.mg.RequestHeaders) > 0 {
		if u, err := url.Parse(streamURL); err == nil {
			host := strings.ToLower(u.Hostname())
			tr := mygoHeaderTransport{mr: p.mr}
			for _, rule := range p.mr.mg.RequestHeaders {
				if len(rule.Kinds) > 0 && !slices.Contains(rule.Kinds, "audio") {
					continue
				}
				if !mygoRuleMatchesHost(rule, host, p.mr.opts.Config) {
					continue
				}
				for k, v := range rule.Headers {
					if strings.EqualFold(k, "host") || strings.EqualFold(k, "content-length") {
						continue
					}
					if filled, ok := tr.fillHeader(v); ok {
						exists := false
						for ek := range headers {
							if strings.EqualFold(ek, k) {
								exists = true
								break
							}
						}
						if !exists {
							if headers == nil {
								headers = make(map[string]string)
							}
							headers[k] = filled
						}
					}
				}
			}
		}
	}
	return &music.Stream{
		URL:     streamURL,
		Format:  format,
		Quality: parseQualityString(st.Quality, q),
		Bitrate: br,
		Size:    st.Size,
		Headers: headers,
	}, nil
}

func (p *MyGoMusicProvider) Lyrics(ctx context.Context, t music.Track) (*music.Lyrics, error) {
	raw, err := p.mr.CallExport(ctx, "lyrics", map[string]any{
		"id":   t.ID,
		"name": t.Name,
	})
	if err != nil {
		if errors.Is(err, music.ErrNotSupported) {
			return &music.Lyrics{}, nil
		}
		return nil, err
	}
	var ly mygoLyrics
	if err := json.Unmarshal(raw, &ly); err != nil {
		return nil, err
	}
	if len(ly.Lines) > 0 {
		out := &music.Lyrics{Lines: make([]music.LyricLine, 0, len(ly.Lines))}
		for _, ln := range ly.Lines {
			var words []music.LyricWord
			for _, w := range ln.Words {
				words = append(words, music.LyricWord{
					At:       time.Duration(w.Start) * time.Millisecond,
					Duration: time.Duration(max(w.End-w.Start, 0)) * time.Millisecond,
					Text:     w.Text,
				})
			}
			out.Lines = append(out.Lines, music.LyricLine{
				At:    time.Duration(ln.Start) * time.Millisecond,
				Text:  ln.Text,
				Trans: ln.Translation,
				Words: words,
			})
		}
		return out, nil
	}
	if strings.TrimSpace(ly.LRC) != "" {
		parsed, err := lrc.Parse(ly.LRC)
		if err != nil {
			return &music.Lyrics{}, nil
		}
		if strings.TrimSpace(ly.Translation) != "" {
			lrc.AttachTranslation(parsed, ly.Translation)
		}
		return parsed, nil
	}
	return &music.Lyrics{}, nil
}

func (p *MyGoMusicProvider) Playlists(ctx context.Context) ([]music.Playlist, error) {
	raw, err := p.mr.CallExport(ctx, "playlists", map[string]any{})
	if err != nil {
		return nil, err
	}
	var pls []mygoPlaylist
	if err := json.Unmarshal(raw, &pls); err != nil {
		return nil, err
	}
	out := make([]music.Playlist, 0, len(pls))
	for _, pl := range pls {
		if strings.TrimSpace(pl.ID) == "" {
			continue
		}
		out = append(out, music.Playlist{
			Source: p.Name(),
			ID:     pl.ID,
			Name:   pl.Name,
			Cover:  pl.ImageURL,
			Owner:  pl.Owner,
			Count:  pl.Count,
		})
	}
	return out, nil
}

func (p *MyGoMusicProvider) PlaylistTracks(ctx context.Context, pl music.Playlist) ([]music.Track, error) {
	_, tracks, err := p.Playlist(ctx, pl.ID, 0)
	return tracks, err
}

func (p *MyGoMusicProvider) Playlist(ctx context.Context, id string, limit int) (*music.Playlist, []music.Track, error) {
	raw, err := p.mr.CallExport(ctx, "playlist", map[string]any{"id": id})
	if err != nil {
		return nil, nil, err
	}
	var pl mygoPlaylist
	if err := json.Unmarshal(raw, &pl); err != nil {
		return nil, nil, err
	}
	tracks := convertMyGoTracks(p.Name(), pl.Tracks)
	if limit > 0 && len(tracks) > limit {
		tracks = tracks[:limit]
	}
	count := pl.Count
	if count == 0 {
		count = len(tracks)
	}
	return &music.Playlist{
		Source: p.Name(),
		ID:     pl.ID,
		Name:   pl.Name,
		Cover:  pl.ImageURL,
		Owner:  pl.Owner,
		Count:  count,
	}, tracks, nil
}
