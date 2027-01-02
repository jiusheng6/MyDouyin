package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	livepkg "douyin/internal/live"
)

// saveLiveShot keeps a render for a look by eye, with LIVE_SHOT_DIR set.
func saveLiveShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("LIVE_SHOT_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func liveGridWithLines(t *testing.T, ly liveGridLayout) *myLiveTestEnv {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(ly)
	for i := range 3 {
		id := fmt.Sprint(1001 + i)
		env.backend.plans["huya:"+id] = livepkg.StreamPlan{
			Platform: livepkg.PlatformHuya, RoomID: id, State: livepkg.StateLive, FlvURL: "https://al.flv.huya.com/" + id + ".flv",
			Lines: []livepkg.Line{{ID: "a", Label: "极速 FLV 主线", Active: true, URL: "https://al.flv.huya.com/" + id + ".flv"}, {ID: "b", Label: "HLS 备线", URL: "https://al.hls.huya.com/" + id + ".m3u8"}},
		}
		a.liveOpenRoomInSlot(i, livepkg.PlatformHuya, id, "", fmt.Sprintf("%d号直播间", i+1), fmt.Sprintf("主播%d", i+1), "")
	}
	env.settle()
	return env
}

// #1915: 旋转 shows in 六宫格 and 九宫格 wherever the bar has room for it, and
// never pushes 互动 or 全屏 out of the pane.
func TestLiveRotateButtonFitsPane1915(t *testing.T) {
	env := liveGridWithLines(t, liveLayout3x3)
	a := env.a
	t.Cleanup(func() { uiEnglish.Store(false) })
	for _, english := range []bool{false, true} {
		uiEnglish.Store(english)
		for _, ly := range []liveGridLayout{liveLayout2x3, liveLayout3x3} {
			a.liveSetLayout(ly)
			for w := 1000; w <= 2400; w += 50 {
				env.tt.SetSize(w, 1200)
				env.tt.Move(float32(w)-1, 5)
				env.tt.Frame()
				env.tt.Move(400, 300)
				for range 3 {
					env.tt.Frame()
				}
				right := 289 + 6 + float32(w-289-12-8)/3
				chat, ok := env.tt.Find(tl("互动"))
				full, _ := env.tt.Find(tl("全屏播放"))
				if !ok || chat.W < 26 || chat.X+chat.W > right-7 || full.W < 30 {
					t.Fatalf("%s at %d (English %v): 互动 %+v 全屏 %+v, pane ends at %v", ly, w, english, chat, full, right)
				}
			}
			// The reporter's window: 2439 px at 150%.
			env.tt.SetSize(1626, 1229)
			env.advance(time.Second)
			env.tt.Move(400, 300)
			env.settle()
			saveLiveShot(t, env.tt, fmt.Sprintf("1915-rotate-%s-en=%v", ly, english))
			if btn, ok := env.tt.Find(tl("旋转画面")); !english && (!ok || btn.W < 30) { // English's chips leave it no room
				t.Fatalf("%s in a 1626 px window: no 旋转画面", ly)
			}
		}
	}
}

// #1915: dragging one pane's picture onto another swaps their rooms, or moves
// the room to an empty pane, without a new stream, a click or 放大.
func TestLiveDragPictureSwapsPanes1915(t *testing.T) {
	env := liveGridWithLines(t, liveLayout3x3)
	a, tt := env.a, env.tt
	tt.SetSize(1626, 1229)
	env.settle()
	l := a.ml
	one, two, three := l.cells[0], l.cells[1], l.cells[2]
	opened := len(env.opened)
	a.ml.focusCell(one)
	center := func(slot int) (float32, float32) {
		w, h := float32(1626-289-12)/3, float32(1229-topBarHeight-13)/3
		return 295 + w*(float32(slot%3)+0.5), topBarHeight + 7 + h*(float32(slot/3)+0.5)
	}
	drag := func(from, to int, release bool) {
		t.Helper()
		env.advance(time.Second)
		x, y := center(from)
		tt.Press(x, y)
		tt.Move(x+3, y)
		tt.Frame()
		if tt.HasText("拖到另一格互换位置") {
			t.Fatal("dragging before 4 px")
		}
		x, y = center(to)
		tt.Move(x, y)
		tt.Frame()
		if release {
			tt.Release(x, y)
			env.settle()
		}
	}
	same := func(want ...*liveCell) {
		t.Helper()
		for i, cell := range want {
			if cell != nil && (l.cells[i] != cell || cell.idx != i || !cell.pl.vp.Playing()) {
				t.Fatalf("pane %d: %q at %d", i+1, l.cells[i].title, cell.idx)
			}
		}
		if len(env.opened) != opened || l.maximizedSlot != -1 || a.fullScreen() || len(tt.Menu()) != 0 {
			t.Fatalf("streams %d (was %d), maximized %d, menu %q", len(env.opened), opened, l.maximizedSlot, tt.Menu())
		}
	}

	drag(1, 2, false)
	if !tt.HasText("与 #3 互换") || !tt.HasText("拖到另一格互换位置") {
		t.Fatalf("no feedback over a pane: %q", tt.Texts())
	}
	saveLiveShot(t, tt, "1915-drag-swap")
	x, y := center(4)
	tt.Move(x, y)
	tt.Frame()
	if !tt.HasText("移到 #5") {
		t.Fatal("no feedback over an empty pane")
	}
	saveLiveShot(t, tt, "1915-drag-empty")
	x, y = center(2)
	tt.Move(x, y)
	tt.Release(x, y)
	env.settle()
	same(one, three, two)
	if l.focusedSlot != 0 {
		t.Fatalf("a drag moved the focus to pane %d", l.focusedSlot+1)
	}
	if tt.HasText("与 #3 互换") {
		t.Fatal("feedback stays after the drop")
	}

	drag(2, 4, true) // to an empty pane
	same(one, three, nil, nil, two)
	if l.cells[2].hasRoom() {
		t.Fatal("the pane it left still has a room")
	}

	drag(4, 0, false) // given up
	tt.Key(0, ui.KeyEscape)
	x, y = center(0)
	tt.Release(x, y)
	env.settle()
	same(one, three, nil, nil, two)

	// A click still focuses, a double click still enlarges.
	env.advance(time.Second)
	x, y = center(4)
	tt.ClickAt(x, y)
	env.settle()
	if l.focusedSlot != 4 {
		t.Fatalf("a click focused pane %d, want 5", l.focusedSlot+1)
	}
	env.advance(time.Second)
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	env.settle()
	if l.maximizedSlot != 4 {
		t.Fatalf("a double click maximized %d", l.maximizedSlot)
	}
}
