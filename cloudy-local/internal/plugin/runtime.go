package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/legacymusic"
)

var (
	ErrPluginTimeout = errors.New("plugin: execution timed out")
	ErrPluginCrash   = errors.New("plugin: runtime panic or uncaught exception")
	ErrPluginClosed  = errors.New("plugin: runtime closed")
)

const (
	defaultCallTimeout    = 12 * time.Second
	maxPluginTimers       = 16
	minTimerIntervalMs    = 50
	maxEventSubsPerPlugin = 32
)

// RegisterSourceFunc mounts a plugin-provided music.Provider into the host registry/bridge.
type RegisterSourceFunc func(p music.Provider) Disposable

// ConfigSnapshot supplies current plugin configuration values and update notifications.
type ConfigAccessor interface {
	Get(key string) (any, bool)
	All() map[string]any
}

// RuntimeOptions configures an isolated goja worker for one plugin.
type RuntimeOptions struct {
	Manifest            Manifest
	Dir                 string
	DataDir             string
	HostVersion         string
	Host                *HostBridge
	RegisterCommand     func(PluginCommand) Disposable
	RegisterTrackAction func(PluginTrackAction) Disposable
	EventBus            *EventBus
	RegisterSrc         RegisterSourceFunc
	RegisterLyrics      RegisterLyricsFunc
	RegisterImp         RegisterImporterFunc
	RegisterAuth        RegisterAuthFunc
	Player              PlayerSnapshotAccessor
	Config              ConfigAccessor
	AllowLoopback       bool
	DisableNetwork      bool
	HTTPClient          HTTPDoer
	CallTimeout         time.Duration
}

type configListener struct {
	id uint64
	fn goja.Callable
}

type vmTask struct {
	fn   func(vm *goja.Runtime)
	done chan struct{}
}

// Runtime runs a single plugin inside its own dedicated goroutine & goja VM,
// exposing ONLY the versioned `cloudy` API and tracking all host resources in `bag`.
type Runtime struct {
	opts        RuntimeOptions
	bag         *DisposableBag
	storage     *Storage
	secrets     *SecretStore
	cache       *MemoryCache
	httpClient  HTTPDoer
	vm          *goja.Runtime
	exports     *goja.Object
	moduleCache map[string]goja.Value

	tasks  chan vmTask
	stopCh chan struct{}
	closed atomic.Bool

	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	activeCallCtx   context.Context
	activeCallSeq   uint64

	timerMu         sync.Mutex
	activeTimer     int
	activeEventSubs int
	activeCommands  map[string]bool
	activeActions   map[string]bool
	listenerSeq     uint64
	configCbs       []configListener
	playerTrackCbs  []playerListener
	playerStateCbs  []playerListener
	playerQueueCbs  []playerListener

	callTimeout time.Duration
}

// NewRuntime boots the isolated VM worker for a plugin and evaluates its entry module,
// returning once the entry module has registered its exports cleanly (or failed safely).
func NewRuntime(opts RuntimeOptions) (*Runtime, error) {
	timeout := opts.CallTimeout
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	lCtx, lCancel := context.WithCancel(context.Background())
	httpClient := opts.HTTPClient
	if httpClient == nil {
		if opts.DisableNetwork {
			httpClient = NewBlockedHTTP()
		} else {
			httpClient = NewControlledHTTP(opts.Manifest, opts.AllowLoopback)
		}
	}
	rt := &Runtime{
		opts:            opts,
		bag:             &DisposableBag{},
		storage:         newStorage(opts.DataDir, opts.Manifest.ID),
		secrets:         newSecretStore(opts.DataDir, opts.Manifest.ID),
		cache:           newMemoryCache(),
		httpClient:      httpClient,
		moduleCache:     make(map[string]goja.Value),
		tasks:           make(chan vmTask, 64),
		stopCh:          make(chan struct{}),
		lifecycleCtx:    lCtx,
		lifecycleCancel: lCancel,
		callTimeout:     timeout,
	}

	ready := make(chan error, 1)
	go rt.loop(ready)
	if err := <-ready; err != nil {
		rt.Close()
		return nil, err
	}
	return rt, nil
}

func (r *Runtime) loop(ready chan<- error) {
	vm := goja.New()
	r.vm = vm
	if err := r.bootstrapVM(vm); err != nil {
		ready <- err
		return
	}
	entryPath := filepath.Join(r.opts.Dir, filepath.FromSlash(r.opts.Manifest.Main))
	exports, err := r.loadModule(vm, entryPath, 0)
	if err != nil {
		ready <- err
		return
	}
	if obj, ok := exports.(*goja.Object); ok {
		r.exports = obj
	} else {
		r.exports = vm.NewObject()
	}
	ready <- nil

	for {
		select {
		case <-r.stopCh:
			return
		case t := <-r.tasks:
			func() {
				defer func() {
					_ = recover()
					if t.done != nil {
						close(t.done)
					}
				}()
				if t.fn != nil {
					t.fn(vm)
				}
			}()
		}
	}
}

// Bag returns the DisposableBag bound to the plugin's active enabled lifetime.
func (r *Runtime) Bag() *DisposableBag { return r.bag }

