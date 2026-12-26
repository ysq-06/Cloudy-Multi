//go:build windows

package app

import (
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	v12plugin "netease-music-mygo/internal/plugin"
)

func TestD3D11ZeroCopyMFOn3397124719ScenePkg(t *testing.T) {
	pkgPath := `D:\Steam\steamapps\workshop\content\431960\3397124719\scene.pkg`
	if _, err := os.Stat(pkgPath); err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	media, err := v12plugin.ExtractScenePkgMedia(pkgPath, t.TempDir())
	if err != nil {
		t.Fatalf("ExtractScenePkgMedia: %v", err)
	}
	reader, err := openMFD3D11ZeroCopyReader(media.Path, pluginVideoMaxW, pluginVideoMaxH)
	if err != nil {
		t.Fatalf("openMFD3D11ZeroCopyReader: %v", err)
	}
	defer reader.close()

	if reader.sharedHandle == 0 {
		t.Fatalf("sharedHandle is 0")
	}

	// Decode 30 consecutive frames purely on GPU VRAM via D3D11 VideoProcessorBlt.
	start := time.Now()
	var decoded int
	for i := 0; i < 30; i++ {
		drew, eof, err := reader.renderNextFrame()
		if err != nil {
			t.Fatalf("renderNextFrame(%d): %v", i, err)
		}
		if eof {
			break
		}
		if drew {
			decoded++
		}
	}
	elapsed := time.Since(start)
	if decoded == 0 {
		t.Fatalf("no frames decoded")
	}

	// Verify a SEPARATE ID3D11Device (simulating mygo-local's UI renderer) can
	// OpenSharedResource, acquire the keyed mutex, create an SRV, and release it.
	featureLevels := []uint32{0xb100, 0xb000}
	var gotFL uint32
	var uiDev, uiCtx *mfComObj
	hr, _, _ := procD3D11CreateDevice.Call(
		0, d3dDriverTypeHardware, 0, d3d11CreateDeviceBGRASupport,
		uintptr(unsafe.Pointer(&featureLevels[0])), uintptr(len(featureLevels)),
		d3d11SDKVersion,
		uintptr(unsafe.Pointer(&uiDev)), uintptr(unsafe.Pointer(&gotFL)), uintptr(unsafe.Pointer(&uiCtx)),
	)
	if mfHrFailed(hr) || uiDev == nil {
		t.Fatalf("create second D3D11 device failed: 0x%08x", uint32(hr))
	}
	defer func() {
		mfComRelease(uiCtx)
		mfComRelease(uiDev)
	}()

	var sharedTex *mfComObj
	// ID3D11Device::OpenSharedResource = vtable 28
	hr, _, _ = syscall.SyscallN(uiDev.vtbl[28], uintptr(unsafe.Pointer(uiDev)), reader.sharedHandle, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&sharedTex)))
	if mfHrFailed(hr) || sharedTex == nil {
		t.Fatalf("OpenSharedResource on UI device failed: 0x%08x", uint32(hr))
	}
	defer mfComRelease(sharedTex)

	var srv *mfComObj
	// ID3D11Device::CreateShaderResourceView = vtable 7
	hr, _, _ = syscall.SyscallN(uiDev.vtbl[7], uintptr(unsafe.Pointer(uiDev)), uintptr(unsafe.Pointer(sharedTex)), 0, uintptr(unsafe.Pointer(&srv)))
	if mfHrFailed(hr) || srv == nil {
		t.Fatalf("CreateShaderResourceView on shared texture failed: 0x%08x", uint32(hr))
	}
	defer mfComRelease(srv)

	var km *mfComObj
	if hr := mfQueryInterface(sharedTex, &iidIDXGIKeyedMutex, &km); mfHrFailed(hr) || km == nil {
		t.Fatalf("QI IDXGIKeyedMutex on shared texture failed: 0x%08x", uint32(hr))
	}
	defer mfComRelease(km)

	hr, _, _ = syscall.SyscallN(km.vtbl[8], uintptr(unsafe.Pointer(km)), 0, 100)
	if mfHrFailed(hr) || uint32(hr) == dxgiWaitTimeout {
		t.Fatalf("AcquireSync on shared texture failed: 0x%08x", uint32(hr))
	}
	_, _, _ = syscall.SyscallN(km.vtbl[9], uintptr(unsafe.Pointer(km)), 0)

	t.Logf("ZERO-COPY D3D11 OK: src=%dx%d -> out=%dx%d | %d frames in %v (%.1f fps max) | handle=0x%x",
		reader.srcW, reader.srcH, reader.outW, reader.outH, decoded, elapsed, float64(decoded)/elapsed.Seconds(), reader.sharedHandle)
}

