package ui

import (
	"testing"
	"time"
)

type queuedPaintHost struct {
	*headless
	queue []func()
}

func TestVideoAnimationBudget(t *testing.T) {
	for _, build := range []bool{false, true} {
		active := true
		var wake func()
		tt := newRepaintTester(func(c *context) {
			if build {
				c.AnimationFrame()
			}
			coreBox(c).Size(40, 20).Draw(func(p *Painter, r Rect) {
				if active {
					p.LimitAnimationRate(60)
					wake = p.RepaintOnDemand()
				}
				p.AnimationFrame()
			})
		})
		h := &queuedPaintHost{headless: tt.h}
		tt.rt.host = h
		tt.rt.changed()
		if _, more := tt.frame(time.Millisecond); more || tt.rt.repaintDue.Sub(tt.clock) != time.Second/60 {
			t.Fatal("unpaced animation")
		}
		wake()
		h.queue[0]()
		if !h.requested.Load() {
			t.Fatal("decoder blocked")
		}
		if built, more := tt.frame(time.Second / 120); built != build || more {
			t.Fatalf("build %v more %v", built, more)
		}
		tt.clock = tt.rt.repaintDue
		tt.rt.repaintNow()
		if !h.requested.Load() {
			t.Fatal("timer lost")
		}
		active = false
		if _, more := tt.frame(0); !more || !tt.rt.repaintDue.IsZero() {
			t.Fatal("animation still limited after leaving video")
		}
	}
}

func TestRepaintVideoKeepsStaticDraw(t *testing.T) {
	static, video := 0, 0
	var wake func()
	tt := NewTester(func(c *Context) {
		Box(c).Size(20, 20).Draw(func(p *Painter, r Rect) { video++; wake = p.RepaintOnDemand() })
		Box(c).Size(20, 20).Draw(func(p *Painter, r Rect) { static++ })
	}, 60, 60)
	tt.Frame()
	a, b := static, video
	wake()
	tt.Advance(30 * time.Millisecond)
	if static != a || video != b+1 {
		t.Fatalf("static +%d video +%d", static-a, video-b)
	}
}

func TestPausedPaintStopsAndResumes(t *testing.T) {
	paused := true
	draws := 0
	tt := NewTester(func(c *Context) {
		if paused {
			c.PauseAnimations()
		}
		Box(c).Size(20, 20).Draw(func(p *Painter, r Rect) {
			draws++
			p.After(time.Millisecond)
			p.AnimationFrameRate(60)
		})
	}, 60, 60)
	tt.Frame()
	before := draws
	tt.Advance(time.Second)
	if draws != before || tt.FramePending() {
		t.Fatal("paused view still paints")
	}
	paused = false
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("resume did not restart animation")
	}
}

func (h *queuedPaintHost) post(fn func()) { h.queue = append(h.queue, fn) }

// Coalesce decoder bursts without displacing a state change or an input.
func TestRepaintOnDemandCoalesces(t *testing.T) {
	var wake func()
	draws := 0
	tt := newRepaintTester(func(c *context) {
		coreBox(c).Size(40, 20).Draw(func(p *Painter, r Rect) {
			draws++
			wake = p.RepaintOnDemand()
		})
	})
	h := &queuedPaintHost{headless: tt.h}
	tt.rt.host = h
	tt.rt.changed()
	tt.frame(time.Millisecond)
	for _, change := range []bool{false, true} {
		before := draws
		wake()
		wake()
		if len(h.queue) != 1 {
			t.Fatal("did not coalesce decoder wakeups")
		}
		if change {
			tt.rt.changed()
		}
		h.queue[0]()
		h.queue = nil
		if !tt.FramePending() {
			t.Fatal("decoder did not wake surface")
		}
		if built, more := tt.frame(time.Millisecond); built != change || more || draws != before+1 {
			t.Fatalf("state change %v: built %v, more %v, draws %d", change, built, more, draws-before)
		}
	}
}
