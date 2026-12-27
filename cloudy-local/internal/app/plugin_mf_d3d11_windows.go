//go:build windows

package app

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"

	"netease-music-mygo/internal/diag"
)

var (
	modD3D11                      = windows.NewLazySystemDLL("d3d11.dll")
	procD3D11CreateDevice         = modD3D11.NewProc("D3D11CreateDevice")
	procMFCreateDXGIDeviceManager = modMFPlat.NewProc("MFCreateDXGIDeviceManager")
)

const (
	d3dDriverTypeHardware          = 1
	d3d11SDKVersion                = 7
	d3d11CreateDeviceBGRASupport   = 0x20
	d3d11CreateDeviceVideoSupport  = 0x800
	d3d11UsageDefault              = 0
	d3d11BindShaderResource        = 0x8
	d3d11BindRenderTarget          = 0x20
	d3d11ResourceMiscSharedKM      = 0x100
	dxgiFormatB8G8R8A8Unorm        = 87
	d3d11VPOVDimensionTexture2D    = 1
	d3d11VPIVDimensionTexture2D    = 1
	d3d11VPAlphaFillModeOpaque     = 0
	d3d11VPUsagePlaybackNormal     = 0
	d3d11VPFrameFormatProgressive  = 0
	dxgiWaitTimeout                = 0x00000102
	mfSourceReaderGetBufferByIndex = 40
)

var (
	iidID3D10Multithread = windows.GUID{
		Data1: 0x9B7E4E00, Data2: 0x342C, Data3: 0x4106,
		Data4: [8]byte{0xA1, 0x9F, 0x4F, 0x27, 0x04, 0xF6, 0x89, 0xF0},
	}
	iidID3D11VideoDevice = windows.GUID{
		Data1: 0x10EC4D5B, Data2: 0x975A, Data3: 0x4689,
		Data4: [8]byte{0xB9, 0xE4, 0xD0, 0xAA, 0xC3, 0x0F, 0xE3, 0x33},
	}
	iidID3D11VideoContext = windows.GUID{
		Data1: 0x61F21C45, Data2: 0x3C0E, Data3: 0x4A74,
		Data4: [8]byte{0x9C, 0xEA, 0x67, 0x10, 0x0D, 0x9A, 0xD5, 0xE4},
	}
	iidID3D11Texture2D = windows.GUID{
		Data1: 0x6F15AAF2, Data2: 0xD208, Data3: 0x4E89,
		Data4: [8]byte{0x9A, 0xB4, 0x48, 0x95, 0x35, 0xD3, 0x4F, 0x9C},
	}
	iidIDXGIResource = windows.GUID{
		Data1: 0x035F3AB4, Data2: 0x482E, Data3: 0x4E50,
		Data4: [8]byte{0xB4, 0x1F, 0x8A, 0x7F, 0x8B, 0xD8, 0x96, 0x0B},
	}
	iidIDXGIKeyedMutex = windows.GUID{
		Data1: 0x9D8E1289, Data2: 0xD7B3, Data3: 0x465F,
		Data4: [8]byte{0x81, 0x26, 0x25, 0x0E, 0x34, 0x9A, 0xF8, 0x5D},
	}
	iidIMFDXGIBuffer = windows.GUID{
		Data1: 0xE7174CFA, Data2: 0x1C9E, Data3: 0x48B1,
		Data4: [8]byte{0x88, 0x66, 0x62, 0x62, 0x26, 0xBF, 0xC2, 0x58},
	}
	guidMFSourceReaderD3DManager = windows.GUID{
		Data1: 0xEC822DA2, Data2: 0xE1E9, Data3: 0x4B29,
		Data4: [8]byte{0xA0, 0xD8, 0x56, 0x3C, 0x71, 0x9F, 0x52, 0x69},
	}
	guidMFReadWriteEnableHWTransforms = windows.GUID{
		Data1: 0xA634A91C, Data2: 0x822B, Data3: 0x41B9,
		Data4: [8]byte{0xA4, 0x94, 0x4D, 0xE4, 0x64, 0x36, 0x12, 0xB0},
	}
	guidMFVideoFormatNV12 = windows.GUID{
		Data1: 0x3231564E, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
)

type d3d11Tex2DDesc struct {
	Width, Height, MipLevels, ArraySize, Format uint32
	SampleCount, SampleQuality                  uint32
	Usage, BindFlags, CPUAccessFlags, MiscFlags uint32
}

type d3d11VPContentDesc struct {
	InputFrameFormat             uint32
	InputRateNum, InputRateDen   uint32
	InputWidth, InputHeight      uint32
	OutputRateNum, OutputRateDen uint32
	OutputWidth, OutputHeight    uint32
	Usage                        uint32
}

type d3d11VPIVDesc struct {
	FourCC        uint32
	ViewDimension uint32
	MipSlice      uint32
	ArraySlice    uint32
}

type d3d11VPOVDesc struct {
	ViewDimension uint32
	MipSlice      uint32
	ArraySlice    uint32
}

type d3d11VPStream struct {
	Enable                int32
	OutputIndex           uint32
	InputFrameOrField     uint32
	PastFrames            uint32
	FutureFrames          uint32
	_                     uint32
	ppPastSurfaces        uintptr
	pInputSurface         uintptr
	ppFutureSurfaces      uintptr
	ppPastSurfacesRight   uintptr
	pInputSurfaceRight    uintptr
	ppFutureSurfacesRight uintptr
}

func mfQueryInterface(p *mfComObj, iid *windows.GUID, out **mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[0], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out)))
	return r
}

