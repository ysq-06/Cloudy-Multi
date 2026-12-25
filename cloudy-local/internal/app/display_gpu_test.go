package app

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDetectSpoofedAdapter(t *testing.T) {
	cases := []struct {
		name    string
		info    displayAdapterInfo
		spoofed bool
		reason  string
	}{
		// Friend's exact machine: RTX 5070 (Blackwell 0x2f04) disguised as GTX 750 Ti.
		{
			name:    "friend_rtx5070_as_gtx750ti",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce GTX 750 Ti", VendorID: 0x10de, DeviceID: 0x2f04},
			spoofed: true,
			reason:  "nvidia-rtx-silicon-named-gtx",
		},
		{
			name:    "nvidia_pre_rtx_as_rtx",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce RTX 5090", VendorID: 0x10de, DeviceID: 0x1380},
			spoofed: true,
			reason:  "nvidia-pre-rtx-named-rtx",
		},
		{
			name:    "nvidia_vram_mismatch",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce GTX 1050 Ti", VendorID: 0x10de, DeviceID: 0x1c82, DedicatedVideoMemory: 12 << 30},
			spoofed: true,
			reason:  "nvidia-vram-mismatch",
		},
		// Cross-vendor spoofing in all directions.
		{
			name:    "amd_as_nvidia",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce RTX 4070", VendorID: 0x1002, DeviceID: 0x7550},
			spoofed: true,
			reason:  "vendor-name-mismatch",
		},
		{
			name:    "intel_as_nvidia",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce GTX 1660", VendorID: 0x8086, DeviceID: 0x4680},
			spoofed: true,
			reason:  "vendor-name-mismatch",
		},
		{
			name:    "nvidia_as_amd",
			info:    displayAdapterInfo{Description: "AMD Radeon RX 7900 XTX", VendorID: 0x10de, DeviceID: 0x2f04},
			spoofed: true,
			reason:  "vendor-name-mismatch",
		},
		{
			name:    "nvidia_as_intel",
			info:    displayAdapterInfo{Description: "Intel(R) UHD Graphics 770", VendorID: 0x10de, DeviceID: 0x2f04},
			spoofed: true,
			reason:  "vendor-name-mismatch",
		},
		{
			name:    "amd_as_intel_arc",
			info:    displayAdapterInfo{Description: "Intel(R) Arc(TM) A770 Graphics", VendorID: 0x1002, DeviceID: 0x7550},
			spoofed: true,
			reason:  "vendor-name-mismatch",
		},
		{
			name:    "multi_vendor_name",
			info:    displayAdapterInfo{Description: "NVIDIA GeForce Radeon RX 5070", VendorID: 0x10de, DeviceID: 0x2f04},
			spoofed: true,
			reason:  "multi-vendor-name",
		},
		{
			name:    "zero_vendor_with_name",
			info:    displayAdapterInfo{Description: "Custom Display Adapter", VendorID: 0, DeviceID: 0x1234},
			spoofed: true,
			reason:  "zero-vendor-id",
		},
		// AMD same-vendor generation contradictions.
		{
			name:    "amd_rdna_as_hd7850",
			info:    displayAdapterInfo{Description: "AMD Radeon HD 7850", VendorID: 0x1002, DeviceID: 0x7550},
			spoofed: true,
			reason:  "amd-rdna-named-legacy",
		},
		{
			name:    "amd_rdna_as_r9",
			info:    displayAdapterInfo{Description: "AMD Radeon R9 390", VendorID: 0x1002, DeviceID: 0x73df},
			spoofed: true,
			reason:  "amd-rdna-named-legacy",
		},
		{
			name:    "amd_legacy_as_rx7900",
			info:    displayAdapterInfo{Description: "AMD Radeon RX 7900 XTX", VendorID: 0x1002, DeviceID: 0x6798},
			spoofed: true,
			reason:  "amd-legacy-named-modern",
		},
		// Genuine GPUs must never trigger.
		{
			name: "genuine_rtx5070",
			info: displayAdapterInfo{Description: "NVIDIA GeForce RTX 5070", VendorID: 0x10de, DeviceID: 0x2f04},
		},
		{
			name: "genuine_gtx1660",
			info: displayAdapterInfo{Description: "NVIDIA GeForce GTX 1660", VendorID: 0x10de, DeviceID: 0x2184},
		},
		{
			name: "genuine_gtx750ti",
			info: displayAdapterInfo{Description: "NVIDIA GeForce GTX 750 Ti", VendorID: 0x10de, DeviceID: 0x1380},
		},
		{
			name: "genuine_rx9070",
			info: displayAdapterInfo{Description: "AMD Radeon RX 9070", VendorID: 0x1002, DeviceID: 0x7550},
		},
		{
			name: "genuine_intel_uhd770",
			info: displayAdapterInfo{Description: "Intel(R) UHD Graphics 770", VendorID: 0x8086, DeviceID: 0x4680},
		},
		{
			name: "genuine_intel_arc_a770",
			info: displayAdapterInfo{Description: "Intel(R) Arc(TM) A770 Graphics", VendorID: 0x8086, DeviceID: 0x56a0},
		},
		{
			name: "msft_basic_render",
			info: displayAdapterInfo{Description: "Microsoft Basic Render Driver", VendorID: 0x1414, DeviceID: 0x008c},
		},
		{
			name: "empty_adapter",
			info: displayAdapterInfo{},
		},
		// Ensure substring "gt" inside "integrated" does not false-positive.
		{
			name: "no_substring_gt_false_positive",
			info: displayAdapterInfo{Description: "NVIDIA Integrated Graphics", VendorID: 0x10de, DeviceID: 0x2f04},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, got := detectSpoofedAdapter(tc.info)
			if got != tc.spoofed || reason != tc.reason {
				t.Fatalf("detectSpoofedAdapter(%+v) = (%q, %t), want (%q, %t)", tc.info, reason, got, tc.reason, tc.spoofed)
			}
		})
	}
}

