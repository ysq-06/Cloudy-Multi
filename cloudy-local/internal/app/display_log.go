package app

import (
	"os"
	"runtime"

	"github.com/egoist/mygo/ui"
	"netease-music-mygo/internal/diag"
)

// Log the decision separately from the renderer's actual presentation mode.
func (a *app) beginDisplayLog(reason string) {
	s := &a.settings
	diag.Note("display: compatibility=%t reason=%s savedExplicit=%t preference=%t build=%q arch=%s pid=%d vendor=0x%04x deviceID=0x%04x inferred=%q vramMB=%d autoDetail=%q adapter=%q envBitBlt=%t envNoPartial=%t envNoGPU=%t",
		s.displayCompatActive, reason, s.DisplayCompat != nil, s.displayPreference(), displayBuild, runtime.GOARCH, os.Getpid(),
		s.displayAdapter.VendorID, s.displayAdapter.DeviceID, knownGPUName(s.displayAdapter.VendorID, s.displayAdapter.DeviceID), s.displayAdapter.DedicatedVideoMemory>>20, s.displayAutoDetail, s.displayAdapter.Description,
		os.Getenv("MYGO_D3D_COMPAT") == "1", os.Getenv("MYGO_PARTIAL") == "0", os.Getenv("MYGO_GPU") == "0")
	if displayBuild != "" {
		ui.SetRenderLog(diag.Note)
		a.noteDisplay("init")
	}
}

type displayView struct {
	page                                                                                           pageKind
	settingsOpen, nowPlaying, opaque, glassBar, glassDialog, glassMain, glassSide, power, vibrancy bool
	tab                                                                                            settingsCategory
}

// Compare only non-personal fields, never log text from a track or search.
func (a *app) trackDisplay(c *ui.Context) {
	s := &a.settings
	v := displayView{page: a.route.page, settingsOpen: a.settingsView.open, tab: a.settingsView.tab, nowPlaying: a.npOpen,
		opaque: s.opaque, glassBar: s.playerGlass(), glassDialog: s.glassIn(sceneDialog), glassMain: s.mainGlass(), glassSide: s.sidebarGlass(), power: s.saving(), vibrancy: c.Vibrancy()}
	if a.lastDisplay == v && a.mk.frame > 1 {
		return
	}
	a.lastDisplay = v
	tab := "closed"
	if v.settingsOpen && int(v.tab) >= 0 && int(v.tab) < len(settingsCategories) {
		tab = settingsCategories[v.tab].label
	}
	w, h := c.Size()
	diag.Note("display: view page=%d settings=%s nowPlaying=%t size=%.0fx%.0f vibrancy=%t opaque=%t glass(bar/dialog/main/side)=%t/%t/%t/%t powerSaver=%t",
		v.page, tab, v.nowPlaying, w, h, v.vibrancy, v.opaque, v.glassBar, v.glassDialog, v.glassMain, v.glassSide, v.power)
}

func (a *app) noteDisplay(event string) {
	if gpuTraceBuild != "" {
		if w := a.win; w != nil && event != "30s" {
			traceNote("window event=%s foreground=%t maximized=%t minimized=%t minimizable=%t taskbarLyrics=%t", event, w.IsFocused(), w.IsMaximized(), w.IsMinimized(), w.IsMinimizable(), a.settings.TaskbarLyrics)
		} else {
			traceNote("window event=%s", event)
		}
	}
	if displayBuild == "" {
		return
	}
	s := &a.settings
	diag.Note("display: event=%s active=%t nextLaunch=%t frame=%d settingsOpen=%t systemOpaque=%t globalGlassPref=%t",
		event, s.displayCompatActive, s.displayPreference(), a.mk.frame, a.settingsView.open, a.sysOpaque, s.GlobalGlass)
	if event == "init" || event == "30s" || event == "restore" || event == "focus" {
		logOverlayHints()
	}
}