// NotifyConfigChanged invokes registered `cloudy.config.onChange` callbacks inside the plugin VM
// and waits briefly for the VM turn to finish so callers immediately observe updated registrations.
func (r *Runtime) NotifyConfigChanged() {
	if r.closed.Load() {
		return
	}
	done := make(chan struct{})
	if err := r.postAsync(func(vm *goja.Runtime) {
		defer close(done)
		r.timerMu.Lock()
		cbs := slices.Clone(r.configCbs)
		r.timerMu.Unlock()
		if len(cbs) == 0 {
			return
		}
		var values map[string]any
		if r.opts.Config != nil {
			values = r.opts.Config.All()
		} else {
			values = map[string]any{}
		}
		snapshot := vm.ToValue(values)
		for _, cb := range cbs {
			_, _ = cb.fn(goja.Undefined(), snapshot)
		}
	}); err != nil {
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-r.stopCh:
	case <-timer.C:
	}
}

// CallHook invokes a lifecycle export (`onLoad`, `onEnable`, `onDisable`, `onUnload`) if exported.
func (r *Runtime) CallHook(ctx context.Context, name string) error {
	_, err := r.CallExport(ctx, name, nil)
	return err
}

type callResult struct {
	val any
	err error
}

// CallExport invokes a top-level exported function on the plugin module (if present).
// Missing hooks return (nil, nil); missing or non-function targets on adapter objects
// use CallObjectMethod instead.
func (r *Runtime) CallExport(ctx context.Context, name string, args ...any) (any, error) {
	if r.closed.Load() {
		return nil, ErrPluginClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, r.callTimeout)
	defer cancel()
	resCh := make(chan callResult, 1)
	err := r.postAsync(func(vm *goja.Runtime) {
		if r.exports == nil {
			resCh <- callResult{}
			return
		}
		v := r.exports.Get(name)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			resCh <- callResult{}
			return
		}
		fn, ok := goja.AssertFunction(v)
		if !ok {
			resCh <- callResult{err: fmt.Errorf("%w: export %q is not a function", ErrPluginCrash, name)}
			return
		}
		jsArgs := make([]goja.Value, len(args))
		for i, arg := range args {
			if name == "onLoad" || name == "onEnable" || name == "onDisable" || name == "onUnload" {
				if i == 0 {
					jsArgs[i] = r.makeHookContext(vm)
					continue
				}
			}
			jsArgs[i] = vm.ToValue(arg)
		}
		r.invokeCallable(ctx, vm, fn, goja.Undefined(), jsArgs, resCh)
	})
	if err != nil {
		return nil, err
	}
	return r.awaitCallResult(ctx, resCh)
}

// CallObjectMethod invokes `method` on JS object `target` under timeout & panic isolation.
func (r *Runtime) CallObjectMethod(ctx context.Context, target *goja.Object, method string, args ...any) (any, error) {
	if r.closed.Load() {
		return nil, ErrPluginClosed
	}
	if target == nil {
		return nil, fmt.Errorf("%w: nil target for method %s", ErrPluginCrash, method)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, r.callTimeout)
	defer cancel()
	resCh := make(chan callResult, 1)
	err := r.postAsync(func(vm *goja.Runtime) {
		v := target.Get(method)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			resCh <- callResult{err: music.ErrNotSupported}
			return
		}
		fn, ok := goja.AssertFunction(v)
		if !ok {
			resCh <- callResult{err: fmt.Errorf("%w: method %q is not a function", ErrPluginCrash, method)}
			return
		}
		jsArgs := make([]goja.Value, len(args))
		for i, a := range args {
			jsArgs[i] = vm.ToValue(a)
		}
		r.invokeCallable(ctx, vm, fn, target, jsArgs, resCh)
	})
	if err != nil {
		return nil, err
	}
	return r.awaitCallResult(ctx, resCh)
}

