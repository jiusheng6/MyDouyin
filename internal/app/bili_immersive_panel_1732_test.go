package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// The immersive layout keeps the side panel as the user last left it (#1732):
// for the next video whether it leads on from this one or not, for a 番剧, in a
// window too narrow to open it unasked, and after a restart. 经典 goes on by
// 打开视频后默认展开右侧面板, and what the panel does in 全屏 is not kept.
func TestBiliImmersivePanelIsKept1732(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.settingsFile = t.TempDir() + "/settings.json"
	a.biliWatchLayout, a.defaultVideoPanel = "immersive", ""
	tt.SetSize(1000, 800) // under biliDrawerDefaultMinW
	n := 0
	next := func() {
		n++
		a.biliOpenVideoInMain(bili.Video{AID: int64(400 + n), BVID: "BV1kept00000" + string(rune('0'+n)), CID: int64(4000 + n), Title: "下一个视频", Duration: 60e9}, 0, nil, false)
		tt.Frame()
		tt.Move(400, 400+float32(n)) // wakes the controls
		tt.Frame()
	}
	want := func(when string, open bool) {
		t.Helper()
		if got := a.bili.player.drawerOpen; got != open {
			t.Fatalf("%s: panel open %v, want %v", when, got, open)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; %q", label, err, tt.Texts())
		}
		tt.Frame()
	}

	next()
	want("never touched", false)
	click("展开侧栏")
	next()
	want("next video", true)
	a.biliOpenPGCInMain(77, 0, "某番剧", "", 0)
	tt.Frame()
	want("番剧", true)

	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(a.settingsFile)
	if b.biliImmersivePanel != "open" {
		t.Fatalf("after a restart: %q", b.biliImmersivePanel)
	}

	// 全屏 hides the panel; opening and shutting it there is for the moment.
	next()
	a.toggleTheater()
	tt.Frame()
	want("网页全屏", false)
	a.biliToggleDrawer()
	a.biliToggleDrawer()
	next()
	want("next video in 网页全屏", false)
	a.toggleTheater()
	tt.Frame()
	want("back from 网页全屏", true)

	a.biliWatchLayout = ""
	next()
	want("经典", false)
	a.biliToggleDrawer()
	a.biliToggleDrawer() // shut in 经典, which is not 沉浸's
	a.biliWatchLayout = "immersive"
	next()
	want("沉浸 again", true)

	a.defaultVideoPanel = "comments"
	tt.Key(0, ui.KeyX) // 打开/收起侧栏
	tt.Frame()
	want("shut by its key", false)
	tt.SetSize(1400, 800)
	next()
	want("after shutting it, over the default", false)

	bw := a.biliOpenVideoInWindow(nil, bili.Video{AID: 500, BVID: "BV1window0001", CID: 5000, Title: "独立窗口"}, 0, nil, false)
	win := newBiliWinTester(bw, 1400, 900)
	win.Frame()
	if bw.player.drawerOpen {
		t.Fatal("a window of its own opened the panel")
	}
	a.biliRightDo(bw.player, biliRightComments)
	next()
	want("opened by a right click in the window", true)
}
