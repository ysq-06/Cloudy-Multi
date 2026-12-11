package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"netease-music-mygo/internal/distprofile"
)

// ErrNoBrowser 表示机器上找不到 Edge 或 Chrome。
var ErrNoBrowser = errors.New("没有找到 Edge 或 Chrome，无法打开登录页")

// ErrLoginTimeout 表示等到超时也没读到登录态。
var ErrLoginTimeout = errors.New("等待登录超时")

var ErrBrowserStartup = errors.New("未能打开 QQ 音乐登录窗口，请确认 Edge 或 Chrome 可以正常启动后重试")
var ErrLoginWindowClosed = errors.New("QQ 音乐登录窗口已关闭，请重试")

const browserStartupBudget = 6 * time.Second

// browserCandidates 按优先级列出可用的浏览器。都是 Chromium 内核，
// 只有它们支持 --remote-debugging-port。
func browserCandidates() []string {
	var out []string
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		if base == "" {
			continue
		}
		out = append(out,
			filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
			filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
		)
	}
	return out
}

// findBrowser 返回第一个存在的浏览器路径。
func findBrowser() (string, error) {
	for _, p := range browserCandidates() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", ErrNoBrowser
}

// LoginWithBrowser 让用户在浏览器里走 QQ 音乐官方的登录流程，
// 再从调试协议里把 cookie 读回来。
//
// 这里不碰用户日常浏览器的数据：用的是我们自己的 --user-data-dir，
// 只有这个实例会暴露调试端口。
//
// timeout 到了、或者浏览器起不来，都会返回错误；成功返回 cookie 串。
func LoginWithBrowser(ctx context.Context, timeout time.Duration) (string, error) {
	s, err := LoginSessionWithBrowser(ctx, timeout, "")
	return s.Cookie, err
}

// LoginSessionWithBrowser reads the expiry from the selected music-key cookie.
// rejectCookie prevents an explicit re-login from accepting the prior key again.
func LoginSessionWithBrowser(ctx context.Context, timeout time.Duration, rejectCookie string) (Session, error) {
	exe, err := findBrowser()
	if err != nil {
		return Session{}, err
	}
	profile, err := loginProfileDir()
	if err != nil {
		return Session{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return loginWithStartupFallback(ctx, exe, profile, func(ctx context.Context, exe, profile string) (Session, error) {
		return loginBrowserAttempt(ctx, exe, profile, rejectCookie)
	})
}

// Retry startup once, in a separate profile; an open or user-closed window
// must not be followed by a surprise second browser window.
func loginWithStartupFallback(ctx context.Context, exe, profile string, attempt func(context.Context, string, string) (Session, error)) (Session, error) {
	s, err := attempt(ctx, exe, profile)
	if !errors.Is(err, ErrBrowserStartup) || ctx.Err() != nil {
		return s, err
	}
	return attempt(ctx, exe, profile+"-recovery")
}

func loginBrowserAttempt(ctx context.Context, exe, profile, rejectCookie string) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	port, err := freePort()
	if err != nil {
		return Session{}, ErrBrowserStartup
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return Session{}, ErrBrowserStartup
	}

	cmd := exec.Command(exe,
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir="+profile,
		"--no-first-run",
		"--no-default-browser-check",
		"https://y.qq.com/",
	)
	// 浏览器自己开窗口，别把它挂在我们的控制台上。
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return Session{}, ErrBrowserStartup
	}
	go func() {
		_ = cmd.Wait()
	}()
	// Cleanup is limited to the process handle we started. Do not spawn a
	// console or kill arbitrary descendants by PID after a Chromium handoff.
	defer cmd.Process.Kill()
	return waitBrowserLogin(ctx, browserStartupBudget, 300*time.Millisecond, 1500*time.Millisecond, rejectCookie,
		func(ctx context.Context) ([]cdpTarget, error) { return cdpTargetsContext(ctx, port) }, cookieSessionOnPages)
}

type pageProbe func(context.Context) ([]cdpTarget, error)
type loginCookieProbe func([]cdpTarget) (string, time.Time, error)

func waitBrowserLogin(ctx context.Context, startup, startupPoll, loginPoll time.Duration, reject string, targets pageProbe, cookies loginCookieProbe) (Session, error) {
	boot, stop := context.WithTimeout(ctx, startup)
	defer stop()
	ready, misses := false, 0
	for {
		probeCtx := boot
		if ready {
			probeCtx = ctx
		}
		pages, err := targets(probeCtx)
		if ctx.Err() != nil {
			return Session{}, ctx.Err()
		}
		if err == nil {
			ready, misses = true, 0
			cookie, expiry, err := cookies(pages)
			if ctx.Err() != nil {
				return Session{}, ctx.Err()
			}
			s := Session{Cookie: cookie, ExpiresAt: expiry}
			if err == nil && cookie != "" && !s.Expired(time.Now()) && !sameMusicKey(cookie, reject) {
				return s, nil
			}
		} else if ready {
			misses++
			if misses >= 3 {
				return Session{}, ErrLoginWindowClosed
			}
		} else if boot.Err() != nil {
			return Session{}, ErrBrowserStartup
		}
		pause := startupPoll
		if ready {
			pause = loginPoll
		}
		timer := time.NewTimer(pause)
		select {
		case <-timer.C:
		case <-probeCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return Session{}, ctx.Err()
			}
			if !ready {
				return Session{}, ErrBrowserStartup
			}
		}
	}
}