func mfSetUnknown(p *mfComObj, key *windows.GUID, val *mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[27], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(val)))
	return r
}

func mfSampleGetBufferByIndex(sample *mfComObj, idx uint32, buf **mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(sample.vtbl[mfSourceReaderGetBufferByIndex], uintptr(unsafe.Pointer(sample)), uintptr(idx), uintptr(unsafe.Pointer(buf)))
	return r
}

type mfSharedSlot struct {
	tex    *mfComObj
	view   *mfComObj
	mutex  *mfComObj
	handle uintptr
}

type mfD3D11ZeroCopyReader struct {
	d3dDevice    *mfComObj
	d3dCtx       *mfComObj
	videoDevice  *mfComObj
	videoCtx     *mfComObj
	dxgiMgr      *mfComObj
	reader       *mfComObj
	byteStream   *mfComObj
	memStream    *mfComObj
	vpEnum       *mfComObj
	vp           *mfComObj
	slots        [3]mfSharedSlot
	front        int
	pendingView  *mfComObj
	pendingTS    int64
	sharedHandle uintptr

	srcW, srcH int
	outW, outH int
	fps        float64
	frameIdx   uint32
	mfStarted  bool
	coInited   bool
}

func openMFD3D11ZeroCopyReader(path string, maxW, maxH int) (*mfD3D11ZeroCopyReader, error) {
	return openMFD3D11ZeroCopyReaderFit(path, maxW, maxH, "contain")
}