func (r *Runtime) invokeCallable(ctx context.Context, vm *goja.Runtime, fn goja.Callable, this goja.Value, args []goja.Value, resCh chan<- callResult) {
	vm.ClearInterrupt()
	// Interrupt synchronous infinite loops promptly on context expiry.
	stopWatch := context.AfterFunc(ctx, func() {
		vm.Interrupt(ErrPluginTimeout)
	})
	r.activeCallSeq++
	callSeq := r.activeCallSeq
	prevCallCtx := r.activeCallCtx
	r.activeCallCtx = ctx
	isAsync := false
	defer func() {
		if !isAsync && r.activeCallSeq == callSeq {
			r.activeCallCtx = prevCallCtx
		}
		if rec := recover(); rec != nil {
			stopWatch()
			vm.ClearInterrupt()
			if r.activeCallSeq == callSeq {
				r.activeCallCtx = prevCallCtx
			}
			resCh <- callResult{err: fmt.Errorf("%w: %v", ErrPluginCrash, rec)}
		}
	}()

	ret, err := fn(this, args...)
	stopWatch()
	vm.ClearInterrupt()
	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) || ctx.Err() != nil {
			resCh <- callResult{err: ErrPluginTimeout}
			return
		}
		resCh <- callResult{err: mapJSError(vm, err)}
		return
	}

	if ret != nil && !goja.IsUndefined(ret) && !goja.IsNull(ret) {
		if obj := ret.ToObject(vm); obj != nil {
			if thenVal := obj.Get("then"); thenVal != nil {
				if thenFn, ok := goja.AssertFunction(thenVal); ok {
					isAsync = true
					var settled atomic.Bool
					resolve := vm.ToValue(func(call goja.FunctionCall) goja.Value {
						if settled.CompareAndSwap(false, true) {
							if r.activeCallSeq == callSeq {
								r.activeCallCtx = prevCallCtx
							}
							var val any
							if len(call.Arguments) > 0 && call.Arguments[0] != nil {
								val = call.Arguments[0].Export()
							}
							resCh <- callResult{val: val}
						}
						return goja.Undefined()
					})
					reject := vm.ToValue(func(call goja.FunctionCall) goja.Value {
						if settled.CompareAndSwap(false, true) {
							if r.activeCallSeq == callSeq {
								r.activeCallCtx = prevCallCtx
							}
							var reason any = "promise rejected"
							if len(call.Arguments) > 0 && call.Arguments[0] != nil {
								if errObj := call.Arguments[0].ToObject(vm); errObj != nil {
									reason = extractJSErrorObject(errObj, call.Arguments[0].Export())
								} else {
									reason = call.Arguments[0].Export()
								}
							}
							resCh <- callResult{err: parseRejectedReason(reason)}
						}
						return goja.Undefined()
					})
					if _, thenErr := thenFn(obj, resolve, reject); thenErr != nil {
						if settled.CompareAndSwap(false, true) {
							if r.activeCallSeq == callSeq {
								r.activeCallCtx = prevCallCtx
							}
							resCh <- callResult{err: mapJSError(vm, thenErr)}
						}
					}
					return
				}
			}
		}
	}

	var exported any
	if ret != nil && !goja.IsUndefined(ret) && !goja.IsNull(ret) {
		exported = ret.Export()
	}
	resCh <- callResult{val: exported}
}

func (r *Runtime) awaitCallResult(ctx context.Context, resCh <-chan callResult) (any, error) {
	select {
	case out := <-resCh:
		return out.val, out.err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ErrPluginTimeout
		}
		return nil, ctx.Err()
	case <-r.stopCh:
		return nil, ErrPluginClosed
	}
}

func (r *Runtime) postAsync(fn func(vm *goja.Runtime)) error {
	if r.closed.Load() {
		return ErrPluginClosed
	}
	select {
	case r.tasks <- vmTask{fn: fn}:
		return nil
	case <-r.stopCh:
		return ErrPluginClosed
	}
}

// ClearHandlers resets config & player listeners (called when disabled/unloaded).
func (r *Runtime) ClearHandlers() {
	r.timerMu.Lock()
	r.configCbs = nil
	r.playerTrackCbs = nil
	r.playerStateCbs = nil
	r.playerQueueCbs = nil
	r.activeEventSubs = 0
	r.activeCommands = nil
	r.activeActions = nil
	r.timerMu.Unlock()
}

// Close terminates the plugin VM worker and disposes all tracked resources.
func (r *Runtime) Close() {
	if !r.closed.CompareAndSwap(false, true) {
		return
	}
	if r.lifecycleCancel != nil {
		r.lifecycleCancel()
	}
	r.ClearHandlers()
	r.bag.DisposeAll()
	close(r.stopCh)
}

func (r *Runtime) makeHookContext(vm *goja.Runtime) *goja.Object {
	ctxObj := vm.NewObject()
	_ = ctxObj.Set("pluginId", r.opts.Manifest.ID)
	_ = ctxObj.Set("version", r.opts.Manifest.Version)
	_ = ctxObj.Set("subscriptions", r.makeSubscriptionsAPI(vm))
	return ctxObj
}

func (r *Runtime) makeSubscriptionsAPI(vm *goja.Runtime) *goja.Object {
	sub := vm.NewObject()
	_ = sub.Set("push", func(call goja.FunctionCall) goja.Value {
		for _, arg := range call.Arguments {
			if d := r.toDisposable(vm, arg); d != nil {
				r.bag.Add(d)
			}
		}
		return goja.Undefined()
	})
	return sub
}

func (r *Runtime) toDisposable(vm *goja.Runtime, v goja.Value) Disposable {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if d, ok := v.Export().(Disposable); ok {
		return d
	}
	obj := v.ToObject(vm)
	if obj == nil {
		return nil
	}
	disposeVal := obj.Get("dispose")
	if fn, ok := goja.AssertFunction(disposeVal); ok {
		return DisposableFunc(func() {
			_ = r.postAsync(func(vm *goja.Runtime) {
				defer func() { _ = recover() }()
				_, _ = fn(obj)
			})
		})
	}
	return nil
}

