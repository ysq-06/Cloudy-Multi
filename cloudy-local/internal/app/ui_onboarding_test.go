package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/netproxy"
	"netease-music-mygo/internal/source/qq"
)

func saveOnboardingFrame(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestOnboardingFlowAndSpoofedGPUWarning(t *testing.T) {
	prevIPv6 := netproxy.IPv6Enabled()
	prevRelaunch := relaunchApp
	t.Cleanup(func() {
		netproxy.SetIPv6(prevIPv6)
		relaunchApp = prevRelaunch
	})

	dir := os.Getenv("NM_FRAMES")

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.Appearance = "dark"
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.displayAutoDetail = "nvidia-rtx-silicon-named-gtx"
	a.settings.displayAdapter = displayAdapterInfo{
		Description:          "NVIDIA GeForce GTX 750 Ti",
		VendorID:             0x10de,
		DeviceID:             0x2f04,
		DedicatedVideoMemory: 12 << 30,
	}
	a.openOnboarding()

	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetDark(true)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	saveOnboardingFrame(t, tt, dir, "onboarding-step1-dark.png")

	// Advance to step 2 (Network & Display) with spoofed GPU warning.
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.onboardingStep != 1 {
		t.Fatalf("onboardingStep = %d, want 1", a.onboardingStep)
	}
	saveOnboardingFrame(t, tt, dir, "onboarding-step2-warn-dark.png")

	// Verify prominent spoofed-GPU compatibility button triggers save + relaunch.
	relaunchCount := 0
	relaunchApp = func() { relaunchCount++ }
	if err := tt.Click("切换并重启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if relaunchCount != 1 || a.settings.DisplayCompat == nil || !*a.settings.DisplayCompat || !a.settings.OnboardingDone {
		t.Fatalf("spoofed GPU onboarding restart failed: relaunch=%d compat=%v done=%t", relaunchCount, a.settings.DisplayCompat, a.settings.OnboardingDone)
	}

	// Re-open, jump directly via stepper, switch theme preview, and finish normally.
	a2 := newTestApp()
	a2.settings = defaultSettings()
	a2.settings.Appearance = "light"
	a2.settings.path = filepath.Join(t.TempDir(), "settings2.json")
	a2.settings.displayAdapter = displayAdapterInfo{
		Description:          "AMD Radeon RX 9070",
		VendorID:             0x1002,
		DeviceID:             0x7550,
		DedicatedVideoMemory: 16 << 30,
	}
	a2.openOnboarding()
	tt2 := ui.NewTester(a2.view, 1000, 700)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt2.Frame()
	saveOnboardingFrame(t, tt2, dir, "onboarding-step1-light.png")

	if err := tt2.Click("网络与显示"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if a2.onboardingStep != 1 {
		t.Fatalf("stepper jump onboardingStep = %d, want 1", a2.onboardingStep)
	}
	saveOnboardingFrame(t, tt2, dir, "onboarding-step2-ok-light.png")

	if err := tt2.Click("下一步"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if a2.onboardingStep != 2 {
		t.Fatalf("onboardingStep = %d, want 2", a2.onboardingStep)
	}
	saveOnboardingFrame(t, tt2, dir, "onboarding-step3-light.png")

	if err := tt2.Click("深色"); err != nil {
		t.Fatal(err)
	}
	tt2.SetDark(true)
	tt2.Frame()
	if a2.settings.Appearance != "dark" {
		t.Fatalf("Appearance = %q, want dark", a2.settings.Appearance)
	}
	saveOnboardingFrame(t, tt2, dir, "onboarding-step3-dark.png")

	if err := tt2.Click("开始使用"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if a2.onboardingOpen || !a2.settings.OnboardingDone {
		t.Fatalf("finish onboarding failed: open=%t done=%t", a2.onboardingOpen, a2.settings.OnboardingDone)
	}
	reloaded := loadSettingsFrom(a2.settings.path)
	if !reloaded.OnboardingDone {
		t.Fatal("OnboardingDone did not persist")
	}
}

func TestOnboardingShortWindowKeepsFooterClickable(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings-short.json")
	a.settings.displayAutoDetail = "nvidia-rtx-silicon-named-gtx"
	a.settings.displayAdapter = displayAdapterInfo{
		Description:          "NVIDIA GeForce GTX 750 Ti",
		VendorID:             0x10de,
		DeviceID:             0x2f04,
		DedicatedVideoMemory: 12 << 30,
	}
	a.openOnboarding()
	a.onboardingStep = 1

	tt := ui.NewTester(a.view, 860, 540)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	r, ok := tt.Find("下一步")
	if !ok {
		t.Fatal("missing 下一步 button in 860x540 window")
	}
	if r.Y < 0 || r.Y+r.H > 540 {
		t.Fatalf("下一步 button clipped in 860x540 window: %+v", r)
	}
	if err := tt.Click("下一步"); err != nil {
		t.Fatalf("clicking 下一步 failed in 860x540 window: %v", err)
	}
	tt.Frame()
	if a.onboardingStep != 2 {
		t.Fatalf("onboardingStep = %d, want 2", a.onboardingStep)
	}
}

func TestOnboardingShowsLoggedInForQQOnlyAccount(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings-qq.json")
	a.qqClient = qq.New("uin=123456; qm_keyst=test-key")
	a.qqRef = a.qqClient.AsMusicSource()
	a.openOnboarding()

	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()

	if _, ok := tt.Find("已登录"); !ok {
		t.Fatal("expected 已登录 badge for QQ-only session")
	}
	if _, ok := tt.Find("管理账号"); !ok {
		t.Fatal("expected 管理账号 button for QQ-only session")
	}
}
