//go:build windows

package app

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modOle32       = windows.NewLazySystemDLL("ole32.dll")
	modShlwapi     = windows.NewLazySystemDLL("shlwapi.dll")
	modMFPlat      = windows.NewLazySystemDLL("mfplat.dll")
	modMFReadWrite = windows.NewLazySystemDLL("mfreadwrite.dll")

	procCoInitializeEx                     = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize                     = modOle32.NewProc("CoUninitialize")
	procSHCreateMemStream                  = modShlwapi.NewProc("SHCreateMemStream")
	procMFStartup                          = modMFPlat.NewProc("MFStartup")
	procMFShutdown                         = modMFPlat.NewProc("MFShutdown")
	procMFCreateAttributes                 = modMFPlat.NewProc("MFCreateAttributes")
	procMFCreateMediaType                  = modMFPlat.NewProc("MFCreateMediaType")
	procMFCreateMFByteStreamOnStream       = modMFPlat.NewProc("MFCreateMFByteStreamOnStream")
	procMFCreateSourceReaderFromURL        = modMFReadWrite.NewProc("MFCreateSourceReaderFromURL")
	procMFCreateSourceReaderFromByteStream = modMFReadWrite.NewProc("MFCreateSourceReaderFromByteStream")
)

const mfMemCacheMaxBytes = 64 << 20

const (
	mfVersionLite   = 0x00020070
	mfStartupLite   = 1
	coInitMulti     = 0x0
	rpcEChangedMode = 0x80010106

	mfSourceReaderAllStreams       = 0xFFFFFFFE
	mfSourceReaderFirstVideoStream = 0xFFFFFFFC
	mfSourceReaderFlagEndOfStream  = 0x00000002
	mfSourceReaderFlagCurrentType  = 0x00000020

	vtI8 = 20
)

var (
	guidNull = windows.GUID{}

	guidMFSourceReaderEnableVideoProcessing = windows.GUID{
		Data1: 0xFB394F3D, Data2: 0xCCF1, Data3: 0x42EE,
		Data4: [8]byte{0xBB, 0xB3, 0xF9, 0xB8, 0x45, 0xD5, 0x68, 0x1D},
	}
	guidMFMTMajorType = windows.GUID{
		Data1: 0x48EBA18E, Data2: 0xF8C9, Data3: 0x4687,
		Data4: [8]byte{0xBF, 0x11, 0x0A, 0x74, 0xC9, 0xF9, 0x6A, 0x8F},
	}
	guidMFMTSubtype = windows.GUID{
		Data1: 0xF7E34C9A, Data2: 0x42E8, Data3: 0x4714,
		Data4: [8]byte{0xB7, 0x4B, 0xCB, 0x29, 0xD7, 0x2C, 0x35, 0xE5},
	}
	guidMFMTFrameSize = windows.GUID{
		Data1: 0x1652C33D, Data2: 0xD6B2, Data3: 0x4012,
		Data4: [8]byte{0xB8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xA3, 0x7D},
	}
	guidMFMTDefaultStride = windows.GUID{
		Data1: 0x644B4E48, Data2: 0x1E02, Data3: 0x4516,
		Data4: [8]byte{0xB0, 0xEB, 0xC0, 0x1C, 0xA9, 0xD4, 0x9A, 0xC6},
	}
	guidMFMTFrameRate = windows.GUID{
		Data1: 0xC459A2E8, Data2: 0x3D2C, Data3: 0x4E44,
		Data4: [8]byte{0xB1, 0x32, 0xFE, 0xE5, 0x15, 0x6C, 0x7B, 0xB0},
	}
	guidMFMediaTypeVideo = windows.GUID{
		Data1: 0x73646976, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	guidMFVideoFormatRGB32 = windows.GUID{
		Data1: 0x00000016, Data2: 0x0000, Data3: 0x0010,
		Data4: [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71},
	}
	iidIMFAttributes = windows.GUID{
		Data1: 0x2CD2D921, Data2: 0xC447, Data3: 0x44A7,
		Data4: [8]byte{0xA1, 0x3C, 0x4A, 0xDA, 0xBF, 0xC2, 0x47, 0xE3},
	}
	guidMFByteStreamContentType = windows.GUID{
		Data1: 0xFC358289, Data2: 0x3CB6, Data3: 0x460C,
		Data4: [8]byte{0xA4, 0x24, 0xB6, 0x68, 0x12, 0x60, 0x37, 0x5A},
	}
)

type mfComObj struct {
	vtbl *[160]uintptr
}

func mfComRelease(p *mfComObj) {
	if p != nil && p.vtbl != nil {
		_, _, _ = syscall.SyscallN(p.vtbl[2], uintptr(unsafe.Pointer(p)))
	}
}

func mfSetUINT32(p *mfComObj, key *windows.GUID, val uint32) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[21], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(val))
	return r
}