func (r *Runtime) bootstrapVM(vm *goja.Runtime) error {
	// Polyfills & web-like URLSearchParams for clean adapter portability.
	const prelude = `
if (!Object.hasOwn) {
  Object.hasOwn = function(obj, prop) {
    return Object.prototype.hasOwnProperty.call(Object(obj), prop);
  };
}
function URLSearchParams(init) {
  this._pairs = [];
  if (!init) return;
  if (typeof init === "string") {
    var s = init.charAt(0) === "?" ? init.slice(1) : init;
    if (!s) return;
    var parts = s.split("&");
    for (var i = 0; i < parts.length; i++) {
      var kv = parts[i].split("=");
      this._pairs.push([decodeURIComponent(kv[0] || ""), decodeURIComponent(kv[1] || "")]);
    }
  } else if (typeof init === "object") {
    var keys = Object.keys(init);
    for (var i = 0; i < keys.length; i++) {
      var k = keys[i];
      if (init[k] !== undefined && init[k] !== null) {
        this.set(k, String(init[k]));
      }
    }
  }
}
URLSearchParams.prototype.set = function(k, v) {
  var key = String(k), val = String(v), replaced = false, next = [];
  for (var i = 0; i < this._pairs.length; i++) {
    if (this._pairs[i][0] === key) {
      if (!replaced) { next.push([key, val]); replaced = true; }
    } else {
      next.push(this._pairs[i]);
    }
  }
  if (!replaced) next.push([key, val]);
  this._pairs = next;
};
URLSearchParams.prototype.append = function(k, v) {
  this._pairs.push([String(k), String(v)]);
};
URLSearchParams.prototype.get = function(k) {
  for (var i = 0; i < this._pairs.length; i++) {
    if (this._pairs[i][0] === String(k)) return this._pairs[i][1];
  }
  return null;
};
URLSearchParams.prototype.toString = function() {
  var out = [];
  for (var i = 0; i < this._pairs.length; i++) {
    out.push(encodeURIComponent(this._pairs[i][0]) + "=" + encodeURIComponent(this._pairs[i][1]));
  }
  return out.join("&");
};
function AbortSignal() {
  this.aborted = false;
  this.reason = undefined;
  Object.defineProperty(this, "_listeners", {
    value: [],
    writable: true,
    enumerable: false,
    configurable: true
  });
}
AbortSignal.prototype.addEventListener = function(type, fn) {
  if (type !== "abort" || typeof fn !== "function") return;
  for (var i = 0; i < this._listeners.length; i++) {
    if (this._listeners[i] === fn) return;
  }
  this._listeners.push(fn);
};
AbortSignal.prototype.removeEventListener = function(type, fn) {
  if (type !== "abort") return;
  var next = [];
  for (var i = 0; i < this._listeners.length; i++) {
    if (this._listeners[i] !== fn) next.push(this._listeners[i]);
  }
  this._listeners = next;
};
function AbortController() {
  this.signal = new AbortSignal();
}
AbortController.prototype.abort = function(reason) {
  if (this.signal.aborted) return;
  this.signal.aborted = true;
  this.signal.reason = reason !== undefined ? reason : {
    name: "AbortError",
    code: "ABORTED",
    message: "The operation was aborted"
  };
  var list = this.signal._listeners.slice();
  for (var i = 0; i < list.length; i++) {
    try { list[i]({ type: "abort", target: this.signal }); } catch (_) {}
  }
};
`
	if _, err := vm.RunString(prelude); err != nil {
		return err
	}

	consoleObj := vm.NewObject()
	logFn := func(level string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			parts := make([]string, len(call.Arguments))
			for i, a := range call.Arguments {
				parts[i] = a.String()
			}
			log.Printf("[plugin:%s][%s] %s", r.opts.Manifest.ID, level, strings.Join(parts, " "))
			return goja.Undefined()
		}
	}
	_ = consoleObj.Set("log", logFn("INFO"))
	_ = consoleObj.Set("info", logFn("INFO"))
	_ = consoleObj.Set("warn", logFn("WARN"))
	_ = consoleObj.Set("error", logFn("ERROR"))
	_ = vm.Set("console", consoleObj)

	// Host `cloudy` API
	cloudyObj := vm.NewObject()
	_ = cloudyObj.Set("apiVersion", CurrentAPIVersion)
	_ = cloudyObj.Set("hostVersion", r.opts.HostVersion)
	_ = cloudyObj.Set("http", r.makeHTTPAPI(vm))
	_ = cloudyObj.Set("crypto", r.makeCryptoAPI(vm))
	_ = cloudyObj.Set("storage", r.makeStorageAPI(vm))
	_ = cloudyObj.Set("secrets", r.makeSecretsAPI(vm))
	_ = cloudyObj.Set("cache", r.makeCacheAPI(vm))
	_ = cloudyObj.Set("config", r.makeConfigAPI(vm))
	_ = cloudyObj.Set("events", r.makeEventsAPI(vm))
	_ = cloudyObj.Set("timers", r.makeTimersAPI(vm))
	_ = cloudyObj.Set("sources", r.makeSourcesAPI(vm))
	_ = cloudyObj.Set("lyrics", r.makeLyricsAPI(vm))
	_ = cloudyObj.Set("importers", r.makeImportersAPI(vm))
	_ = cloudyObj.Set("auth", r.makeAuthAPI(vm))
	_ = cloudyObj.Set("player", r.makePlayerAPI(vm))
	r.bindHostAPIs(vm, cloudyObj)
	_ = cloudyObj.Set("capabilities", r.makeCapabilitiesAPI(vm))
	_ = cloudyObj.Set("log", consoleObj)
	_ = vm.Set("cloudy", cloudyObj)
	return nil
}

