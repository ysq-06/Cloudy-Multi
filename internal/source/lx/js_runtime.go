package lx

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"netease-music-mygo/internal/music"
)

// TrackMeta supplies optional track metadata passed to LX JS scripts alongside
// source, songID, and requested quality.
type TrackMeta struct {
	Name       string
	Artist     string
	Album      string
	DurationMs int64
}

type jsResult struct {
	url string
	err error
}

// ExecuteScriptStream executes an LX Music standard JS custom source script in
// a pure-Go goja sandbox (providing globalThis.lx, request, fetch, Promise,
// timers, Buffer, and utils) and resolves a playable stream URL.
func ExecuteScriptStream(ctx context.Context, script, scriptName, lxSource, songID, lxQuality string, meta TrackMeta) (*StreamResult, error) {
	if strings.TrimSpace(script) == "" {
		return nil, errors.New("lx: 空的 JS 音源脚本")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	execCtx, cancelExec := context.WithTimeout(ctx, 5*time.Second)
	defer cancelExec()

	tasks := make(chan func(), 256)
	stopCh := make(chan struct{})
	resCh := make(chan jsResult, 1)
	var stopOnce sync.Once

	var (
		mu          sync.Mutex
		timers      = make(map[int]*time.Timer)
		reqCancels  = make(map[int]context.CancelFunc)
		nextTimerID = 1
		nextReqID   = 1
		reqCount    = 0
	)

	cleanupAll := func() {
		mu.Lock()
		for id, tm := range timers {
			tm.Stop()
			delete(timers, id)
		}
		for id, fn := range reqCancels {
			fn()
			delete(reqCancels, id)
		}
		mu.Unlock()
	}

	finish := func(streamURL string, err error) {
		stopOnce.Do(func() {
			close(stopCh)
			cleanupAll()
			resCh <- jsResult{url: streamURL, err: err}
		})
	}

	post := func(fn func()) {
		select {
		case <-stopCh:
			return
		default:
		}
		select {
		case tasks <- fn:
		case <-stopCh:
		}
	}

	go func() {
		vm := goja.New()
		vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))

		// Interrupt JS execution if the context is canceled or times out.
		go func() {
			select {
			case <-execCtx.Done():
				vm.Interrupt("timeout")
				finish("", execCtx.Err())
			case <-stopCh:
			}
		}()

		var reqHandler goja.Callable
		installJSGlobals(vm, execCtx, post, &mu, timers, reqCancels, &nextTimerID, &nextReqID, &reqCount, script, scriptName, func(fn goja.Callable) {
			reqHandler = fn
		})

		if _, err := vm.RunString(script); err != nil {
			finish("", fmt.Errorf("lx-js: 脚本初始化失败: %w", err))
			return
		}

		invokeRequest := func() {
			if reqHandler == nil {
				finish("", errors.New("lx-js: 脚本未注册 request 监听回调"))
				return
			}
			payload := map[string]any{
				"source": lxSource,
				"action": "musicUrl",
				"info": map[string]any{
					"type": lxQuality,
					"musicInfo": map[string]any{
						"id":          songID,
						"songmid":     songID,
						"mid":         songID,
						"strMediaMid": songID,
						"hash":        songID,
						"copyrightId": songID,
						"rid":         songID,
						"name":        meta.Name,
						"singer":      meta.Artist,
						"albumName":   meta.Album,
						"album":       meta.Album,
						"source":      lxSource,
					},
				},
			}
			ret, err := reqHandler(goja.Undefined(), vm.ToValue(payload))
			if err != nil {
				finish("", fmt.Errorf("lx-js: 取流调用失败: %w", err))
				return
			}
			handleJSReturn(vm, ret, finish)
		}

		var waitAsync func(attempts int)
		waitAsync = func(attempts int) {
			if reqHandler != nil || attempts >= 16 {
				invokeRequest()
				return
			}
			tm := time.AfterFunc(50*time.Millisecond, func() {
				post(func() { waitAsync(attempts + 1) })
			})
			mu.Lock()
			timers[nextTimerID] = tm
			nextTimerID++
			mu.Unlock()
		}
		waitAsync(0)

		for {
			select {
			case <-stopCh:
				return
			case fn := <-tasks:
				if fn != nil {
					fn()
				}
			}
		}
	}()

	out := <-resCh
	if out.err != nil {
		return nil, out.err
	}
	streamURL := strings.TrimSpace(out.url)
	if !strings.HasPrefix(streamURL, "http://") && !strings.HasPrefix(streamURL, "https://") {
		return nil, music.ErrNoPermission
	}
	return finalizeStreamResult(ctx, streamURL, lxQuality, meta.DurationMs)
}