func openMFD3D11ZeroCopyReaderFit(path string, dispW, dispH int, fit string) (*mfD3D11ZeroCopyReader, error) {
	if err := modOle32.Load(); err != nil {
		return nil, err
	}
	if err := modMFPlat.Load(); err != nil {
		return nil, err
	}
	if err := modMFReadWrite.Load(); err != nil {
		return nil, err
	}
	if err := modD3D11.Load(); err != nil {
		return nil, err
	}

	r := &mfD3D11ZeroCopyReader{}
	hr, _, _ := procCoInitializeEx.Call(0, coInitMulti)
	if !mfHrFailed(hr) {
		r.coInited = true
	} else if uint32(hr) != rpcEChangedMode {
		return nil, fmt.Errorf("CoInitializeEx: 0x%08x", uint32(hr))
	}
	hr, _, _ = procMFStartup.Call(mfVersionLite, mfStartupLite)
	if mfHrFailed(hr) {
		r.close()
		return nil, fmt.Errorf("MFStartup: 0x%08x", uint32(hr))
	}
	r.mfStarted = true

	// Create hardware D3D11 device with video + BGRA support.
	featureLevels := []uint32{0xb100, 0xb000} // 11.1, 11.0
	var gotFL uint32
	hr, _, _ = procD3D11CreateDevice.Call(
		0,
		d3dDriverTypeHardware,
		0,
		d3d11CreateDeviceBGRASupport|d3d11CreateDeviceVideoSupport,
		uintptr(unsafe.Pointer(&featureLevels[0])),
		uintptr(len(featureLevels)),
		d3d11SDKVersion,
		uintptr(unsafe.Pointer(&r.d3dDevice)),
		uintptr(unsafe.Pointer(&gotFL)),
		uintptr(unsafe.Pointer(&r.d3dCtx)),
	)
	if mfHrFailed(hr) || r.d3dDevice == nil || r.d3dCtx == nil {
		r.close()
		return nil, fmt.Errorf("D3D11CreateDevice(video): 0x%08x", uint32(hr))
	}

	// Enable multithread protection for MF + VideoProcessor access.
	var mt *mfComObj
	if hr := mfQueryInterface(r.d3dDevice, &iidID3D10Multithread, &mt); !mfHrFailed(hr) && mt != nil {
		_, _, _ = syscall.SyscallN(mt.vtbl[5], uintptr(unsafe.Pointer(mt)), 1) // SetMultithreadProtected(TRUE)
		mfComRelease(mt)
	}

	if hr := mfQueryInterface(r.d3dDevice, &iidID3D11VideoDevice, &r.videoDevice); mfHrFailed(hr) || r.videoDevice == nil {
		r.close()
		return nil, fmt.Errorf("QI ID3D11VideoDevice: 0x%08x", uint32(hr))
	}
	if hr := mfQueryInterface(r.d3dCtx, &iidID3D11VideoContext, &r.videoCtx); mfHrFailed(hr) || r.videoCtx == nil {
		r.close()
		return nil, fmt.Errorf("QI ID3D11VideoContext: 0x%08x", uint32(hr))
	}

	var resetToken uint32
	hr, _, _ = procMFCreateDXGIDeviceManager.Call(uintptr(unsafe.Pointer(&resetToken)), uintptr(unsafe.Pointer(&r.dxgiMgr)))
	if mfHrFailed(hr) || r.dxgiMgr == nil {
		r.close()
		return nil, fmt.Errorf("MFCreateDXGIDeviceManager: 0x%08x", uint32(hr))
	}
	// IMFDXGIDeviceManager::ResetDevice = vtable 7
	if hr, _, _ = syscall.SyscallN(r.dxgiMgr.vtbl[7], uintptr(unsafe.Pointer(r.dxgiMgr)), uintptr(unsafe.Pointer(r.d3dDevice)), uintptr(resetToken)); mfHrFailed(hr) {
		r.close()
		return nil, fmt.Errorf("DXGIDeviceManager.ResetDevice: 0x%08x", uint32(hr))
	}

	var attrs *mfComObj
	hr, _, _ = procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&attrs)), 2)
	if mfHrFailed(hr) || attrs == nil {
		r.close()
		return nil, fmt.Errorf("MFCreateAttributes: 0x%08x", uint32(hr))
	}
	mfSetUnknown(attrs, &guidMFSourceReaderD3DManager, r.dxgiMgr)
	mfSetUINT32(attrs, &guidMFReadWriteEnableHWTransforms, 1)

	reader, bs, ms, hr, err := openMFSourceReader(path, attrs)
	mfComRelease(attrs)
	if err != nil {
		r.close()
		return nil, err
	}
	if mfHrFailed(hr) || reader == nil {
		mfComRelease(bs)
		mfComRelease(ms)
		r.close()
		return nil, fmt.Errorf("MFCreateSourceReader(D3D11): 0x%08x", uint32(hr))
	}
	r.reader = reader
	r.byteStream = bs
	r.memStream = ms

	_ = mfSetStreamSelection(r.reader, mfSourceReaderAllStreams, false)
	if hr = mfSetStreamSelection(r.reader, mfSourceReaderFirstVideoStream, true); mfHrFailed(hr) {
		r.close()
		return nil, fmt.Errorf("select video stream: 0x%08x", uint32(hr))
	}

	var wantMT *mfComObj
	hr, _, _ = procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&wantMT)))
	if mfHrFailed(hr) || wantMT == nil {
		r.close()
		return nil, fmt.Errorf("MFCreateMediaType: 0x%08x", uint32(hr))
	}
	mfSetGUID(wantMT, &guidMFMTMajorType, &guidMFMediaTypeVideo)
	mfSetGUID(wantMT, &guidMFMTSubtype, &guidMFVideoFormatNV12)
	hr = mfSetCurrentMediaType(r.reader, mfSourceReaderFirstVideoStream, wantMT)
	mfComRelease(wantMT)
	if mfHrFailed(hr) {
		r.close()
		return nil, fmt.Errorf("SetCurrentMediaType(NV12): 0x%08x", uint32(hr))
	}

	if err := r.initVideoProcessor(dispW, dispH, fit); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

