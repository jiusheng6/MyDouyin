package app

import (
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
	"douyin/internal/rr"
	"douyin/internal/yt"
)

// play1948 has the mode shown play fp, as its player page does.
func play1948(t *testing.T, a *app, fp *fakeHGVideoPlayer) {
	t.Helper()
	pl := players{vp: fp}
	switch a.mode {
	case modeDouyin, modeTikTok:
		p := &page{title: "视频", list: []*slot{{v: dy.Video{ID: "1"}, players: pl}}, done: true}
		a.pages, a.paused = append(a.pages, p), false
	case modeBili:
		v := bili.Video{BVID: "BV1"}
		a.bili.player = &biliPlayer{video: v, pl: pl}
		a.bili.stack = []*biliPage{{kind: biliPagePlayer, video: v}}
	case modeYouTube:
		a.yt.player = &ytPlayer{video: yt.Video{ID: "A"}, pl: pl}
		a.yt.stack = []*ytPage{{kind: ytPagePlayer}}
	case modeHongguo:
		a.hg.player = &hgPlayer{series: hg.Series{ID: "1"}, pl: pl}
		a.hg.stack = []*hgPage{{kind: hgPagePlayer}}
	case modeRenren:
		a.rr.player = &rrPlayer{drama: rr.Drama{ID: "1"}, pl: pl}
		a.rr.stack = []*rrPage{{kind: rrPagePlayer, player: a.rr.player}}
	case modeTVBox:
		a.tv.player = &tvPlayer{pl: pl}
		a.tv.stack = []*tvPage{{kind: tvPagePlayer}}
	default:
		p := a.activePlugin()
		p.player = &pluginPlayer{pl: pl}
		p.stack = []*pluginPage{{kind: pluginPagePlayer}}
	}
	if a.browser.on && !a.browserTabPlaying(a.browserActiveTab()) {
		t.Fatalf("%v does not play to begin with", a.mode)
	}
}

// #1948: leaving a tab pauses its video where it is, whichever way it is left,
// and coming back plays it on; one the user had paused stays paused. In the
// background nothing comes on again.
func TestLeavingTabPausesVideo1948(t *testing.T) {
	a, _ := allModesApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.setBrowserMode(true)
	away := a.openModeBrowserTab(modeFanqie, false)
	leave := map[string]func(){
		"another tab":    func() { a.activateBrowserTab(away.id) },
		"a new tab":      func() { a.openNewBrowserTab() },
		"another mode's": func() { a.browser.byMode = true; a.switchMode(modeFanqie); a.browser.byMode = false },
	}
	for _, m := range []appMode{modeDouyin, modeTikTok, modeBili, modeYouTube, modeHongguo, modeRenren, modeTVBox, pluginMode("dongpian")} {
		for how, leave := range leave {
			tab := a.openModeBrowserTab(m, false)
			fp := &fakeHGVideoPlayer{playing: true, pos: 30 * time.Second, dur: 300 * time.Second}
			play1948(t, a, fp)

			leave()
			if a.browser.activeID == tab.id {
				t.Fatalf("%v: still at the tab", m)
			}
			if fp.Playing() || a.browserTabPlaying(tab) {
				t.Errorf("%v, left for %s: plays on behind it", m, how)
			}
			if fp.isClosed() {
				t.Errorf("%v, left for %s: closed, not paused", m, how)
			}
			now = now.Add(2 * time.Second)
			a.browserTickBackgroundTabs(now)
			if fp.Playing() {
				t.Errorf("%v, left for %s: came on again behind it", m, how)
			}

			a.activateBrowserTab(tab.id)
			if !fp.Playing() || fp.isClosed() || !a.browserTabPlaying(tab) {
				t.Errorf("%v, back from %s: does not play on", m, how)
			}

			toggle, _ := a.browserVideoControl()
			toggle() // paused by the user
			leave()
			a.activateBrowserTab(tab.id)
			if fp.Playing() {
				t.Errorf("%v, back from %s: plays though the user had paused it", m, how)
			}
			leave()
		}
	}
}

// #1948: 切走标签页后继续播放, 小窗 and what is only listened to play on.
func TestLeavingTabKeepsPlaying1948(t *testing.T) {
	for name, set := range map[string]func(*app){
		"切走标签页后继续播放": func(a *app) { a.browser.playBehind = true },
		"小窗":         func(a *app) { a.pipOn = true },
		"自动小窗":       func(a *app) { a.browser.autoPip = true },
	} {
		a, _ := allModesApp(t)
		a.setBrowserMode(true)
		a.openModeBrowserTab(modeBili, false)
		fp := &fakeHGVideoPlayer{playing: true, dur: 300 * time.Second}
		play1948(t, a, fp)
		set(a)
		a.openModeBrowserTab(modeFanqie, false)
		a.browserTickBackgroundTabs(a.clockNow().Add(time.Minute))
		if !fp.Playing() {
			t.Errorf("%s: the video stopped", name)
		}
	}

	a, _ := allModesApp(t)
	a.setBrowserMode(true)
	a.openModeBrowserTab(modeXimalaya, false)
	book := newFakeXMAudioPlayer("https://example.com/a.mp3", time.Hour)
	book.Play()
	a.xm.player = xmPlayerState{active: true, audio: book}
	a.openModeBrowserTab(modeFanqie, false)
	if !book.Playing() {
		t.Error("the audiobook stopped")
	}

	a.openModeBrowserTab(pluginMode("dongpian"), false)
	radio := &fakeHGVideoPlayer{playing: true}
	play1948(t, a, radio)
	a.activePlugin().player.stream = plugin.ResolvedStream{URLKind: "audio"}
	if !a.activePlugin().player.isAudioStage() {
		t.Fatal("not an audio stage")
	}
	a.openModeBrowserTab(modeFanqie, false)
	if !radio.Playing() {
		t.Error("a plugin's radio stopped")
	}
}