func handleJSReturn(vm *goja.Runtime, ret goja.Value, finish func(string, error)) {
	if ret == nil || goja.IsUndefined(ret) || goja.IsNull(ret) {
		finish("", music.ErrNoPermission)
		return
	}
	if obj := ret.ToObject(vm); obj != nil {
		if thenVal := obj.Get("then"); thenVal != nil {
			if thenFn, ok := goja.AssertFunction(thenVal); ok {
				onResolve := vm.ToValue(func(call goja.FunctionCall) goja.Value {
					u, err := extractURLValue(vm, call.Argument(0))
					finish(u, err)
					return goja.Undefined()
				})
				onReject := vm.ToValue(func(call goja.FunctionCall) goja.Value {
					msg := "lx-js: 脚本返回拒绝"
					if arg := call.Argument(0); arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
						if o := arg.ToObject(vm); o != nil {
							if m := o.Get("message"); m != nil && !goja.IsUndefined(m) {
								msg = m.String()
							} else {
								msg = arg.String()
							}
						} else {
							msg = arg.String()
						}
					}
					finish("", errors.New(msg))
					return goja.Undefined()
				})
				if _, err := thenFn(ret, onResolve, onReject); err != nil {
					finish("", err)
				}
				return
			}
		}
	}
	u, err := extractURLValue(vm, ret)
	finish(u, err)
}

func extractURLValue(vm *goja.Runtime, val goja.Value) (string, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return "", music.ErrNoPermission
	}
	if s, ok := val.Export().(string); ok {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return s, nil
		}
		return "", music.ErrNoPermission
	}
	if obj := val.ToObject(vm); obj != nil {
		if u := obj.Get("url"); u != nil && !goja.IsUndefined(u) && !goja.IsNull(u) {
			s := strings.TrimSpace(u.String())
			if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
				return s, nil
			}
		}
	}
	return "", music.ErrNoPermission
}

const maxJSHTTPRequests = 12

