package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// #1914: a room's own window moves by its picture, wherever no control is;
// clicks, double clicks, the menu, the buttons and a zoomed picture's pan
// stay what they were.
func TestLiveWindowDragsByPicture1914(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1914", "", "拖动窗口", "主播甲", "")
	env.settle()
	lw := a.livePopOutCell(0)
	env.settle()
	drags := 0
	old := liveSystemDrag
	liveSystemDrag = func(*mygo.Window) bool { drags++; return true }
	t.Cleanup(func() { liveSystemDrag = old })

	tt := ui.NewTester(lw.view, 720, 1000)
	drag := func(x, y float32) {
		t.Helper()
		tt.Advance(time.Second) // apart from the last press: no double click
		tt.Move(x, y)
		tt.Frame()
		tt.Press(x, y)
		tt.Move(x+3, y+1)
		tt.Move(x+30, y+20)
		tt.Release(x+30, y+20)
		tt.Frame()
	}
	tt.Frame()
	for i, y := range []float32{200, 500, 900} {
		if drag(360, y); drags != i+1 {
			t.Fatalf("dragging the picture at y=%v: %d window drags, want %d", y, drags, i+1)
		}
	}

	// Pressing again right after a drag is a first click.
	tt.Press(360, 500)
	tt.Release(360, 500)
	if lw.winFS {
		t.Fatal("a click after a drag toggled 全屏")
	}
	tt.Advance(time.Second)
	tt.ClickAt(360, 500)
	tt.ClickAt(360, 500)
	tt.Frame()
	if !lw.winFS || drags != 3 {
		t.Fatalf("double click: 全屏 %v, drags %d", lw.winFS, drags)
	}
	if drag(360, 500); drags != 3 {
		t.Fatal("dragged a window in 全屏")
	}
	lw.winFS = false
	tt.Frame()

	tt.RightClickAt(360, 500)
	tt.Frame()
	if len(tt.Menu()) == 0 {
		t.Fatal("no right-click menu over the picture")
	}
	tt.CloseMenu()

	center := func(label string) (float32, float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %s in %q", label, tt.Texts())
		}
		return r.X + r.W/2, r.Y + r.H/2
	}
	for _, label := range []string{"开始录制", "静音", "互动"} {
		tt.Move(360, 990)
		tt.Frame()
		x, y := center(label)
		if drag(x, y); drags != 3 {
			t.Fatalf("a drag from %s moved the window", label)
		}
	}

	tt.Advance(time.Second)
	tt.Move(360, 990)
	tt.Frame()
	if err := tt.Click("暂停播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !lw.cell.paused {
		t.Fatal("暂停播放 did not pause")
	}
	if drag(200, 500); drags != 4 {
		t.Fatal("a paused picture does not move the window")
	}

	lw.cell.zoom.zoomTo(2)
	tt.Frame()
	if drag(360, 300); drags != 4 || lw.cell.zoom.panX == 0 {
		t.Fatalf("zoomed in: drags %d, pan %v; want the picture panned", drags, lw.cell.zoom.panX)
	}
}