func mfGetUINT32(p *mfComObj, key *windows.GUID, out *uint32) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[7], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(out)))
	return r
}

func mfGetUINT64(p *mfComObj, key *windows.GUID, out *uint64) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[8], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(out)))
	return r
}

func mfSetGUID(p *mfComObj, key *windows.GUID, val *windows.GUID) uintptr {
	r, _, _ := syscall.SyscallN(p.vtbl[24], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(val)))
	return r
}

func mfSetString(p *mfComObj, key *windows.GUID, val string) uintptr {
	ptr, err := windows.UTF16PtrFromString(val)
	if err != nil {
		return 0x80070057 // E_INVALIDARG
	}
	r, _, _ := syscall.SyscallN(p.vtbl[25], uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return r
}

func mfContentTypeForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".wmv", ".asf":
		return "video/x-ms-wmv"
	default:
		return ""
	}
}

// openMFSourceReader caches looping local wallpaper files <= mfMemCacheMaxBytes
// in an SHCreateMemStream-backed IMFByteStream so Media Foundation never re-reads
// the file from disk on every loop. Larger files fall back to URL streaming.
func openMFSourceReader(path string, attrs *mfComObj) (reader, byteStream, memStream *mfComObj, hr uintptr, err error) {
	if fi, statErr := os.Stat(path); statErr == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() <= mfMemCacheMaxBytes {
		if data, readErr := os.ReadFile(path); readErr == nil && len(data) > 0 && len(data) <= mfMemCacheMaxBytes {
			if modShlwapi.Load() == nil && procSHCreateMemStream.Find() == nil &&
				procMFCreateMFByteStreamOnStream.Find() == nil &&
				procMFCreateSourceReaderFromByteStream.Find() == nil {
				rawStream, _, _ := procSHCreateMemStream.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(uint32(len(data))))
				runtime.KeepAlive(data)
				if rawStream != 0 {
					ms := (*mfComObj)(*(*unsafe.Pointer)(unsafe.Pointer(&rawStream)))
					var bs *mfComObj
					if bhr, _, _ := procMFCreateMFByteStreamOnStream.Call(uintptr(unsafe.Pointer(ms)), uintptr(unsafe.Pointer(&bs))); !mfHrFailed(bhr) && bs != nil {
						if ct := mfContentTypeForPath(path); ct != "" {
							var bsAttrs *mfComObj
							if ahr, _, _ := syscall.SyscallN(bs.vtbl[0], uintptr(unsafe.Pointer(bs)), uintptr(unsafe.Pointer(&iidIMFAttributes)), uintptr(unsafe.Pointer(&bsAttrs))); !mfHrFailed(ahr) && bsAttrs != nil {
								_ = mfSetString(bsAttrs, &guidMFByteStreamContentType, ct)
								mfComRelease(bsAttrs)
							}
						}
						var r *mfComObj
						rhr, _, _ := procMFCreateSourceReaderFromByteStream.Call(
							uintptr(unsafe.Pointer(bs)),
							uintptr(unsafe.Pointer(attrs)),
							uintptr(unsafe.Pointer(&r)),
						)
						if !mfHrFailed(rhr) && r != nil {
							return r, bs, ms, rhr, nil
						}
						mfComRelease(bs)
					}
					mfComRelease(ms)
				}
			}
		}
	}
	urlPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	var r *mfComObj
	hr, _, _ = procMFCreateSourceReaderFromURL.Call(
		uintptr(unsafe.Pointer(urlPtr)),
		uintptr(unsafe.Pointer(attrs)),
		uintptr(unsafe.Pointer(&r)),
	)
	runtime.KeepAlive(urlPtr)
	return r, nil, nil, hr, nil
}

