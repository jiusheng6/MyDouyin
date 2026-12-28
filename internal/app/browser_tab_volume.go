package app

import "slices"

// 标签页独立音量 (#1574): each browser tab has a volume and a mute of its own.
//
// While it is on, a.volume and a.muted are those of the tab shown. setVolume
// writes them back to the tab, and showing another tab puts that one's in
// their place, so every slider, wheel and key of the players sets the tab it
// is in. MyLive's cells have had volumes of their own since #1276, so its
// tabs keep volumeScale, which multiplies those.

// tabsOwnVolume reports whether each tab has its own volume now.
func (a *app) tabsOwnVolume() bool { return a.browser.on && a.browser.ownVolume }

func (t *browserTab) mixesCells() bool { return t.kind == browserTabMode && t.mode == modeLive }

// newTabVolume is what a tab starts at: 固定启动音量, or else the volume
// there was when the tabs parted.
func (a *app) newTabVolume() float64 {
	if a.startupVolPct > 0 {
		return float64(a.startupVolPct) / 100
	}
	return a.browser.mainVolume
}

// ownTabVolume is t's own volume.
func (a *app) ownTabVolume(t *browserTab) float64 {
	return min(onOff(t.volumeSet, t.volume, a.newTabVolume()), a.maxVolume())
}

// tabVolume is what 标签页音量 shows and sets of t: its own volume, or its
// share of the volume all tabs have.
func (a *app) tabVolume(t *browserTab) float64 {
	if a.tabsOwnVolume() && t != nil && !t.mixesCells() {
		return a.ownTabVolume(t)
	}
	return browserTabVolumeScale(t)
}

// soundTab is the tab whose session of m is in place: the one shown, or one
// behind it that browserWithTab runs or whose audiobook plays on.
func (a *app) soundTab(m appMode) *browserTab {
	var s any
	switch m {
	case modeDouyin, modeTikTok, modeLive: // only the tab shown has theirs in place
	case modeBili:
		s = a.bili
	case modeYouTube:
		s = a.yt
	case modeHongguo:
		s = a.hg
	case modeFanqie:
		s = a.fq
	case modeRenren:
		s = a.rr
	case modeTVBox:
		s = a.tv
	case modeXimalaya:
		s = a.xm
	default:
		s = a.plugins[a.resolvePluginID(m)]
	}
	if t := a.browserBackgroundTabOf(s); t != nil {
		return t
	}
	if t := a.browserActiveTab(); t != nil && t.kind == browserTabMode && t.mode == m {
		return t
	}
	return nil
}

// keepTabVolume writes the volume just set back to the tab shown.
func (a *app) keepTabVolume() {
	if t := a.browserTabByID(a.browser.activeID); t != nil && a.tabsOwnVolume() {
		t.volume, t.volumeSet, t.muted = a.volume, true, a.muted
	}
}

// takeTabVolume makes t's volume the one the players set, as t comes to show.
func (a *app) takeTabVolume(t *browserTab) {
	if !a.tabsOwnVolume() {
		return
	}
	if a.split.on && !a.split.sideVolumeSet { // 分屏's side stays as loud as it was
		a.split.sideVolume, a.split.sideVolumeSet = a.volume, true
	}
	a.volume, a.muted = a.ownTabVolume(t), t.muted
	t.volume, t.volumeSet = a.volume, true
}

// savedVolume is the volume and the mute settings.json keeps for all tabs.
func (a *app) savedVolume() (float64, bool) {
	if a.tabsOwnVolume() {
		return a.browser.mainVolume, false
	}
	return a.volume, a.muted
}

// loadVolume puts the settings' volume in place, which leaves the tab shown
// at its own.
func (a *app) loadVolume(v float64, muted bool) {
	a.browser.mainVolume = v
	if t := a.browserTabByID(a.browser.activeID); t != nil && a.tabsOwnVolume() {
		v, muted = a.ownTabVolume(t), t.muted
	}
	a.setVolume(v, muted)
}

// setTabsOwnVolume turns 标签页独立音量 on or off in every window. Each tab
// goes on as loud as it is; only one louder than the tab shown comes down to
// it as they join again.
func (a *app) setTabsOwnVolume(on bool) {
	h := a.hostApp()
	if h.browser.ownVolume == on {
		return
	}
	shown := h
	if h.settingsWin != nil {
		shown = h.settingsWin
	}
	v := shown.volume
	for _, w := range h.allWindows() {
		if on {
			w.partTabVolumes()
		} else {
			w.joinTabVolumes(v)
		}
	}
	h.saveSettings()
	h.redraw()
}

func (a *app) partTabVolumes() {
	a.browser.ownVolume, a.browser.mainVolume = true, a.volume
	for _, t := range slices.Concat(a.browser.tabs, a.browser.closed) {
		if t == nil {
			continue
		}
		t.volume, t.volumeSet, t.muted = a.volume, true, t.muted || a.muted
		if !t.mixesCells() {
			t.volume, t.volumeScale = a.volume*browserTabVolumeScale(t), 0
		}
	}
	a.loadVolume(a.volume, a.muted)
}

func (a *app) joinTabVolumes(v float64) {
	for _, t := range slices.Concat(a.browser.tabs, a.browser.closed) {
		if t == nil {
			continue
		}
		own := a.ownTabVolume(t)
		t.volume, t.volumeSet = 0, false
		switch {
		case t.mixesCells():
		case own <= 0: // a share of the volume cannot be none
			t.muted = true
		case own < v:
			t.volumeScale = max(0.1, own/v)
		}
	}
	a.browser.ownVolume = false
	if a.browser.on { // each tab has kept its mute
		a.setVolume(v, false)
	}
}