func installJSGlobals(
	vm *goja.Runtime,
	execCtx context.Context,
	post func(func()),
	mu *sync.Mutex,
	timers map[int]*time.Timer,
	reqCancels map[int]context.CancelFunc,
	nextTimerID, nextReqID, reqCount *int,
	script, scriptName string,
	onRegisterRequest func(goja.Callable),
) {
	g := vm.GlobalObject()
	_ = g.Set("window", g)
	_ = g.Set("self", g)

	// No-op console with grouping & diagnostics helpers used by community scripts
	noop := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	_ = vm.Set("console", map[string]any{
		"log": noop, "info": noop, "warn": noop, "error": noop, "debug": noop,
		"group": noop, "groupEnd": noop, "groupCollapsed": noop,
		"table": noop, "dir": noop, "time": noop, "timeEnd": noop, "trace": noop,
	})

	// Timers
	_ = vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return vm.ToValue(0)
		}
		delayMs := int64(0)
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			delayMs = call.Argument(1).ToInteger()
		}
		if delayMs < 0 {
			delayMs = 0
		}
		var args []goja.Value
		if len(call.Arguments) > 2 {
			args = append(args, call.Arguments[2:]...)
		}

		mu.Lock()
		id := *nextTimerID
		*nextTimerID++
		var tm *time.Timer
		tm = time.AfterFunc(time.Duration(delayMs)*time.Millisecond, func() {
			post(func() {
				mu.Lock()
				cur, alive := timers[id]
				if !alive || cur != tm {
					mu.Unlock()
					return
				}
				delete(timers, id)
				mu.Unlock()
				_, _ = fn(goja.Undefined(), args...)
			})
		})
		timers[id] = tm
		mu.Unlock()
		return vm.ToValue(id)
	})
	_ = vm.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		id := int(call.Argument(0).ToInteger())
		mu.Lock()
		if tm, ok := timers[id]; ok {
			tm.Stop()
			delete(timers, id)
		}
		mu.Unlock()
		return goja.Undefined()
	})

	// atob / btoa
	_ = vm.Set("btoa", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(base64.StdEncoding.EncodeToString([]byte(call.Argument(0).String())))
	})
	_ = vm.Set("atob", func(call goja.FunctionCall) goja.Value {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
		if err != nil {
			raw, _ = base64.RawStdEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
		}
		return vm.ToValue(string(raw))
	})

	// Buffer shim
	bufferFrom := func(call goja.FunctionCall) goja.Value {
		enc := "utf8"
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			enc = call.Argument(1).String()
		}
		b := decodeBufferInput(vm, call.Argument(0), enc)
		return makeJSBuffer(vm, b)
	}
	bufToString := func(call goja.FunctionCall) goja.Value {
		enc := "utf8"
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			enc = call.Argument(1).String()
		}
		return vm.ToValue(encodeBufferOutput(extractJSBytes(vm, call.Argument(0)), enc))
	}
	_ = vm.Set("Buffer", map[string]any{
		"from": bufferFrom,
		"isBuffer": func(call goja.FunctionCall) goja.Value {
			if obj := call.Argument(0).ToObject(vm); obj != nil {
				if v := obj.Get("_rawBytes"); v != nil && !goja.IsUndefined(v) {
					return vm.ToValue(true)
				}
			}
			_, ok := call.Argument(0).Export().([]byte)
			return vm.ToValue(ok)
		},
		"alloc": func(call goja.FunctionCall) goja.Value {
			n := int(call.Argument(0).ToInteger())
			if n < 0 {
				n = 0
			}
			return makeJSBuffer(vm, make([]byte, n))
		},
		"concat": func(call goja.FunctionCall) goja.Value {
			var combined []byte
			if obj := call.Argument(0).ToObject(vm); obj != nil {
				l := int(obj.Get("length").ToInteger())
				for i := 0; i < l; i++ {
					combined = append(combined, extractJSBytes(vm, obj.Get(strconv.Itoa(i)))...)
				}
			}
			return makeJSBuffer(vm, combined)
		},
	})

	// URLSearchParams minimal constructor
	_ = vm.Set("URLSearchParams", func(call goja.ConstructorCall) *goja.Object {
		vals := url.Values{}
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			arg := call.Arguments[0]
			if s, ok := arg.Export().(string); ok {
				vals, _ = url.ParseQuery(strings.TrimPrefix(s, "?"))
			} else if m, ok := arg.Export().(map[string]any); ok {
				for k, v := range m {
					vals.Set(k, fmt.Sprint(v))
				}
			}
		}
		o := call.This
		_ = o.Set("get", func(c goja.FunctionCall) goja.Value {
			k := c.Argument(0).String()
			if !vals.Has(k) {
				return goja.Null()
			}
			return vm.ToValue(vals.Get(k))
		})
		_ = o.Set("set", func(c goja.FunctionCall) goja.Value {
			vals.Set(c.Argument(0).String(), c.Argument(1).String())
			return goja.Undefined()
		})
		_ = o.Set("append", func(c goja.FunctionCall) goja.Value {
			vals.Add(c.Argument(0).String(), c.Argument(1).String())
			return goja.Undefined()
		})
		_ = o.Set("toString", func(goja.FunctionCall) goja.Value {
			return vm.ToValue(vals.Encode())
		})
		return nil
	})

	// Browser-like fetch(url, init) returning a Promise
	_ = vm.Set("fetch", func(call goja.FunctionCall) goja.Value {
		targetURL := strings.TrimSpace(call.Argument(0).String())
		opts := extractOptionsMap(vm, call.Argument(1))
		p, resolve, reject := vm.NewPromise()
		startHTTPAsync(execCtx, mu, reqCancels, nextReqID, reqCount, targetURL, opts, func(err error, status int, statusMsg string, hdrs map[string]string, bodyAny any, rawStr string) {
			post(func() {
				if err != nil {
					_ = reject(vm.ToValue(err.Error()))
					_, _ = vm.RunString("void 0")
					return
				}
				_ = resolve(map[string]any{
					"ok":         status >= 200 && status < 300,
					"status":     status,
					"statusText": statusMsg,
					"headers": map[string]any{
						"get": func(c goja.FunctionCall) goja.Value {
							if v, ok := hdrs[strings.ToLower(c.Argument(0).String())]; ok {
								return vm.ToValue(v)
							}
							return goja.Null()
						},
					},
					"json": func(goja.FunctionCall) goja.Value {
						jp, jRes, _ := vm.NewPromise()
						_ = jRes(bodyAny)
						return vm.ToValue(jp)
					},
					"text": func(goja.FunctionCall) goja.Value {
						tp, tRes, _ := vm.NewPromise()
						_ = tRes(rawStr)
						return vm.ToValue(tp)
					},
				})
				_, _ = vm.RunString("void 0")
			})
		})
		return vm.ToValue(p)
	})

	// globalThis.lx bridge
	parsedMeta := ParseScriptMetadata(script)
	infoName := scriptName
	if infoName == "" {
		infoName = parsedMeta.Name
	}
	lxObj := map[string]any{
		"EVENT_NAMES": map[string]any{
			"request":     "request",
			"inited":      "inited",
			"updateAlert": "updateAlert",
		},
		"env":     "desktop",
		"version": "2.0.0",
		"currentScriptInfo": map[string]any{
			"name":        infoName,
			"description": parsedMeta.Description,
			"version":     parsedMeta.Version,
			"author":      parsedMeta.Author,
			"homepage":    parsedMeta.Homepage,
			"rawScript":   script,
		},
		"on": func(call goja.FunctionCall) goja.Value {
			p, res, rej := vm.NewPromise()
			ev := call.Argument(0).String()
			if ev == "request" {
				if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
					onRegisterRequest(fn)
				}
				_ = res(goja.Undefined())
			} else {
				_ = rej(vm.ToValue("The event is not supported: " + ev))
			}
			return vm.ToValue(p)
		},
		"send": func(call goja.FunctionCall) goja.Value {
			p, res, _ := vm.NewPromise()
			_ = res(goja.Undefined())
			return vm.ToValue(p)
		},
		"request": func(call goja.FunctionCall) goja.Value {
			targetURL := strings.TrimSpace(call.Argument(0).String())
			var opts map[string]any
			var cb goja.Callable
			if len(call.Arguments) >= 3 {
				opts = extractOptionsMap(vm, call.Argument(1))
				cb, _ = goja.AssertFunction(call.Argument(2))
			} else if len(call.Arguments) == 2 {
				cb, _ = goja.AssertFunction(call.Argument(1))
			}
			cancel := startHTTPAsync(execCtx, mu, reqCancels, nextReqID, reqCount, targetURL, opts, func(err error, status int, statusMsg string, hdrs map[string]string, bodyAny any, rawStr string) {
				if cb == nil {
					return
				}
				post(func() {
					if err != nil {
						_, _ = cb(goja.Undefined(), vm.ToValue(map[string]any{"message": err.Error()}), goja.Null(), goja.Null())
						return
					}
					respObj := map[string]any{
						"statusCode":    status,
						"statusMessage": statusMsg,
						"headers":       hdrs,
						"bytes":         len(rawStr),
						"body":          bodyAny,
						"raw":           makeJSBuffer(vm, []byte(rawStr)),
					}
					_, _ = cb(goja.Undefined(), goja.Null(), vm.ToValue(respObj), vm.ToValue(bodyAny))
				})
			})
			return vm.ToValue(func(goja.FunctionCall) goja.Value {
				cancel()
				return goja.Undefined()
			})
		},
		"utils": map[string]any{
			"buffer": map[string]any{
				"from":        bufferFrom,
				"bufToString": bufToString,
			},
			"crypto": map[string]any{
				"md5": func(call goja.FunctionCall) goja.Value {
					sum := md5.Sum([]byte(call.Argument(0).String()))
					return vm.ToValue(hex.EncodeToString(sum[:]))
				},
				"randomBytes": func(call goja.FunctionCall) goja.Value {
					n := int(call.Argument(0).ToInteger())
					if n < 0 {
						n = 0
					}
					buf := make([]byte, n)
					_, _ = rand.Read(buf)
					return makeJSBuffer(vm, buf)
				},
				"aesEncrypt": func(call goja.FunctionCall) goja.Value {
					plain := extractJSBytes(vm, call.Argument(0))
					mode := strings.ToLower(call.Argument(1).String())
					key := extractJSBytes(vm, call.Argument(2))
					iv := extractJSBytes(vm, call.Argument(3))
					out, err := aesEncryptLX(plain, mode, key, iv)
					if err != nil {
						panic(vm.NewGoError(err))
					}
					return makeJSBuffer(vm, out)
				},
				"rsaEncrypt": func(call goja.FunctionCall) goja.Value {
					plain := extractJSBytes(vm, call.Argument(0))
					key := call.Argument(1).String()
					out, err := rsaEncryptLX(plain, key)
					if err != nil {
						panic(vm.NewGoError(err))
					}
					return makeJSBuffer(vm, out)
				},
			},
			"zlib": map[string]any{
				"deflate": func(call goja.FunctionCall) goja.Value {
					p, resolve, reject := vm.NewPromise()
					src := extractJSBytes(vm, call.Argument(0))
					var out bytes.Buffer
					zw := zlib.NewWriter(&out)
					if _, err := zw.Write(src); err != nil {
						_ = reject(vm.ToValue(err.Error()))
					} else if err := zw.Close(); err != nil {
						_ = reject(vm.ToValue(err.Error()))
					} else {
						_ = resolve(makeJSBuffer(vm, out.Bytes()))
					}
					return vm.ToValue(p)
				},
				"inflate": func(call goja.FunctionCall) goja.Value {
					p, resolve, reject := vm.NewPromise()
					src := extractJSBytes(vm, call.Argument(0))
					zr, err := zlib.NewReader(bytes.NewReader(src))
					if err != nil {
						_ = reject(vm.ToValue(err.Error()))
						return vm.ToValue(p)
					}
					defer zr.Close()
					out, err := io.ReadAll(io.LimitReader(zr, 4<<20))
					if err != nil {
						_ = reject(vm.ToValue(err.Error()))
						return vm.ToValue(p)
					}
					_ = resolve(makeJSBuffer(vm, out))
					return vm.ToValue(p)
				},
			},
		},
	}
	_ = vm.Set("lx", lxObj)
}

