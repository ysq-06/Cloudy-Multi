//go:build windows && !mobile

package plugin

import (
	"syscall"
	"unsafe"
)

var (
	crypt32DLL          = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtect    = crypt32DLL.NewProc("CryptProtectData")
	procCryptUnprotect  = crypt32DLL.NewProc("CryptUnprotectData")
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procLocalFreeSecret = kernel32DLL.NewProc("LocalFree")
)

const cryptProtectUIForbidden = 0x1

type dpapiDataBlob struct {
	cbData uint32
	pbData *byte
}

func makeDataBlob(data []byte) dpapiDataBlob {
	if len(data) == 0 {
		return dpapiDataBlob{}
	}
	return dpapiDataBlob{
		cbData: uint32(len(data)),
		pbData: &data[0],
	}
}

func protectSecretBytes(pluginID string, plain []byte) ([]byte, error) {
	in := makeDataBlob(plain)
	entropy := makeDataBlob([]byte("cloudy-plugin-secret:" + pluginID))
	var out dpapiDataBlob
	r1, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, err
	}
	defer procLocalFreeSecret.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}

func unprotectSecretBytes(pluginID string, cipher []byte) ([]byte, error) {
	in := makeDataBlob(cipher)
	entropy := makeDataBlob([]byte("cloudy-plugin-secret:" + pluginID))
	var out dpapiDataBlob
	r1, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		uintptr(unsafe.Pointer(&entropy)),
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, err
	}
	defer procLocalFreeSecret.Call(uintptr(unsafe.Pointer(out.pbData)))
	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}
