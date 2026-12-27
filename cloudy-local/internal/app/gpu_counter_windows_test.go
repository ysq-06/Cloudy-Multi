package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestGPUTraceFilter(t *testing.T) {
	if unsafe.Sizeof(traceItem{}) != 24 || unsafe.Offsetof(traceItem{}.value) != 16 {
		t.Fatal("PDH layout")
	}
	c := traceCounter{prefix: "pid_42_"}
	var g gpuLoad
	for _, item := range []struct {
		name string
		v    float64
	}{
		{"pid_420_luid_0_engtype_3D", 97}, {"pid_42_luid_0_engtype_3D", 31}, {"pid_42_luid_1_engtype_3D", 7}, {"pid_42_luid_0_engtype_VideoDecode", 5}, {"pid_42_luid_0_engtype_VideoProcessing", 10}, {"pid_42_luid_0_engtype_Copy", 4}, {"pid_42_luid_0_engtype_Compute", 8},
	} {
		c.include(&g, item.name, item.v)
	}
	if g != (gpuLoad{6, 31, 5, 10, 4, 8, "Compute"}) {
		t.Fatal(g)
	}
}

func TestGPUTraceWindows(t *testing.T) {
	var device, ctx *mfComObj
	hr, _, _ := procD3D11CreateDevice.Call(0, d3dDriverTypeHardware, 0, d3d11CreateDeviceBGRASupport, 0, 0, d3d11SDKVersion, uintptr(unsafe.Pointer(&device)), 0, uintptr(unsafe.Pointer(&ctx)))
	if !mfHrFailed(hr) {
		defer mfComRelease(device)
		defer mfComRelease(ctx)
	} else {
		t.Logf("hardware device unavailable: %#x", hr)
	}
	path := filepath.Join(t.TempDir(), "trace.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &traceSession{lines: make(chan string, 64), stop: make(chan struct{}), done: make(chan struct{})}
	gpuTrace.Store(s)
	defer gpuTrace.Store(nil)
	go s.write(f, path)
	traceRender("input: pointer down=%t", true)
	traceRender("render: draw-failed error=%s", "private")
	time.Sleep(2400 * time.Millisecond)
	close(s.stop)
	select {
	case <-s.done:
	case <-time.After(8 * time.Second):
		t.Fatal("trace timeout")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	t.Log(log)
	if strings.Contains(log, "private") || !strings.Contains(log, "pointer down=true") || !strings.Contains(log, "gpu ") || !strings.HasSuffix(log, "stop\n") {
		t.Fatal("trace incomplete")
	}
}