// #1948: a video that opens only after its tab was left does not sound there,
// and plays once the tab shows; a video 自动休眠 let go of plays on too.
func TestTabLeftWhileLoading1948(t *testing.T) {
	t.Parallel()
	gate := make(chan struct{}, 8)
	a, opened := newYTBackgroundApp(gate)
	a.browser.playBehind = false
	tab := a.openModeBrowserTab(modeYouTube, false)
	a.ytOpenVideo(yt.Video{ID: "A"})
	yp := a.yt.player
	other := a.openModeBrowserTab(modeYouTube, false)
	gate <- struct{}{}
	waitPosted(t, a, func() bool { return len(*opened) == 1 && !yp.loading })
	if (*opened)[0].Playing() || a.browserTabPlaying(tab) {
		t.Fatal("it came on behind the other tab")
	}
	plays := func(n int) {
		t.Helper()
		gate <- struct{}{}
		waitPosted(t, a, func() bool { return len(*opened) == n && yp.pl.vp != nil })
		if fp := (*opened)[n-1]; !fp.Playing() || yp.paused {
			t.Fatalf("back at the tab, video %d does not play", n)
		}
	}
	a.activateBrowserTab(tab.id)
	plays(2)

	a.activateBrowserTab(other.id)
	if (*opened)[1].Playing() || (*opened)[1].isClosed() {
		t.Fatal("not paused in place")
	}
	a.sleepBrowserTab(tab.id)
	a.activateBrowserTab(tab.id)
	plays(3)
}

// #1948: MyLive lets go of its rooms' streams as its tab is left, those still
// connecting too, and opens them again; a room in a window of its own plays on.
func TestLeavingLiveTab1948(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.setBrowserMode(true)
	tab := a.openModeBrowserTab(modeLive, false)
	env.settle()
	a.liveSetLayout(liveLayout1x2)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1", "", "", "", "")
	env.settle()
	first := env.lastPlayer()
	lw := a.liveOpenRoomInWindow(livepkg.PlatformHuya, "9", "", "", "", "")
	env.settle()
	window := env.lastPlayer()
	if first == window || !first.Playing() || !window.Playing() {
		t.Fatal("the rooms do not play")
	}
	a.liveOpenRoomInSlot(1, livepkg.PlatformHuya, "2", "", "", "", "") // still connecting

	other := a.openModeBrowserTab(modeBili, false)
	env.settle()
	l := tab.ml
	if !first.isClosed() || l.cells[0].pl.vp != nil || l.cells[1].pl.vp != nil {
		t.Fatal("the grid's rooms play on behind the tab")
	}
	if !window.Playing() || lw.cell.pl.vp == nil {
		t.Fatal("the room in its own window stopped")
	}

	a.activateBrowserTab(tab.id)
	env.settle()
	for i := range 2 {
		if vp := l.cells[i].pl.vp; vp == nil || !vp.Playing() {
			t.Errorf("back at the tab, room %d does not play", i+1)
		}
	}
	a.activateBrowserTab(other.id)
	if !window.Playing() {
		t.Error("the window's room stopped the second time")
	}
}

// #1948: switching modes without tabs stops every mode's video, which the tabs
// now match.
func TestLeavingModePausesVideo1948(t *testing.T) {
	a, _ := allModesApp(t)
	for _, m := range []appMode{modeDouyin, modeTikTok, modeBili, modeYouTube, modeHongguo, modeRenren, modeTVBox, pluginMode("dongpian")} {
		a.switchMode(m)
		fp := &fakeHGVideoPlayer{playing: true, dur: 300 * time.Second}
		play1948(t, a, fp)
		a.switchMode(modeFanqie)
		if fp.Playing() {
			t.Errorf("%v plays on behind another mode", m)
		}
	}
}

// #1948: a live room of a mode with one player is let go of too, not held
// paused to come back minutes late, and is connected to again.
func TestLeavingTabWithLiveRoom1948(t *testing.T) {
	a, _ := allModesApp(t)
	a.setBrowserMode(true)
	tab := a.openModeBrowserTab(modeBili, false)
	fp := &fakeHGVideoPlayer{playing: true}
	lp := &biliLivePlayer{room: bili.LiveRoom{RoomID: 7}, pl: players{vp: fp}}
	a.bili.live = lp
	a.bili.stack = []*biliPage{{kind: biliPageLive, live: lp.room}}
	a.openModeBrowserTab(modeFanqie, false)
	if !fp.isClosed() || a.browserTabPlaying(tab) {
		t.Fatal("the live room plays on behind the tab")
	}
	a.activateBrowserTab(tab.id)
	if got := a.bili.live; got == nil || got.paused || !got.loading && got.pl.vp == nil {
		t.Fatalf("back at the tab, the room is not connected to again: %+v", got)
	}
}

// 切走标签页后继续播放 is off at first, sits with the other tab settings, and is
// saved.
func TestPlayBehindSetting1948(t *testing.T) {
	a, tt := allModesApp(t)
	tt.SetSize(1180, 820)
	a.setBrowserMode(true)
	a.openSettings(settingsLook)
	a.settingsQuery = "切走"
	tt.Frame()
	if a.browser.playBehind || a.current().BrowserPlayBehind {
		t.Fatal("on at first")
	}
	saveLiveShot(t, tt, "1948-setting")
	if err := tt.Click("切走标签页后继续播放开关"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if s := a.current(); !s.BrowserPlayBehind {
		t.Fatal("not saved")
	} else {
		next, _ := allModesApp(t)
		next.applySettings(s, false, "")
		if !next.browser.playBehind {
			t.Fatal("not read back")
		}
	}
}
