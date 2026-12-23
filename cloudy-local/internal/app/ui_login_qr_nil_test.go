package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

func TestQRTileDoesNotPanicWhenOldNilBeforeAt(t *testing.T) {
	code, err := qr.Encode("https://example.com/login", qr.M)
	if err != nil {
		t.Fatal(err)
	}
	a := newTestApp()
	a.motion = motionFull
	a.lm.within = true
	// Reproduce upstream crash.log: q.old is nil while q.at is still in the future.
	a.lm.qr = qrTileState{
		lay:       layoutQR(code),
		old:       nil,
		at:        time.Now().Add(blowEnd),
		fromCloud: false,
		state:     "code",
	}

	view := func(c *ui.Context) {
		ui.Box(c).Size(240, 240).Children(func() {
			a.qrTile(c, "qq", "QQ 音乐", code, false, false)
		})
	}
	tt := ui.NewTester(view, 300, 300)
	tt.Advance(16 * time.Millisecond)
	tt.Advance(blowEnd + 100*time.Millisecond)
}
