package app

import "github.com/egoist/mygo"

// Player changes include queue and metadata updates. Hold just one request
// across those updates, even when the window is minimized to the tray.
func (a *app) syncPlaybackAwake() {
	a.updatePlaybackAwake(mygo.Power.KeepAwake)
}

func (a *app) updatePlaybackAwake(acquire func(string, bool) func()) {
	want := !a.quitting && a.settings.KeepScreenOn && a.pl != nil && a.pl.Playing()
	if want && a.releasePlaybackAwake == nil {
		a.releasePlaybackAwake = acquire("Cloudy 播放时保持屏幕常亮", true)
	} else if !want && a.releasePlaybackAwake != nil {
		release := a.releasePlaybackAwake
		a.releasePlaybackAwake = nil
		release()
	}
}