func (r *mfD3D11ZeroCopyReader) initVideoProcessor(dispW, dispH int, fit string) error {
	var curMT *mfComObj
	if hr := mfGetCurrentMediaType(r.reader, mfSourceReaderFirstVideoStream, &curMT); mfHrFailed(hr) || curMT == nil {
		return fmt.Errorf("GetCurrentMediaType: 0x%08x", uint32(hr))
	}
	defer mfComRelease(curMT)

	var frameSize uint64
	if hr := mfGetUINT64(curMT, &guidMFMTFrameSize, &frameSize); mfHrFailed(hr) {
		return fmt.Errorf("MF_MT_FRAME_SIZE: 0x%08x", uint32(hr))
	}
	w := int(frameSize >> 32)
	h := int(frameSize & 0xFFFFFFFF)
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid frame size %dx%d", w, h)
	}
	r.srcW, r.srcH = w, h
	r.outW, r.outH = computeBackdropVideoSize(w, h, dispW, dispH, fit)

	var rate uint64
	rateNum, rateDen := uint32(30), uint32(1)
	if hr := mfGetUINT64(curMT, &guidMFMTFrameRate, &rate); !mfHrFailed(hr) {
		num := uint32(rate >> 32)
		den := uint32(rate & 0xFFFFFFFF)
		if num > 0 && den > 0 {
			fps := float64(num) / float64(den)
			if fps >= 1 && fps <= 1000 {
				rateNum, rateDen = num, den
				r.fps = fps
			}
		}
	}
	if r.fps <= 0 {
		r.fps = 24
	}

	// Create ping-pong shared BGRA8 textures readable by mygo-local's D3D11 renderer
	// (true zero-copy, zero tearing: decoder writes the idle slot while UI reads the front slot).
	desc := d3d11Tex2DDesc{
		Width:       uint32(r.outW),
		Height:      uint32(r.outH),
		MipLevels:   1,
		ArraySize:   1,
		Format:      dxgiFormatB8G8R8A8Unorm,
		SampleCount: 1,
		Usage:       d3d11UsageDefault,
		BindFlags:   d3d11BindShaderResource | d3d11BindRenderTarget,
		MiscFlags:   d3d11ResourceMiscSharedKM,
	}
	for i := range r.slots {
		if hr, _, _ := syscall.SyscallN(r.d3dDevice.vtbl[5], uintptr(unsafe.Pointer(r.d3dDevice)), uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&r.slots[i].tex))); mfHrFailed(hr) || r.slots[i].tex == nil {
			return fmt.Errorf("CreateTexture2D(shared[%d]): 0x%08x", i, uint32(hr))
		}
		var dxgiRes *mfComObj
		if hr := mfQueryInterface(r.slots[i].tex, &iidIDXGIResource, &dxgiRes); mfHrFailed(hr) || dxgiRes == nil {
			return fmt.Errorf("QI IDXGIResource[%d]: 0x%08x", i, uint32(hr))
		}
		hr, _, _ := syscall.SyscallN(dxgiRes.vtbl[8], uintptr(unsafe.Pointer(dxgiRes)), uintptr(unsafe.Pointer(&r.slots[i].handle)))
		mfComRelease(dxgiRes)
		if mfHrFailed(hr) || r.slots[i].handle == 0 {
			return fmt.Errorf("GetSharedHandle[%d]: 0x%08x", i, uint32(hr))
		}
		if hr := mfQueryInterface(r.slots[i].tex, &iidIDXGIKeyedMutex, &r.slots[i].mutex); mfHrFailed(hr) || r.slots[i].mutex == nil {
			return fmt.Errorf("QI IDXGIKeyedMutex[%d]: 0x%08x", i, uint32(hr))
		}
	}
	r.front = len(r.slots) - 1
	r.sharedHandle = r.slots[0].handle

	// Create VideoProcessorEnumerator (vtable 10) & VideoProcessor (vtable 4).
	vpDesc := d3d11VPContentDesc{
		InputFrameFormat: d3d11VPFrameFormatProgressive,
		InputRateNum:     rateNum, InputRateDen: rateDen,
		InputWidth: uint32(r.srcW), InputHeight: uint32(r.srcH),
		OutputRateNum: rateNum, OutputRateDen: rateDen,
		OutputWidth: uint32(r.outW), OutputHeight: uint32(r.outH),
		Usage: d3d11VPUsagePlaybackNormal,
	}
	if hr, _, _ := syscall.SyscallN(r.videoDevice.vtbl[10], uintptr(unsafe.Pointer(r.videoDevice)), uintptr(unsafe.Pointer(&vpDesc)), uintptr(unsafe.Pointer(&r.vpEnum))); mfHrFailed(hr) || r.vpEnum == nil {
		return fmt.Errorf("CreateVideoProcessorEnumerator: 0x%08x", uint32(hr))
	}
	if hr, _, _ := syscall.SyscallN(r.videoDevice.vtbl[4], uintptr(unsafe.Pointer(r.videoDevice)), uintptr(unsafe.Pointer(r.vpEnum)), 0, uintptr(unsafe.Pointer(&r.vp))); mfHrFailed(hr) || r.vp == nil {
		return fmt.Errorf("CreateVideoProcessor: 0x%08x", uint32(hr))
	}
	// Guarantee opaque alpha (255) when converting NV12 -> BGRA8.
	_, _, _ = syscall.SyscallN(r.videoCtx.vtbl[16], uintptr(unsafe.Pointer(r.videoCtx)), uintptr(unsafe.Pointer(r.vp)), d3d11VPAlphaFillModeOpaque, 0)

	// Output views (vtable 9): (pResource, pEnum, pDesc, ppVPOV).
	ovDesc := d3d11VPOVDesc{ViewDimension: d3d11VPOVDimensionTexture2D}
	for i := range r.slots {
		if hr, _, _ := syscall.SyscallN(
			r.videoDevice.vtbl[9],
			uintptr(unsafe.Pointer(r.videoDevice)),
			uintptr(unsafe.Pointer(r.slots[i].tex)),
			uintptr(unsafe.Pointer(r.vpEnum)),
			uintptr(unsafe.Pointer(&ovDesc)),
			uintptr(unsafe.Pointer(&r.slots[i].view)),
		); mfHrFailed(hr) || r.slots[i].view == nil {
			return fmt.Errorf("CreateVideoProcessorOutputView[%d]: 0x%08x", i, uint32(hr))
		}
	}
	return nil
}

