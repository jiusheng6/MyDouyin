package app

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	livepkg "douyin/internal/live"
	"douyin/internal/yt"

	"github.com/egoist/mygo/ui"
)

// addPlayingTab opens a MyYouTube tab whose video plays, and shows it.
func addPlayingTab(a *app, id string) (*browserTab, *fakeHGVideoPlayer) {
	tab := a.openModeBrowserTab(modeYouTube, false)
	vp := &fakeHGVideoPlayer{playing: true, pos: 15 * time.Second, dur: time.Hour}
	v := yt.Video{ID: id, Title: id}
	tab.yt.player = &ytPlayer{video: v, pl: players{vp: vp}}
	tab.yt.stack = []*ytPage{{kind: ytPagePlayer, title: v.Title, video: v}}
	return tab, vp
}

func wantVolume(t *testing.T, what string, vp *fakeHGVideoPlayer, want float64) {
	t.Helper()
	if math.Abs(vp.volume-want) > 1e-6 || vp.muted != (want == 0) {
		t.Fatalf("%s: plays at %v, muted %v; want %v", what, vp.volume, vp.muted, want)
	}
}

// The player's volume keys, wheel and slider set every tab, or with
// 标签页独立音量 on only the one shown (#1574).
func TestTabVolumePlayerControls1574(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(onOff(own, "own", "shared"), func(t *testing.T) {
			a, _, back := newWindowsApp(t)
			if a.browser.ownVolume {
				t.Fatal("on by default")
			}
			_, front := addPlayingTab(a, "front")
			a.setVolume(0.6, false)
			a.setTabsOwnVolume(own)
			tt := drawWindow(t, a)
			both := func(what string, want float64) {
				t.Helper()
				wantVolume(t, what+", the tab shown", front, want)
				wantVolume(t, what+", the other tab", back, onOff(own, 0.6, want))
			}
			both("at first", 0.6)

			tt.Key(ui.Shift, ui.KeyEqual)
			tt.Frame()
			both("after the volume key", 0.65)

			speaker, ok := tt.Find("音量")
			if !ok {
				t.Fatal("no volume button")
			}
			x, y := speaker.X+speaker.W/2, speaker.Y+speaker.H/2
			tt.Move(x, y)
			tt.Scroll(x, y, 0, 120)
			tt.Frame()
			both("after the wheel", 0.6)

			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			slider, ok := tt.Find("音量大小")
			if !ok {
				t.Fatal("no volume slider under the pointer")
			}
			tt.Click("音量大小") // its middle
			tt.Frame()
			got := front.volume
			if math.Abs(got-0.5) > 0.03 {
				t.Fatalf("a click in the middle of the slider %v set %v", slider, got)
			}
			both("after the slider", got)
		})
	}
}

// A mute in the player is the shown tab's too, and each tab comes back at
// the volume and the mute it was left with.
func TestTabVolumeFollowsTab1574(t *testing.T) {
	a, tab1, vp1 := newWindowsApp(t)
	tab2, vp2 := addPlayingTab(a, "two")
	a.setVolume(0.6, false)
	a.setTabsOwnVolume(true)

	a.setVolume(0.2, false)
	a.activateBrowserTab(tab1.id)
	if a.volume != 0.6 || a.muted {
		t.Fatalf("the first tab's player shows %v, muted %v; want 0.6", a.volume, a.muted)
	}
	a.setVolume(a.volume, true)
	wantVolume(t, "the tab muted", vp1, 0)
	wantVolume(t, "the tab behind it", vp2, 0.2)

	a.activateBrowserTab(tab2.id)
	if a.volume != 0.2 || a.muted {
		t.Fatalf("the second tab's player shows %v, muted %v; want 0.2 with sound", a.volume, a.muted)
	}
	a.nudgeVolume(0.05)
	wantVolume(t, "the second tab turned up", vp2, 0.25)
	wantVolume(t, "the first, still muted", vp1, 0)

	// The tab strip's mute and the player's are one.
	a.toggleMuteBrowserTab(tab1.id)
	wantVolume(t, "the first tab unmuted from the strip", vp1, 0.6)
	a.toggleMuteBrowserTab(tab2.id)
	if !a.muted {
		t.Fatal("the shown tab's player does not show the strip's mute")
	}

	a.setGlobalMute(true)
	wantVolume(t, "under 全局静音", vp1, 0)
	a.setGlobalMute(false)
	wantVolume(t, "after 全局静音", vp1, 0.6)
}