func mfSetStreamSelection(reader *mfComObj, idx uint32, selected bool) uintptr {
	var sel uintptr
	if selected {
		sel = 1
	}
	r, _, _ := syscall.SyscallN(reader.vtbl[4], uintptr(unsafe.Pointer(reader)), uintptr(idx), sel)
	return r
}

func mfGetCurrentMediaType(reader *mfComObj, idx uint32, out **mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(reader.vtbl[6], uintptr(unsafe.Pointer(reader)), uintptr(idx), uintptr(unsafe.Pointer(out)))
	return r
}

func mfSetCurrentMediaType(reader *mfComObj, idx uint32, mt *mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(reader.vtbl[7], uintptr(unsafe.Pointer(reader)), uintptr(idx), 0, uintptr(unsafe.Pointer(mt)))
	return r
}

func mfSetCurrentPositionZero(reader *mfComObj) uintptr {
	return mfSetPosition(reader, 0)
}

func mfSetPosition(reader *mfComObj, ts int64) uintptr {
	// PROPVARIANT (24 bytes on amd64): VT_I8, time in 100 ns units.
	var pv [24]byte
	binary.LittleEndian.PutUint16(pv[0:2], vtI8)
	binary.LittleEndian.PutUint64(pv[8:16], uint64(ts))
	r, _, _ := syscall.SyscallN(reader.vtbl[8], uintptr(unsafe.Pointer(reader)), uintptr(unsafe.Pointer(&guidNull)), uintptr(unsafe.Pointer(&pv[0])))
	runtime.KeepAlive(pv)
	return r
}

func mfReadSample(reader *mfComObj, streamIdx uint32, actualIdx, flags *uint32, timestamp *int64, sample **mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(reader.vtbl[9],
		uintptr(unsafe.Pointer(reader)),
		uintptr(streamIdx),
		0,
		uintptr(unsafe.Pointer(actualIdx)),
		uintptr(unsafe.Pointer(flags)),
		uintptr(unsafe.Pointer(timestamp)),
		uintptr(unsafe.Pointer(sample)),
	)
	return r
}

func mfSampleConvertToContiguous(sample *mfComObj, buf **mfComObj) uintptr {
	r, _, _ := syscall.SyscallN(sample.vtbl[41], uintptr(unsafe.Pointer(sample)), uintptr(unsafe.Pointer(buf)))
	return r
}

func mfBufferLock(buf *mfComObj, data **byte, maxLen, curLen *uint32) uintptr {
	r, _, _ := syscall.SyscallN(buf.vtbl[3],
		uintptr(unsafe.Pointer(buf)),
		uintptr(unsafe.Pointer(data)),
		uintptr(unsafe.Pointer(maxLen)),
		uintptr(unsafe.Pointer(curLen)),
	)
	return r
}

func mfBufferUnlock(buf *mfComObj) {
	_, _, _ = syscall.SyscallN(buf.vtbl[4], uintptr(unsafe.Pointer(buf)))
}

func mfHrFailed(hr uintptr) bool {
	return int32(uint32(hr)) < 0
}

type mfVideoReader struct {
	reader     *mfComObj
	byteStream *mfComObj
	memStream  *mfComObj
	srcW       int
	srcH       int
	stride     int
	outW       int
	outH       int
	fit        string
	fps        float64
	mfStarted  bool
	coInited   bool
}

func computeScaledVideoSize(srcW, srcH, maxW, maxH int) (int, int) {
	return computeBackdropVideoSize(srcW, srcH, maxW, maxH, "contain")
}

func openMFVideoReader(path string, maxW, maxH int) (*mfVideoReader, error) {
	return openMFVideoReaderFit(path, maxW, maxH, "contain")
}

