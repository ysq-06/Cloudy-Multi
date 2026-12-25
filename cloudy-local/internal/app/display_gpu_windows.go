//go:build windows

package app

import (
	"strings"
	"syscall"
	"unsafe"
)

type dxgiGUID struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

type dxgiAdapterDesc struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	AdapterLuid           [2]uint32
}

var iidDXGIFactory1 = dxgiGUID{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}

const (
	dxgiVtblRelease      = 2
	dxgiVtblEnumAdapters = 7
	dxgiVtblGetDesc      = 8
)

func dxgiSystemDir() string {
	buf := make([]uint16, 260)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) > len(buf) {
		return `C:\Windows\System32`
	}
	return syscall.UTF16ToString(buf[:n])
}

type dxgiObject struct {
	vtbl *[16]uintptr
}

//go:uintptrescapes
func dxgiCall(obj *dxgiObject, index int, args ...uintptr) uintptr {
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(unsafe.Pointer(obj)))
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(obj.vtbl[index], all...)
	return r
}

func dxgiRelease(obj **dxgiObject) {
	if *obj != nil {
		dxgiCall(*obj, dxgiVtblRelease)
		*obj = nil
	}
}

// queryPrimaryAdapter reads DXGI's first adapter without touching WMI.
func queryPrimaryAdapter() displayAdapterInfo {
	proc := syscall.NewLazyDLL(dxgiSystemDir() + `\dxgi.dll`).NewProc("CreateDXGIFactory1")
	if proc.Find() != nil {
		return displayAdapterInfo{}
	}
	var factory, adapter *dxgiObject
	hr, _, _ := proc.Call(uintptr(unsafe.Pointer(&iidDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if int32(uint32(hr)) < 0 || factory == nil {
		return displayAdapterInfo{}
	}
	defer dxgiRelease(&factory)
	if int32(uint32(dxgiCall(factory, dxgiVtblEnumAdapters, 0, uintptr(unsafe.Pointer(&adapter))))) < 0 || adapter == nil {
		return displayAdapterInfo{}
	}
	defer dxgiRelease(&adapter)
	var desc dxgiAdapterDesc
	if int32(uint32(dxgiCall(adapter, dxgiVtblGetDesc, uintptr(unsafe.Pointer(&desc))))) < 0 {
		return displayAdapterInfo{}
	}
	return displayAdapterInfo{
		Description:          strings.TrimSpace(syscall.UTF16ToString(desc.Description[:])),
		VendorID:             desc.VendorID,
		DeviceID:             desc.DeviceID,
		SubSysID:             desc.SubSysID,
		Revision:             desc.Revision,
		DedicatedVideoMemory: uint64(desc.DedicatedVideoMemory),
	}
}
