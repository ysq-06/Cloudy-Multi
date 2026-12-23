package app

// savedEffects are the effects that cost power, as they were before the
// power saver turned them off.
type savedEffects struct {
	LiquidGlass  bool `json:"liquidGlass"`
	GlobalGlass  bool `json:"globalGlass,omitempty"`
	GlassPanels  bool `json:"glassPanels"`
	SidebarGlass bool `json:"sidebarGlass,omitempty"`
	MainGlass    bool `json:"mainGlass,omitempty"`
	BarSpin      bool `json:"barSpin"`
	NpLight      bool `json:"npLight"`
	Fog          bool `json:"fog"`
	Smoke        bool `json:"smoke"`
}

// powerSaving reports whether power-saving behavior is currently active,
// combining the manual toggle with the OS power saver state when enabled.
func (a *app) powerSaving() bool {
	return a.settings.saving()
}

// backdropPausedByPowerSaver reports whether dynamic backdrops should pause
// while power saver is active.
func (a *app) backdropPausedByPowerSaver() bool {
	return a.powerSaving() && a.settings.powerSaverPauseBackdrop()
}

// syncSystemPowerSaver refreshes the runtime OS power saver flag and keeps
// the dynamic backdrop pause state aligned.
func (a *app) syncSystemPowerSaver() {
	active := systemPowerSaverActive()
	changed := active != a.settings.sysPowerSaver
	if changed {
		a.settings.sysPowerSaver = active
	}
	if a.pluginBackdrops != nil {
		a.pluginBackdrops.setPowerPaused(a.backdropPausedByPowerSaver())
	}
	if changed && a.settings.followSystemPowerSaver() {
		a.redraw()
	}
}

// setPowerSaver turns the effects that cost power off, keeping how they
// were, or puts them back as they were.
func (a *app) setPowerSaver(on bool) {
	s := &a.settings
	if on == s.PowerSaver {
		return
	}
	if on {
		s.SaverBefore = &savedEffects{
			LiquidGlass: s.LiquidGlass, GlobalGlass: s.GlobalGlass, GlassPanels: s.GlassPanels,
			SidebarGlass: s.SidebarGlass, MainGlass: s.MainGlass,
			BarSpin: s.BarSpin, NpLight: s.NpLight, Fog: s.Fog, Smoke: s.Smoke,
		}
		s.GlobalGlass, s.SidebarGlass, s.MainGlass, s.GlassPanels = false, false, false, false
		s.LiquidGlass, s.BarSpin, s.NpLight, s.Fog, s.Smoke = false, false, false, false, false
	} else if b := s.SaverBefore; b != nil {
		s.GlobalGlass, s.SidebarGlass, s.MainGlass, s.GlassPanels = b.GlobalGlass, b.SidebarGlass, b.MainGlass, b.GlassPanels
		s.LiquidGlass, s.BarSpin, s.NpLight, s.Fog, s.Smoke = b.LiquidGlass, b.BarSpin, b.NpLight, b.Fog, b.Smoke
	}
	s.PowerSaver = on
	if !on {
		s.SaverBefore = nil
	}
	if a.pluginBackdrops != nil {
		a.pluginBackdrops.setPowerPaused(a.backdropPausedByPowerSaver())
	}
	a.changed()
}

// leavePowerSaver ends the saver as the listener turns an effect back on by
// hand, leaving the others as they are now.
func (a *app) leavePowerSaver() {
	s := &a.settings
	if !s.PowerSaver {
		return
	}
	if s.GlassPanels || s.GlobalGlass || s.SidebarGlass || s.MainGlass || s.LiquidGlass || s.BarSpin || s.NpLight || s.Fog || s.Smoke {
		s.PowerSaver, s.SaverBefore = false, nil
		if a.pluginBackdrops != nil {
			a.pluginBackdrops.setPowerPaused(a.backdropPausedByPowerSaver())
		}
	}
}
