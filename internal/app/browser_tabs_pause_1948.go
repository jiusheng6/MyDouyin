package app

import "github.com/egoist/mygo/ui"

// 切走标签页时暂停 (#1948): a tab left for another one, or for another mode's
// under 按模式独立标签页, stops its video as switching modes does, and plays on
// once it shows again. A video waits paused where it is; a live room, or what
// opens only after its tab was left, lets its stream go and opens it again.
// 小窗, the windows of their own and the audiobooks play on, and so does every
// tab under 切走标签页后继续播放.

// browserPauseLeft stops what tab t, still the one installed, plays as the
// user leaves it.
func (a *app) browserPauseLeft(t *browserTab) {
	inPip := a.pipOn && (a.browser.autoPipTabID == 0 || a.browser.autoPipTabID == t.id)
	if a.browser.playBehind || inPip || a.split.on && a.split.side == t.mode {
		return
	}
	t.pausedBehind = true
	switch {
	case t.mode == modeLive: // rooms still connecting too
		if a.livePlaying() {
			a.browserStopBehind(t)
		}
	case !a.browserTabVideoPlays(t):
	case a.browserShowsLive():
		a.browserStopBehind(t)
	default:
		if toggle, playing := a.browserVideoControl(); playing {
			toggle()
			t.playOnShow = true
			a.browserCaptureCurrentIntoTab(t)
		} else { // it plays on under a page opened over it
			a.browserStopBehind(t)
		}
	}
}

// browserStopBehind lets go of what t plays; showing t opens it again.
func (a *app) browserStopBehind(t *browserTab) {
	a.browserSuspendTabMedia(t, true)
	t.released = true
}

// browserHoldBehind stops a video that came on in t after t was left.
func (a *app) browserHoldBehind(t *browserTab) {
	if t.pausedBehind && a.browserTabVideoPlays(t) {
		a.browserStopBehind(t)
	}
}

// browserTabVideoPlays is browserTabPlaying without what is only listened to.
func (a *app) browserTabVideoPlays(t *browserTab) bool {
	if t.mode == modeXimalaya || t.mode == modeFanqie || t.plugin != nil && t.plugin.player.isAudioStage() {
		return false
	}
	return a.browserTabPlaying(t)
}

// browserVideoControl is the player of the mode shown, without the audiobook
// that mainPlayControl falls back on.
func (a *app) browserVideoControl() (toggle func(), playing bool) {
	if a.isShortVideo() {
		return a.flipPlayback, !a.paused
	}
	if a.hgPlaying() || a.biliPlaying() || a.ytPlaying() || a.rrPlaying() || a.tvPlaying() || a.pluginPlaying() {
		return a.mainPlayControl()
	}
	return nil, false
}

// browserShowsLive reports whether what the mode shown plays is on air.
func (a *app) browserShowsLive() bool {
	switch {
	case a.isShortVideo():
		s := a.shownVideo()
		return s != nil && s.v.Live != nil
	case a.mode == modeBili:
		return a.biliLivePlaying()
	case a.mode == modeYouTube:
		return a.yt.player.isLive()
	case a.mode == modeTVBox:
		return a.tv.player.live
	case a.mode.isPlugin():
		return a.activePlugin().player.isLive()
	}
	return false
}

// browserUnpauseReleased has t's video, stopped as t was left and let go of
// since (自动休眠), open playing.
func browserUnpauseReleased(t *browserTab) {
	switch {
	case t.short != nil:
		t.short.paused = false
		if n := len(t.short.pages); n > 0 && t.short.pages[n-1] != nil {
			t.short.pages[n-1].paused = false
		}
	case t.bili != nil && t.bili.player != nil:
		t.bili.player.paused = false
	case t.yt != nil && t.yt.player != nil:
		t.yt.player.paused = false
	case t.hg != nil && t.hg.player != nil:
		t.hg.player.paused = false
	case t.rr != nil && t.rr.player != nil:
		t.rr.player.paused = false
	case t.tv != nil && t.tv.player != nil:
		t.tv.player.paused = false
	case t.plugin != nil && t.plugin.player != nil:
		t.plugin.player.paused = false
	}
}

// browserPlayBehindRow is the switch in 设置 → 浏览器标签页模式.
func (a *app) browserPlayBehindRow(s *settingsUI) {
	s.row("切走标签页后继续播放", "切到其他标签页时，原来的视频和直播在后台接着播。关闭时自动暂停，切回来再接着播；小窗、独立窗口和听书不受影响", func() {
		if ui.Switch(s.c.Key("browserPlayBehind"), &a.browser.playBehind).Label(tl("切走标签页后继续播放开关")).Changed() {
			a.saveSettings()
		}
	})
}

// holdBehind is browserHoldBehind, wired in init() to break the package-var
// init cycle through keyActions.
var holdBehind func(*app, *browserTab)

func init() {
	holdBehind = (*app).browserHoldBehind
	enText["切走标签页后继续播放"] = "Keep Playing in Background Tabs"
	enText["切走标签页后继续播放开关"] = "Keep playing in background tabs toggle"
	enText["切到其他标签页时，原来的视频和直播在后台接着播。关闭时自动暂停，切回来再接着播；小窗、独立窗口和听书不受影响"] = "Videos and live streams go on playing when you switch to another tab. Off, they pause, and play on once you come back. Mini player, separate windows and audiobooks aren't affected."
}