func TestD3D11ZeroCopyMFOn3400422354Video(t *testing.T) {
	videoPath := `D:\Steam\steamapps\workshop\content\431960\3400422354\库莉姆Cream 病弱人偶.mp4`
	if _, err := os.Stat(videoPath); err != nil {
		t.Skip("local workshop 3400422354 video not present")
	}
	dispW, dispH := displaySizeForHWND(0)
	reader, err := openMFD3D11ZeroCopyReaderFit(videoPath, dispW, dispH, "cover")
	if err != nil {
		t.Fatalf("openMFD3D11ZeroCopyReaderFit: %v", err)
	}
	defer reader.close()

	start := time.Now()
	var decoded int
	for i := 0; i < 30; i++ {
		drew, eof, err := reader.renderNextFrame()
		if err != nil {
			t.Fatalf("renderNextFrame(%d): %v", i, err)
		}
		if eof {
			if hr := mfSetCurrentPositionZero(reader.reader); mfHrFailed(hr) {
				t.Fatalf("loop rewind: 0x%08x", uint32(hr))
			}
			continue
		}
		if drew {
			decoded++
		}
	}
	elapsed := time.Since(start)
	if decoded == 0 {
		t.Fatalf("no frames decoded from 3400422354 video")
	}
	wantW, wantH := computeBackdropVideoSize(reader.srcW, reader.srcH, dispW, dispH, "cover")
	if reader.outW != wantW || reader.outH != wantH {
		t.Fatalf("got out=%dx%d, want %dx%d for display %dx%d", reader.outW, reader.outH, wantW, wantH, dispW, dispH)
	}
	t.Logf("3400422354 ZERO-COPY D3D11 OK: disp=%dx%d | src=%dx%d -> out=%dx%d | %d frames in %v (%.1f fps max) | handle=0x%x",
		dispW, dispH, reader.srcW, reader.srcH, reader.outW, reader.outH, decoded, elapsed, float64(decoded)/elapsed.Seconds(), reader.sharedHandle)
}

func TestD3D11ZeroCopyMFMemoryLoopZeroDiskIO(t *testing.T) {
	videoPath := `D:\Steam\steamapps\workshop\content\431960\3708869407\stormlight-over-fields.3840x2160.mp4`
	if _, err := os.Stat(videoPath); err != nil {
		t.Skip("local workshop 3708869407 video not present")
	}
	dispW, dispH := displaySizeForHWND(0)
	reader, err := openMFD3D11ZeroCopyReaderFit(videoPath, dispW, dispH, "cover")
	if err != nil {
		t.Fatalf("openMFD3D11ZeroCopyReaderFit: %v", err)
	}
	defer reader.close()
	if reader.memStream == nil {
		t.Fatalf("expected SHCreateMemStream-backed reader for <= 64 MiB video")
	}

	procGetIO := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIoCounters")
	readIO := func() windows.IO_COUNTERS {
		var c windows.IO_COUNTERS
		r, _, err := procGetIO.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&c)))
		if r == 0 {
			t.Fatalf("GetProcessIoCounters: %v", err)
		}
		return c
	}
	ioBefore := readIO()
	var eofs, decoded int
	for i := 0; i < 600 && eofs < 2; i++ {
		drew, eof, err := reader.renderNextFrame()
		if err != nil {
			t.Fatalf("renderNextFrame(%d): %v", i, err)
		}
		if eof {
			eofs++
			_ = mfFlushReader(reader.reader)
			if hr := mfSetCurrentPositionZero(reader.reader); mfHrFailed(hr) {
				t.Fatalf("loop rewind: 0x%08x", uint32(hr))
			}
			continue
		}
		if drew {
			decoded++
		}
	}
	ioAfter := readIO()
	dRead := ioAfter.ReadTransferCount - ioBefore.ReadTransferCount
	t.Logf("MEM-LOOP OK: decoded=%d eofs=%d dReadOps=%d dReadBytes=%d", decoded, eofs, ioAfter.ReadOperationCount-ioBefore.ReadOperationCount, dRead)
	if eofs < 2 || decoded == 0 {
		t.Fatalf("expected >=2 EOF loops, got eofs=%d decoded=%d", eofs, decoded)
	}
	if dRead != 0 {
		t.Fatalf("expected 0 disk bytes read during memory loop, got %d bytes", dRead)
	}
}

func TestMFFrameClockCadence(t *testing.T) {
	for _, src := range []int64{25, 30, 50, 60, 120} {
		c := newMFFrameClock(float64(src), 24)
		start := time.Now()
		count := 0
		for i := int64(0); i < src*10; i++ {
			ts := i * 10_000_000 / src
			if c.last >= 0 && ts-c.last < c.minDelta() {
				continue
			}
			due := c.schedule(ts, start)
			want := start.Add(time.Duration(count) * time.Second / 24)
			if d := due.Sub(want); d < -time.Millisecond || d > time.Millisecond {
				t.Fatalf("src=%d frame=%d drift=%v", src, count, d)
			}
			count++
		}
		if count != 240 {
			t.Fatalf("src=%d frames=%d", src, count)
		}
	}
}

