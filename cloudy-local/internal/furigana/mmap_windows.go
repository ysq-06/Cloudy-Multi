//go:build windows

package furigana

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

type mappedFile struct {
	addr uintptr
	data []byte
}

// openMappedFile maps path read-only into the process address space using
// Win32 file mapping APIs without CGO. Both the file handle and section
// handle are closed immediately once the view is mapped.
func openMappedFile(path string) (*mappedFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size <= 0 {
		return nil, fmt.Errorf("furigana: empty flat dict %q", path)
	}
	maxInt := int64(^uint(0) >> 1)
	if size > maxInt {
		return nil, fmt.Errorf("furigana: flat dict too large: %d", size)
	}

	hMap, err := syscall.CreateFileMapping(
		syscall.Handle(f.Fd()),
		nil,
		syscall.PAGE_READONLY,
		uint32(uint64(size)>>32),
		uint32(uint64(size)),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("furigana: CreateFileMapping: %w", err)
	}
	defer syscall.CloseHandle(hMap)

	addr, err := syscall.MapViewOfFile(hMap, syscall.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return nil, fmt.Errorf("furigana: MapViewOfFile: %w", err)
	}
	// Reinterpret the OS mapping address via pointer-to-uintptr so go vet
	// does not treat a raw syscall return value as a Go heap pointer conversion.
	base := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	return &mappedFile{
		addr: addr,
		data: unsafe.Slice((*byte)(base), int(size)),
	}, nil
}

func (m *mappedFile) close() error {
	if m == nil || m.addr == 0 {
		return nil
	}
	addr := m.addr
	m.addr = 0
	m.data = nil
	return syscall.UnmapViewOfFile(addr)
}