func TestTabVolumeNewTab1574(t *testing.T) {
	a, _, _ := newWindowsApp(t)
	a.setVolume(0.6, false)
	a.setTabsOwnVolume(true)
	a.setVolume(0.1, true)
	a.openNewBrowserTab()
	if a.volume != 0.6 || a.muted {
		t.Fatalf("a new tab starts at %v, muted %v; want the main volume 0.6", a.volume, a.muted)
	}
	a.startupVolPct = 30
	_, vp := addPlayingTab(a, "new")
	a.browserApplyAllBackgroundVolumes()
	wantVolume(t, "a new tab with 固定启动音量 at 30%", vp, 0.3)
}

// Turning the switch either way changes no tab's loudness, but for one
// louder than the tab shown, which joins it.
func TestTabVolumeSwitch1574(t *testing.T) {
	a, tab1, vp1 := newWindowsApp(t)
	tab2, vp2 := addPlayingTab(a, "two")
	tab3, vp3 := addPlayingTab(a, "three")
	a.setVolume(0.8, false)
	a.setBrowserTabVolumeScale(tab1.id, 0.5)
	check := func(what string, v1, v2, v3 float64) {
		t.Helper()
		wantVolume(t, what+", first tab", vp1, v1)
		wantVolume(t, what+", second tab", vp2, v2)
		wantVolume(t, what+", third tab", vp3, v3)
	}
	check("shared", 0.4, 0.8, 0.8)
	a.setTabsOwnVolume(true)
	check("own", 0.4, 0.8, 0.8)
	a.setTabsOwnVolume(false)
	check("shared again", 0.4, 0.8, 0.8)
	a.setVolume(0.4, false)
	check("the volume all share halved", 0.2, 0.4, 0.4)

	a.setTabsOwnVolume(true)
	a.activateBrowserTab(tab2.id)
	a.setVolume(1, false)
	a.toggleMuteBrowserTab(tab3.id)
	a.activateBrowserTab(tab1.id)
	check("own, set apart", 0.2, 1, 0)
	a.setTabsOwnVolume(false)
	check("joined at the first tab's", 0.2, 0.2, 0)
}