func (r *Runtime) loadModule(vm *goja.Runtime, filePath string, depth int) (goja.Value, error) {
	if depth > 24 {
		return nil, errors.New("plugin: require nesting too deep")
	}
	absDir, err := filepath.Abs(r.opts.Dir)
	if err != nil {
		return nil, err
	}
	absFile, err := filepath.Abs(filePath)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(absDir, absFile)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("plugin: forbidden require path outside plugin dir: %s", filePath)
	}
	// Try .js or index.js if omitted
	if info, statErr := os.Stat(absFile); statErr != nil || info.IsDir() {
		if info != nil && info.IsDir() {
			absFile = filepath.Join(absFile, "index.js")
		} else if _, errJS := os.Stat(absFile + ".js"); errJS == nil {
			absFile += ".js"
		} else if _, errJSON := os.Stat(absFile + ".json"); errJSON == nil {
			absFile += ".json"
		}
	}
	if cached, ok := r.moduleCache[absFile]; ok {
		return cached, nil
	}

	raw, err := os.ReadFile(absFile)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(absFile), ".json") {
		var parsed any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, err
		}
		val := vm.ToValue(parsed)
		r.moduleCache[absFile] = val
		return val, nil
	}

	modObj := vm.NewObject()
	exportsObj := vm.NewObject()
	_ = modObj.Set("exports", exportsObj)
	// Pre-populate cache to break circular requires gracefully.
	r.moduleCache[absFile] = exportsObj

	curDir := filepath.Dir(absFile)
	reqFn := func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("require: path required"))
		}
		spec := strings.TrimSpace(call.Arguments[0].String())
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			panic(vm.NewTypeError(fmt.Sprintf("require: external module %q not permitted", spec)))
		}
		target := filepath.Join(curDir, filepath.FromSlash(spec))
		val, reqErr := r.loadModule(vm, target, depth+1)
		if reqErr != nil {
			panic(vm.ToValue(reqErr.Error()))
		}
		return val
	}

	wrapper := "(function(exports, require, module, __filename, __dirname) {\n" + string(raw) + "\n})"
	compiled, err := goja.Compile(absFile, wrapper, false)
	if err != nil {
		delete(r.moduleCache, absFile)
		return nil, err
	}
	fnVal, err := vm.RunProgram(compiled)
	if err != nil {
		delete(r.moduleCache, absFile)
		return nil, err
	}
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		delete(r.moduleCache, absFile)
		return nil, errors.New("plugin: module wrapper did not return function")
	}
	if _, err := fn(exportsObj, exportsObj, vm.ToValue(reqFn), modObj, vm.ToValue(absFile), vm.ToValue(curDir)); err != nil {
		delete(r.moduleCache, absFile)
		return nil, mapJSError(vm, err)
	}
	finalExports := modObj.Get("exports")
	r.moduleCache[absFile] = finalExports
	return finalExports, nil
}

func (r *Runtime) makeHTTPAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("request", func(call goja.FunctionCall) goja.Value {
		p, resolve, reject := vm.NewPromise()
		if len(call.Arguments) == 0 {
			_ = reject(vm.NewTypeError("http.request: options object required"))
			return vm.ToValue(p)
		}
		var req HTTPRequest
		exported := call.Arguments[0].Export()
		if m, ok := exported.(map[string]any); ok {
			cleaned := make(map[string]any, len(m))
			for k, v := range m {
				if k == "signal" {
					continue
				}
				cleaned[k] = v
			}
			exported = cleaned
		}
		if raw, err := json.Marshal(exported); err == nil {
			_ = json.Unmarshal(raw, &req)
		}
		parentCtx := r.activeCallCtx
		if parentCtx == nil {
			parentCtx = r.lifecycleCtx
		}
		if parentCtx == nil {
			parentCtx = context.Background()
		}

		reqCtx, reqCancel := context.WithCancel(parentCtx)
		var abortedBySignal atomic.Bool
		var sigObj *goja.Object
		var abortListener goja.Value
		if optObj := call.Arguments[0].ToObject(vm); optObj != nil {
			sigVal := optObj.Get("signal")
			if sigVal != nil && !goja.IsUndefined(sigVal) && !goja.IsNull(sigVal) {
				if so := sigVal.ToObject(vm); so != nil {
					if abortedVal := so.Get("aborted"); abortedVal != nil && abortedVal.ToBoolean() {
						reqCancel()
						_ = reject(vm.ToValue(map[string]any{
							"code":    string(ErrCodeAborted),
							"message": "request aborted",
						}))
						return vm.ToValue(p)
					}
					if addFn, ok := goja.AssertFunction(so.Get("addEventListener")); ok {
						sigObj = so
						abortListener = vm.ToValue(func(goja.FunctionCall) goja.Value {
							abortedBySignal.Store(true)
							reqCancel()
							return goja.Undefined()
						})
						_, _ = addFn(so, vm.ToValue("abort"), abortListener)
					}
				}
			}
		}

		go func() {
			stopLife := func() bool { return false }
			if r.lifecycleCtx != nil && parentCtx != r.lifecycleCtx {
				stopLife = context.AfterFunc(r.lifecycleCtx, reqCancel)
			}
			defer func() {
				_ = stopLife()
				reqCancel()
			}()
			resp, err := r.httpClient.Do(reqCtx, req)
			_ = r.postAsync(func(vm *goja.Runtime) {
				if sigObj != nil && abortListener != nil {
					if remFn, ok := goja.AssertFunction(sigObj.Get("removeEventListener")); ok {
						_, _ = remFn(sigObj, vm.ToValue("abort"), abortListener)
					}
				}
				if err != nil {
					code := ErrCodeUpstreamError
					msg := err.Error()
					if abortedBySignal.Load() && errors.Is(err, context.Canceled) {
						code = ErrCodeAborted
						msg = "request aborted"
					}
					_ = reject(vm.ToValue(map[string]any{
						"code":    string(code),
						"message": msg,
					}))
					return
				}
				_ = resolve(vm.ToValue(map[string]any{
					"status":     resp.Status,
					"headers":    resp.Headers,
					"rawHeaders": resp.RawHeaders,
					"cookies":    resp.Cookies,
					"body":       resp.Body,
					"url":        resp.URL,
				}))
			})
		}()
		return vm.ToValue(p)
	})
	return obj
}

