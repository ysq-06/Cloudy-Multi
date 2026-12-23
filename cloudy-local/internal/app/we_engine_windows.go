//go:build windows

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	v12plugin "netease-music-mygo/internal/plugin"
)

var (
	modUser32WE = windows.NewLazySystemDLL("user32.dll")
	modDwmAPIWE = windows.NewLazySystemDLL("dwmapi.dll")
	modGDI32WE  = windows.NewLazySystemDLL("gdi32.dll")
	modKern32WE = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExWWE           = modUser32WE.NewProc("RegisterClassExW")
	procCreateWindowExWWE            = modUser32WE.NewProc("CreateWindowExW")
	procDestroyWindowWE              = modUser32WE.NewProc("DestroyWindow")
	procDefWindowProcWWE             = modUser32WE.NewProc("DefWindowProcW")
	procShowWindowWE                 = modUser32WE.NewProc("ShowWindow")
	procSetWindowPosWE               = modUser32WE.NewProc("SetWindowPos")
	procGetClientRectWE              = modUser32WE.NewProc("GetClientRect")
	procClientToScreenWE             = modUser32WE.NewProc("ClientToScreen")
	procGetWindowLongPtrWWE          = modUser32WE.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrWWE          = modUser32WE.NewProc("SetWindowLongPtrW")
	procIsWindowWE                   = modUser32WE.NewProc("IsWindow")
	procIsIconicWE                   = modUser32WE.NewProc("IsIconic")
	procIsWindowVisibleWE            = modUser32WE.NewProc("IsWindowVisible")
	procEnumWindowsWE                = modUser32WE.NewProc("EnumWindows")
	procGetWindowTextWWE             = modUser32WE.NewProc("GetWindowTextW")
	procGetWindowTextLengthWWE       = modUser32WE.NewProc("GetWindowTextLengthW")
	procPeekMessageWWE               = modUser32WE.NewProc("PeekMessageW")
	procTranslateMessageWE           = modUser32WE.NewProc("TranslateMessage")
	procDispatchMessageWWE           = modUser32WE.NewProc("DispatchMessageW")
	procSetWindowRgnWE               = modUser32WE.NewProc("SetWindowRgn")
	procCreateRoundRectRgnWE         = modGDI32WE.NewProc("CreateRoundRectRgn")
	procDeleteObjectWE               = modGDI32WE.NewProc("DeleteObject")
	procGetModuleHandleWWE           = modKern32WE.NewProc("GetModuleHandleW")
	procDwmRegisterThumbnailWE       = modDwmAPIWE.NewProc("DwmRegisterThumbnail")
	procDwmUnregisterThumbnailWE     = modDwmAPIWE.NewProc("DwmUnregisterThumbnail")
	procDwmUpdateThumbnailPropsWE    = modDwmAPIWE.NewProc("DwmUpdateThumbnailProperties")
	procDwmSetWindowAttributeWE      = modDwmAPIWE.NewProc("DwmSetWindowAttribute")
)

const (
	wsPopupWE         = 0x80000000
	wsExToolWindowWE  = 0x00000080
	wsExAppWindowWE   = 0x00040000
	wsExNoActivateWE  = 0x08000000
	wsExTransparentWE = 0x00000020
	gwlExStyleWE      = -20
	swHideWE          = 0
	swpNoActivateWE   = 0x0010
	swpShowWindowWE   = 0x0040
	swpNoSizeWE       = 0x0001
	swpNoMoveWE       = 0x0002
	swpNoZOrderWE     = 0x0004
	swpFrameChangedWE = 0x0020
	pmRemoveWE        = 0x0001

	dwmTnpRectDestWE          = 0x00000001
	dwmTnpOpacityWE           = 0x00000004
	dwmTnpVisibleWE           = 0x00000008
	dwmTnpSourceClientOnlyWE  = 0x00000010
	dwmwaSystemBackdropTypeWE = 38
	dwmsbtNoneWE              = 1
)

type weRect struct{ Left, Top, Right, Bottom int32 }
type wePoint struct{ X, Y int32 }

type weMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      wePoint
	Private uint32
}

type weWndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type weDwmThumbProps struct {
	DwFlags               uint32
	RcDestination         weRect
	RcSource              weRect
	Opacity               byte
	FVisible              int32
	FSourceClientAreaOnly int32
}

var (
	weClassOnce   sync.Once
	weClassName   = windows.StringToUTF16Ptr("CloudyWESurface")
	weSigCacheMu  sync.Mutex
	weSigCache    = map[string]bool{}
	weVDFPathRe   = regexp.MustCompile(`(?i)"path"\s+"([^"]+)"`)
	weVDFLegacyRe = regexp.MustCompile(`(?i)"\d+"\s+"([a-z]:\\{1,2}[^"]+)"`)
	weMuteDelays  = []time.Duration{200 * time.Millisecond, 600 * time.Millisecond, 1400 * time.Millisecond, 3000 * time.Millisecond}
)

func weWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	ret, _, _ := procDefWindowProcWWE.Call(hwnd, msg, wParam, lParam)
	return ret
}

func registerWESurfaceClass() {
	weClassOnce.Do(func() {
		hInst, _, _ := procGetModuleHandleWWE.Call(0)
		wc := weWndClassExW{
			CbSize:        uint32(unsafe.Sizeof(weWndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(weWndProc),
			HInstance:     hInst,
			LpszClassName: weClassName,
		}
		_, _, _ = procRegisterClassExWWE.Call(uintptr(unsafe.Pointer(&wc)))
	})
}

func verifyWESigner(exe string) bool {
	fi, err := os.Stat(exe)
	if err != nil || fi.IsDir() {
		return false
	}
	key := fmt.Sprintf("%s|%d|%d", strings.ToLower(exe), fi.Size(), fi.ModTime().UnixNano())
	weSigCacheMu.Lock()
	if ok, seen := weSigCache[key]; seen {
		weSigCacheMu.Unlock()
		return ok
	}
	weSigCacheMu.Unlock()

	ps := fmt.Sprintf(
		"$sig = Get-AuthenticodeSignature -LiteralPath '%s'; if ($sig.Status -eq 'Valid' -and $sig.SignerCertificate.Subject -match 'Skutta Software') { 'OK' }",
		strings.ReplaceAll(exe, "'", "''"),
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	configureHiddenExec(cmd)
	out, err := cmd.CombinedOutput()
	ok := err == nil && strings.Contains(string(out), "OK")
	if !ok {
		log.Printf("we-native: signature check failed for %q: err=%v out=%q", exe, err, strings.TrimSpace(string(out)))
	}
	weSigCacheMu.Lock()
	weSigCache[key] = ok
	weSigCacheMu.Unlock()
	return ok
}

func hasWallpaperEngineCandidate(workshopItemPath string) bool {
	return len(wallpaperEngineCandidates(workshopItemPath)) > 0
}

func wallpaperEngineCandidates(workshopItemPath string) []string {
	var cands []string
	addSteamLib := func(libRoot string) {
		if strings.TrimSpace(libRoot) == "" {
			return
		}
		for _, name := range []string{"wallpaper64.exe", "wallpaper32.exe"} {
			cands = append(cands, filepath.Join(libRoot, "steamapps", "common", "wallpaper_engine", name))
		}
	}

	// 1. Same Steam library as the workshop item (fastest, zero registry hit).
	clean := filepath.Clean(workshopItemPath)
	if idx := strings.Index(strings.ToLower(clean), string(filepath.Separator)+"steamapps"+string(filepath.Separator)); idx > 0 {
		addSteamLib(clean[:idx])
	}

	// 2. Steam registry (HKCU + HKLM WOW6432Node + HKLM) + both libraryfolders.vdf paths
	// (matching Mineradio-paused's discoverSteamLibraries).
	readVDF := func(steamRoot string) {
		addSteamLib(steamRoot)
		for _, vdf := range []string{
			filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf"),
			filepath.Join(steamRoot, "config", "libraryfolders.vdf"),
		} {
			if b, err := os.ReadFile(vdf); err == nil {
				text := strings.TrimPrefix(string(b), "\xef\xbb\xbf")
				for _, m := range weVDFPathRe.FindAllStringSubmatch(text, -1) {
					addSteamLib(strings.ReplaceAll(m[1], `\\`, `\`))
				}
				for _, m := range weVDFLegacyRe.FindAllStringSubmatch(text, -1) {
					addSteamLib(strings.ReplaceAll(m[1], `\\`, `\`))
				}
			}
		}
	}
	regSpecs := []struct {
		root registry.Key
		path string
		name string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamExe"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"},
	}
	for _, rs := range regSpecs {
		if k, err := registry.OpenKey(rs.root, rs.path, registry.QUERY_VALUE); err == nil {
			if val, _, err := k.GetStringValue(rs.name); err == nil && val != "" {
				p := filepath.FromSlash(val)
				if strings.HasSuffix(strings.ToLower(p), "steam.exe") {
					p = filepath.Dir(p)
				}
				readVDF(p)
			}
			_ = k.Close()
		}
	}

	// 3. Common fallback locations.
	for _, root := range []string{
		`C:\Program Files (x86)\Steam`,
		`C:\Program Files\Steam`,
		`D:\Steam`, `D:\SteamLibrary`,
		`E:\Steam`, `E:\SteamLibrary`,
		`F:\Steam`, `F:\SteamLibrary`,
	} {
		readVDF(root)
	}

	var out []string
	seen := map[string]bool{}
	for _, cand := range cands {
		low := strings.ToLower(cand)
		if seen[low] {
			continue
		}
		seen[low] = true
		if fi, err := os.Stat(cand); err == nil && fi.Mode().IsRegular() {
			out = append(out, cand)
		}
	}
	return out
}

func discoverWallpaperEngineExe(workshopItemPath string) string {
	for _, cand := range wallpaperEngineCandidates(workshopItemPath) {
		if verifyWESigner(cand) {
			return cand
		}
	}
	return ""
}

func runWEControl(exe string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	configureHiddenExec(cmd)
	return cmd.Run()
}

func findWindowByTitleExact(title string) uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		ln, _, _ := procGetWindowTextLengthWWE.Call(hwnd)
		if ln <= 0 || ln > 512 {
			return 1
		}
		buf := make([]uint16, ln+1)
		procGetWindowTextWWE.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if windows.UTF16ToString(buf) == title {
			found = hwnd
			return 0
		}
		return 1
	})
	procEnumWindowsWE.Call(cb, 0)
	return found
}

func setMainBackdropMaterialDisabled(hwnd uintptr, disabled bool) {
	if hwnd == 0 {
		return
	}
	val := uint32(dwmsbtNoneWE)
	if !disabled {
		val = 2 // DWMSBT_MAINWINDOW (Mica default on Windows 11)
	}
	_, _, _ = procDwmSetWindowAttributeWE.Call(hwnd, dwmwaSystemBackdropTypeWE, uintptr(unsafe.Pointer(&val)), unsafe.Sizeof(val))
}

type nativeWESession struct {
	exe           string
	locationTitle string
	cancel        context.CancelFunc
	done          chan struct{}
	once          sync.Once
}

func (s *nativeWESession) stop() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.done != nil {
			select {
			case <-s.done:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		go func(exe, loc string) {
			_ = runWEControl(exe, "-control", "closeWallpaper", "-location", loc)
		}(s.exe, s.locationTitle)
	})
}

func applyWEMuteProperties(exe, loc string, muteProps map[string]any) {
	if len(muteProps) == 0 {
		muteProps = map[string]any{"volume": 0}
	}
	props, _ := json.Marshal(muteProps)
	arg := fmt.Sprintf("RAW~(%s)~END", string(props))
	_ = runWEControl(exe, "-control", "applyProperties", "-properties", arg, "-location", loc)
}

func startNativeWEScene(ent *pluginBackdropEntry, hostHWND uintptr, scenePkgPath, cacheDir string, onReady func()) (*nativeWESession, bool) {
	if hostHWND == 0 {
		return nil, false
	}
	exe := discoverWallpaperEngineExe(scenePkgPath)
	if exe == "" {
		return nil, false
	}

	// Layer 1 silence: patch scene.json inside a cached copy of scene.pkg (Mineradio-paused strategy).
	launchFile := scenePkgPath
	if mutedPath, mutedCnt, err := v12plugin.PrepareMutedScenePkg(scenePkgPath, cacheDir); err == nil && mutedPath != "" {
		launchFile = mutedPath
		if mutedCnt > 0 {
			log.Printf("we-native: muted %d audio object(s) in %s", mutedCnt, filepath.Base(launchFile))
		}
	}

	// Compute initial size from host client rect.
	var cr weRect
	procGetClientRectWE.Call(hostHWND, uintptr(unsafe.Pointer(&cr)))
	initW := max(320, int(cr.Right-cr.Left))
	initH := max(240, int(cr.Bottom-cr.Top))

	locTitle := fmt.Sprintf("CloudyMultiWE_%d_%d", os.Getpid(), time.Now().UnixNano()%1000000)

	// Open wallpaper in a dedicated Wallpaper Engine window.
	if err := runWEControl(
		exe,
		"-control", "openWallpaper",
		"-file", launchFile,
		"-playInWindow", locTitle,
		"-width", fmt.Sprint(initW),
		"-height", fmt.Sprint(initH),
		"-borderless",
	); err != nil {
		log.Printf("we-native: openWallpaper failed: %v", err)
		return nil, false
	}

	// Wait briefly for the source HWND to appear.
	var srcHWND uintptr
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if h := findWindowByTitleExact(locTitle); h != 0 {
			srcHWND = h
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if srcHWND == 0 {
		log.Printf("we-native: timed out waiting for window %q", locTitle)
		go func() { _ = runWEControl(exe, "-control", "closeWallpaper", "-location", locTitle) }()
		return nil, false
	}

	// Layer 2 silence: derive wallpaper-specific mute properties from project.json
	// (Mineradio-paused's analyzeSceneProperties — mutes BGM/volume without disabling audio visualizers!).
	muteProps := v12plugin.DeriveSceneMutePropertiesFromFile(filepath.Join(filepath.Dir(scenePkgPath), "project.json"))
	log.Printf("we-native: derived mute properties: %v", muteProps)
	go func() {
		for _, d := range weMuteDelays {
			time.Sleep(d)
			applyWEMuteProperties(exe, locTitle, muteProps)
		}
	}()

	// Hide source window from taskbar and Alt+Tab.
	var gwlNeg int32 = gwlExStyleWE
	exIdx := uintptr(gwlNeg)
	exStyle, _, _ := procGetWindowLongPtrWWE.Call(srcHWND, exIdx)
	exStyle = (exStyle | wsExToolWindowWE | wsExNoActivateWE | wsExTransparentWE) &^ wsExAppWindowWE
	procSetWindowLongPtrWWE.Call(srcHWND, exIdx, exStyle)
	procSetWindowPosWE.Call(srcHWND, 0, 0, 0, 0, 0, swpNoMoveWE|swpNoSizeWE|swpNoZOrderWE|swpNoActivateWE|swpFrameChangedWE)

	ctx, cancel := context.WithCancel(context.Background())
	sess := &nativeWESession{
		exe:           exe,
		locationTitle: locTitle,
		cancel:        cancel,
		done:          make(chan struct{}),
	}

	go func() {
		defer close(sess.done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		registerWESurfaceClass()
		hInst, _, _ := procGetModuleHandleWWE.Call(0)
		surfTitle := windows.StringToUTF16Ptr("CloudyWESurface_" + locTitle)
		surfHWND, _, _ := procCreateWindowExWWE.Call(
			wsExToolWindowWE|wsExNoActivateWE|wsExTransparentWE,
			uintptr(unsafe.Pointer(weClassName)),
			uintptr(unsafe.Pointer(surfTitle)),
			wsPopupWE,
			0, 0, uintptr(initW), uintptr(initH),
			0, 0, hInst, 0,
		)
		if surfHWND == 0 {
			log.Printf("we-native: CreateWindowExW surface failed")
			return
		}
		defer procDestroyWindowWE.Call(surfHWND)

		var thumb uintptr
		if hr, _, _ := procDwmRegisterThumbnailWE.Call(surfHWND, srcHWND, uintptr(unsafe.Pointer(&thumb))); hr != 0 || thumb == 0 {
			log.Printf("we-native: DwmRegisterThumbnail failed: 0x%08x", uint32(hr))
			return
		}
		defer procDwmUnregisterThumbnailWE.Call(thumb)

		if onReady != nil {
			onReady()
		}

		ticker := time.NewTicker(16 * time.Millisecond)
		defer ticker.Stop()

		var lastW, lastH int32
		var visible bool
		var msg weMsg

		for {
			for {
				ret, _, _ := procPeekMessageWWE.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemoveWE)
				if ret == 0 {
					break
				}
				procTranslateMessageWE.Call(uintptr(unsafe.Pointer(&msg)))
				procDispatchMessageWWE.Call(uintptr(unsafe.Pointer(&msg)))
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if r, _, _ := procIsWindowWE.Call(hostHWND); r == 0 {
					return
				}
				if r, _, _ := procIsWindowWE.Call(srcHWND); r == 0 {
					return
				}
				iconic, _, _ := procIsIconicWE.Call(hostHWND)
				hostVis, _, _ := procIsWindowVisibleWE.Call(hostHWND)
				shouldShow := iconic == 0 && hostVis != 0 && !ent.isIdle(time.Now())
				if !shouldShow {
					if visible {
						procShowWindowWE.Call(surfHWND, swHideWE)
						visible = false
					}
					sleepTimer := time.NewTimer(120 * time.Millisecond)
					select {
					case <-ctx.Done():
						sleepTimer.Stop()
						return
					case <-sleepTimer.C:
					}
					continue
				}

				var r weRect
				procGetClientRectWE.Call(hostHWND, uintptr(unsafe.Pointer(&r)))
				pt := wePoint{X: r.Left, Y: r.Top}
				procClientToScreenWE.Call(hostHWND, uintptr(unsafe.Pointer(&pt)))
				w := max(int32(1), r.Right-r.Left)
				h := max(int32(1), r.Bottom-r.Top)

				// Place DWM surface immediately behind Cloudy Multi in Z-order (Mineradio-paused pattern).
				procSetWindowPosWE.Call(surfHWND, hostHWND, uintptr(pt.X), uintptr(pt.Y), uintptr(w), uintptr(h), swpNoActivateWE|swpShowWindowWE)
				procSetWindowPosWE.Call(srcHWND, surfHWND, uintptr(pt.X), uintptr(pt.Y), uintptr(w), uintptr(h), swpNoActivateWE|swpShowWindowWE)
				visible = true

				if w != lastW || h != lastH {
					rgn, _, _ := procCreateRoundRectRgnWE.Call(0, 0, uintptr(w+1), uintptr(h+1), 24, 24)
					if rgn != 0 {
						if ok, _, _ := procSetWindowRgnWE.Call(surfHWND, rgn, 1); ok == 0 {
							procDeleteObjectWE.Call(rgn)
						}
					}
					lastW, lastH = w, h
				}

				props := weDwmThumbProps{
					DwFlags:               dwmTnpRectDestWE | dwmTnpOpacityWE | dwmTnpVisibleWE | dwmTnpSourceClientOnlyWE,
					RcDestination:         weRect{Left: 0, Top: 0, Right: w, Bottom: h},
					Opacity:               255,
					FVisible:              1,
					FSourceClientAreaOnly: 1,
				}
				procDwmUpdateThumbnailPropsWE.Call(thumb, uintptr(unsafe.Pointer(&props)))
			}
		}
	}()

	return sess, true
}
