package ui

import (
	"sync/atomic"
	"time"
)

// LimitAnimationRate bounds automatic animation requests for this frame's
// window. A producer using RepaintOnDemand can still deliver faster frames.
func (p *Painter) LimitAnimationRate(fps int) {
	if fps > 0 {
		p.rt.animationInterval = max(p.rt.animationInterval, time.Second/time.Duration(fps))
	}
}

// PauseAnimations suppresses animation and painter timers for this view
// until its next build. State updates and Context.After still work.
func (c *Context) PauseAnimations() {
	if rt := c.runtime(); rt != nil {
		rt.pausedPaint = true
	}
}

// RepaintOnDemand lets a producer such as a video decoder request another
// paint from any goroutine. Call it while drawing each frame. There is no
// periodic wakeup. Input and state changes still rebuild the view.
func (p *Painter) RepaintOnDemand() func() {
	rt := p.rt
	rt.externalPaint = true
	// Reuse unchanged scene operations. A material outside a tracked Draw
	// can call this too to require painting the entire dependent scene.
	p.asks()
	if h, ok := rt.host.(*headless); ok {
		return h.requestFrame
	}
	if rt.wakePaint == nil {
		var queued atomic.Bool
		wake := func() {
			queued.Store(false)
			if rt.closed || !rt.externalPaint || rt.held || rt.pausedPaint {
				return
			}
			// A decoder flip is independent of a slower animation's pace.
			// Never turn a pending full frame into a repaint.
			rt.paceEvery = 1
			rt.host.requestFrame()
		}
		post := rt.host.post
		rt.wakePaint = func() {
			if queued.CompareAndSwap(false, true) {
				post(wake)
			}
		}
	}
	return rt.wakePaint
}