func openMFVideoReaderFit(path string, maxW, maxH int, fit string) (*mfVideoReader, error) {
	if err := modOle32.Load(); err != nil {
		return nil, err
	}
	if err := modMFPlat.Load(); err != nil {
		return nil, err
	}
	if err := modMFReadWrite.Load(); err != nil {
		return nil, err
	}
	m := &mfVideoReader{fit: fit}
	hr, _, _ := procCoInitializeEx.Call(0, coInitMulti)
	if !mfHrFailed(hr) {
		m.coInited = true
	} else if uint32(hr) != rpcEChangedMode {
		return nil, fmt.Errorf("CoInitializeEx failed: 0x%08x", uint32(hr))
	}
	hr, _, _ = procMFStartup.Call(mfVersionLite, mfStartupLite)
	if mfHrFailed(hr) {
		m.close()
		return nil, fmt.Errorf("MFStartup failed: 0x%08x", uint32(hr))
	}
	m.mfStarted = true

	var attrs *mfComObj
	hr, _, _ = procMFCreateAttributes.Call(uintptr(unsafe.Pointer(&attrs)), 1)
	if mfHrFailed(hr) || attrs == nil {
		m.close()
		return nil, fmt.Errorf("MFCreateAttributes failed: 0x%08x", uint32(hr))
	}
	mfSetUINT32(attrs, &guidMFSourceReaderEnableVideoProcessing, 1)

	reader, bs, ms, hr, err := openMFSourceReader(path, attrs)
	mfComRelease(attrs)
	if err != nil {
		m.close()
		return nil, err
	}
	if mfHrFailed(hr) || reader == nil {
		mfComRelease(bs)
		mfComRelease(ms)
		m.close()
		return nil, fmt.Errorf("MFCreateSourceReader failed: 0x%08x", uint32(hr))
	}
	m.reader = reader
	m.byteStream = bs
	m.memStream = ms

	// Select video only (no audio stream decoding overhead).
	_ = mfSetStreamSelection(reader, mfSourceReaderAllStreams, false)
	if hr = mfSetStreamSelection(reader, mfSourceReaderFirstVideoStream, true); mfHrFailed(hr) {
		m.close()
		return nil, fmt.Errorf("select video stream failed: 0x%08x", uint32(hr))
	}

	var wantMT *mfComObj
	hr, _, _ = procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&wantMT)))
	if mfHrFailed(hr) || wantMT == nil {
		m.close()
		return nil, fmt.Errorf("MFCreateMediaType failed: 0x%08x", uint32(hr))
	}
	mfSetGUID(wantMT, &guidMFMTMajorType, &guidMFMediaTypeVideo)
	mfSetGUID(wantMT, &guidMFMTSubtype, &guidMFVideoFormatRGB32)
	hr = mfSetCurrentMediaType(reader, mfSourceReaderFirstVideoStream, wantMT)
	mfComRelease(wantMT)
	if mfHrFailed(hr) {
		m.close()
		return nil, fmt.Errorf("SetCurrentMediaType(RGB32) failed: 0x%08x", uint32(hr))
	}

	if err := m.refreshFormat(maxW, maxH); err != nil {
		m.close()
		return nil, err
	}
	return m, nil
}

func (m *mfVideoReader) refreshFormat(maxW, maxH int) error {
	var curMT *mfComObj
	if hr := mfGetCurrentMediaType(m.reader, mfSourceReaderFirstVideoStream, &curMT); mfHrFailed(hr) || curMT == nil {
		return fmt.Errorf("GetCurrentMediaType failed: 0x%08x", uint32(hr))
	}
	defer mfComRelease(curMT)

	var frameSize uint64
	if hr := mfGetUINT64(curMT, &guidMFMTFrameSize, &frameSize); mfHrFailed(hr) {
		return fmt.Errorf("get MF_MT_FRAME_SIZE failed: 0x%08x", uint32(hr))
	}
	w := int(frameSize >> 32)
	h := int(frameSize & 0xFFFFFFFF)
	if w <= 0 || h <= 0 {
		return fmt.Errorf("invalid MF video frame size %dx%d", w, h)
	}
	m.srcW = w
	m.srcH = h
	m.outW, m.outH = computeBackdropVideoSize(w, h, maxW, maxH, m.fit)

	var rawStride uint32
	if hr := mfGetUINT32(curMT, &guidMFMTDefaultStride, &rawStride); !mfHrFailed(hr) && rawStride != 0 {
		m.stride = int(int32(rawStride))
	} else {
		m.stride = w * 4
	}

	var rate uint64
	if hr := mfGetUINT64(curMT, &guidMFMTFrameRate, &rate); !mfHrFailed(hr) {
		num := float64(rate >> 32)
		den := float64(rate & 0xFFFFFFFF)
		if num > 0 && den > 0 {
			fps := num / den
			if fps >= 1 && fps <= 1000 {
				m.fps = fps
			}
		}
	}
	if m.fps <= 0 {
		m.fps = 24
	}
	return nil
}