// loginProfileDir 是登录专用配置目录，和用户自己的浏览器互不相干。
// 做成变量是为了测试能指向一个已有登录态的目录。
var loginProfileDir = func() (string, error) {
	if distprofile.Installed() {
		return distprofile.Path("qq", "qq-login")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "music3", "qq-login"), nil
}

// freePort 让系统给一个空闲端口，避免和别的调试实例撞上。
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// readCookies 通过 CDP 读一次全部 cookie，拼成 QQ 音乐认的串。
// 还没登录时返回空串和 nil。
func readCookies(port int) (string, error) {
	cookie, _, err := readCookieSession(port)
	return cookie, err
}

// officialQQPage rejects non-HTTPS and lookalike hostnames.
func officialQQPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Hostname(), "y.qq.com")
}

func readCookieSession(port int) (string, time.Time, error) {
	targets, err := cdpTargets(port)
	if err != nil {
		return "", time.Time{}, err
	}
	return cookieSessionOnPages(targets)
}

func cookieSessionOnPages(targets []cdpTarget) (string, time.Time, error) {
	for _, t := range targets {
		if t.Type != "page" || !officialQQPage(t.URL) || t.WebSocketDebuggerURL == "" {
			continue
		}
		cookies, err := cdpCookies(t.WebSocketDebuggerURL)
		if err != nil {
			return "", time.Time{}, err
		}
		var uin, key string
		var expires time.Time
		for _, c := range cookies {
			switch c.Name {
			case "uin", "p_uin", "wxuin":
				if uin == "" {
					uin = strings.TrimPrefix(c.Value, "o")
				}
			case "qm_keyst", "qqmusic_key":
				if key == "" {
					key = c.Value
					// CDP represents session cookies with -1; invalid/sentinel values
					// remain unknown rather than inventing an expiry.
					expires = sessionExpiryFromCDP(c.Expires)
				}
			}
		}
		if uin != "" && key != "" {
			return fmt.Sprintf("uin=o%s; qm_keyst=%s", uin, key), expires, nil
		}
	}
	return "", time.Time{}, nil
}

func sameMusicKey(a, b string) bool {
	_, ka, _ := parseCookie(a)
	_, kb, _ := parseCookie(b)
	return ka != "" && kb != "" && ka == kb
}

func sessionExpiryFromCDP(seconds float64) time.Time {
	// CDP uses -1 for session cookies; zero, non-finite and unreasonable
	// timestamps are treated as unknown, never guessed.
	if seconds <= 0 || seconds >= 253402300799 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0)
}

// cdpTarget 是 /json/list 里的一项，只留用得上的字段。
type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func cdpTargets(port int) ([]cdpTarget, error) {
	return cdpTargetsContext(context.Background(), port)
}

func cdpTargetsContext(ctx context.Context, port int) ([]cdpTarget, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/list", port), nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out []cdpTarget
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// cdpCookie 是 CDP 返回的 cookie，只取名字和值。
type cdpCookie struct {
	Name    string  `json:"name"`
	Value   string  `json:"value"`
	Expires float64 `json:"expires"`
}

// cdpCookies 连上调试端口，要一次全部 cookie。
// 协议是 JSON-RPC over WebSocket，这里只用两条命令。
func cdpCookies(wsURL string) ([]cdpCookie, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	send := func(id int, method string) error {
		return conn.WriteJSON(map[string]any{"id": id, "method": method})
	}
	if err := send(1, "Network.enable"); err != nil {
		return nil, err
	}
	if err := conn.WriteJSON(map[string]any{"id": 2, "method": "Network.getCookies", "params": map[string]any{"urls": []string{"https://y.qq.com/"}}}); err != nil {
		return nil, err
	}

	for {
		var msg struct {
			ID     int `json:"id"`
			Result struct {
				Cookies []cdpCookie `json:"cookies"`
			} `json:"result"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			return nil, err
		}
		if msg.ID == 2 {
			return msg.Result.Cookies, nil
		}
	}
}

// BrowserReady 报告这台机器上有没有能用来登录的浏览器。
func BrowserReady() bool {
	_, err := findBrowser()
	return err == nil
}
