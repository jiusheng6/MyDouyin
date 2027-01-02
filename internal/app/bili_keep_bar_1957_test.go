package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// stageTop1957 is the first row of the window from which x is the stage's black.
func stageTop1957(tt *ui.Tester, x int) int {
	img := tt.Image()
	run := 0
	for y := range img.Bounds().Dy() {
		if p := img.RGBAAt(x, y); p.R > 12 || p.G > 12 || p.B > 12 {
			run = 0
		} else if run++; run == 24 {
			return y - 23
		}
	}
	return -1
}

// 播放时保留顶栏与标签页 (#1957) keeps the account row, and the tabs over it,
// above the picture in 网页全屏 and in 沉浸 however long the video plays; the
// picture takes what is left, its bar in the window. Off, as it was before the
// setting, and in 全屏, the video has the window's top.
func TestBiliKeepsTopBar1957(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.orbit.theme = "light"
	bp := a.bili.player
	bp.drawerOpen, bp.dmLoading, bp.dmLoaded = false, false, true
	tt.SetSize(1280, 820)
	check := func(when string, bar, tabs bool, stageTop int) {
		t.Helper()
		bp.paused = false
		tt.Move(640, 500)
		for range 3 {
			tt.Advance(3 * time.Second) // what hides by itself is gone
			tt.Frame()
		}
		if _, ok := tt.Access("设置"); ok != bar {
			t.Errorf("%s: account row shows %v, want %v", when, ok, bar)
		}
		if _, ok := tt.Access("新建标签页"); ok != tabs {
			t.Errorf("%s: tabs show %v, want %v", when, ok, tabs)
		}
		if got := stageTop1957(tt, 300); got < stageTop-1 || got > stageTop+1 {
			t.Errorf("%s: the picture starts at %d, want %d", when, got, stageTop)
		}
		tt.Move(640, 520) // the bar under the picture
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if full, ok := tt.Access(onOff(a.videoFull(), "退出全屏", "全屏")); !ok || full.Bounds.Y+full.Bounds.H > 820 || full.Bounds.Y < 740 {
			t.Errorf("%s: the player's bar is out of the window: %v %+v", when, ok, full.Bounds)
		}
	}
	const tabsH = browserTopBarHeight
	for _, tabs := range []bool{false, true} {
		a.setBrowserMode(tabs)
		bp = a.bili.player
		h := onOff(tabs, int(tabsH), 0)
		name := onOff(tabs, "tabs, ", "")

		a.biliWatchLayout = "immersive"
		a.settingsSave.biliKeepTopBar = false
		check(name+"沉浸, off", false, tabs, h)
		a.settingsSave.biliKeepTopBar = true
		check(name+"沉浸, on", true, tabs, h+topBarHeight+4) // the page's own gap under its bar

		a.biliWatchLayout = ""
		a.toggleTheater()
		check(name+"网页全屏, on", true, tabs, h+topBarHeight)
		a.toggleFullScreen()
		check(name+"全屏, on", false, false, 0)
		a.toggleFullScreen()
		check(name+"back from 全屏", true, tabs, h+topBarHeight)
		a.settingsSave.biliKeepTopBar = false
		check(name+"网页全屏, off", false, false, 0)
		a.settingsSave.biliKeepTopBar = true
		tt.Frame()
		tt.Frame()
		if err := tt.Click("退出网页全屏"); err != nil || a.theater || a.bili.player != bp {
			t.Errorf("%sthe bar's back button: %v, theater %v; want the watch page again", name, err, a.theater)
		}
		tt.Frame()
	}

	// A window smaller than the regular layout is the video's alone.
	tt.SetSize(700, 420)
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Access("设置"); ok || !a.theater {
		t.Errorf("700x420: account row shows %v in 网页全屏 %v", ok, a.theater)
	}
}

// A live room's 网页全屏 keeps them too, and 搜索's key types in the field
// showing rather than leaving it (#1957).
func TestBiliLiveKeepsTopBar1957(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	room := bili.LiveRoom{RoomID: 7, Title: "深夜电台"}
	a.bili.player, a.bili.live = nil, &biliLivePlayer{room: room, startedAt: time.Now()}
	a.bili.stack = []*biliPage{{kind: biliPageLive, title: room.Title, live: room}}
	tt.SetSize(1280, 820)
	a.theater = true
	tt.Frame()
	if _, ok := tt.Access("设置"); ok {
		t.Fatal("off: the account row shows over a live room in 网页全屏")
	}
	a.settingsSave.biliKeepTopBar = true
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Access("设置"); !ok || !tt.HasText("深夜电台") {
		t.Fatalf("on: account row %v, %q", ok, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !a.theater || !tt.Focused("搜索") {
		t.Fatalf("搜索's key: 网页全屏 %v, field focused %v", a.theater, tt.Focused("搜索"))
	}
}

// 去黑边 fits the picture to what the bar and the tabs leave of the window
// (#1957), and to all of a window too small to have them.
func TestBiliKeepTopBarFit1957(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.setBrowserMode(true)
	a.theater, a.settingsSave.biliKeepTopBar = true, true
	tt.SetSize(1800, 900)
	tt.Frame()
	var wide, tall *fitAction
	ui.NewTester(func(c *ui.Context) {
		wide = a.fitSize(c, 1600, 900, 1800, 0, theaterPanel{})
		tall = a.fitSize(c, 900, 1600, 1800, 0, theaterPanel{})
	}, 1800, 900)
	stageH := float32(900 - topBarHeight - browserTopBarHeight)
	if wide == nil || wide.h != 900 || wide.w < stageH*16/9-1 || wide.w > stageH*16/9+1 {
		t.Errorf("16:9: %+v, want the stage's %v rows filled", wide, stageH)
	}
	if tall == nil || tall.h != 900 || tall.w < 505 || tall.w > 508 {
		t.Errorf("9:16: %+v, want the whole window the picture's", tall)
	}
}

func TestBiliKeepTopBarPersists1957(t *testing.T) {
	t.Parallel()
	file := t.TempDir() + "/settings.json"
	a := &app{settingsFile: file}
	a.loadSettings(file)
	if a.settingsSave.biliKeepTopBar {
		t.Fatal("on without having been chosen")
	}
	before := a.current()
	a.settingsSave.biliKeepTopBar = true
	if before.equal(a.current()) {
		t.Fatal("the switch alone is not a change to save and give the other windows")
	}
	a.saveSettings()
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	b := &app{}
	b.loadSettings(file)
	if !b.settingsSave.biliKeepTopBar {
		t.Fatal("lost over a restart")
	}
}