func (r *Runtime) makeCryptoAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("md5", func(s string) string { return md5Hex(s) })
	_ = obj.Set("sha256", func(s string) string { return sha256Hex(s) })
	_ = obj.Set("hmacSha256", func(key, msg string) string { return hmacSha256Hex(key, msg) })
	_ = obj.Set("base64Encode", func(s string) string { return base64Encode(s) })
	_ = obj.Set("base64Decode", func(s string) string {
		decoded, err := base64Decode(s)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return decoded
	})
	_ = obj.Set("hexEncode", func(s string) string { return hexEncode(s) })
	_ = obj.Set("hexDecode", func(s string) string {
		decoded, err := hexDecode(s)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return decoded
	})
	_ = obj.Set("aesEncrypt", func(plain, key string, rest ...string) string {
		iv, mode := "", "cbc"
		if len(rest) > 0 {
			iv = rest[0]
		}
		if len(rest) > 1 && rest[1] != "" {
			mode = rest[1]
		}
		out, err := aesEncryptBase64(plain, key, iv, mode)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return out
	})
	_ = obj.Set("aesDecrypt", func(cipherB64, key string, rest ...string) string {
		iv, mode := "", "cbc"
		if len(rest) > 0 {
			iv = rest[0]
		}
		if len(rest) > 1 && rest[1] != "" {
			mode = rest[1]
		}
		out, err := aesDecryptBase64(cipherB64, key, iv, mode)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return out
	})
	_ = obj.Set("zlibInflate", func(b64 string) string {
		out, err := zlibInflateBase64(b64)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return out
	})
	_ = obj.Set("gzipDecompress", func(b64 string) string {
		out, err := gzipDecompressBase64(b64)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return out
	})
	_ = obj.Set("xorBase64", func(plain, key string) string { return xorBase64(plain, key) })
	_ = obj.Set("randomHex", func(n int) string { return randomHex(n) })
	_ = obj.Set("krcDecode", func(raw string) string {
		decoded, err := decodeKRC(raw)
		if err != nil {
			panic(vm.ToValue(err.Error()))
		}
		return decoded
	})
	return obj
}

func (r *Runtime) makeStorageAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	checkPerm := func() {
		if !r.opts.Manifest.HasPermission(PermStorageLocal) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermStorageLocal))
		}
	}
	_ = obj.Set("get", func(key string) any {
		checkPerm()
		return r.storage.Get(key)
	})
	_ = obj.Set("keys", func() []string {
		checkPerm()
		return r.storage.Keys()
	})
	_ = obj.Set("clear", func() {
		checkPerm()
		if err := r.storage.Clear(); err != nil {
			panic(vm.ToValue(err.Error()))
		}
	})
	_ = obj.Set("set", func(key string, val any) {
		checkPerm()
		if err := r.storage.Set(key, val); err != nil {
			panic(vm.ToValue(err.Error()))
		}
	})
	_ = obj.Set("delete", func(key string) {
		checkPerm()
		if err := r.storage.Delete(key); err != nil {
			panic(vm.ToValue(err.Error()))
		}
	})
	return obj
}

