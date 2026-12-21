//go:build !windows

package app

type nativeWESession struct{}

func (s *nativeWESession) stop() {}

func hasWallpaperEngineCandidate(workshopItemPath string) bool {
	return false
}

func discoverWallpaperEngineExe(workshopItemPath string) string {
	return ""
}

func startNativeWEScene(ent *pluginBackdropEntry, hostHWND uintptr, scenePkgPath, cacheDir string, onReady func()) (*nativeWESession, bool) {
	return nil, false
}

func setMainBackdropMaterialDisabled(hwnd uintptr, disabled bool) {}