func startHTTPAsync(
	execCtx context.Context,
	mu *sync.Mutex,
	reqCancels map[int]context.CancelFunc,
	nextReqID, reqCount *int,
	targetURL string,
	opts map[string]any,
	done func(err error, status int, statusMsg string, hdrs map[string]string, bodyAny any, rawStr string),
) context.CancelFunc {
	mu.Lock()
	if reqCount != nil && *reqCount >= maxJSHTTPRequests {
		mu.Unlock()
		if done != nil {
			done(errors.New("lx-js: 请求次数超限"), 0, "", nil, nil, "")
		}
		return func() {}
	}
	if reqCount != nil {
		*reqCount++
	}
	mu.Unlock()

	timeout := 4 * time.Second
	if opts != nil {
		if tv, ok := opts["timeout"]; ok {
			switch n := tv.(type) {
			case int64:
				if n > 0 {
					timeout = time.Duration(n) * time.Millisecond
				}
			case float64:
				if n > 0 {
					timeout = time.Duration(n) * time.Millisecond
				}
			}
		}
	}
	if timeout < 500*time.Millisecond {
		timeout = 500 * time.Millisecond
	}
	if timeout > 5*time.Second {
		timeout = 5 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(execCtx, timeout)
	mu.Lock()
	reqID := *nextReqID
	*nextReqID++
	reqCancels[reqID] = cancel
	mu.Unlock()

	cleanup := func() {
		cancel()
		mu.Lock()
		delete(reqCancels, reqID)
		mu.Unlock()
	}

	go func() {
		defer cleanup()

		method := http.MethodGet
		if opts != nil {
			if m, ok := opts["method"].(string); ok && strings.TrimSpace(m) != "" {
				method = strings.ToUpper(strings.TrimSpace(m))
			}
		}

		var bodyReader io.Reader
		contentType := ""
		if opts != nil {
			if b, ok := opts["body"]; ok && b != nil {
				switch v := b.(type) {
				case string:
					bodyReader = strings.NewReader(v)
				default:
					if raw, err := json.Marshal(v); err == nil {
						bodyReader = bytes.NewReader(raw)
						contentType = "application/json"
					}
				}
			} else if f, ok := opts["form"]; ok && f != nil {
				switch v := f.(type) {
				case string:
					bodyReader = strings.NewReader(v)
				case map[string]any:
					vals := url.Values{}
					for fk, fv := range v {
						vals.Set(fk, fmt.Sprint(fv))
					}
					bodyReader = strings.NewReader(vals.Encode())
				}
				contentType = "application/x-www-form-urlencoded"
			} else if f, ok := opts["formData"]; ok && f != nil {
				switch v := f.(type) {
				case string:
					bodyReader = strings.NewReader(v)
				case map[string]any:
					vals := url.Values{}
					for fk, fv := range v {
						vals.Set(fk, fmt.Sprint(fv))
					}
					bodyReader = strings.NewReader(vals.Encode())
				}
				contentType = "application/x-www-form-urlencoded"
			}
		}

		req, err := http.NewRequestWithContext(reqCtx, method, targetURL, bodyReader)
		if err != nil {
			done(err, 0, "", nil, nil, "")
			return
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		hasUA := false
		if opts != nil {
			if hm, ok := opts["headers"].(map[string]any); ok {
				for hk, hv := range hm {
					if strings.EqualFold(hk, "User-Agent") {
						hasUA = true
					}
					req.Header.Set(hk, fmt.Sprint(hv))
				}
			}
		}
		if !hasUA {
			req.Header.Set("User-Agent", "lx-music-request/2.0.0")
		}

		client := &http.Client{Timeout: timeout}
		if opts != nil {
			if fm, ok := opts["follow_max"]; ok {
				disableRedirect := false
				switch n := fm.(type) {
				case int64:
					disableRedirect = n <= 0
				case float64:
					disableRedirect = n <= 0
				}
				if disableRedirect {
					client.CheckRedirect = func(*http.Request, []*http.Request) error {
						return http.ErrUseLastResponse
					}
				}
			}
		}

		resp, err := client.Do(req)
		if err != nil {
			done(err, 0, "", nil, nil, "")
			return
		}
		defer resp.Body.Close()

		rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			done(err, resp.StatusCode, resp.Status, nil, nil, "")
			return
		}
		hdrs := make(map[string]string, len(resp.Header))
		for k, vals := range resp.Header {
			if len(vals) > 0 {
				hdrs[strings.ToLower(k)] = vals[0]
			}
		}
		rawStr := string(rawBytes)
		var bodyAny any = rawStr
		trimmed := strings.TrimSpace(rawStr)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var parsed any
			if json.Unmarshal(rawBytes, &parsed) == nil {
				bodyAny = parsed
			}
		}
		done(nil, resp.StatusCode, resp.Status, hdrs, bodyAny, rawStr)
	}()

	return cleanup
}