func mfFlushReader(reader *mfComObj) uintptr {
	if reader == nil {
		return 0
	}
	// IMFSourceReader::Flush is vtable index 10.
	r, _, _ := syscall.SyscallN(reader.vtbl[10], uintptr(unsafe.Pointer(reader)), mfSourceReaderFirstVideoStream)
	return r
}

func (r *mfD3D11ZeroCopyReader) blitView(inView *mfComObj) (int, bool, error) {
	// Triple-buffer ring: try every non-front slot before giving up so a single
	// contended slot never stalls the decoder for 25ms and drops the next frame.
	n := len(r.slots)
	slotIdx := -1
	for step := 1; step < n; step++ {
		cand := (r.front + step) % n
		waitMs := uintptr(4)
		if step > 1 {
			waitMs = 8
		}
		kmHR, _, _ := syscall.SyscallN(r.slots[cand].mutex.vtbl[8], uintptr(unsafe.Pointer(r.slots[cand].mutex)), 0, waitMs)
		if !mfHrFailed(kmHR) && uint32(kmHR) != dxgiWaitTimeout {
			slotIdx = cand
			break
		}
	}
	if slotIdx < 0 {
		return -1, false, nil
	}
	slot := &r.slots[slotIdx]
	stream := d3d11VPStream{
		Enable:        1,
		pInputSurface: uintptr(unsafe.Pointer(inView)),
	}
	bltHR, _, _ := syscall.SyscallN(
		r.videoCtx.vtbl[53], // VideoProcessorBlt
		uintptr(unsafe.Pointer(r.videoCtx)),
		uintptr(unsafe.Pointer(r.vp)),
		uintptr(unsafe.Pointer(slot.view)),
		uintptr(r.frameIdx),
		1,
		uintptr(unsafe.Pointer(&stream)),
	)
	// Flush ensures VideoProcessorBlt is queued on GPU before releasing the mutex.
	_, _, _ = syscall.SyscallN(r.d3dCtx.vtbl[111], uintptr(unsafe.Pointer(r.d3dCtx)))
	_, _, _ = syscall.SyscallN(slot.mutex.vtbl[9], uintptr(unsafe.Pointer(slot.mutex)), 0)
	if mfHrFailed(bltHR) {
		return -1, false, fmt.Errorf("VideoProcessorBlt: 0x%08x", uint32(bltHR))
	}
	r.front = slotIdx
	r.sharedHandle = slot.handle
	r.frameIdx++
	return slotIdx, true, nil
}

func (r *mfD3D11ZeroCopyReader) renderNextFrame() (bool, bool, error) {
	_, _, drew, eof, err := r.renderNextFrameTS()
	return drew, eof, err
}

func (r *mfD3D11ZeroCopyReader) renderNextFrameTS() (int, int64, bool, bool, error) {
	return r.renderNextFrameMinTS(-1, 0)
}

