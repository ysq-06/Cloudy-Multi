package d3d11

import (
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/renderdiag"
)

var nextRendererID atomic.Uint64

// One record per renderer, on its drawing thread. Never log frame contents.
// Count presentations, not draws: a deferred Present may fail or be dropped.
type displayStats struct {
	id                                                        uint64
	since                                                     time.Time
	first                                                     bool
	lastStatus                                                uint32
	full, partial, unchanged, deferred, failed, slow, resized int
	maxPresent                                                time.Duration
}

func (r *Renderer) startStats(adapter uintptr) {
	if !renderdiag.Enabled() {
		return
	}
	r.stats = &displayStats{id: nextRendererID.Add(1), since: time.Now()}
	var desc adapterDesc
	if failed(call(adapter, adapterGetDesc, uintptr(unsafe.Pointer(&desc)))) {
		desc = adapterDesc{}
	}
	mode := "flip-sequential"
	if r.bitblt {
		mode = "bitblt"
	} else if r.composed {
		mode = "composition"
	}
	renderdiag.Note("d3d11: id=%d adapter=%q vendor=0x%04x deviceID=0x%04x warp=%t presentation=%s partialAllowed=%t legacyEffects=%t",
		r.stats.id, syscall.UTF16ToString(desc.Description[:]), desc.VendorID, desc.DeviceID, r.warp, mode, r.ctx1 != 0, legacyEffects())
}

func (s *displayStats) record(r *Renderer, hr uintptr, elapsed time.Duration) {
	s.maxPresent = max(s.maxPresent, elapsed)
	if elapsed >= 100*time.Millisecond {
		s.slow++
	}
	if failed(hr) {
		s.failed++
		renderdiag.Note("d3d11: id=%d present-failed hr=%#x size=%dx%d partial=%t", s.id, uint32(hr), r.w, r.h, r.redrew == redrewPart)
	} else {
		if r.redrew == redrewPart {
			s.partial++
		} else {
			s.full++
		}
		if !s.first || s.lastStatus != uint32(hr) {
			renderdiag.Note("d3d11: id=%d present status=%#x size=%dx%d partial=%t", s.id, uint32(hr), r.w, r.h, r.redrew == redrewPart)
			s.first = true
		}
	}
	s.lastStatus = uint32(hr)
	s.flush(r, "interval")
}

func (s *displayStats) flush(r *Renderer, reason string) {
	interval := 30 * time.Second
	if renderdiag.GPUTrace.Load() {
		interval = time.Second
	}
	if reason == "interval" && time.Since(s.since) < interval {
		return
	}
	renderdiag.Note("d3d11: id=%d %s spanMs=%d size=%dx%d full=%d partial=%d unchanged=%d deferred=%d resized=%d failed=%d slowPresent100ms=%d maxPresentMs=%d", s.id, reason, time.Since(s.since).Milliseconds(), r.w, r.h, s.full, s.partial, s.unchanged, s.deferred, s.resized, s.failed, s.slow, s.maxPresent.Milliseconds())
	*s = displayStats{id: s.id, since: time.Now(), first: s.first, lastStatus: s.lastStatus}
}