func extractOptionsMap(vm *goja.Runtime, val goja.Value) map[string]any {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil
	}
	if m, ok := val.Export().(map[string]any); ok {
		return m
	}
	return nil
}

func makeJSBuffer(vm *goja.Runtime, data []byte) goja.Value {
	buf := vm.NewObject()
	cp := append([]byte(nil), data...)
	_ = buf.Set("_rawBytes", cp)
	_ = buf.Set("length", len(cp))
	_ = buf.Set("toString", func(call goja.FunctionCall) goja.Value {
		enc := "utf8"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			enc = call.Arguments[0].String()
		}
		return vm.ToValue(encodeBufferOutput(cp, enc))
	})
	_ = buf.Set("slice", func(call goja.FunctionCall) goja.Value {
		start := int(call.Argument(0).ToInteger())
		end := len(cp)
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) {
			end = int(call.Argument(1).ToInteger())
		}
		start = max(0, min(len(cp), start))
		end = max(start, min(len(cp), end))
		return makeJSBuffer(vm, cp[start:end])
	})
	return buf
}

func decodeBufferInput(vm *goja.Runtime, val goja.Value, enc string) []byte {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil
	}
	if obj := val.ToObject(vm); obj != nil {
		if raw := obj.Get("_rawBytes"); raw != nil && !goja.IsUndefined(raw) {
			if b, ok := raw.Export().([]byte); ok {
				return append([]byte(nil), b...)
			}
		}
	}
	if s, ok := val.Export().(string); ok {
		switch strings.ToLower(strings.TrimSpace(enc)) {
		case "base64":
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
			if err != nil {
				b, _ = base64.RawStdEncoding.DecodeString(strings.TrimSpace(s))
			}
			return b
		case "hex":
			b, _ := hex.DecodeString(strings.TrimSpace(s))
			return b
		default:
			return []byte(s)
		}
	}
	if b, ok := val.Export().([]byte); ok {
		return append([]byte(nil), b...)
	}
	if arr, ok := val.Export().([]any); ok {
		out := make([]byte, 0, len(arr))
		for _, item := range arr {
			switch n := item.(type) {
			case int64:
				out = append(out, byte(n))
			case float64:
				out = append(out, byte(n))
			}
		}
		return out
	}
	return []byte(val.String())
}