func TestMFFrameClockRecovery(t *testing.T) {
	c := newMFFrameClock(30, 60)
	start := time.Now()
	c.schedule(0, start)
	if c.schedule(400000, start) != start.Add(40*time.Millisecond) {
		t.Fatal("lost variable source PTS")
	}
	late := start.Add(300 * time.Millisecond)
	if !c.schedule(700000, late).Equal(late) || c.schedule(1000000, late).Sub(late) != 30*time.Millisecond {
		t.Fatal("burst after stall")
	}
	if !c.schedule(0, late).Equal(late) {
		t.Fatal("rewind failed")
	}
}

func TestD3D11WallpaperCadence(t *testing.T) {
	path := `D:\Steam\steamapps\workshop\content\431960\3708869407\stormlight-over-fields.3840x2160.mp4`
	if _, err := os.Stat(path); err != nil {
		t.Skip("workshop video unavailable")
	}
	w, h := displaySizeForHWND(0)
	r, err := openMFD3D11ZeroCopyReaderFit(path, w, h, "cover")
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	c := newMFFrameClock(r.fps, 24)
	start := time.Now()
	var first, oldLast int64
	var oldCount, count int
	for i := 0; i < 600; i++ {
		_, ts, drew, eof, err := r.renderNextFrameTS()
		if err != nil {
			t.Fatal(err)
		}
		if eof {
			break
		}
		if !drew {
			continue
		}
		if count == 0 {
			first = ts
		}
		if ts-first >= 40_000_000 {
			break
		}
		if oldCount == 0 || r.fps <= 24.5 || ts-oldLast >= 396666 {
			oldCount++
			oldLast = ts
		}
		if c.last >= 0 && ts-c.last < c.minDelta() {
			continue
		}
		c.schedule(ts, start)
		count++
	}
	t.Logf("source=%.3f cap=24 old=%d new=%d", r.fps, oldCount, count)
	if count == 0 || count < oldCount {
		t.Fatalf("unexpected cadence %d vs %d", count, oldCount)
	}
}

func TestD3D11WallpaperPlaybackClock(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time playback")
	}
	path := `D:\Steam\steamapps\workshop\content\431960\3708869407\stormlight-over-fields.3840x2160.mp4`
	if _, err := os.Stat(path); err != nil {
		t.Skip("workshop video unavailable")
	}
	flips := make(chan time.Time, 256)
	m := newPluginBackdropManager(func() {
		select {
		case flips <- time.Now():
		default:
		}
	})
	e := &pluginBackdropEntry{mgr: m, startedAt: time.Now(), spec: v12plugin.HostBackdropSpec{Kind: "video", FPS: 24, Fit: "cover"}}
	defer e.stopVideo()
	if !m.startD3D11ZeroCopyDecoder(e, path) {
		t.Fatal("decoder unavailable")
	}
	timeout := time.NewTimer(12 * time.Second)
	defer timeout.Stop()
	var first, prev time.Time
	var minGap, maxGap time.Duration
	for i := 0; i <= 144; i++ {
		select {
		case now := <-flips:
			e.markPainted(now)
			if i == 0 {
				first = now
			} else {
				gap := now.Sub(prev)
				if i == 1 || gap < minGap {
					minGap = gap
				}
				maxGap = max(gap, maxGap)
			}
			prev = now
		case <-timeout.C:
			t.Fatalf("timeout after %d flips", i)
		}
	}
	elapsed := prev.Sub(first)
	t.Logf("144 intervals in %v (%.2f fps), min=%v max=%v", elapsed, 144/elapsed.Seconds(), minGap, maxGap)
	if elapsed < 5500*time.Millisecond || elapsed > 7*time.Second {
		t.Errorf("24 fps playback took %v", elapsed)
	}
}

func TestMFPluginVideoFPS(t *testing.T) {
	for _, requested := range []int{1, 24, 48, 60, 90, 120} {
		spec := v12plugin.HostBackdropSpec{FPS: requested}
		c := newMFFrameClock(120, spec.VideoFPS())
		start := time.Now()
		count := 0
		for i := int64(0); i < 120; i++ {
			ts := i * 10_000_000 / 120
			if c.last >= 0 && ts-c.last < c.minDelta() {
				continue
			}
			c.schedule(ts, start)
			count++
		}
		if count != requested {
			t.Fatalf("requested %d fps, selected %d frames", requested, count)
		}
	}
}