// The tab menu's 标签页音量 shows and sets the volume the player does.
func TestTabVolumeMenu1574(t *testing.T) {
	a, _, vp1 := newWindowsApp(t) // "A Video"
	_, vp2 := addPlayingTab(a, "two")
	a.setVolume(0.6, false)
	a.setTabsOwnVolume(true)
	a.setVolume(0.35, false)
	tt := drawWindow(t, a)
	choose := func(title, menu, item string) {
		t.Helper()
		if err := tt.RightClick(title); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !slices.Contains(tt.Menu(), menu) {
			t.Fatalf("%s's menu %q has no %q", title, tt.Menu(), menu)
		}
		if err := tt.ChooseMenuItem(menu, item); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose("two", "标签页音量 · 35%", "75%")
	if a.volume != 0.75 {
		t.Fatalf("the player shows %v after 75%% in the tab's menu", a.volume)
	}
	wantVolume(t, "the tab shown", vp2, 0.75)
	wantVolume(t, "the other tab", vp1, 0.6)
	choose("A Video", "标签页音量 · 60%", "25%")
	wantVolume(t, "the tab shown", vp2, 0.75)
	wantVolume(t, "the other tab", vp1, 0.25)
}

// MyLive's cells keep their own volumes, times the tab's 标签页音量.
func TestTabVolumeLiveTab1574(t *testing.T) {
	a, _, _ := newWindowsApp(t)
	live := a.openModeBrowserTab(modeLive, false)
	vp := &fakeHGVideoPlayer{playing: true}
	cell := newLiveCell(0)
	cell.platform, cell.roomID, cell.volume, cell.pl.vp = livepkg.PlatformBili, "555", 0.8, vp
	live.ml.cells[0] = cell
	live.ml.modeSuspended = false
	a.setVolume(0.5, false)
	wantVolume(t, "shared", vp, 0.8)
	a.setTabsOwnVolume(true)
	wantVolume(t, "own", vp, 0.8)
	a.setBrowserTabVolumeScale(live.id, 0.5)
	wantVolume(t, "at 50% in the tab's menu", vp, 0.4)
}

func TestTabVolumeRestored1574(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a, _, _ := newTestBrowserApp()
	a.loadSettings(file)
	a.setBrowserMode(true)
	a.setVolume(0.6, false)
	tt := newTester(a)
	a.openSettings(settingsLook)
	a.settingsQuery = "标签页独立音量"
	tt.Frame()
	clickScrolled(t, tt, "标签页独立音量开关")
	tt.Frame()
	a.settingsOpen = false
	for _, v := range []float64{0.25, 0, 0.9} {
		a.openModeBrowserTab(modeYouTube, false)
		a.setVolume(v, false)
	}
	a.setVolume(0.9, true)
	flushTestSettings(t, a)

	b, _, _ := newTestBrowserApp()
	b.loadSettings(file)
	b.browserMaybeRestoreOnReady()
	if !b.browser.ownVolume || len(b.browser.tabs) != 4 {
		t.Fatalf("restored: own %v, %d tabs", b.browser.ownVolume, len(b.browser.tabs))
	}
	if b.volume != 0.9 || !b.muted {
		t.Fatalf("the tab shown is at %v, muted %v; want 0.9 muted", b.volume, b.muted)
	}
	for i, want := range []float64{0.6, 0.25, 0} {
		b.activateBrowserTab(b.browser.tabs[i].id)
		if b.volume != want || b.muted {
			t.Fatalf("tab %d is at %v, muted %v; want %v", i, b.volume, b.muted, want)
		}
	}
	b.openNewBrowserTab()
	if b.volume != 0.6 {
		t.Fatalf("a new tab after the restart is at %v, want 0.6", b.volume)
	}
}

// The switch goes to every window; the tabs' volumes stay in theirs, and a
// tab moved to another window or closed and reopened keeps its own.
func TestTabVolumeWindows1574(t *testing.T) {
	a, tab1, vp1 := newWindowsApp(t)
	tab2, vp2 := addPlayingTab(a, "two")
	a.setVolume(0.6, false)
	a.setTabsOwnVolume(true)
	a.setVolume(0.3, false)
	if !a.tearOffTab(tab2.id, a.nextFrame()) {
		t.Fatal("no second window")
	}
	w := a.windows[0]
	first, second := drawWindow(t, a), drawWindow(t, w)
	frames := func() {
		for range 3 {
			second.Frame()
			first.Frame()
		}
	}
	frames()
	if !w.browser.ownVolume || w.volume != 0.3 || a.volume != 0.6 {
		t.Fatalf("second window: own %v at %v, first at %v; want 0.3 and 0.6", w.browser.ownVolume, w.volume, a.volume)
	}
	w.setVolume(0.1, false)
	w.dockLabels = true // a setting the windows share, which has them all load
	frames()
	wantVolume(t, "the second window's tab", vp2, 0.1)
	wantVolume(t, "the first window's tab", vp1, 0.6)
	if !a.dockLabels {
		t.Fatal("the windows no longer share settings")
	}

	a.setTabsOwnVolume(false)
	frames()
	if w.browser.ownVolume || a.volume != w.volume {
		t.Fatalf("off: second window own %v at %v, first at %v", w.browser.ownVolume, w.volume, a.volume)
	}

	a.setTabsOwnVolume(true)
	a.activateBrowserTab(tab1.id)
	a.setVolume(0.45, false)
	a.closeBrowserTab(tab1.id)
	if a.reopenClosedBrowserTab() != tab1 || a.volume != 0.45 {
		t.Fatalf("the tab reopened is at %v, want 0.45", a.volume)
	}
}

// A player behind the tab shown that sets its sound as it loads on takes its
// own tab's, and leaves the shown tab's as it is.
func TestTabVolumeBackgroundPlayer1574(t *testing.T) {
	a, back, vp1 := newWindowsApp(t)
	_, vp2 := addPlayingTab(a, "two")
	a.setVolume(0.6, false)
	a.setTabsOwnVolume(true)
	a.setVolume(0.2, true)
	for len(a.posted) > 0 {
		<-a.posted
	}
	a.postTab(back.yt, func() { a.ytApplyVolume(a.sound(modeYouTube)) })
	(<-a.posted)()
	wantVolume(t, "the tab behind", vp1, 0.6)
	wantVolume(t, "the tab shown", vp2, 0)
	if a.volume != 0.2 || !a.muted {
		t.Fatalf("the shown tab's player shows %v, muted %v; want 0.2 muted", a.volume, a.muted)
	}
}
