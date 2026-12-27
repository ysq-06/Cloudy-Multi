package app

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PDH reads GPU engine activity without polling WMI or starting a helper.
// A wildcard lets us see engines created after startup. Keep only this PID.
var (
	tracePDH     = windows.NewLazySystemDLL("pdh.dll")
	traceOpen    = tracePDH.NewProc("PdhOpenQueryW")
	traceAdd     = tracePDH.NewProc("PdhAddEnglishCounterW")
	traceCollect = tracePDH.NewProc("PdhCollectQueryData")
	traceRead    = tracePDH.NewProc("PdhGetFormattedCounterArrayW")
	traceClose   = tracePDH.NewProc("PdhCloseQuery")
)

type traceCounter struct {
	query, counter uintptr
	buf            []uint64
	prefix         string
}

// PDH_FMT_COUNTERVALUE_ITEM_W with a PDH_FMT_DOUBLE value on Windows x64.
type traceItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

func init() { openTraceCounter = newTraceCounter }

func newTraceCounter() (gpuReader, error) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return nil, fmt.Errorf("unsupported-architecture")
	}
	for _, p := range []*windows.LazyProc{traceOpen, traceAdd, traceCollect, traceRead, traceClose} {
		if p.Find() != nil {
			return nil, fmt.Errorf("pdh-unavailable")
		}
	}
	c := &traceCounter{prefix: fmt.Sprintf("pid_%d_", os.Getpid()), buf: make([]uint64, 8192)}
	if rc, _, _ := traceOpen.Call(0, 0, uintptr(unsafe.Pointer(&c.query))); rc != 0 {
		return nil, fmt.Errorf("open-%08x", uint32(rc))
	}
	path, _ := windows.UTF16PtrFromString(`\GPU Engine(*)\Utilization Percentage`)
	if rc, _, _ := traceAdd.Call(c.query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&c.counter))); rc != 0 {
		c.close()
		return nil, fmt.Errorf("add-%08x", uint32(rc))
	}
	traceCollect.Call(c.query) // establish the first rate sample
	return c, nil
}

func (c *traceCounter) close() { traceClose.Call(c.query) }

func (c *traceCounter) sample() (gpuLoad, error) {
	var load gpuLoad
	if rc, _, _ := traceCollect.Call(c.query); rc != 0 {
		return load, fmt.Errorf("collect-%08x", uint32(rc))
	}
	for range 3 {
		n := uint32(len(c.buf) * 8)
		var count uint32
		rc, _, _ := traceRead.Call(c.counter, 0x200, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&c.buf[0])))
		if uint32(rc) == 0x800007d2 && n < 16<<20 { // PDH_MORE_DATA
			c.buf = make([]uint64, int(n)/8+1024)
			continue
		}
		if rc != 0 {
			return load, fmt.Errorf("read-%08x", uint32(rc))
		}
		if uintptr(count)*unsafe.Sizeof(traceItem{}) > uintptr(len(c.buf)*8) {
			return load, fmt.Errorf("invalid-size")
		}
		for _, it := range unsafe.Slice((*traceItem)(unsafe.Pointer(&c.buf[0])), int(count)) {
			if it.name == nil || it.status > 1 || it.value < 0 || math.IsNaN(it.value) || math.IsInf(it.value, 0) {
				continue
			}
			c.include(&load, windows.UTF16PtrToString(it.name), it.value)
		}
		runtime.KeepAlive(c.buf)
		return load, nil
	}
	return load, fmt.Errorf("counter-list-changing")
}

func (c *traceCounter) include(g *gpuLoad, name string, value float64) {
	if !strings.HasPrefix(name, c.prefix) {
		return
	}
	_, kind, ok := strings.Cut(name, "_engtype_")
	if ok {
		g.add(kind, value)
	}
}