func (m *mfVideoReader) nextFrame(maxW, maxH int) (*image.RGBA, bool, error) {
	return m.nextCappedFrame(maxW, maxH, nil)
}

func (m *mfVideoReader) nextCappedFrame(maxW, maxH int, clock *mfFrameClock) (*image.RGBA, bool, error) {
	return m.readFrame(maxW, maxH, clock, nil)
}

func (m *mfVideoReader) readFrame(maxW, maxH int, clock *mfFrameClock, ent *pluginBackdropEntry) (*image.RGBA, bool, error) {
	for tries, skipped := 0, 0; tries < 8 && skipped < 1000; tries++ {
		var actualIdx, flags uint32
		var ts int64
		var sample *mfComObj
		hr := mfReadSample(m.reader, mfSourceReaderFirstVideoStream, &actualIdx, &flags, &ts, &sample)
		if mfHrFailed(hr) {
			if sample != nil {
				mfComRelease(sample)
			}
			return nil, false, fmt.Errorf("ReadSample failed: 0x%08x", uint32(hr))
		}
		if flags&mfSourceReaderFlagCurrentType != 0 {
			_ = m.refreshFormat(maxW, maxH)
		}
		if flags&mfSourceReaderFlagEndOfStream != 0 {
			if sample != nil {
				mfComRelease(sample)
			}
			return nil, true, nil
		}
		if sample == nil {
			continue
		}
		var buf *mfComObj
		if clock != nil && clock.last >= 0 && ts >= clock.last && ts-clock.last < clock.minDelta() {
			mfComRelease(sample)
			skipped++
			tries-- // Dropping a sample to keep playback speed is not a read failure.
			continue
		}
		hr = mfSampleConvertToContiguous(sample, &buf)
		mfComRelease(sample)
		if mfHrFailed(hr) || buf == nil {
			continue
		}
		var dataPtr *byte
		var maxLen, curLen uint32
		hr = mfBufferLock(buf, &dataPtr, &maxLen, &curLen)
		if mfHrFailed(hr) || dataPtr == nil || curLen == 0 {
			mfComRelease(buf)
			continue
		}
		src := unsafe.Slice(dataPtr, int(curLen))
		img := convertRGB32Scaled(src, m.srcW, m.srcH, m.stride, m.outW, m.outH, ent)
		mfBufferUnlock(buf)
		mfComRelease(buf)
		if img != nil {
			if clock != nil {
				clock.schedule(ts, time.Now())
			}
			return img, false, nil
		}
	}
	return nil, false, nil
}

func convertRGB32Scaled(src []byte, srcW, srcH, stride, dstW, dstH int, ent *pluginBackdropEntry) *image.RGBA {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return nil
	}
	bottomUp := stride < 0
	absStride := stride
	if bottomUp {
		absStride = -stride
	}
	if absStride < srcW*4 {
		absStride = srcW * 4
	}
	if len(src) < absStride*srcH {
		return nil
	}
	var out *image.RGBA
	if ent == nil {
		out = image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	} else {
		out = ent.takeRGBA(dstW, dstH)
	}
	dstPix := out.Pix
	for y := 0; y < dstH; y++ {
		sy := y * srcH / dstH
		if bottomUp {
			sy = srcH - 1 - sy
		}
		sRow := sy * absStride
		dRow := y * dstW * 4
		if srcW == dstW {
			s, d := src[sRow:sRow+4*srcW], dstPix[dRow:dRow+4*dstW]
			for i := 0; i+3 < len(s); i += 4 {
				d[i], d[i+1], d[i+2], d[i+3] = s[i+2], s[i+1], s[i], 255
			}
			continue
		}
		for x := 0; x < dstW; x++ {
			sx := (x * srcW / dstW) * 4
			si := sRow + sx
			di := dRow + x*4
			// MFVideoFormat_RGB32 is BGRA in memory.
			dstPix[di] = src[si+2]
			dstPix[di+1] = src[si+1]
			dstPix[di+2] = src[si]
			dstPix[di+3] = 255
		}
	}
	return out
}