func TestDisplayAutoCompatAndGuideDialog(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	oldInspect := inspectPrimaryAdapter
	oldRelaunch := relaunchApp
	defer func() {
		inspectPrimaryAdapter = oldInspect
		relaunchApp = oldRelaunch
	}()

	spoofed := displayAdapterInfo{Description: "NVIDIA GeForce GTX 750 Ti", VendorID: 0x10de, DeviceID: 0x2f04}
	inspectPrimaryAdapter = func() displayAdapterInfo { return spoofed }

	// 1. Implicit default keeps normal rendering active and only requests a prompt dialog.
	s := defaultSettings()
	s.path = filepath.Join(t.TempDir(), "settings.json")
	if reason := s.startDisplay(nil); reason != "spoofed-gpu-prompt" {
		t.Fatalf("startDisplay reason = %q, want spoofed-gpu-prompt", reason)
	}
	if s.displayCompatActive || s.displayPreference() || s.DisplayCompat != nil || s.displayAutoDetail == "" {
		t.Fatalf("unexpected spoof-prompt state: active=%t pref=%t explicit=%v detail=%q", s.displayCompatActive, s.displayPreference(), s.DisplayCompat, s.displayAutoDetail)
	}

	// 2. Explicit user choice (true) enables compatibility mode cleanly.
	setBoolPtr(&s.DisplayCompat, true)
	if reason := s.startDisplay(nil); reason != "saved-preference" {
		t.Fatalf("explicit true reason = %q, want saved-preference", reason)
	}
	if !s.displayCompatActive || !s.displayPreference() {
		t.Fatalf("explicit true did not enable compatibility mode")
	}

	// 3. Guide dialog "暂不开启" persists false and closes dialog without relaunch.
	relaunchCount := 0
	relaunchApp = func() { relaunchCount++ }
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings-keep.json")
	a.settings.startDisplay(nil)
	a.displayGuideOpen = true
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	if err := tt.Click("暂不开启"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.displayGuideOpen || a.settings.DisplayCompat == nil || *a.settings.DisplayCompat || relaunchCount != 0 {
		t.Fatalf("keep-normal failed: open=%t explicit=%v relaunch=%d", a.displayGuideOpen, a.settings.DisplayCompat, relaunchCount)
	}

	// 4. Guide dialog "切换并重启" persists true and triggers relaunch.
	a2 := newTestApp()
	a2.settings = defaultSettings()
	a2.settings.path = filepath.Join(t.TempDir(), "settings-on.json")
	a2.settings.startDisplay(nil)
	a2.displayGuideOpen = true
	tt2 := ui.NewTester(a2.view, 1000, 700)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt2.Frame()
	if err := tt2.Click("切换并重启"); err != nil {
		t.Fatal(err)
	}
	tt2.Frame()
	if a2.displayGuideOpen || a2.settings.DisplayCompat == nil || !*a2.settings.DisplayCompat || relaunchCount != 1 {
		t.Fatalf("enable-restart failed: open=%t explicit=%v relaunch=%d", a2.displayGuideOpen, a2.settings.DisplayCompat, relaunchCount)
	}
	reloaded := loadSettingsFrom(a2.settings.path)
	if reloaded.DisplayCompat == nil || !*reloaded.DisplayCompat {
		t.Fatalf("enable-restart did not persist DisplayCompat=true: %v", reloaded.DisplayCompat)
	}
}

func TestDisplayCompatSettingsRestartButton(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	oldInspect := inspectPrimaryAdapter
	oldRelaunch := relaunchApp
	defer func() {
		inspectPrimaryAdapter = oldInspect
		relaunchApp = oldRelaunch
	}()

	inspectPrimaryAdapter = func() displayAdapterInfo {
		return displayAdapterInfo{Description: "AMD Radeon RX 9070", VendorID: 0x1002, DeviceID: 0x7550}
	}
	relaunchCount := 0
	relaunchApp = func() { relaunchCount++ }

	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.path = filepath.Join(t.TempDir(), "settings.json")
	a.settings.startDisplay(nil)
	a.settingsView.open, a.settingsView.tab = true, settingsAppearance
	tt := ui.NewTester(a.view, 1000, 700)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	scrollAppearanceTo(t, tt, "切换显示兼容模式")
	if err := tt.Click("切换显示兼容模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollAppearanceTo(t, tt, "立即重启")
	if err := tt.Click("立即重启"); err != nil {
		t.Fatal(err)
	}
	if relaunchCount != 1 {
		t.Fatalf("expected relaunchCount=1, got %d", relaunchCount)
	}
}

func TestFormatAdapterSummaryAndKnownGPU(t *testing.T) {
	spoof := displayAdapterInfo{Description: "NVIDIA GeForce GTX 750 Ti", VendorID: 0x10de, DeviceID: 0x2f04, DedicatedVideoMemory: 12 << 30}
	got := formatAdapterSummary(spoof)
	if got != "NVIDIA GeForce GTX 750 Ti（0x10de / 0x2f04） · PCI ID 对应 GeForce RTX 5070 · 显存 12.0 GB" {
		t.Fatalf("unexpected spoof summary: %q", got)
	}
	genuine := displayAdapterInfo{Description: "AMD Radeon RX 9070", VendorID: 0x1002, DeviceID: 0x7550, DedicatedVideoMemory: 16 << 30}
	if g := formatAdapterSummary(genuine); g != "AMD Radeon RX 9070（0x1002 / 0x7550） · 显存 16.0 GB" {
		t.Fatalf("unexpected genuine summary: %q", g)
	}
}