func extractJSBytes(vm *goja.Runtime, val goja.Value) []byte {
	return decodeBufferInput(vm, val, "utf8")
}

func encodeBufferOutput(b []byte, enc string) string {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		return base64.StdEncoding.EncodeToString(b)
	case "hex":
		return hex.EncodeToString(b)
	default:
		return string(b)
	}
}

func aesEncryptLX(plain []byte, mode string, key, iv []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	padLen := bs - len(plain)%bs
	padded := append([]byte(nil), plain...)
	padded = append(padded, bytes.Repeat([]byte{byte(padLen)}, padLen)...)

	out := make([]byte, len(padded))
	if strings.Contains(mode, "ecb") {
		for off := 0; off < len(padded); off += bs {
			block.Encrypt(out[off:off+bs], padded[off:off+bs])
		}
		return out, nil
	}
	if len(iv) != bs {
		iv = make([]byte, bs)
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return out, nil
}

func rsaEncryptLX(plain []byte, pemKey string) ([]byte, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return nil, errors.New("lx-js: invalid PEM public key")
	}
	var pub *rsa.PublicKey
	if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if r, ok := k.(*rsa.PublicKey); ok {
			pub = r
		}
	}
	if pub == nil {
		if r, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
			pub = r
		}
	}
	if pub == nil {
		return nil, errors.New("lx-js: unsupported RSA public key")
	}
	return rsa.EncryptPKCS1v15(rand.Reader, pub, plain)
}