func (m *mfVideoReader) close() {
	if m.reader != nil {
		mfComRelease(m.reader)
		m.reader = nil
	}
	if m.byteStream != nil {
		mfComRelease(m.byteStream)
		m.byteStream = nil
	}
	if m.memStream != nil {
		mfComRelease(m.memStream)
		m.memStream = nil
	}
	if m.mfStarted {
		_, _, _ = procMFShutdown.Call()
		m.mfStarted = false
	}
	if m.coInited {
		_, _, _ = procCoUninitialize.Call()
		m.coInited = false
	}
}

func (m *pluginBackdropManager) startNativeVideoDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	ctx, cancel := context.WithCancel(context.Background())
	ent.mu.Lock()
	if ent.stopped {
		ent.mu.Unlock()
		cancel()
		return false
	}
	ent.cancelVideo = cancel
	ent.videoStarted = true
	ent.videoEngine = "mf"
	ent.mu.Unlock()

	targetFPS := ent.spec.VideoFPS()
	ready := make(chan bool, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		dispW, dispH := m.targetDisplaySize()
		reader, err := openMFVideoReaderFit(mediaPath, dispW, dispH, ent.spec.Fit)
		if err != nil {
			log.Printf("backdrop mf open %q: %v", mediaPath, err)
			ent.mu.Lock()
			ent.videoFallback = true
			ent.videoStarted = false
			ent.videoEngine = ""
			ent.mu.Unlock()
			ready <- false
			ent.wakeVideo()
			return
		}
		defer reader.close()

		// Decode one frame synchronously enough for callers to know MF works cleanly.
		clock := newMFFrameClock(reader.fps, targetFPS)
		firstFrame, _, err := reader.nextCappedFrame(dispW, dispH, &clock)
		if err != nil || firstFrame == nil {
			if err != nil {
				log.Printf("backdrop mf first frame %q: %v", mediaPath, err)
			}
			ent.mu.Lock()
			ent.videoFallback = true
			ent.videoStarted = false
			ent.videoEngine = ""
			ent.mu.Unlock()
			ready <- false
			ent.wakeVideo()
			return
		}
		ent.postRGBA(firstFrame)
		ready <- true

		fps := float64(targetFPS)
		if reader.fps > 0 && reader.fps < fps {
			fps = reader.fps
		}
		interval := time.Duration(float64(time.Second) / fps)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ent.isIdle(time.Now()) {
					ticker.Stop()
					if !ent.waitVideoActive(ctx) {
						return
					}
					ticker.Reset(interval)
				}
				img, eof, err := reader.readFrame(dispW, dispH, &clock, ent)
				if err != nil {
					log.Printf("backdrop mf read %q: %v", mediaPath, err)
					ent.mu.Lock()
					ent.videoFallback = true
					ent.videoFrame = nil
					ent.videoW, ent.videoH = 0, 0
					ent.videoStarted = false
					ent.videoEngine = ""
					ent.mu.Unlock()
					if m.onFrame != nil {
						m.onFrame()
					}
					return
				}
				if eof {
					clock.last = -1
					_ = mfSetCurrentPositionZero(reader.reader)
					continue
				}
				if img == nil {
					continue
				}
				ent.postRGBA(img)
			}
		}
	}()

	select {
	case ok := <-ready:
		return ok
	case <-time.After(3 * time.Second):
		// Still initializing on a huge file; let it continue in background.
		return true
	}
}

func decodeVideoFirstFrameNative(path string, maxW, maxH int) (image.Image, int, int, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	reader, err := openMFVideoReaderFit(path, maxW, maxH, "contain")
	if err != nil {
		return nil, 0, 0, err
	}
	defer reader.close()

	img, eof, err := reader.nextFrame(maxW, maxH)
	if err != nil {
		return nil, 0, 0, err
	}
	if eof || img == nil {
		return nil, 0, 0, fmt.Errorf("no video frame decoded from %q", path)
	}
	b := img.Bounds()
	return img, max(1, b.Dx()), max(1, b.Dy()), nil
}