func (r *Runtime) makeConfigAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("get", func(key string, defVal ...any) any {
		if r.opts.Config != nil {
			if v, ok := r.opts.Config.Get(key); ok {
				return v
			}
		}
		for _, f := range r.opts.Manifest.ConfigSchema {
			if f.Key == key && f.Default != nil {
				return f.Default
			}
		}
		if len(defVal) > 0 {
			return defVal[0]
		}
		return nil
	})
	_ = obj.Set("all", func() map[string]any {
		out := make(map[string]any)
		for _, f := range r.opts.Manifest.ConfigSchema {
			if f.Default != nil {
				out[f.Key] = f.Default
			}
		}
		if r.opts.Config != nil {
			for k, v := range r.opts.Config.All() {
				out[k] = v
			}
		}
		return out
	})
	_ = obj.Set("onChange", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		cb, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			panic(vm.NewTypeError("config.onChange: function required"))
		}
		r.timerMu.Lock()
		r.listenerSeq++
		id := r.listenerSeq
		r.configCbs = append(r.configCbs, configListener{id: id, fn: cb})
		r.timerMu.Unlock()
		d := vm.NewObject()
		_ = d.Set("dispose", func() {
			r.timerMu.Lock()
			r.configCbs = slices.DeleteFunc(r.configCbs, func(c configListener) bool { return c.id == id })
			r.timerMu.Unlock()
		})
		return d
	})
	return obj
}

func (r *Runtime) makeEventsAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	checkPerm := func() {
		if !r.opts.Manifest.HasPermission(PermEventsSub) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermEventsSub))
		}
	}
	_ = obj.Set("on", func(call goja.FunctionCall) goja.Value {
		checkPerm()
		if len(call.Arguments) < 2 || r.opts.EventBus == nil {
			return vm.ToValue(map[string]any{"dispose": func() {}})
		}
		eventName := strings.TrimSpace(call.Arguments[0].String())
		if eventName == "" {
			panic(vm.NewTypeError("events.on: event name is required"))
		}
		cb, ok := goja.AssertFunction(call.Arguments[1])
		if !ok {
			panic(vm.NewTypeError("events.on: callback function required"))
		}
		r.timerMu.Lock()
		if r.activeEventSubs >= maxEventSubsPerPlugin {
			r.timerMu.Unlock()
			panic(vm.ToValue(ErrQuotaExceeded.Error() + ": too many event subscriptions"))
		}
		r.activeEventSubs++
		r.timerMu.Unlock()

		sub := r.opts.EventBus.Subscribe(eventName, func(ev string, payload any) {
			_ = r.postAsync(func(vm *goja.Runtime) {
				_, _ = cb(goja.Undefined(), vm.ToValue(payload), vm.ToValue(ev))
			})
		})
		dispose := sync.OnceFunc(func() {
			sub.Dispose()
			r.timerMu.Lock()
			if r.activeEventSubs > 0 {
				r.activeEventSubs--
			}
			r.timerMu.Unlock()
		})
		disp := DisposableFunc(dispose)
		r.bag.Add(disp)
		d := vm.NewObject()
		_ = d.Set("dispose", dispose)
		return d
	})
	_ = obj.Set("emit", func(call goja.FunctionCall) goja.Value {
		checkPerm()
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("events.emit: event name is required"))
		}
		eventName := strings.TrimSpace(call.Arguments[0].String())
		if eventName == "" {
			panic(vm.NewTypeError("events.emit: event name is required"))
		}
		if strings.HasPrefix(eventName, "plugin:") {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": reserved host event namespace plugin:*"))
		}
		if r.opts.EventBus == nil {
			return goja.Undefined()
		}
		var data any
		if len(call.Arguments) > 1 {
			data = call.Arguments[1].Export()
		}
		r.opts.EventBus.Emit(eventName, data)
		return goja.Undefined()
	})
	return obj
}

func (r *Runtime) makeTimersAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	addTimer := func(repeat bool, call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		cb, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			panic(vm.NewTypeError("timers: function required"))
		}
		delayMs := minTimerIntervalMs
		if len(call.Arguments) > 1 {
			delayMs = max(int(call.Arguments[1].ToInteger()), minTimerIntervalMs)
		}
		r.timerMu.Lock()
		if r.activeTimer >= maxPluginTimers {
			r.timerMu.Unlock()
			panic(vm.ToValue("plugin: active timer limit reached"))
		}
		r.activeTimer++
		r.timerMu.Unlock()

		stop := make(chan struct{})
		var stopOnce sync.Once
		cancelFn := func() {
			stopOnce.Do(func() {
				close(stop)
				r.timerMu.Lock()
				if r.activeTimer > 0 {
					r.activeTimer--
				}
				r.timerMu.Unlock()
			})
		}
		d := DisposableFunc(cancelFn)
		r.bag.Add(d)

		dur := time.Duration(delayMs) * time.Millisecond
		go func() {
			if !repeat {
				timer := time.NewTimer(dur)
				defer timer.Stop()
				select {
				case <-timer.C:
					_ = r.postAsync(func(vm *goja.Runtime) {
						_, _ = cb(goja.Undefined())
					})
					cancelFn()
				case <-stop:
				case <-r.stopCh:
					cancelFn()
				}
				return
			}
			ticker := time.NewTicker(dur)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					_ = r.postAsync(func(vm *goja.Runtime) {
						_, _ = cb(goja.Undefined())
					})
				case <-stop:
					return
				case <-r.stopCh:
					cancelFn()
					return
				}
			}
		}()

		ret := vm.NewObject()
		_ = ret.Set("dispose", func() { cancelFn() })
		return ret
	}
	_ = obj.Set("setTimeout", func(call goja.FunctionCall) goja.Value { return addTimer(false, call) })
	_ = obj.Set("setInterval", func(call goja.FunctionCall) goja.Value { return addTimer(true, call) })
	_ = obj.Set("clear", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			if d := r.toDisposable(vm, call.Arguments[0]); d != nil {
				d.Dispose()
			}
		}
		return goja.Undefined()
	})
	return obj
}

