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