func (r *mfD3D11ZeroCopyReader) renderNextFrameMinTS(lastPresentedTS, minPTSDelta int64) (int, int64, bool, bool, error) {
	if r.pendingView != nil {
		slot, drew, err := r.blitView(r.pendingView)
		ts := r.pendingTS
		if err != nil {
			mfComRelease(r.pendingView)
			r.pendingView = nil
			return -1, 0, false, false, err
		}
		if !drew {
			return -1, ts, false, false, nil
		}
		mfComRelease(r.pendingView)
		r.pendingView = nil
		return slot, ts, true, false, nil
	}
	maxTries := 8
	if minPTSDelta > 0 {
		maxTries = 16
	}
	for tries := 0; tries < maxTries; tries++ {
		var actualIdx, flags uint32
		var ts int64
		var sample *mfComObj
		hr := mfReadSample(r.reader, mfSourceReaderFirstVideoStream, &actualIdx, &flags, &ts, &sample)
		if mfHrFailed(hr) {
			if sample != nil {
				mfComRelease(sample)
			}
			return -1, 0, false, false, fmt.Errorf("ReadSample(D3D11): 0x%08x", uint32(hr))
		}
		if flags&mfSourceReaderFlagEndOfStream != 0 {
			if sample != nil {
				mfComRelease(sample)
			}
			return -1, 0, false, true, nil
		}
		if sample == nil {
			continue
		}
		if minPTSDelta > 0 && lastPresentedTS >= 0 && ts >= lastPresentedTS && (ts-lastPresentedTS) < minPTSDelta {
			mfComRelease(sample)
			continue
		}
		var buf *mfComObj
		hr = mfSampleGetBufferByIndex(sample, 0, &buf)
		mfComRelease(sample)
		if mfHrFailed(hr) || buf == nil {
			continue
		}
		var dxgiBuf *mfComObj
		hr = mfQueryInterface(buf, &iidIMFDXGIBuffer, &dxgiBuf)
		mfComRelease(buf)
		if mfHrFailed(hr) || dxgiBuf == nil {
			return -1, 0, false, false, fmt.Errorf("decoded sample is not a D3D11 GPU surface (0x%08x)", uint32(hr))
		}
		var srcTex *mfComObj
		hr, _, _ = syscall.SyscallN(dxgiBuf.vtbl[3], uintptr(unsafe.Pointer(dxgiBuf)), uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&srcTex)))
		var subIdx uint32
		_, _, _ = syscall.SyscallN(dxgiBuf.vtbl[4], uintptr(unsafe.Pointer(dxgiBuf)), uintptr(unsafe.Pointer(&subIdx)))
		mfComRelease(dxgiBuf)
		if mfHrFailed(hr) || srcTex == nil {
			continue
		}

		ivDesc := d3d11VPIVDesc{
			ViewDimension: d3d11VPIVDimensionTexture2D,
			ArraySlice:    subIdx,
		}
		var inView *mfComObj
		hr, _, _ = syscall.SyscallN(r.videoDevice.vtbl[8], uintptr(unsafe.Pointer(r.videoDevice)), uintptr(unsafe.Pointer(srcTex)), uintptr(unsafe.Pointer(r.vpEnum)), uintptr(unsafe.Pointer(&ivDesc)), uintptr(unsafe.Pointer(&inView)))
		mfComRelease(srcTex)
		if mfHrFailed(hr) || inView == nil {
			return -1, 0, false, false, fmt.Errorf("CreateVideoProcessorInputView: 0x%08x", uint32(hr))
		}

		slot, drew, err := r.blitView(inView)
		if err != nil {
			mfComRelease(inView)
			return -1, 0, false, false, err
		}
		if !drew {
			r.pendingView = inView
			r.pendingTS = ts
			return -1, ts, false, false, nil
		}
		mfComRelease(inView)
		return slot, ts, true, false, nil
	}
	return -1, 0, false, false, nil
}

func (r *mfD3D11ZeroCopyReader) close() {
	mfComRelease(r.pendingView)
	r.pendingView = nil
	for i := range r.slots {
		mfComRelease(r.slots[i].view)
		mfComRelease(r.slots[i].mutex)
		mfComRelease(r.slots[i].tex)
		r.slots[i] = mfSharedSlot{}
	}
	mfComRelease(r.vp)
	r.vp = nil
	mfComRelease(r.vpEnum)
	r.vpEnum = nil
	mfComRelease(r.reader)
	r.reader = nil
	mfComRelease(r.byteStream)
	r.byteStream = nil
	mfComRelease(r.memStream)
	r.memStream = nil
	mfComRelease(r.dxgiMgr)
	r.dxgiMgr = nil
	mfComRelease(r.videoCtx)
	r.videoCtx = nil
	mfComRelease(r.videoDevice)
	r.videoDevice = nil
	mfComRelease(r.d3dCtx)
	r.d3dCtx = nil
	mfComRelease(r.d3dDevice)
	r.d3dDevice = nil
	r.sharedHandle = 0
	if r.mfStarted {
		_, _, _ = procMFShutdown.Call()
		r.mfStarted = false
	}
	if r.coInited {
		_, _, _ = procCoUninitialize.Call()
		r.coInited = false
	}
}

// mfFrameClock samples the nearest source frame on a fixed output grid when
// capped. All timestamps are in Media Foundation units (100 ns).
type mfFrameClock struct {
	step, halfSource int64
	last, next       int64
	due              time.Time
}

func newMFFrameClock(src float64, capFPS int) mfFrameClock {
	c := mfFrameClock{last: -1}
	if src > float64(capFPS)+0.5 {
		c.step = (10_000_000 + int64(capFPS)/2) / int64(capFPS)
		c.halfSource = int64(5_000_000 / src)
	}
	return c
}

func (c *mfFrameClock) minDelta() int64 {
	if c.last < 0 || c.step == 0 {
		return 0
	}
	return c.next - c.halfSource - c.last
}

func (c *mfFrameClock) schedule(ts int64, now time.Time) time.Time {
	delta := ts - c.last
	if c.last < 0 || delta <= 0 || delta > 20_000_000 {
		c.due = now
		c.next = ts + c.step
	} else {
		if c.step > 0 {
			// Preserve phase even when the selected sample is early or late.
			skipped := max(int64(0), (ts+c.halfSource-c.next)/c.step)
			delta = (1 + skipped) * c.step
			c.next += delta
		}
		interval := time.Duration(delta) * 100 * time.Nanosecond
		c.due = c.due.Add(interval)
		// Do not replay a backlog in a burst after a decoder stall.
		if now.Sub(c.due) >= interval {
			c.due = now
		}
	}
	c.last = ts
	return c.due
}