func (r *Runtime) makeSourcesAPI(vm *goja.Runtime) *goja.Object {
	obj := vm.NewObject()
	_ = obj.Set("register", func(call goja.FunctionCall) goja.Value {
		if !r.opts.Manifest.HasPermission(PermSourceRegister) {
			panic(vm.ToValue(ErrPermissionDenied.Error() + ": " + PermSourceRegister))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("sources.register(descriptor, adapter) requires 2 arguments"))
		}
		var desc SourceContribution
		if raw, err := json.Marshal(call.Arguments[0].Export()); err == nil {
			_ = json.Unmarshal(raw, &desc)
		}
		desc.ID = strings.TrimSpace(desc.ID)
		if desc.ID == "" {
			panic(vm.NewTypeError("sources.register: descriptor.id is required"))
		}
		if !r.declaresSource(desc.ID) {
			panic(vm.ToValue(fmt.Errorf("%w: source %q is not declared in manifest contributes.sources", ErrPermissionDenied, desc.ID).Error()))
		}
		adapterObj := call.Arguments[1].ToObject(vm)
		if adapterObj == nil {
			panic(vm.NewTypeError("sources.register: adapter must be an object"))
		}
		if r.opts.RegisterSrc == nil {
			d := vm.NewObject()
			_ = d.Set("dispose", func() {})
			return d
		}
		bridge := newPluginMusicProvider(r, desc, adapterObj)
		disp := r.opts.RegisterSrc(bridge)
		d := vm.NewObject()
		dispose := func() {}
		if disp != nil {
			// Manual unmount and runtime teardown share a single cleanup.
			dispose = sync.OnceFunc(disp.Dispose)
			r.bag.Add(DisposableFunc(dispose))
		}
		_ = d.Set("dispose", dispose)
		return d
	})
	return obj
}

func (r *Runtime) declaresSource(id string) bool {
	for _, s := range r.opts.Manifest.Contributes.Sources {
		if s.ID == id {
			return true
		}
	}
	return false
}

func extractJSErrorObject(obj *goja.Object, exported any) map[string]any {
	out := make(map[string]any)
	if m, ok := exported.(map[string]any); ok {
		for k, v := range m {
			out[k] = v
		}
	}
	if obj == nil {
		return out
	}
	for _, key := range []string{"code", "message", "msg", "retryAfterMs"} {
		if v := obj.Get(key); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			out[key] = v.Export()
		}
	}
	return out
}

func mapJSError(vm *goja.Runtime, err error) error {
	if err == nil {
		return nil
	}
	if exc, ok := err.(*goja.Exception); ok {
		val := exc.Value()
		if val != nil {
			if vm != nil {
				if obj := val.ToObject(vm); obj != nil {
					fields := extractJSErrorObject(obj, val.Export())
					if len(fields) > 0 && (fields["code"] != nil || fields["message"] != nil || fields["msg"] != nil) {
						parsed := parseRejectedReason(fields)
						var pe *PluginError
						if errors.As(parsed, &pe) || errors.Is(parsed, music.ErrNeedLogin) || errors.Is(parsed, music.ErrNoPermission) || errors.Is(parsed, music.ErrNotSupported) {
							return parsed
						}
						return fmt.Errorf("%w: %s", ErrPluginCrash, parsed.Error())
					}
				}
			}
			if m, isMap := val.Export().(map[string]any); isMap {
				return parseRejectedReason(m)
			}
			return fmt.Errorf("%w: %s", ErrPluginCrash, val.String())
		}
	}
	return fmt.Errorf("%w: %v", ErrPluginCrash, err)
}

func parseRejectedReason(reason any) error {
	switch v := reason.(type) {
	case map[string]any:
		msg := toString(v["message"])
		if v["code"] == "NOT_SUPPORTED" {
			return music.ErrNotSupported
		}
		if msg == "" {
			msg = toString(v["msg"])
		}
		if ec := ParseErrorCode(toString(v["code"])); ec != "" {
			return NewPluginError(ec, msg, toInt(v["retryAfterMs"]))
		}
		code := toInt(v["code"])
		if code == 401 {
			return NewPluginError(ErrCodeAuthRequired, msg, 0)
		}
		if code == 403 {
			return NewPluginError(ErrCodeCopyrightRestricted, msg, 0)
		}
		if code == 429 {
			return NewPluginError(ErrCodeRateLimited, msg, toInt(v["retryAfterMs"]))
		}
		if code == 404 {
			if msg != "" {
				return NewPluginError(ErrCodeNotFound, msg, 0)
			}
			return music.ErrNotSupported
		}
		if msg != "" {
			return errors.New(msg)
		}
	case string:
		if v != "" {
			return errors.New(v)
		}
	}
	return fmt.Errorf("%v", reason)
}
