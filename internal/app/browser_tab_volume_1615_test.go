package app

import (
	"math"
	"testing"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

// #1615: playing on after a pause keeps 标签页音量 and the tab's mute, in the
// feed and in a long video, shown or behind another tab.
func TestTabVolumeKeptOnResume1615(t *testing.T) {
	t.Parallel()
	a, _, _ := newTestBrowserApp()
	a.setBrowserMode(true)
	a.browser.playBehind = true
	a.setVolume(0.8, false)
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

	feed := a.openModeBrowserTab(modeDouyin, false)
	music := &fakeMusic{}
	a.pages = []*page{{list: []*slot{{v: dy.Video{ID: "v"}, players: players{vp: &fakeHGVideoPlayer{}, music: music}}}}}
	a.paused = false
	a.setBrowserTabVolumeScale(feed.id, 0.5)
	resumeFeed := func() float64 {
		a.flipPlayback()
		a.flipPlayback()
		return music.vol
	}
	if got := resumeFeed(); !near(got, 0.4) {
		t.Fatalf("the feed's video plays on at %v, want 0.4", got)
	}
	a.toggleMuteBrowserTab(feed.id)
	if got := resumeFeed(); got != 0 {
		t.Fatalf("a muted tab's video plays on at %v", got)
	}

	tab := a.openModeBrowserTab(modeBili, false)
	vp := &fakeHGVideoPlayer{playing: true}
	bp := &biliPlayer{video: bili.Video{BVID: "BV1"}, pl: players{vp: vp}}
	a.bili.player = bp
	a.setBrowserTabVolumeScale(tab.id, 0.25)
	resume := func() {
		a.biliTogglePlay()
		a.biliTogglePlay()
	}
	resume()
	if !vp.playing || vp.muted || !near(vp.volume, 0.2) {
		t.Fatalf("the long video plays on at %v, muted %v; want 0.2", vp.volume, vp.muted)
	}
	if a.volume != 0.8 {
		t.Fatalf("the slider moved to %v", a.volume)
	}

	other := a.openModeBrowserTab(modeBili, false)
	a.setBrowserTabVolumeScale(other.id, 0.5)
	a.browserWithTab(tab, resume)
	if !near(vp.volume, 0.2) {
		t.Fatalf("behind another tab it plays on at %v, want 0.2", vp.volume)
	}

	a.activateBrowserTab(tab.id)
	a.setTabsOwnVolume(true)
	a.setVolume(0.3, false)
	resume()
	if !near(vp.volume, 0.3) {
		t.Fatalf("under 标签页独立音量 it plays on at %v, want 0.3", vp.volume)
	}
}
