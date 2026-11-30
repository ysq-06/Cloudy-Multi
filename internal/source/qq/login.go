package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// ErrNoBrowser 表示机器上找不到 Edge 或 Chrome。
var ErrNoBrowser = errors.New("没有找到 Edge 或 Chrome，无法打开登录页")

// ErrLoginTimeout 表示等到超时也没读到登录态。
var ErrLoginTimeout = errors.New("等待登录超时")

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
	exe, err := findBrowser()
	if err != nil {
		return "", err
	}
	port, err := freePort()
	if err != nil {
		return "", err
	}
	profile, err := loginProfileDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return "", err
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
		return "", fmt.Errorf("启动浏览器失败：%w", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	defer closeBrowser(cmd)

	deadline := time.Now().Add(timeout)
	for {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if time.Now().After(deadline) {
			return "", ErrLoginTimeout
		}
		select {
		case <-done:
			return "", errors.New("登录窗口被关掉了")
		case <-time.After(1500 * time.Millisecond):
		}

		cookie, err := readCookies(port)
		if err != nil {
			continue // 浏览器可能还没起来，或者页面还在跳转
		}
		if cookie != "" {
			return cookie, nil
		}
	}
}

// closeBrowser 关掉登录窗口。Edge 会派生子进程，只杀父进程会留下
// 一堆后台进程，所以 Windows 上用 taskkill 连整棵树一起关。
func closeBrowser(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		if err := kill.Run(); err == nil {
			return
		}
	}
	_ = cmd.Process.Kill()
}

// loginProfileDir 是登录专用配置目录，和用户自己的浏览器互不相干。
// 做成变量是为了测试能指向一个已有登录态的目录。
var loginProfileDir = func() (string, error) {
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
	targets, err := cdpTargets(port)
	if err != nil {
		return "", err
	}
	for _, t := range targets {
		if t.Type != "page" || !strings.Contains(t.URL, "qq.com") || t.WebSocketDebuggerURL == "" {
			continue
		}
		cookies, err := cdpCookies(t.WebSocketDebuggerURL)
		if err != nil {
			return "", err
		}
		var uin, key string
		for _, c := range cookies {
			switch c.Name {
			case "uin", "p_uin", "wxuin":
				if uin == "" {
					uin = strings.TrimPrefix(c.Value, "o")
				}
			case "qm_keyst", "qqmusic_key":
				if key == "" {
					key = c.Value
				}
			}
		}
		if uin != "" && key != "" {
			return fmt.Sprintf("uin=o%s; qm_keyst=%s", uin, key), nil
		}
	}
	return "", nil
}

// cdpTarget 是 /json/list 里的一项，只留用得上的字段。
type cdpTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func cdpTargets(port int) ([]cdpTarget, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", port))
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
	Name  string `json:"name"`
	Value string `json:"value"`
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
	if err := send(2, "Network.getAllCookies"); err != nil {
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