const mfHiddenReleaseDelay = 15 * time.Second

func (m *pluginBackdropManager) startD3D11ZeroCopyDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	ctx, cancel := context.WithCancel(context.Background())
	ent.mu.Lock()
	ent.cancelVideo = cancel
	ent.videoStarted = true
	ent.videoEngine = "d3d11-mf"
	ent.mu.Unlock()

	targetFPS := ent.spec.VideoFPS()
	ready := make(chan bool, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		var reader *mfD3D11ZeroCopyReader
		var sharedBmps []*ui.Bitmap
		var frozen *mfComObj
		var resumeTS int64
		defer func() { mfComRelease(frozen) }()

		closeSession := func() {
			sharedBmps = nil
			if reader != nil {
				reader.close()
				reader = nil
			}
		}

		openSession := func() (int64, error) {
			dispW, dispH := m.targetDisplaySize()
			r, err := openMFD3D11ZeroCopyReaderFit(mediaPath, dispW, dispH, ent.spec.Fit)
			if err != nil {
				return 0, fmt.Errorf("open: %w", err)
			}
			if resumeTS > 0 {
				_ = mfSetPosition(r.reader, resumeTS)
			}
			firstSlot, firstTS, ok, _, err := r.renderNextFrameTS()
			if err != nil || !ok || firstSlot < 0 {
				r.close()
				if err != nil {
					return 0, fmt.Errorf("first frame: %w", err)
				}
				return 0, fmt.Errorf("first frame unavailable")
			}
			bmps := make([]*ui.Bitmap, len(r.slots))
			for i := range r.slots {
				bmps[i] = ui.NewSharedBitmap(r.slots[i].handle, r.outW, r.outH, true)
			}
			reader = r
			sharedBmps = bmps
			ent.mu.Lock()
			if ent.stopped {
				ent.mu.Unlock()
				return 0, context.Canceled
			}
			ent.videoFrame = bmps[firstSlot]
			ent.videoW = r.outW
			ent.videoH = r.outH
			ent.videoFallback = false
			ent.videoEngine = "d3d11-mf"
			ent.videoFrameSeq.Add(1)
			ent.mu.Unlock()
			return firstTS, nil
		}

		// A slow open can fail after the caller's 350 ms wait. Notify the
		// fallback only after this decoder has finished clearing its state.
		started := false
		defer func() {
			if !started {
				ready <- false
			} else if ctx.Err() == nil {
				// A failed reopen, read or seek must not leave a blank
				// backdrop when a software decoder is available.
				if !m.startSoftwareVideo(ent, mediaPath) {
					ent.wakeVideo()
				}
			}
		}()
		defer closeSession()
		defer func() {
			ent.mu.Lock()
			ent.videoFrame = nil
			ent.videoW, ent.videoH = 0, 0
			ent.videoStarted = false
			if ent.videoEngine == "d3d11-mf" {
				ent.videoEngine = ""
			}
			ent.mu.Unlock()
		}()

		firstTS, err := openSession()
		if err != nil {
			log.Printf("backdrop d3d11-mf %q: %v", mediaPath, err)
			return
		}
		started = true
		ready <- true
		ent.wakeVideo()

		// Pace frame flips against source presentation timestamps (PTS) and wake the UI
		// directly on each flip so decoder and UI share a single clock (no 3:2 pulldown judder).
		var fps float64
		var minInterval time.Duration
		var clock mfFrameClock
		var statStart time.Time
		afterEOF := false
		statFrames := 0
		statAcquireTimeouts := 0
		statEOF := 0
		var statDecodeTotal time.Duration
		var statMaxDec time.Duration
		var statMaxEOF time.Duration
		var hiddenSince time.Time
		resetStats := func(now time.Time) {
			statStart = now
			statFrames = 0
			statAcquireTimeouts = 0
			statEOF = 0
			statDecodeTotal = 0
			statMaxDec = 0
			statMaxEOF = 0
		}
		initClock := func(ts int64, now time.Time) {
			fps = float64(targetFPS)
			if reader.fps > 0 && reader.fps < fps {
				fps = reader.fps
			}
			minInterval = time.Duration(float64(time.Second) / fps)
			clock = newMFFrameClock(reader.fps, targetFPS)
			afterEOF = false
			resetStats(clock.schedule(ts, now))
		}
		initClock(firstTS, time.Now())
		resumeTS = firstTS

		flushStats := func(now time.Time) {
			elapsed := now.Sub(statStart)
			if elapsed < 5*time.Second || reader == nil {
				return
			}
			actualFPS := float64(statFrames) / elapsed.Seconds()
			if gpuTraceBuild != "" {
				traceNote("decoder fps=%.1f size=%dx%d timeouts=%d loops=%d maxDecMs=%.1f", actualFPS, reader.outW, reader.outH, statAcquireTimeouts, statEOF, float64(statMaxDec.Microseconds())/1000)
			}
			avgMs := 0.0
			if statFrames > 0 {
				avgMs = float64(statDecodeTotal.Microseconds()) / float64(statFrames) / 1000.0
			}
			diag.Note("backdrop-d3d11: media=%q out=%dx%d fps=%.1f frames=%d acquireTimeouts=%d eof=%d avgFrameMs=%.2f maxDecMs=%.1f maxEofMs=%.1f",
				mediaPath, reader.outW, reader.outH, actualFPS, statFrames, statAcquireTimeouts, statEOF, avgMs,
				float64(statMaxDec.Microseconds())/1000.0, float64(statMaxEOF.Microseconds())/1000.0)
			resetStats(now)
		}

		for {
			if ctx.Err() != nil {
				return
			}
			now := time.Now()
			if ent.isIdle(now) {
				// Re-sync clock and stats cleanly upon waking from idle so we never burst frames or bogus fps logs.
				clock.last = -1
				afterEOF = false
				resetStats(now)
				if m.hidden.Load() {
					if hiddenSince.IsZero() {
						hiddenSince = now
					} else if reader != nil && now.Sub(hiddenSince) >= mfHiddenReleaseDelay {
						// Keep exactly the displayed shared texture alive while
						// retiring the decoder. A bitmap handle alone is borrowed.
						mfComRelease(frozen)
						slot := &reader.slots[reader.front]
						frozen, slot.tex = slot.tex, nil
						closeSession()
					}
				} else {
					hiddenSince = time.Time{}
				}
				idleTimer := time.NewTimer(100 * time.Millisecond)
				select {
				case <-ctx.Done():
					idleTimer.Stop()
					return
				case <-idleTimer.C:
				}
				continue
			}
			hiddenSince = time.Time{}
			if reader == nil {
				ts, err := openSession()
				if err != nil {
					log.Printf("backdrop d3d11-mf reopen %q: %v", mediaPath, err)
					return
				}
				initClock(ts, time.Now())
				resumeTS = ts
				ent.wakeVideo()
				continue
			}
			// The UI has consumed the new session's first frame.
			if frozen != nil && ent.lastPaintedNano.Load() > statStart.UnixNano() {
				mfComRelease(frozen)
				frozen = nil
			}
			decStart := time.Now()
			slot, ts, drew, eof, err := reader.renderNextFrameMinTS(clock.last, clock.minDelta())
			decElapsed := time.Since(decStart)
			if decElapsed > statMaxDec {
				statMaxDec = decElapsed
			}
			if err != nil {
				log.Printf("backdrop d3d11-mf read %q: %v", mediaPath, err)
				return
			}
			if eof {
				statEOF++
				eofStart := time.Now()
				if gpuTrace.Load() != nil {
					traceNote("decoder rewind")
				}
				if reader.pendingView != nil {
					mfComRelease(reader.pendingView)
					reader.pendingView = nil
				}
				_ = mfFlushReader(reader.reader)
				if afterEOF || mfHrFailed(mfSetCurrentPositionZero(reader.reader)) {
					return
				}
				if ed := time.Since(eofStart); ed > statMaxEOF {
					statMaxEOF = ed
				}
				clock.last = -1
				afterEOF = true
				flushStats(time.Now())
				continue
			}
			if !drew || slot < 0 {
				statAcquireTimeouts++
				retryTimer := time.NewTimer(4 * time.Millisecond)
				select {
				case <-ctx.Done():
					retryTimer.Stop()
					return
				case <-retryTimer.C:
				}
				flushStats(time.Now())
				continue
			}
			now = time.Now()
			if afterEOF {
				// Rewind and decoding already consumed part of the last frame.
				if next := clock.due.Add(minInterval); next.After(now) {
					now = next
				}
				afterEOF = false
			}
			targetAt := clock.schedule(ts, now)
			if wait := time.Until(targetAt); wait > 0 {
				waitTimer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					waitTimer.Stop()
					return
				case <-waitTimer.C:
				}
			}
			ent.mu.Lock()
			if ent.stopped {
				ent.mu.Unlock()
				return
			}
			ent.videoFrame = sharedBmps[slot]
			ent.sharedDirty.Store(true)
			ent.videoFrameSeq.Add(1)
			ent.mu.Unlock()
			resumeTS = ts
			ent.wakeVideo()
			statFrames++
			statDecodeTotal += decElapsed
			flushStats(time.Now())
		}
	}()

	select {
	case ok := <-ready:
		return ok
	case <-time.After(350 * time.Millisecond):
		go func() {
			if ok := <-ready; !ok && ctx.Err() == nil {
				if !m.startSoftwareVideo(ent, mediaPath) {
					ent.wakeVideo()
				}
			}
		}()
		return true
	}
}
